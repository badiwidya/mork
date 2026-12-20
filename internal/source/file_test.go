package source_test

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/badiwidya/mork/internal/source"
)

func writeTempFile(t *testing.T, name string, content []byte) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadFileSupportedExts(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"a.md", "b.MD", "c.Md", "d.markdown", "e.Markdown", "f.MARKDOWN"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			path := writeTempFile(t, name, []byte("# Hi\n"))
			data, err := source.LoadFile(path)
			if err != nil {
				t.Fatalf("LoadFile(%q) error = %v, want nil", path, err)
			}
			if string(data) != "# Hi\n" {
				t.Errorf("LoadFile(%q) = %q, want %q", path, data, "# Hi\n")
			}
		})
	}
}

func TestLoadFileEmptyMarkdown(t *testing.T) {
	t.Parallel()

	path := writeTempFile(t, "empty.md", nil)
	data, err := source.LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile(empty) error = %v, want nil", err)
	}
	if data == nil {
		t.Errorf("LoadFile(empty) = nil, want non-nil empty slice")
	}
	if len(data) != 0 {
		t.Errorf("LoadFile(empty) len = %d, want 0", len(data))
	}
}

func TestLoadFileMissing(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "missing.md")
	data, err := source.LoadFile(path)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("LoadFile(missing) error = %v, want fs.ErrNotExist", err)
	}
	if data != nil {
		t.Errorf("LoadFile(missing) data = %v, want nil", data)
	}
}

func TestLoadFileUnreadable(t *testing.T) {
	t.Parallel()

	if os.Geteuid() == 0 {
		t.Skip("root bypasses file permissions")
	}

	path := writeTempFile(t, "secret.md", []byte("secret\n"))
	if err := os.Chmod(path, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(path, 0o644); err != nil {
			t.Errorf("chmod restore: %v", err)
		}
	})

	data, err := source.LoadFile(path)
	if !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("LoadFile(unreadable) error = %v, want fs.ErrPermission", err)
	}
	if data != nil {
		t.Errorf("LoadFile(unreadable) data = %v, want nil", data)
	}
}

func TestLoadFileUnsupportedFormat(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"post.mdx", "POST.MDX", "img.png", "photo.jpg", "doc.pdf", "a.txt", "README", "a.md.txt"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			path := writeTempFile(t, name, []byte("content\n"))
			data, err := source.LoadFile(path)
			if !errors.Is(err, source.ErrUnsupportedFormat) {
				t.Fatalf("LoadFile(%q) error = %v, want ErrUnsupportedFormat", name, err)
			}
			if !strings.Contains(err.Error(), ".md") || !strings.Contains(err.Error(), ".markdown") {
				t.Errorf("LoadFile(%q) error = %q, want mention of .md and .markdown", name, err)
			}
			if data != nil {
				t.Errorf("LoadFile(%q) data = %v, want nil", name, data)
			}
		})
	}
}

func TestLoadFileDirectory(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	tricky := filepath.Join(dir, "tricky.md")
	if err := os.Mkdir(tricky, 0o755); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{dir, tricky} {
		data, err := source.LoadFile(path)
		if !errors.Is(err, source.ErrIsDirectory) {
			t.Fatalf("LoadFile(%q) error = %v, want ErrIsDirectory", path, err)
		}
		if data != nil {
			t.Errorf("LoadFile(%q) data = %v, want nil", path, data)
		}
	}
}

func TestLoadFileEmptyPath(t *testing.T) {
	t.Parallel()

	data, err := source.LoadFile("")
	if err == nil {
		t.Fatalf("LoadFile(\"\") error = nil, want non-nil")
	}
	if !strings.Contains(err.Error(), "empty path") {
		t.Errorf("LoadFile(\"\") error = %q, want empty path mention", err)
	}
	if data != nil {
		t.Errorf("LoadFile(\"\") data = %v, want nil", data)
	}
}

func TestLoadFileReadOnly(t *testing.T) {
	t.Parallel()

	content := []byte("# Title\n\nbody\n")
	path := writeTempFile(t, "doc.md", content)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := source.LoadFile(path); err != nil {
		t.Fatalf("LoadFile error = %v, want nil", err)
	}

	afterContent, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(afterContent, content) {
		t.Errorf("source content changed: got %q, want %q", afterContent, content)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("source modtime changed: got %v, want %v", after.ModTime(), before.ModTime())
	}
}

