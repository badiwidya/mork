package tui_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/badiwidya/mork/internal/session"
	"github.com/badiwidya/mork/internal/tui"
	"github.com/badiwidya/mork/internal/watch"
)

type fakeWatcher struct {
	starts []string
	chans  []chan watch.Result
	err    error
	stops  int
	closed bool
}

func (f *fakeWatcher) start(path string) (<-chan watch.Result, func(), error) {
	f.starts = append(f.starts, path)
	if f.err != nil {
		return nil, nil, f.err
	}
	ch := make(chan watch.Result, 1)
	if f.closed {
		close(ch)
	}
	f.chans = append(f.chans, ch)
	return ch, func() { f.stops++ }, nil
}

func (f *fakeWatcher) latest() chan watch.Result {
	return f.chans[len(f.chans)-1]
}

func newLiveModel(t *testing.T) (tui.Model, *fakeWatcher) {
	t.Helper()

	s := session.New([]byte("# V1\n"), 40, 10)
	s.SetDocumentName("doc.md")
	s.SetFilePath("doc.md")
	fw := &fakeWatcher{}
	return tui.NewModel(s, tui.WithWatcher(fw.start)), fw
}

func newSnapshotModel(t *testing.T) (tui.Model, *fakeWatcher, string) {
	t.Helper()

	dir := t.TempDir()
	target := filepath.Join(dir, "guide.md")
	if err := os.WriteFile(target, []byte("# Guide V1\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(%q) error = %v", target, err)
	}
	s := session.New([]byte("# Snapshot\n\n[guide](guide.md)\n"), 40, 10)
	s.SetBaseDir(dir)
	s.SetDocumentName("stdin")
	s.SetSnapshot()
	fw := &fakeWatcher{}
	return tui.NewModel(s, tui.WithWatcher(fw.start)), fw, target
}

func clickSnapshotLink(t *testing.T, m tui.Model) (tui.Model, tea.Cmd) {
	t.Helper()

	return updateModel(t, m, tea.MouseClickMsg{Button: tea.MouseLeft, X: 0, Y: 2})
}

func deliverResult(
	t *testing.T,
	ch chan watch.Result,
	cmd tea.Cmd,
	result watch.Result,
) tea.Msg {
	t.Helper()

	if cmd == nil {
		t.Fatal("cmd = nil, want reload wait command")
	}
	ch <- result
	msg := cmd()
	if msg == nil {
		t.Fatal("reload cmd() = nil, want reload message")
	}
	return msg
}

