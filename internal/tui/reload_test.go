package tui_test

import (
	"io/fs"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/badiwidya/mdr/internal/session"
	"github.com/badiwidya/mdr/internal/tui"
	"github.com/badiwidya/mdr/internal/watch"
)

func applyWatchResult(
	t *testing.T,
	ch chan watch.Result,
	m tui.Model,
	cmd tea.Cmd,
	result watch.Result,
) (tui.Model, tea.Cmd) {
	t.Helper()

	ch <- result
	msg := cmd()
	if msg == nil {
		t.Fatal("reload cmd() = nil, want reload message")
	}
	updated, next := m.Update(msg)
	if next == nil {
		t.Fatal("Update(reload) cmd = nil, want next reload wait command")
	}
	model, ok := updated.(tui.Model)
	if !ok {
		t.Fatalf("Update returned %T, want tui.Model", updated)
	}
	return model, next
}

func TestModelReload(t *testing.T) {
	t.Parallel()

	t.Run("current preview stays visible until ready", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("# V1\n"), 40, 10)
		ch := make(chan watch.Result, 1)
		m := tui.NewModel(s, tui.WithReloads(ch))

		if before := m.View().Content; !strings.Contains(before, "V1") || strings.Contains(before, "V2") {
			t.Fatalf("View() before reload = %q, want containing V1 only", before)
		}

		cmd := m.Init()
		if cmd == nil {
			t.Fatal("Init() = nil, want reload wait command")
		}

		updatedModel, _ := applyWatchResult(t, ch, m, cmd, watch.Result{Content: []byte("# V2\n")})
		if after := updatedModel.View().Content; !strings.Contains(after, "V2") {
			t.Errorf("View() after reload = %q, want containing V2", after)
		}
	})

	t.Run("error retains view then recovery updates", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("# V1\n"), 80, 10)
		s.SetDocumentName("doc.md")
		ch := make(chan watch.Result, 1)
		m := tui.NewModel(s, tui.WithReloads(ch))

		cmd := m.Init()
		if cmd == nil {
			t.Fatal("Init() = nil, want reload wait command")
		}

		errorModel, next := applyWatchResult(t, ch, m, cmd, watch.Result{Err: fs.ErrNotExist})
		if view := errorModel.View().Content; !strings.Contains(view, "V1") || !strings.Contains(view, "reload failed") {
			t.Errorf("View() after error reload = %q, want containing V1 and reload failed warning", view)
		}

		recoveredModel, next := applyWatchResult(t, ch, errorModel, next, watch.Result{Content: []byte("# V2\n")})
		if view := recoveredModel.View().Content; !strings.Contains(view, "V2") || strings.Contains(view, "reload failed") {
			t.Errorf("View() after recovery reload = %q, want containing V2 only", view)
		}

		followupModel, _ := applyWatchResult(t, ch, recoveredModel, next, watch.Result{Content: []byte("# V3\n")})
		if view := followupModel.View().Content; !strings.Contains(view, "V3") {
			t.Errorf("View() after subsequent reload = %q, want containing V3", view)
		}
	})

	t.Run("closed channel terminates listener cleanly", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("# V1\n"), 40, 10)
		ch := make(chan watch.Result)
		close(ch)
		m := tui.NewModel(s, tui.WithReloads(ch))

		cmd := m.Init()
		if cmd == nil {
			t.Fatal("Init() = nil, want reload wait command")
		}
		if msg := cmd(); msg != nil {
			t.Fatalf("closed channel cmd() = %v, want nil", msg)
		}
	})

	t.Run("nil channel returns nil Init", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("# V1\n"), 40, 10)
		for name, model := range map[string]tui.Model{
			"no option":        tui.NewModel(s),
			"nil reloads chan": tui.NewModel(s, tui.WithReloads(nil)),
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				if cmd := model.Init(); cmd != nil {
					t.Errorf("Init() = %v, want nil", cmd)
				}
			})
		}
	})
}
