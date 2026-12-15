package tui_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/badiwidya/mdr/internal/session"
	"github.com/badiwidya/mdr/internal/tui"
)

func mouseLinkModel(t *testing.T) tui.Model {
	t.Helper()

	dir := t.TempDir()
	target := filepath.Join(dir, "target.md")
	if err := os.WriteFile(target, []byte("# LinkedTarget\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(%q) error = %v", target, err)
	}
	s := session.New([]byte("[link](target.md)\n"), 40, 10)
	s.SetBaseDir(dir)
	s.SetDocumentName("README.md")
	return tui.NewModel(s)
}

func mouseClick(t *testing.T, m tui.Model, msg tea.MouseClickMsg) tui.Model {
	t.Helper()

	updated, cmd := m.Update(msg)
	if cmd != nil {
		t.Fatalf("Update(%v) cmd = %v, want nil", msg, cmd)
	}
	updatedModel, ok := updated.(tui.Model)
	if !ok {
		t.Fatalf("Update returned %T, want tui.Model", updated)
	}
	return updatedModel
}

func TestModelMouseModeCellMotion(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		width  int
		height int
	}{
		{name: "populated view", width: 40, height: 10},
		{name: "empty view", width: 0, height: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := session.New([]byte("# Heading\nBody"), tt.width, tt.height)
			m := tui.NewModel(s)
			if got := m.View().MouseMode; got != tea.MouseModeCellMotion {
				t.Errorf("View().MouseMode = %v, want %v", got, tea.MouseModeCellMotion)
			}
		})
	}
}

func TestModelMouseLeftClickOpensLinkedFile(t *testing.T) {
	t.Parallel()

	m := mouseLinkModel(t)
	updatedModel := mouseClick(t, m, tea.MouseClickMsg{X: 0, Y: 0, Button: tea.MouseLeft})
	if content := updatedModel.View().Content; !strings.Contains(content, "LinkedTarget") {
		t.Errorf("View().Content = %q, want containing LinkedTarget", content)
	}
}

func TestModelBackForwardKeys(t *testing.T) {
	t.Parallel()

	m := mouseLinkModel(t)
	m = mouseClick(t, m, tea.MouseClickMsg{X: 0, Y: 0, Button: tea.MouseLeft})
	if content := m.View().Content; !strings.Contains(content, "LinkedTarget") {
		t.Fatalf("after click View().Content = %q, want containing LinkedTarget", content)
	}

	updated, cmd := navTUIUpdate(t, m, navTUIKey('h'))
	navTUIWantNoQuit(t, cmd)
	if content := updated.View().Content; !strings.Contains(content, "link") || strings.Contains(content, "LinkedTarget") {
		t.Errorf("after h View().Content = %q, want the original link preview", content)
	}

	updated, cmd = navTUIUpdate(t, updated, navTUIKey('l'))
	navTUIWantNoQuit(t, cmd)
	if content := updated.View().Content; !strings.Contains(content, "LinkedTarget") {
		t.Errorf("after l View().Content = %q, want containing LinkedTarget", content)
	}
}

func TestModelMouseRightClickDoesNotNavigate(t *testing.T) {
	t.Parallel()

	m := mouseLinkModel(t)
	updatedModel := mouseClick(t, m, tea.MouseClickMsg{X: 0, Y: 0, Button: tea.MouseRight})
	content := updatedModel.View().Content
	if strings.Contains(content, "LinkedTarget") {
		t.Errorf("View().Content = %q, want not containing LinkedTarget", content)
	}
	if !strings.Contains(content, "link") {
		t.Errorf("View().Content = %q, want containing original link label", content)
	}
}
