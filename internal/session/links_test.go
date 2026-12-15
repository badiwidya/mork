package session_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/badiwidya/mdr/internal/session"
)

func linkWriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll(%q) error = %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile(%q) error = %v", path, err)
	}
}

func linkNewSession(dir, name, content string, width int) *session.Session {
	s := session.New([]byte(content), width, 6)
	s.SetBaseDir(dir)
	s.SetDocumentName(name)
	return s
}

func linkJoined(s *session.Session) string {
	return strings.Join(s.VisibleLines(), "\n")
}

func linkWantVisibleContains(t *testing.T, s *session.Session, want string) {
	t.Helper()
	if got := linkJoined(s); !strings.Contains(got, want) {
		t.Errorf("VisibleLines() = %q, want containing %q", got, want)
	}
}

func linkWantStatusContains(t *testing.T, s *session.Session, wants ...string) {
	t.Helper()
	status := s.StatusLine()
	if strings.Contains(status, "\x1b") {
		t.Errorf("StatusLine() = %q, want no escape sequence", status)
	}
	for _, want := range wants {
		if !strings.Contains(status, want) {
			t.Errorf("StatusLine() = %q, want containing %q", status, want)
		}
	}
}

func linkWantUnchanged(t *testing.T, s *session.Session, before []string) {
	t.Helper()
	if got := s.VisibleLines(); !reflect.DeepEqual(got, before) {
		t.Errorf("VisibleLines() = %q, want unchanged %q", got, before)
	}
}

func linkWantStatusUnchanged(t *testing.T, s *session.Session, before string) {
	t.Helper()
	if got := s.StatusLine(); got != before {
		t.Errorf("StatusLine() = %q, want unchanged %q", got, before)
	}
}

func TestLinkRelativeNestedAndChaining(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	linkWriteFile(t, filepath.Join(dir, "sub", "deep", "leaf.md"), "# Leaf\n")
	linkWriteFile(t, filepath.Join(dir, "sub", "guide.md"), "# Guide\n\n[leaf](deep/leaf.md)\n")

	s := linkNewSession(dir, "README.md", "[guide](sub/guide.md)\n", 80)
	s.HandleClick(0, 0)
	linkWantVisibleContains(t, s, "Guide")
	linkWantStatusContains(t, s, "guide.md")

	s.HandleClick(0, 2)
	linkWantVisibleContains(t, s, "Leaf")
	linkWantStatusContains(t, s, "leaf.md")
}

func TestLinkParentDirectoryOutsideOriginal(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	linkWriteFile(t, filepath.Join(root, "outside.md"), "# Outside\n")

	s := linkNewSession(filepath.Join(root, "dir", "sub"), "guide.md", "[outside](../../outside.md)\n", 80)
	s.HandleClick(0, 0)
	linkWantVisibleContains(t, s, "Outside")
	linkWantStatusContains(t, s, "outside.md")
}

func TestLinkAbsoluteOutsideOriginal(t *testing.T) {
	t.Parallel()

	startDir := t.TempDir()
	extDir := t.TempDir()
	absPath := filepath.Join(extDir, "abs.md")
	linkWriteFile(t, absPath, "# Abs\n")

	s := linkNewSession(startDir, "README.md", fmt.Sprintf("[abs](%s)\n", absPath), 80)
	s.HandleClick(0, 0)
	linkWantVisibleContains(t, s, "Abs")
	linkWantStatusContains(t, s, "abs.md")
}

func TestLinkWrappedFragmentsOpenSameFile(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		x    int
		y    int
	}{
		{name: "alpha start", x: 9, y: 0},
		{name: "alpha end", x: 13, y: 0},
		{name: "beta start", x: 0, y: 1},
		{name: "beta end", x: 3, y: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			linkWriteFile(t, filepath.Join(dir, "target.md"), "# Target\n")
			s := linkNewSession(dir, "README.md", "日本語 é [alpha beta](target.md)\n", 14)
			s.HandleClick(tt.x, tt.y)
			linkWantVisibleContains(t, s, "Target")
			linkWantStatusContains(t, s, "target")
		})
	}
}

