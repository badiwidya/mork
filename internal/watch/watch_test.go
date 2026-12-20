package watch

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/badiwidya/mork/internal/source"
)

const (
	testQuietPeriod = 20 * time.Millisecond
	testMaxWait     = 60 * time.Millisecond
)

func writeTestFile(t *testing.T, path string, content []byte) {
	t.Helper()
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
}

// Renaming onto the watched path prevents the watcher from reading a
// partially written file while a large write is still in flight.
func replaceFileAtomically(t *testing.T, path string, content []byte) {
	t.Helper()

	tmp := filepath.Join(filepath.Dir(path), ".doc.md.tmp")
	writeTestFile(t, tmp, content)
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
}

func recvResult(t *testing.T, ch <-chan Result) Result {
	t.Helper()
	select {
	case result, ok := <-ch:
		if !ok {
			t.Fatal("reload channel closed, want result")
		}
		return result
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for reload")
		return Result{}
	}
}

func recvContent(t *testing.T, ch <-chan Result, want string) {
	t.Helper()
	got := recvResult(t, ch)
	if got.Err != nil {
		t.Fatalf("reload error = %v, want nil content %q", got.Err, want)
	}
	if string(got.Content) != want {
		t.Fatalf("reload content = %q, want %q", got.Content, want)
	}
}

func recvError(t *testing.T, ch <-chan Result, target error) {
	t.Helper()
	got := recvResult(t, ch)
	if !errors.Is(got.Err, target) {
		t.Fatalf("reload error = %v, want errors.Is %v", got.Err, target)
	}
	if got.Content != nil {
		t.Fatalf("reload content length = %d, want nil on error", len(got.Content))
	}
}

func assertWatchClosed(t *testing.T, ch <-chan Result) {
	t.Helper()
	// A result already in flight can race cancellation, so drain
	// until the channel closes instead of requiring immediate close.
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return
			}
		case <-timer.C:
			t.Fatal("timed out waiting for reload channel to close after cancel")
		}
	}
}

func startWatch(t *testing.T, path string) (<-chan Result, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	ch, err := watchFile(ctx, path, testQuietPeriod, testMaxWait)
	if err != nil {
		t.Fatalf("watchFile() error = %v, want nil", err)
	}
	if ch == nil {
		t.Fatal("watchFile() channel = nil, want reload channel")
	}
	return ch, cancel
}

func TestFile(t *testing.T) {
	t.Parallel()

	t.Run("in-place write emits updated bytes", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "doc.md")
		writeTestFile(t, path, []byte("# V1\n"))
		ch, cancel := startWatch(t, path)

		writeTestFile(t, path, []byte("# V2\n"))
		recvContent(t, ch, "# V2\n")

		cancel()
		assertWatchClosed(t, ch)
	})

	t.Run("atomic rename replacement emits bytes", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		path := filepath.Join(dir, "doc.md")
		writeTestFile(t, path, []byte("# V1\n"))
		ch, cancel := startWatch(t, path)

		for _, want := range []string{"# V2\n", "# V3\n"} {
			replaceFileAtomically(t, path, []byte(want))
			recvContent(t, ch, want)
		}

		cancel()
		assertWatchClosed(t, ch)
	})

	t.Run("exact 20 MiB accepted on reload", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "doc.md")
		writeTestFile(t, path, []byte("# V1\n"))
		ch, cancel := startWatch(t, path)

		replaceFileAtomically(t, path, bytes.Repeat([]byte("a"), int(source.MaxInputBytes)))
		got := recvResult(t, ch)
		if got.Err != nil {
			t.Fatalf("reload error = %v, want nil", got.Err)
		}
		if int64(len(got.Content)) != source.MaxInputBytes {
			t.Fatalf("reload length = %d, want %d", len(got.Content), source.MaxInputBytes)
		}

		cancel()
		assertWatchClosed(t, ch)
	})

	t.Run("20 MiB plus 1 byte emits error then recovers", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "doc.md")
		writeTestFile(t, path, []byte("# V1\n"))
		ch, cancel := startWatch(t, path)

		replaceFileAtomically(t, path, bytes.Repeat([]byte("a"), int(source.MaxInputBytes)+1))
		recvError(t, ch, source.ErrInputTooLarge)

		writeTestFile(t, path, []byte("# V2\n"))
		recvContent(t, ch, "# V2\n")

		cancel()
		assertWatchClosed(t, ch)
	})

	t.Run("remove and restore emits error then content", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "doc.md")
		writeTestFile(t, path, []byte("# V1\n"))
		ch, cancel := startWatch(t, path)

		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		recvError(t, ch, fs.ErrNotExist)

		writeTestFile(t, path, []byte("# V2\n"))
		recvContent(t, ch, "# V2\n")

		writeTestFile(t, path, []byte("# V3\n"))
		recvContent(t, ch, "# V3\n")

		cancel()
		assertWatchClosed(t, ch)
	})

	t.Run("chmod 000 and restore emits error then bytes", func(t *testing.T) {
		t.Parallel()
		if os.Geteuid() == 0 {
			t.Skip("chmod 000 does not restrict root")
		}

		path := filepath.Join(t.TempDir(), "doc.md")
		writeTestFile(t, path, []byte("# V1\n"))
		t.Cleanup(func() { _ = os.Chmod(path, 0o644) })
		ch, cancel := startWatch(t, path)

		if err := os.Chmod(path, 0o000); err != nil {
			t.Fatal(err)
		}
		recvError(t, ch, fs.ErrPermission)

		if err := os.Chmod(path, 0o644); err != nil {
			t.Fatal(err)
		}
		recvContent(t, ch, "# V1\n")

		cancel()
		assertWatchClosed(t, ch)
	})
}

