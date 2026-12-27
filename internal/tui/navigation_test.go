package tui_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/badiwidya/mork/internal/session"
	"github.com/badiwidya/mork/internal/tui"
)

func docContent(n int) []byte {
	parts := make([]string, 0, n)
	for i := 1; i <= n; i++ {
		parts = append(parts, fmt.Sprintf("Line %02d", i))
	}
	return []byte(strings.Join(parts, "\n\n"))
}

func displayedLines(n int) []string {
	lines := make([]string, 0, 2*n-1)
	for i := 1; i <= n; i++ {
		if i > 1 {
			lines = append(lines, "")
		}
		lines = append(lines, fmt.Sprintf("Line %02d", i))
	}
	return lines
}

func viewLines(t *testing.T, m tui.Model, wantRows int) []string {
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

	s := session.New(docContent(13), 40, 6)
	m := tui.NewModel(s)

	steps := []struct {
		name   string
		msg    tea.KeyPressMsg
		offset int
	}{
		{name: "j down", msg: keyMsg('j'), offset: 1},
		{name: "k up", msg: keyMsg('k'), offset: 0},
		{name: "ctrl+d half down", msg: tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}, offset: 2},
		{name: "ctrl+u half up", msg: tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}, offset: 0},
		{name: "f page down", msg: keyMsg('f'), offset: 5},
		{name: "b page up", msg: keyMsg('b'), offset: 0},
		{name: "ctrl+f page down", msg: tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl}, offset: 5},
		{name: "ctrl+b page up", msg: tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl}, offset: 0},
	}
	for _, step := range steps {
		m = updateNoCmd(t, m, step.msg)

		lines := viewLines(t, m, 6)
		want := displayedLines(13)[step.offset : step.offset+5]
		if !slices.Equal(lines[:5], want) {
			t.Errorf("after %s viewport = %q, want %q", step.name, lines[:5], want)
		}
		hasBadge := strings.Contains(lines[5], "\x1b[30;46m") && strings.HasSuffix(lines[5], "\x1b[0m")
		if strings.Contains(lines[5], "\x1b[7m") || !hasBadge {
			t.Errorf("after %s status row = %q, want progress badge and reset without reverse video", step.name, lines[5])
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

			s := session.New(docContent(11), 40, 6)
			m := tui.NewModel(s)
			updated := updateNoCmd(t, m, tt.msg)

			lines := viewLines(t, updated, 6)
			want := displayedLines(11)[16:21]
			if !slices.Equal(lines[:5], want) {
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

	s := session.New(docContent(11), 40, 6)
	m := tui.NewModel(s)

	m = updateNoCmd(t, m, keyMsg('G'))

	m = updateNoCmd(t, m, keyMsg('g'))
	lines := viewLines(t, m, 6)
	if want := displayedLines(11)[16:21]; !slices.Equal(lines[:5], want) {
		t.Errorf("after first g viewport = %q, want still last page %q", lines[:5], want)
	}
	if !strings.Contains(lines[5], "Bot") {
		t.Errorf("after first g status row = %q, want containing Bot", lines[5])
	}

	m = updateNoCmd(t, m, keyMsg('g'))
	lines = viewLines(t, m, 6)
	if want := displayedLines(11)[:5]; !slices.Equal(lines[:5], want) {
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

	updated := updateNoCmd(t, m, tea.WindowSizeMsg{Width: 30, Height: 5})

	lines := viewLines(t, updated, 5)
	if lines[0] != "Hello" {
		t.Errorf("lines[0] = %q, want Hello", lines[0])
	}
	for i := 1; i <= 3; i++ {
		if lines[i] != "" {
			t.Errorf("lines[%d] = %q, want empty padding row", i, lines[i])
		}
	}
	wantStatus := " note.md \x1b[2m" + strings.Repeat("─", 15) + "\x1b[0m \x1b[30;46m All \x1b[0m"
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
		{name: "q dismisses help", dismiss: keyMsg('q')},
		{name: "esc dismisses help", dismiss: tea.KeyPressMsg{Code: tea.KeyEscape}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := session.New(docContent(11), 60, 10)
			m := tui.NewModel(s)

			m = updateNoCmd(t, m, keyMsg('?'))
			if !strings.Contains(m.View().Content, "Keyboard Shortcuts") {
				t.Fatalf("after ? View().Content = %q, want help overlay", m.View().Content)
			}

			m = updateNoCmd(t, m, tt.dismiss)
			if strings.Contains(m.View().Content, "Keyboard Shortcuts") {
				t.Fatalf("after dismiss View().Content = %q, want help closed", m.View().Content)
			}

			_, cmd := updateModel(t, m, keyMsg('q'))
			wantQuitCmd(t, cmd)
		})
	}

	t.Run("ctrl+c quits even while help open", func(t *testing.T) {
		t.Parallel()

		s := session.New(docContent(11), 60, 10)
		m := tui.NewModel(s)

		m = updateNoCmd(t, m, keyMsg('?'))

		_, cmd := updateModel(t, m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
		wantQuitCmd(t, cmd)
	})
}

func TestModelMouseWheelScrollsThreeDisplayedLines(t *testing.T) {
	t.Parallel()

	m := tui.NewModel(session.New(docContent(5), 40, 6))
	for _, step := range []struct {
		button tea.MouseButton
		offset int
	}{
		{tea.MouseWheelDown, 3},
		{tea.MouseWheelRight, 3},
		{tea.MouseWheelDown, 4},
		{tea.MouseWheelDown, 4},
		{tea.MouseWheelUp, 1},
		{tea.MouseWheelUp, 0},
		{tea.MouseWheelUp, 0},
	} {
		m = updateNoCmd(t, m, tea.MouseWheelMsg{Button: step.button, X: 1, Y: 2})
		got := viewLines(t, m, 6)[:5]
		want := displayedLines(5)[step.offset : step.offset+5]
		if !slices.Equal(got, want) {
			t.Fatalf("after %v viewport = %q, want %q", step.button, got, want)
		}
	}
}
