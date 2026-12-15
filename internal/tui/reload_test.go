package tui_test

import (
	"strings"
	"testing"

	"github.com/badiwidya/mdr/internal/session"
	"github.com/badiwidya/mdr/internal/tui"
)

func TestModelReload(t *testing.T) {
	t.Parallel()

	t.Run("current preview stays visible until ready", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("# V1\n"), 40, 10)
		ch := make(chan []byte, 1)
		m := tui.NewModel(s, tui.WithReloads(ch))

		if before := m.View().Content; !strings.Contains(before, "V1") || strings.Contains(before, "V2") {
			t.Fatalf("View() before reload = %q, want containing V1 only", before)
		}

		cmd := m.Init()
		if cmd == nil {
			t.Fatal("Init() = nil, want reload wait command")
		}

		ch <- []byte("# V2\n")
		msg := cmd()
		if msg == nil {
			t.Fatal("reload cmd() = nil, want reload message")
		}

		updated, next := m.Update(msg)
		if next == nil {
			t.Fatal("Update(reload) cmd = nil, want next reload wait command")
		}
		updatedModel, ok := updated.(tui.Model)
		if !ok {
			t.Fatalf("Update returned %T, want tui.Model", updated)
		}
		if after := updatedModel.View().Content; !strings.Contains(after, "V2") {
			t.Errorf("View() after reload = %q, want containing V2", after)
		}
	})

	t.Run("closed channel terminates listener cleanly", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("# V1\n"), 40, 10)
		ch := make(chan []byte)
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