func TestLinkWrappedAfterScroll(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		x    int
		y    int
	}{
		{name: "alpha after scroll", x: 9, y: 0},
		{name: "beta after scroll", x: 0, y: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			linkWriteFile(t, filepath.Join(dir, "target.md"), "# Target\n")
			content := "Filler one\n\nFiller two\n\n日本語 é [alpha beta](target.md)\n\nTail one\n\nTail two\n\nTail three\n"
			s := linkNewSession(dir, "README.md", content, 14)
			for range 4 {
				s.HandleKey("j")
			}
			s.HandleClick(tt.x, tt.y)
			linkWantVisibleContains(t, s, "Target")
			linkWantStatusContains(t, s, "target")
		})
	}
}

func TestLinkWrappedAfterResizeAndCentering(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		x    int
		y    int
		want string
	}{
		{name: "alpha start shifted", x: 19, y: 0, want: "target.md"},
		{name: "inner space shifted", x: 24, y: 0, want: "target.md"},
		{name: "beta end shifted", x: 28, y: 0, want: "target.md"},
		{name: "left margin start", x: 0, y: 0, want: "README.md"},
		{name: "left margin end", x: 9, y: 0, want: "README.md"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			linkWriteFile(t, filepath.Join(dir, "target.md"), "# Target\n")
			s := linkNewSession(dir, "README.md", "日本語 é [alpha beta](target.md)\n", 14)
			s.Resize(120, 6)
			before := s.VisibleLines()
			beforeStatus := s.StatusLine()
			s.HandleClick(tt.x, tt.y)
			if tt.want == "target.md" {
				linkWantVisibleContains(t, s, "Target")
				linkWantStatusContains(t, s, "target.md")
			} else {
				linkWantUnchanged(t, s, before)
				linkWantStatusUnchanged(t, s, beforeStatus)
			}
		})
	}
}

func TestLinkNeighborsAndPadding(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		x    int
		y    int
		want string
	}{
		{name: "first link", x: 0, y: 0, want: "a.md"},
		{name: "second link", x: 6, y: 0, want: "b.md"},
		{name: "inter-link space", x: 5, y: 0, want: ""},
		{name: "trailing period", x: 12, y: 0, want: ""},
		{name: "right padding", x: 20, y: 0, want: ""},
		{name: "blank row below document", x: 0, y: 3, want: ""},
		{name: "status bar row", x: 0, y: 5, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			linkWriteFile(t, filepath.Join(dir, "a.md"), "# Aye\n")
			linkWriteFile(t, filepath.Join(dir, "b.md"), "# Bee\n")
			s := linkNewSession(dir, "README.md", "[first](a.md) [second](b.md).\n", 40)
			before := s.VisibleLines()
			beforeStatus := s.StatusLine()
			s.HandleClick(tt.x, tt.y)
			if tt.want != "" {
				linkWantStatusContains(t, s, tt.want)
			} else {
				linkWantUnchanged(t, s, before)
				linkWantStatusUnchanged(t, s, beforeStatus)
			}
		})
	}
}

func TestLinkHelpOpenClickDoesNothing(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	linkWriteFile(t, filepath.Join(dir, "a.md"), "# Aye\n")
	s := linkNewSession(dir, "README.md", "[first](a.md)\n", 40)
	s.HandleKey("?")
	before := s.VisibleLines()
	s.HandleClick(0, 0)
	linkWantUnchanged(t, s, before)
	linkWantStatusContains(t, s, "Help")
}

func TestLinkQuotePrefixNotClickable(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		x    int
		want string
	}{
		{name: "quote bar", x: 0, want: ""},
		{name: "quote space", x: 1, want: ""},
		{name: "quoted start", x: 2, want: "target.md"},
		{name: "quoted end", x: 7, want: "target.md"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			linkWriteFile(t, filepath.Join(dir, "target.md"), "# Target\n")
			s := linkNewSession(dir, "README.md", "> [quoted](target.md)\n", 40)
			before := s.VisibleLines()
			beforeStatus := s.StatusLine()
			s.HandleClick(tt.x, 0)
			if tt.want != "" {
				linkWantVisibleContains(t, s, "Target")
				linkWantStatusContains(t, s, tt.want)
			} else {
				linkWantUnchanged(t, s, before)
				linkWantStatusUnchanged(t, s, beforeStatus)
			}
		})
	}
}

