package watch

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/badiwidya/mdr/internal/source"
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

func recvReload(t *testing.T, ch <-chan []byte) []byte {
	t.Helper()
	select {
	case data, ok := <-ch:
		if !ok {
			t.Fatal("reload channel closed, want updated bytes")
		}
		return data
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for reload")
		return nil
	}
}

func assertNoReload(t *testing.T, ch <-chan []byte, within time.Duration) {
	t.Helper()
	select {
	case data, ok := <-ch:
		if !ok {
			t.Fatalf("reload channel closed with data %q, want no emission", data)
		}
		t.Fatalf("unexpected reload %q, want no emission within %s", data, within)
	case <-time.After(within):
	}
}

func assertWatchClosed(t *testing.T, ch <-chan []byte) {
	t.Helper()
	select {
	case data, ok := <-ch:
		if ok {
			t.Fatalf("channel emitted %q after cancel, want closed", data)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for reload channel to close after cancel")
	}
}

func startWatch(t *testing.T, path string) (<-chan []byte, context.CancelFunc) {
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
		if got := recvReload(t, ch); string(got) != "# V2\n" {
			t.Fatalf("reload = %q, want %q", got, "# V2\n")
		}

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
			tmp := filepath.Join(dir, ".doc.md.tmp")
			writeTestFile(t, tmp, []byte(want))
			if err := os.Rename(tmp, path); err != nil {
				t.Fatal(err)
			}
			if got := recvReload(t, ch); string(got) != want {
				t.Fatalf("reload = %q, want %q", got, want)
			}
		}

		cancel()
		assertWatchClosed(t, ch)
	})

	t.Run("exact 20 MiB accepted on reload", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "doc.md")
		writeTestFile(t, path, []byte("# V1\n"))
		ch, cancel := startWatch(t, path)

		writeTestFile(t, path, bytes.Repeat([]byte("a"), int(source.MaxInputBytes)))
		got := recvReload(t, ch)
		if int64(len(got)) != source.MaxInputBytes {
			t.Fatalf("reload length = %d, want %d", len(got), source.MaxInputBytes)
		}

		cancel()
		assertWatchClosed(t, ch)
	})

	t.Run("20 MiB plus 1 byte keeps previous preview", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "doc.md")
		writeTestFile(t, path, []byte("# V1\n"))
		ch, cancel := startWatch(t, path)

		writeTestFile(t, path, bytes.Repeat([]byte("a"), int(source.MaxInputBytes)+1))
		assertNoReload(t, ch, 300*time.Millisecond)

		writeTestFile(t, path, []byte("# V2\n"))
		if got := recvReload(t, ch); string(got) != "# V2\n" {
			t.Fatalf("reload = %q, want %q", got, "# V2\n")
		}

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
