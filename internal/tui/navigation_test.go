package tui_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/badiwidya/mdr/internal/session"
	"github.com/badiwidya/mdr/internal/tui"
)

func navTUIDocContent(n int) []byte {
	parts := make([]string, 0, n)
	for i := 1; i <= n; i++ {
		parts = append(parts, fmt.Sprintf("Line %02d", i))
	}
	return []byte(strings.Join(parts, "\n\n"))
}

func navTUIDisplayedLines(n int) []string {
	lines := make([]string, 0, 2*n-1)
	for i := 1; i <= n; i++ {
		if i > 1 {
			lines = append(lines, "")
		}
		lines = append(lines, fmt.Sprintf("Line %02d", i))
	}
	return lines
}

func navTUIUpdate(t *testing.T, m tui.Model, msg tea.Msg) (tui.Model, tea.Cmd) {
	t.Helper()
	updated, cmd := m.Update(msg)
	model, ok := updated.(tui.Model)
	if !ok {
		t.Fatalf("Update returned %T, want tui.Model", updated)
	}
	return model, cmd
}

func navTUIKey(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

func navTUIWantNoQuit(t *testing.T, cmd tea.Cmd) {
	t.Helper()
	if cmd != nil {
		t.Fatalf("cmd = %v, want nil", cmd)
	}
}

func navTUIWantQuit(t *testing.T, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		t.Fatal("cmd = nil, want quit command")
	}
	msg := cmd()
	if _, ok := msg.(tea.QuitMsg); !ok {
		t.Fatalf("quit cmd() = %T, want tea.QuitMsg", msg)
	}
}

func navTUIViewLines(t *testing.T, m tui.Model, wantRows int) []string {
	t.Helper()
	view := m.View()
	if !view.AltScreen {
		t.Errorf("View().AltScreen = false, want true")
	}
	lines := strings.Split(view.Content, "\n")
	if len(lines) != wantRows {
		t.Fatalf("View() rows = %d, want %d: %q", len(lines), wantRows, view.Content)
	}
	return lines
}

func TestModelNavigationKeys(t *testing.T) {
	t.Parallel()

	s := session.New(navTUIDocContent(13), 40, 6)
	m := tui.NewModel(s)

	steps := []struct {
		name   string
		msg    tea.KeyPressMsg
		offset int
	}{
		{name: "j down", msg: navTUIKey('j'), offset: 1},
		{name: "k up", msg: navTUIKey('k'), offset: 0},
		{name: "ctrl+d half down", msg: tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}, offset: 2},
		{name: "ctrl+u half up", msg: tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}, offset: 0},
		{name: "f page down", msg: navTUIKey('f'), offset: 5},
		{name: "b page up", msg: navTUIKey('b'), offset: 0},
		{name: "ctrl+f page down", msg: tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl}, offset: 5},
		{name: "ctrl+b page up", msg: tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl}, offset: 0},
	}
	for _, step := range steps {
		var cmd tea.Cmd
		m, cmd = navTUIUpdate(t, m, step.msg)
		navTUIWantNoQuit(t, cmd)

		lines := navTUIViewLines(t, m, 6)
		want := navTUIDisplayedLines(13)[step.offset : step.offset+5]
		if !reflect.DeepEqual(lines[:5], want) {
			t.Errorf("after %s viewport = %q, want %q", step.name, lines[:5], want)
		}
		if !strings.HasPrefix(lines[5], "\x1b[7m") || !strings.HasSuffix(lines[5], "\x1b[0m") {
			t.Errorf("after %s status row = %q, want reverse-video status line", step.name, lines[5])
		}
	}
}

func TestModelShiftGJumpsToBottom(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		msg  tea.KeyPressMsg
	}{
		{name: "capital G", msg: tea.KeyPressMsg{Code: 'G', Text: "G"}},
		{name: "shift g", msg: tea.KeyPressMsg{Code: 'g', Mod: tea.ModShift}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := session.New(navTUIDocContent(11), 40, 6)
			m := tui.NewModel(s)
			updated, cmd := navTUIUpdate(t, m, tt.msg)
			navTUIWantNoQuit(t, cmd)

			lines := navTUIViewLines(t, updated, 6)
			want := navTUIDisplayedLines(11)[16:21]
			if !reflect.DeepEqual(lines[:5], want) {
				t.Errorf("viewport = %q, want last page %q", lines[:5], want)
			}
			if !strings.Contains(lines[5], "Bot") {
				t.Errorf("status row = %q, want containing Bot", lines[5])
			}
		})
	}
}