func TestModelReload(t *testing.T) {
	t.Parallel()

	t.Run("live file starts watcher and applies reloads", func(t *testing.T) {
		t.Parallel()

		m, fw := newLiveModel(t)
		if before := m.View().Content; !strings.Contains(before, "V1") || strings.Contains(before, "V2") {
			t.Fatalf("View() before reload = %q, want containing V1 only", before)
		}

		cmd := m.Init()
		if cmd == nil {
			t.Fatal("Init() = nil, want reload wait command")
		}
		if len(fw.starts) != 1 || fw.starts[0] != "doc.md" {
			t.Fatalf("watcher starts = %q, want [doc.md]", fw.starts)
		}

		msg := deliverResult(t, fw.latest(), cmd, watch.Result{Content: []byte("# V2\n")})
		updated, next := updateModel(t, m, msg)
		if next == nil {
			t.Fatal("Update(reload) cmd = nil, want next reload wait command")
		}
		if after := updated.View().Content; !strings.Contains(after, "V2") {
			t.Errorf("View() after reload = %q, want containing V2", after)
		}
	})

	t.Run("error retains view then recovery updates", func(t *testing.T) {
		t.Parallel()

		m, fw := newLiveModel(t)
		cmd := m.Init()
		if cmd == nil {
			t.Fatal("Init() = nil, want reload wait command")
		}

		errorMsg := deliverResult(t, fw.latest(), cmd, watch.Result{Err: fs.ErrNotExist})
		errorModel, next := updateModel(t, m, errorMsg)
		if view := errorModel.View().Content; !strings.Contains(view, "V1") || !strings.Contains(view, "reload failed") {
			t.Errorf("View() after error reload = %q, want containing V1 and reload failed warning", view)
		}

		recoveredMsg := deliverResult(t, fw.latest(), next, watch.Result{Content: []byte("# V2\n")})
		recoveredModel, next := updateModel(t, errorModel, recoveredMsg)
		if view := recoveredModel.View().Content; !strings.Contains(view, "V2") || strings.Contains(view, "reload failed") {
			t.Errorf("View() after recovery reload = %q, want containing V2 only", view)
		}

		followupMsg := deliverResult(t, fw.latest(), next, watch.Result{Content: []byte("# V3\n")})
		followupModel, _ := updateModel(t, recoveredModel, followupMsg)
		if view := followupModel.View().Content; !strings.Contains(view, "V3") {
			t.Errorf("View() after subsequent reload = %q, want containing V3", view)
		}
	})

	t.Run("closed channel terminates listener cleanly", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("# V1\n"), 40, 10)
		s.SetFilePath("doc.md")
		fw := &fakeWatcher{closed: true}
		m := tui.NewModel(s, tui.WithWatcher(fw.start))

		cmd := m.Init()
		if cmd == nil {
			t.Fatal("Init() = nil, want reload wait command")
		}
		if msg := cmd(); msg != nil {
			t.Fatalf("closed channel cmd() = %v, want nil", msg)
		}
	})

	t.Run("snapshot does not start a watcher", func(t *testing.T) {
		t.Parallel()

		m, fw, _ := newSnapshotModel(t)
		if cmd := m.Init(); cmd != nil {
			t.Errorf("Init() = %v, want nil on a snapshot", cmd)
		}
		if len(fw.starts) != 0 {
			t.Errorf("watcher starts = %q, want none", fw.starts)
		}
	})

	t.Run("snapshot link starts watcher and applies reloads", func(t *testing.T) {
		t.Parallel()

		m, fw, target := newSnapshotModel(t)
		if cmd := m.Init(); cmd != nil {
			t.Fatalf("Init() = %v, want nil on a snapshot", cmd)
		}

		m, cmd := clickSnapshotLink(t, m)
		if cmd == nil {
			t.Fatal("Update(click) cmd = nil, want reload wait command")
		}
		if len(fw.starts) != 1 || fw.starts[0] != target {
			t.Fatalf("watcher starts = %q, want [%s]", fw.starts, target)
		}
		if view := m.View().Content; !strings.Contains(view, "Guide V1") {
			t.Errorf("View() after click = %q, want containing Guide V1", view)
		}

		msg := deliverResult(t, fw.latest(), cmd, watch.Result{Content: []byte("# Updated\n")})
		updated, next := updateModel(t, m, msg)
		if next == nil {
			t.Fatal("Update(reload) cmd = nil, want next reload wait command")
		}
		if view := updated.View().Content; !strings.Contains(view, "Updated") {
			t.Errorf("View() after reload = %q, want containing Updated", view)
		}
	})

	t.Run("back to snapshot stops watcher and drops stale reload", func(t *testing.T) {
		t.Parallel()

		m, fw, _ := newSnapshotModel(t)
		m, cmd := clickSnapshotLink(t, m)
		if cmd == nil {
			t.Fatal("Update(click) cmd = nil, want reload wait command")
		}

		fw.latest() <- watch.Result{Content: []byte("# Stale\n")}

		m, backCmd := updateModel(t, m, keyMsg('h'))
		if backCmd != nil {
			t.Errorf("Update(h) cmd = %v, want nil after stopping the watcher", backCmd)
		}
		if fw.stops != 1 {
			t.Errorf("watcher stops = %d, want 1", fw.stops)
		}
		if view := m.View().Content; !strings.Contains(view, "Snapshot") || strings.Contains(view, "Stale") {
			t.Errorf("View() after Back = %q, want snapshot without stale content", view)
		}

		staleMsg := cmd()
		if staleMsg == nil {
			t.Fatal("stale reload cmd() = nil, want reload message")
		}
		updated, staleCmd := updateModel(t, m, staleMsg)
		if staleCmd != nil {
			t.Errorf("Update(stale) cmd = %v, want nil", staleCmd)
		}
		if view := updated.View().Content; !strings.Contains(view, "Snapshot") || strings.Contains(view, "Stale") {
			t.Errorf("View() after stale reload = %q, want snapshot without stale content", view)
		}
	})

	t.Run("forward resumes watcher and applies new reloads", func(t *testing.T) {
		t.Parallel()

		m, fw, target := newSnapshotModel(t)
		m, clickCmd := clickSnapshotLink(t, m)
		if clickCmd == nil {
			t.Fatal("Update(click) cmd = nil, want reload wait command")
		}

		m, _ = updateModel(t, m, keyMsg('h'))
		m, forwardCmd := updateModel(t, m, keyMsg('l'))
		if forwardCmd == nil {
			t.Fatal("Update(l) cmd = nil, want reload wait command")
		}
		if len(fw.starts) != 2 || fw.starts[1] != target {
			t.Fatalf("watcher starts = %q, want second start for %s", fw.starts, target)
		}

		msg := deliverResult(t, fw.latest(), forwardCmd, watch.Result{Content: []byte("# Resumed\n")})
		updated, next := updateModel(t, m, msg)
		if next == nil {
			t.Fatal("Update(reload) cmd = nil, want next reload wait command")
		}
		if view := updated.View().Content; !strings.Contains(view, "Resumed") {
			t.Errorf("View() after Forward reload = %q, want containing Resumed", view)
		}

		_, quitCmd := updateModel(t, updated, keyMsg('q'))
		wantQuitCmd(t, quitCmd)
		if fw.stops != 2 {
			t.Errorf("watcher stops = %d, want 2", fw.stops)
		}
	})

	t.Run("ctrl+c quits and stops watcher", func(t *testing.T) {
		t.Parallel()

		m, fw := newLiveModel(t)
		cmd := m.Init()
		if cmd == nil {
			t.Fatal("Init() = nil, want reload wait command")
		}
		_, quitCmd := updateModel(t, m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
		wantQuitCmd(t, quitCmd)
		if fw.stops != 1 {
			t.Errorf("watcher stops = %d, want 1", fw.stops)
		}
	})

	t.Run("watcher start failure is best-effort", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("# V1\n"), 40, 10)
		s.SetFilePath("doc.md")
		fw := &fakeWatcher{err: errors.New("watch failed")}
		m := tui.NewModel(s, tui.WithWatcher(fw.start))

		if cmd := m.Init(); cmd != nil {
			t.Errorf("Init() = %v, want nil when the watcher cannot start", cmd)
		}
		if len(fw.starts) != 1 {
			t.Errorf("watcher starts = %q, want one attempt", fw.starts)
		}

		updateNoCmd(t, m, keyMsg('j'))
		if len(fw.starts) != 1 {
			t.Errorf("watcher starts after keypress = %q, want no retry", fw.starts)
		}
	})

	t.Run("no watcher returns nil Init", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("# V1\n"), 40, 10)
		s.SetFilePath("doc.md")
		tests := []struct {
			name  string
			model tui.Model
		}{
			{name: "no option", model: tui.NewModel(s)},
			{name: "nil watcher", model: tui.NewModel(s, tui.WithWatcher(nil))},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				if cmd := tt.model.Init(); cmd != nil {
					t.Errorf("Init() = %v, want nil", cmd)
				}
			})
		}
	})
}