func TestReadBoundedExactLimit(t *testing.T) {
	t.Parallel()

	data, err := source.ReadBounded(bytes.NewReader(make([]byte, source.MaxInputBytes)), source.MaxInputBytes)
	if err != nil {
		t.Fatalf("ReadBounded(exact) error = %v, want nil", err)
	}
	if int64(len(data)) != source.MaxInputBytes {
		t.Errorf("ReadBounded(exact) len = %d, want %d", len(data), source.MaxInputBytes)
	}

	empty, err := source.ReadBounded(bytes.NewReader(nil), source.MaxInputBytes)
	if err != nil {
		t.Fatalf("ReadBounded(empty) error = %v, want nil", err)
	}
	if empty == nil {
		t.Errorf("ReadBounded(empty) = nil, want non-nil empty slice")
	}
}

type infiniteReader struct {
	read atomic.Int64
}

func (r *infiniteReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'a'
	}
	r.read.Add(int64(len(p)))
	return len(p), nil
}

func TestReadBoundedExceedsByOneByte(t *testing.T) {
	t.Parallel()

	r := &infiniteReader{}
	data, err := source.ReadBounded(r, source.MaxInputBytes)
	if !errors.Is(err, source.ErrInputTooLarge) {
		t.Fatalf("ReadBounded(infinite) error = %v, want ErrInputTooLarge", err)
	}
	if data != nil {
		t.Errorf("ReadBounded(infinite) data = %v, want nil", data)
	}
	if got := r.read.Load(); got != source.MaxInputBytes+1 {
		t.Errorf("bytes read from underlying reader = %d, want %d", got, source.MaxInputBytes+1)
	}

	if _, err := source.ReadBounded(bytes.NewReader(nil), -1); !errors.Is(err, source.ErrInputTooLarge) {
		t.Errorf("ReadBounded(negative limit) error = %v, want ErrInputTooLarge", err)
	}
}

func TestLoadFileExact20MiB(t *testing.T) {
	t.Parallel()

	path := writeTempFile(t, "exact.md", make([]byte, source.MaxInputBytes))
	data, err := source.LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile(exact 20MiB) error = %v, want nil", err)
	}
	if int64(len(data)) != source.MaxInputBytes {
		t.Errorf("LoadFile(exact 20MiB) len = %d, want %d", len(data), source.MaxInputBytes)
	}
}

func TestLoadFileOver20MiBRegular(t *testing.T) {
	t.Parallel()

	path := writeTempFile(t, "large.md", make([]byte, source.MaxInputBytes+1))
	data, err := source.LoadFile(path)
	if !errors.Is(err, source.ErrInputTooLarge) {
		t.Fatalf("LoadFile(over 20MiB) error = %v, want ErrInputTooLarge", err)
	}
	if data != nil {
		t.Errorf("LoadFile(over 20MiB) data = %v, want nil", data)
	}
}

func TestLoadFileUnknownLengthFIFO(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "stream.md")
	if err := syscall.Mkfifo(path, 0o644); err != nil {
		t.Fatalf("Mkfifo: %v", err)
	}

	done := make(chan struct{})
	wrote := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	closeRelease := func() { releaseOnce.Do(func() { close(release) }) }
	defer func() {
		closeRelease()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Errorf("FIFO writer goroutine did not finish")
		}
	}()

	go func() {
		f, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err != nil {
			close(wrote)
			close(done)
			return
		}
		defer func() {
			_ = f.Close()
			close(done)
		}()
		payload := make([]byte, source.MaxInputBytes+4096)
		for i := range payload {
			payload[i] = 'a'
		}
		_, _ = f.Write(payload)
		close(wrote)
		<-release
	}()

	type result struct {
		data []byte
		err  error
	}
	resultCh := make(chan result, 1)
	go func() {
		data, err := source.LoadFile(path)
		resultCh <- result{data: data, err: err}
	}()

	var res result
	select {
	case res = <-resultCh:
	case <-time.After(10 * time.Second):
		t.Fatal("LoadFile(FIFO over limit) did not return before writer EOF")
	}
	if !errors.Is(res.err, source.ErrInputTooLarge) {
		t.Fatalf("LoadFile(FIFO over limit) error = %v, want ErrInputTooLarge", res.err)
	}
	if res.data != nil {
		t.Errorf("LoadFile(FIFO over limit) data = %v, want nil", res.data)
	}

	select {
	case <-wrote:
	case <-time.After(10 * time.Second):
		t.Fatal("FIFO writer did not finish writing")
	}
	select {
	case <-done:
		t.Fatal("FIFO writer finished before release, so LoadFile may have waited for EOF")
	default:
	}
	closeRelease()
}

