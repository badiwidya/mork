package watch

import (
	"context"
	"path/filepath"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/badiwidya/mdr/internal/source"
)

const (
	defaultQuietPeriod = 100 * time.Millisecond
	defaultMaxWait     = 300 * time.Millisecond
)

type Result struct {
	Content []byte
	Err     error
}

func File(ctx context.Context, path string) (<-chan Result, error) {
	return watchFile(ctx, path, defaultQuietPeriod, defaultMaxWait)
}

func watchFile(ctx context.Context, path string, quiet, maxWait time.Duration) (<-chan Result, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	absPath = filepath.Clean(absPath)

	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	if err := w.Add(filepath.Dir(absPath)); err != nil {
		_ = w.Close()
		return nil, err
	}

	raw := make(chan struct{}, 1)
	reloads := make(chan Result, 1)

	go pumpEvents(ctx, w, absPath, raw)

	triggers := debounce(ctx, raw, quiet, maxWait)
	go loadLoop(ctx, absPath, triggers, reloads)

	return reloads, nil
}

func pumpEvents(ctx context.Context, w *fsnotify.Watcher, absPath string, raw chan<- struct{}) {
	defer close(raw)
	defer func() { _ = w.Close() }()

	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-w.Events:
			if !ok {
				return
			}
			if isTargetChange(event, absPath) {
				select {
				case raw <- struct{}{}:
				default:
				}
			}
		case _, ok := <-w.Errors:
			if !ok {
				return
			}
		}
	}
}

func isTargetChange(event fsnotify.Event, absPath string) bool {
	targetOps := fsnotify.Write | fsnotify.Create | fsnotify.Remove | fsnotify.Rename | fsnotify.Chmod
	if !event.Has(targetOps) {
		return false
	}
	return filepath.Clean(event.Name) == absPath
}

func debounce(ctx context.Context, raw <-chan struct{}, quiet, maxWait time.Duration) <-chan struct{} {
	out := make(chan struct{}, 1)
	state := newDebounceState(out, quiet, maxWait)
	go state.run(ctx, raw)
	return out
}

type debounceState struct {
	quietTimer *time.Timer
	maxTimer   *time.Timer
	out        chan struct{}
	quiet      time.Duration
	maxWait    time.Duration
	pending    bool
}

func newDebounceState(out chan struct{}, quiet, maxWait time.Duration) *debounceState {
	quietTimer := time.NewTimer(0)
	quietTimer.Stop()
	maxTimer := time.NewTimer(0)
	maxTimer.Stop()
	return &debounceState{
		quietTimer: quietTimer,
		maxTimer:   maxTimer,
		out:        out,
		quiet:      quiet,
		maxWait:    maxWait,
	}
}

func (s *debounceState) stopAll() {
	stopTimer(s.quietTimer)
	stopTimer(s.maxTimer)
}

func (s *debounceState) onRaw() {
	if !s.pending {
		s.pending = true
		stopTimer(s.maxTimer)
		s.maxTimer.Reset(s.maxWait)
	}
	stopTimer(s.quietTimer)
	s.quietTimer.Reset(s.quiet)
}

func (s *debounceState) flush() {
	s.stopAll()
	s.pending = false
	select {
	case s.out <- struct{}{}:
	default:
	}
}

func (s *debounceState) run(ctx context.Context, raw <-chan struct{}) {
	defer close(s.out)

	for {
		select {
		case <-ctx.Done():
			s.stopAll()
			return
		case _, ok := <-raw:
			if !ok {
				s.stopAll()
				return
			}
			s.onRaw()
		case <-s.quietTimer.C:
			s.flush()
		case <-s.maxTimer.C:
			s.flush()
		}
	}
}

func stopTimer(t *time.Timer) {
	if !t.Stop() {
		select {
		case <-t.C:
		default:
		}
	}
}

func loadLoop(ctx context.Context, absPath string, triggers <-chan struct{}, reloads chan Result) {
	defer close(reloads)

	for {
		select {
		case <-ctx.Done():
			return
		case _, ok := <-triggers:
			if !ok {
				return
			}
			data, err := source.LoadFile(absPath)
			result := Result{Content: data, Err: err}
			select {
			case <-reloads:
			default:
			}
			select {
			case reloads <- result:
			case <-ctx.Done():
				return
			}
		}
	}
}
