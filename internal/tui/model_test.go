package tui_test

import (
	"bytes"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/badiwidya/mdr/internal/config"
	"github.com/badiwidya/mdr/internal/session"
	"github.com/badiwidya/mdr/internal/tui"
)

func updateModel(t *testing.T, m tui.Model, msg tea.Msg) (tui.Model, tea.Cmd) {
	t.Helper()

	updated, cmd := m.Update(msg)
	model, ok := updated.(tui.Model)
	if !ok {
		t.Fatalf("Update(%T) returned %T, want tui.Model", msg, updated)
	}
	return model, cmd
}

func updateNoCmd(t *testing.T, m tui.Model, msg tea.Msg) tui.Model {
	t.Helper()

	model, cmd := updateModel(t, m, msg)
	if cmd != nil {
		t.Fatalf("Update(%v) cmd = %v, want nil", msg, cmd)
	}
	return model
}

func keyMsg(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

func wantQuitCmd(t *testing.T, cmd tea.Cmd) {
	t.Helper()

	if cmd == nil {
		t.Fatal("cmd = nil, want quit command")
	}
	msg := cmd()
	if _, ok := msg.(tea.QuitMsg); !ok {
		t.Fatalf("quit cmd() = %T, want tea.QuitMsg", msg)
	}
}

func TestModelQuitKeys(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		msg     tea.KeyPressMsg
		wantCmd bool
	}{
		{name: "q quits", msg: keyMsg('q'), wantCmd: true},
		{name: "ctrl+c quits", msg: tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}, wantCmd: true},
		{name: "a ignored", msg: keyMsg('a'), wantCmd: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := session.New([]byte("hello\n"), 40, 10)
			m := tui.NewModel(s)
			if tt.wantCmd {
				_, cmd := updateModel(t, m, tt.msg)
				wantQuitCmd(t, cmd)
				return
			}
			updateNoCmd(t, m, tt.msg)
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

	updatedModel := updateNoCmd(t, m, tea.WindowSizeMsg{Width: 40, Height: 4})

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

func TestModelViewAppliesSessionTheme(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		theme      config.Theme
		wantBG     string
		wantStatus string
	}{
		{
			name:       "light",
			theme:      config.ThemeLight,
			wantBG:     "48;2;250;250;248",
			wantStatus: "\x1b[48;2;226;230;236;38;2;36;41;47m",
		},
		{
			name:       "dark",
			theme:      config.ThemeDark,
			wantBG:     "48;2;24;26;31",
			wantStatus: "\x1b[48;2;44;49;60;38;2;220;223;228m",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := session.New([]byte("hello\n"), 40, 5)
			s.SetTheme(tt.theme)
			if strings.Contains(s.StatusLine(), "\x1b") {
				t.Fatalf("StatusLine() = %q, want no escape", s.StatusLine())
			}
			view := tui.NewModel(s).View()
			lines := strings.Split(view.Content, "\n")
			if len(lines) != 5 {
				t.Fatalf("View() lines = %d, want 5: %q", len(lines), view.Content)
			}
			for i := 1; i < 4; i++ {
				if !strings.Contains(lines[i], tt.wantBG) {
					t.Errorf("trailing row %d = %q, want containing bg %q", i, lines[i], tt.wantBG)
				}
			}
			if !strings.HasPrefix(lines[4], tt.wantStatus) || !strings.HasSuffix(lines[4], "\x1b[0m") {
				t.Errorf("status row = %q, want prefix %q and reset suffix", lines[4], tt.wantStatus)
			}
		})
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
