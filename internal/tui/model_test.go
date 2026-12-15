package tui_test

import (
	"bytes"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/badiwidya/mdr/internal/session"
	"github.com/badiwidya/mdr/internal/tui"
)

func TestModelQuitKeys(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		msg     tea.KeyPressMsg
		wantCmd bool
	}{
		{name: "q quits", msg: tea.KeyPressMsg{Code: 'q', Text: "q"}, wantCmd: true},
		{name: "ctrl+c quits", msg: tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}, wantCmd: true},
		{name: "a ignored", msg: tea.KeyPressMsg{Code: 'a', Text: "a"}, wantCmd: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := session.New([]byte("hello\n"), 40, 10)
			m := tui.NewModel(s)
			_, cmd := m.Update(tt.msg)

			if tt.wantCmd {
				if cmd == nil {
					t.Fatalf("after %q cmd = nil, want quit command", tt.msg.String())
				}
				if _, ok := cmd().(tea.QuitMsg); !ok {
					t.Errorf("quit cmd() = %T, want tea.QuitMsg", cmd())
				}
			} else if cmd != nil {
				t.Errorf("after %q cmd = non-nil, want nil", tt.msg.String())
			}
		})
	}
}

func TestModelViewUsesAltScreen(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("# Heading\nBody"), 0, 0)
	m := tui.NewModel(s)
	if cmd := m.Init(); cmd != nil {
		t.Fatalf("Init() = %v, want nil", cmd)
	}

	updated, cmd := m.Update(tea.WindowSizeMsg{Width: 40, Height: 4})
	if cmd != nil {
		t.Fatalf("WindowSizeMsg Update cmd = %v, want nil", cmd)
	}
	updatedModel, ok := updated.(tui.Model)
	if !ok {
		t.Fatalf("Update returned %T, want tui.Model", updated)
	}

	view := updatedModel.View()
	if !view.AltScreen {
		t.Errorf("View().AltScreen = false, want true")
	}
	lines := strings.Split(view.Content, "\n")
	if len(lines) != 4 {
		t.Fatalf("View().Content lines = %d, want 4: %q", len(lines), view.Content)
	}
	if !strings.Contains(lines[0], "Heading") || strings.Contains(lines[0], "# Heading") {
		t.Errorf("lines[0] = %q, want styled Heading without raw delimiter", lines[0])
	}
	if lines[1] != "" {
		t.Errorf("lines[1] = %q, want blank separator between heading and body", lines[1])
	}
	if !strings.Contains(lines[2], "Body") {
		t.Errorf("lines[2] = %q, want containing Body", lines[2])
	}
	if !strings.HasPrefix(lines[3], "\x1b[7m") || !strings.HasSuffix(lines[3], "\x1b[0m") {
		t.Errorf("lines[3] = %q, want reverse-video status line", lines[3])
	}
	if !strings.Contains(lines[3], "All") {
		t.Errorf("lines[3] = %q, want containing All", lines[3])
	}
}

func TestRunExitsImmediatelyOnQ(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("hello\n"), 40, 10)
	var out bytes.Buffer
	err := tui.Run(s, bytes.NewBufferString("q"), &out)
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
	if !strings.Contains(out.String(), "\x1b[?1049h") {
		t.Errorf("Run() output missing alt-screen enter, got %q", out.String())
	}
	if !strings.Contains(out.String(), "\x1b[?1049l") {
		t.Errorf("Run() output missing alt-screen exit, got %q", out.String())
	}
}