func TestLinkExact20MiBOpens(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	const exactSize = 20 << 20
	head := "# Exact\n"
	linkWriteFile(t, filepath.Join(dir, "exact.md"), head+strings.Repeat(" ", exactSize-len(head)))

	s := linkNewSession(dir, "README.md", "[exact](exact.md)\n", 40)
	s.HandleClick(0, 0)
	linkWantVisibleContains(t, s, "Exact")
	linkWantStatusContains(t, s, "exact.md")
}

func TestLinkUnknownLengthFIFOStopsAtLimit(t *testing.T) {
	t.Parallel()

	if runtime.GOOS != "linux" {
		t.Skip("FIFO test requires Linux")
	}

	dir := t.TempDir()
	fifoPath := filepath.Join(dir, "stream.md")
	if err := syscall.Mkfifo(fifoPath, 0o600); err != nil {
		t.Fatalf("Mkfifo(%q) error = %v", fifoPath, err)
	}

	writerErr := make(chan error, 1)
	writerClosed := make(chan struct{})
	go func() {
		defer close(writerClosed)
		f, err := os.OpenFile(fifoPath, os.O_WRONLY, 0)
		if err != nil {
			writerErr <- err
			return
		}
		defer func() { _ = f.Close() }()
		chunk := make([]byte, 32*1024)
		for i := range chunk {
			chunk[i] = 'a'
		}
		for {
			if _, err := f.Write(chunk); err != nil {
				writerErr <- err
				return
			}
		}
	}()
	t.Cleanup(func() {
		select {
		case <-writerClosed:
		case <-time.After(5 * time.Second):
		}
	})

	content := "Filler one\n\n[stream](stream.md)\n\nTail one\n\nTail two\n\nTail three\n\nTail four\n"
	s := linkNewSession(dir, "README.md", content, 200)
	s.HandleKey("j")
	s.HandleKey("j")
	before := s.VisibleLines()

	clickDone := make(chan struct{})
	go func() {
		s.HandleClick(50, 0)
		close(clickDone)
	}()
	select {
	case <-clickDone:
	case <-time.After(15 * time.Second):
		t.Fatal("HandleClick on FIFO did not return promptly")
	}

	linkWantUnchanged(t, s, before)
	linkWantStatusContains(t, s, "README.md", "20 MiB")

	select {
	case <-writerClosed:
		if err := <-writerErr; err == nil {
			t.Error("FIFO writer finished without error, want write failure after reader closed")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("FIFO writer did not finish after reader closed")
	}
}

func TestLinkMissingLeavesPreview(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	content := "Filler one\n\n[missing](nope.md)\n\nTail one\n\nTail two\n\nTail three\n\nTail four\n"
	s := linkNewSession(dir, "README.md", content, 200)
	s.HandleKey("j")
	s.HandleKey("j")
	before := s.VisibleLines()

	s.HandleClick(50, 0)
	linkWantUnchanged(t, s, before)
	linkWantStatusContains(t, s, "README.md", "nope.md", "does not exist")
}

func TestLinkUnreadableLeavesPreview(t *testing.T) {
	t.Parallel()

	if os.Geteuid() == 0 {
		t.Skip("root ignores chmod 000")
	}

	dir := t.TempDir()
	secretPath := filepath.Join(dir, "secret.md")
	linkWriteFile(t, secretPath, "# Secret\n")
	if err := os.Chmod(secretPath, 0o000); err != nil {
		t.Fatalf("Chmod(%q) error = %v", secretPath, err)
	}
	t.Cleanup(func() { _ = os.Chmod(secretPath, 0o644) })

	s := linkNewSession(dir, "README.md", "[secret](secret.md)\n", 200)
	before := s.VisibleLines()
	s.HandleClick(50, 0)
	linkWantUnchanged(t, s, before)
	linkWantStatusContains(t, s, "README.md", "permission denied")
}

func TestLinkOversizedRegularFileLeavesPreview(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	bigPath := filepath.Join(dir, "big.md")
	f, err := os.Create(bigPath)
	if err != nil {
		t.Fatalf("Create(%q) error = %v", bigPath, err)
	}
	if _, err := f.WriteString("# Big\n"); err != nil {
		t.Fatalf("WriteString(%q) error = %v", bigPath, err)
	}
	if err := f.Truncate((20 << 20) + 1); err != nil {
		t.Fatalf("Truncate(%q) error = %v", bigPath, err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("Close(%q) error = %v", bigPath, err)
	}

	s := linkNewSession(dir, "README.md", "[big](big.md)\n", 200)
	before := s.VisibleLines()
	s.HandleClick(50, 0)
	linkWantUnchanged(t, s, before)
	linkWantStatusContains(t, s, "README.md", "20 MiB")
}

func TestLinkUnsupportedDestinationsLeavePreview(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		dest string
		want string
	}{
		{name: "text file", dest: "note.txt", want: "unsupported file format"},
		{name: "pdf file", dest: "doc.pdf", want: "unsupported file format"},
		{name: "directory", dest: "subdir/", want: "is a directory"},
		{name: "https URL", dest: "https://example.com", want: "unsupported link destination"},
		{name: "file URL", dest: "file:///etc/passwd", want: "unsupported link destination"},
		{name: "javascript URL", dest: "javascript:alert(1)", want: "unsupported link destination"},
		{name: "fragment only", dest: "#heading", want: "unsupported link destination"},
		{name: "cross-document fragment", dest: "other.md#sec", want: "unsupported link destination"},
		{name: "query string", dest: "other.md?x=1", want: "unsupported link destination"},
		{name: "scheme-relative URL", dest: "//example.com/a.md", want: "unsupported link destination"},
		{name: "malformed URL escape", dest: "%zz.md", want: "unsupported link destination"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			linkWriteFile(t, filepath.Join(dir, "note.txt"), "# Note\n")
			linkWriteFile(t, filepath.Join(dir, "doc.pdf"), "%PDF-1.4\n")
			linkWriteFile(t, filepath.Join(dir, "other.md"), "# Other\n")
			if err := os.Mkdir(filepath.Join(dir, "subdir"), 0o755); err != nil {
				t.Fatalf("Mkdir(subdir) error = %v", err)
			}

			s := linkNewSession(dir, "README.md", fmt.Sprintf("[link](%s)\n", tt.dest), 200)
			before := s.VisibleLines()
			s.HandleClick(50, 0)
			linkWantUnchanged(t, s, before)
			linkWantStatusContains(t, s, "README.md", tt.want)
		})
	}
}

func TestLinkCommandLikeDestinationDoesNotExecute(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	s := linkNewSession(dir, "README.md", "[cmd]($(touch pwned).md)\n", 80)
	before := s.VisibleLines()
	s.HandleClick(0, 0)
	linkWantUnchanged(t, s, before)
	if strings.Contains(s.StatusLine(), "\x1b") {
		t.Errorf("StatusLine() = %q, want no escape sequence", s.StatusLine())
	}
	for _, marker := range []string{filepath.Join(dir, "pwned"), "pwned"} {
		if _, err := os.Stat(marker); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("marker %q exists or stat error = %v, want not exists", marker, err)
		}
	}
}

func TestLinkControlDestinationSanitized(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	s := linkNewSession(dir, "README.md", "[ansi](bad\x1b[31m.md)\n", 80)
	before := s.VisibleLines()
	s.HandleClick(0, 0)
	linkWantUnchanged(t, s, before)
	if status := s.StatusLine(); strings.Contains(status, "\x1b") {
		t.Errorf("StatusLine() = %q, want no escape sequence", status)
	}
}