var _ io.Reader = (*infiniteReader)(nil)

func TestLoadTargetFile(t *testing.T) {
	t.Parallel()

	path := writeTempFile(t, "doc.md", []byte("# Doc\n"))
	resolved, data, err := source.LoadTarget(path)
	if err != nil {
		t.Fatalf("LoadTarget(%q) error = %v, want nil", path, err)
	}
	if resolved != path {
		t.Errorf("LoadTarget(%q) resolved = %q, want %q", path, resolved, path)
	}
	if string(data) != "# Doc\n" {
		t.Errorf("LoadTarget(%q) data = %q, want %q", path, data, "# Doc\n")
	}
}

func TestLoadTargetDirectoryWithREADME(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	readme := filepath.Join(dir, "README.md")
	if err := os.WriteFile(readme, []byte("# Repo\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	resolved, data, err := source.LoadTarget(dir)
	if err != nil {
		t.Fatalf("LoadTarget(%q) error = %v, want nil", dir, err)
	}
	if resolved != readme {
		t.Errorf("LoadTarget(%q) resolved = %q, want %q", dir, resolved, readme)
	}
	if string(data) != "# Repo\n" {
		t.Errorf("LoadTarget(%q) data = %q, want %q", dir, data, "# Repo\n")
	}
}

func TestLoadTargetDirectoryMissingREADME(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	wantAttempt := filepath.Join(dir, "README.md")

	resolved, data, err := source.LoadTarget(dir)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("LoadTarget(%q) error = %v, want fs.ErrNotExist", dir, err)
	}
	if resolved != "" {
		t.Errorf("LoadTarget(%q) resolved = %q, want empty", dir, resolved)
	}
	if data != nil {
		t.Errorf("LoadTarget(%q) data = %v, want nil", dir, data)
	}
	if !strings.Contains(err.Error(), wantAttempt) {
		t.Errorf("LoadTarget(%q) error = %q, want attempted path %q", dir, err.Error(), wantAttempt)
	}
}

func TestLoadStdinValidAndEmpty(t *testing.T) {
	t.Parallel()

	t.Run("empty", func(t *testing.T) {
		t.Parallel()

		data, err := source.LoadStdin(strings.NewReader(""))
		if err != nil {
			t.Fatalf("LoadStdin(empty) error = %v, want nil", err)
		}
		if len(data) != 0 {
			t.Errorf("LoadStdin(empty) len = %d, want 0", len(data))
		}
	})

	t.Run("exact limit", func(t *testing.T) {
		t.Parallel()

		payload := bytes.Repeat([]byte("a"), int(source.MaxInputBytes))
		data, err := source.LoadStdin(bytes.NewReader(payload))
		if err != nil {
			t.Fatalf("LoadStdin(20MiB) error = %v, want nil", err)
		}
		if len(data) != int(source.MaxInputBytes) {
			t.Errorf("LoadStdin(20MiB) len = %d, want %d", len(data), source.MaxInputBytes)
		}
	})
}

func TestLoadStdinFailsOnFirstExtraByteWithoutWaitingForEOF(t *testing.T) {
	t.Parallel()

	pr, pw := io.Pipe()
	t.Cleanup(func() {
		_ = pr.Close()
		_ = pw.Close()
	})

	release := make(chan struct{})
	t.Cleanup(func() { close(release) })

	go func() {
		chunk := bytes.Repeat([]byte("x"), 64*1024)
		for written := int64(0); written < source.MaxInputBytes; {
			n := min(int64(len(chunk)), source.MaxInputBytes-written)
			if _, err := pw.Write(chunk[:n]); err != nil {
				return
			}
			written += n
		}
		// Write the first extra byte, then block before closing to prove
		// LoadStdin fails immediately without waiting for EOF.
		_, _ = pw.Write([]byte("y"))
		<-release
	}()

	type result struct {
		data []byte
		err  error
	}
	resCh := make(chan result, 1)
	go func() {
		data, err := source.LoadStdin(pr)
		resCh <- result{data: data, err: err}
	}()

	select {
	case res := <-resCh:
		if !errors.Is(res.err, source.ErrInputTooLarge) {
			t.Fatalf("LoadStdin(20MiB+1) error = %v, want ErrInputTooLarge", res.err)
		}
		if res.data != nil {
			t.Errorf("LoadStdin(20MiB+1) data = %v, want nil", res.data)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("LoadStdin(20MiB+1) waited for EOF instead of failing on first extra byte")
	}
}