func assertNoDebounceEmit(t *testing.T, out <-chan struct{}) {
	t.Helper()
	select {
	case <-out:
		t.Fatal("debounce emitted, want no emission yet")
	default:
	}
}

func assertDebounceEmitted(t *testing.T, out <-chan struct{}) {
	t.Helper()
	select {
	case <-out:
	default:
		t.Fatal("debounce did not emit")
	}
}

func TestDebounce(t *testing.T) {
	t.Parallel()

	t.Run("burst coalesces after 100ms quiet", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			raw := make(chan struct{}, 1)
			out := debounce(ctx, raw, 100*time.Millisecond, 300*time.Millisecond)

			for i := range 5 {
				raw <- struct{}{}
				if i < 4 {
					synctest.Sleep(20 * time.Millisecond)
				}
			}
			synctest.Wait()
			assertNoDebounceEmit(t, out)

			synctest.Sleep(99 * time.Millisecond)
			assertNoDebounceEmit(t, out)

			synctest.Sleep(1 * time.Millisecond)
			assertDebounceEmitted(t, out)

			synctest.Sleep(200 * time.Millisecond)
			assertNoDebounceEmit(t, out)

			cancel()
			synctest.Wait()
		})
	})

	t.Run("sustained writes flush at maxWait cap", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			raw := make(chan struct{}, 1)
			out := debounce(ctx, raw, 100*time.Millisecond, 300*time.Millisecond)

			// Events at 0,50,...,250ms. Pause before 300ms so the
			// max-wait firing is observed before the next event.
			for i := range 6 {
				raw <- struct{}{}
				if i < 5 {
					synctest.Sleep(50 * time.Millisecond)
				}
			}
			synctest.Sleep(49 * time.Millisecond)
			assertNoDebounceEmit(t, out)

			synctest.Sleep(1 * time.Millisecond)
			assertDebounceEmitted(t, out)

			// Next burst starts cleanly at 300ms: events at
			// 300,350,400,450ms emit after 100ms quiet at 550ms.
			for i := range 4 {
				raw <- struct{}{}
				if i < 3 {
					synctest.Sleep(50 * time.Millisecond)
				}
			}
			synctest.Sleep(99 * time.Millisecond)
			assertNoDebounceEmit(t, out)

			synctest.Sleep(1 * time.Millisecond)
			assertDebounceEmitted(t, out)

			cancel()
			synctest.Wait()
		})
	})
}