func TestModelGGJumpsToTop(t *testing.T) {
	t.Parallel()

	s := session.New(navTUIDocContent(11), 40, 6)
	m := tui.NewModel(s)

	var cmd tea.Cmd
	m, cmd = navTUIUpdate(t, m, navTUIKey('G'))
	navTUIWantNoQuit(t, cmd)

	m, cmd = navTUIUpdate(t, m, navTUIKey('g'))
	navTUIWantNoQuit(t, cmd)
	lines := navTUIViewLines(t, m, 6)
	if want := navTUIDisplayedLines(11)[16:21]; !reflect.DeepEqual(lines[:5], want) {
		t.Errorf("after first g viewport = %q, want still last page %q", lines[:5], want)
	}
	if !strings.Contains(lines[5], "Bot") {
		t.Errorf("after first g status row = %q, want containing Bot", lines[5])
	}

	m, cmd = navTUIUpdate(t, m, navTUIKey('g'))
	navTUIWantNoQuit(t, cmd)
	lines = navTUIViewLines(t, m, 6)
	if want := navTUIDisplayedLines(11)[:5]; !reflect.DeepEqual(lines[:5], want) {
		t.Errorf("after gg viewport = %q, want first page %q", lines[:5], want)
	}
	if !strings.Contains(lines[5], "Top") {
		t.Errorf("after gg status row = %q, want containing Top", lines[5])
	}
}

func TestModelViewPinsStatusBarToBottom(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("Hello"), 0, 0)
	s.SetDocumentName("note.md")
	m := tui.NewModel(s)

	updated, cmd := navTUIUpdate(t, m, tea.WindowSizeMsg{Width: 30, Height: 5})
	navTUIWantNoQuit(t, cmd)

	lines := navTUIViewLines(t, updated, 5)
	if lines[0] != "Hello" {
		t.Errorf("lines[0] = %q, want Hello", lines[0])
	}
	for i := 1; i <= 3; i++ {
		if lines[i] != "" {
			t.Errorf("lines[%d] = %q, want empty padding row", i, lines[i])
		}
	}
	wantStatus := "\x1b[7m" + s.StatusLine() + "\x1b[0m"
	if lines[4] != wantStatus {
		t.Errorf("lines[4] = %q, want %q", lines[4], wantStatus)
	}
	if !strings.Contains(lines[4], "note.md") || !strings.Contains(lines[4], "All") {
		t.Errorf("lines[4] = %q, want document name and All progress", lines[4])
	}
}

func TestModelHelpDismissVsQuit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		dismiss tea.KeyPressMsg
	}{
		{name: "q dismisses help", dismiss: navTUIKey('q')},
		{name: "esc dismisses help", dismiss: tea.KeyPressMsg{Code: tea.KeyEscape}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := session.New(navTUIDocContent(11), 60, 10)
			m := tui.NewModel(s)

			var cmd tea.Cmd
			m, cmd = navTUIUpdate(t, m, navTUIKey('?'))
			navTUIWantNoQuit(t, cmd)
			if !strings.Contains(m.View().Content, "Keyboard Shortcuts") {
				t.Fatalf("after ? View().Content = %q, want help overlay", m.View().Content)
			}

			m, cmd = navTUIUpdate(t, m, tt.dismiss)
			navTUIWantNoQuit(t, cmd)
			if strings.Contains(m.View().Content, "Keyboard Shortcuts") {
				t.Fatalf("after dismiss View().Content = %q, want help closed", m.View().Content)
			}

			_, cmd = navTUIUpdate(t, m, navTUIKey('q'))
			navTUIWantQuit(t, cmd)
		})
	}

	t.Run("ctrl+c quits even while help open", func(t *testing.T) {
		t.Parallel()

		s := session.New(navTUIDocContent(11), 60, 10)
		m := tui.NewModel(s)

		var cmd tea.Cmd
		m, cmd = navTUIUpdate(t, m, navTUIKey('?'))
		navTUIWantNoQuit(t, cmd)

		_, cmd = navTUIUpdate(t, m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
		navTUIWantQuit(t, cmd)
	})
}
