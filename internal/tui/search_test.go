package tui_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/badiwidya/mork/internal/session"
	"github.com/badiwidya/mork/internal/tui"
)

func TestModelSearchKeysAndSpace(t *testing.T) {
	t.Parallel()

	doc := strings.Join([]string{
		"Intro line",
		"gap 1",
		"gap 2",
		"gap 3",
		"quiet quail one",
		"gap 4",
		"gap 5",
		"quiet quail two",
	}, "\n\n")
	s := session.New([]byte(doc), 50, 4)
	m := tui.NewModel(s)

	m = updateNoCmd(t, m, keyMsg('/'))
	for _, msg := range []tea.KeyPressMsg{
		keyMsg('q'),
		keyMsg('u'),
		keyMsg('i'),
		keyMsg('e'),
		keyMsg('t'),
		{Code: tea.KeySpace, Text: " "},
		keyMsg('q'),
		keyMsg('u'),
		keyMsg('a'),
		keyMsg('i'),
		keyMsg('l'),
	} {
		m = updateNoCmd(t, m, msg)
	}

	lines := viewLines(t, m, 4)
	if !strings.Contains(lines[3], "/quiet quail") || !strings.Contains(lines[3], "1/2") {
		t.Errorf("status row = %q, want /quiet quail and 1/2", lines[3])
	}
	if !strings.Contains(strings.Join(lines[:3], "\n"), "\x1b[1;43;30mquiet quail\x1b[0m") {
		t.Errorf("viewport = %q, want highlighted quiet quail", lines[:3])
	}

	m = updateNoCmd(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updateNoCmd(t, m, keyMsg('n'))
	lines = viewLines(t, m, 4)
	if !strings.Contains(lines[3], "2/2") {
		t.Errorf("after n status row = %q, want 2/2", lines[3])
	}

	m = updateNoCmd(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
	lines = viewLines(t, m, 4)
	if strings.Contains(lines[3], "quiet quail") {
		t.Errorf("after esc status row = %q, want search cleared", lines[3])
	}
	if strings.Contains(strings.Join(lines[:3], "\n"), "\x1b[1;43;30m") {
		t.Errorf("after esc viewport = %q, want highlights cleared", lines[:3])
	}

	_, cmd := updateModel(t, m, keyMsg('q'))
	wantQuitCmd(t, cmd)
}

func TestModelSearchCtrlCStillQuits(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("hello world"), 40, 6)
	m := tui.NewModel(s)

	m = updateNoCmd(t, m, keyMsg('/'))
	m = updateNoCmd(t, m, keyMsg('q'))
	m = updateNoCmd(t, m, tea.KeyPressMsg{Code: tea.KeyBackspace})

	_, cmd := updateModel(t, m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	wantQuitCmd(t, cmd)
}
