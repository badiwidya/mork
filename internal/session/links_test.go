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
		{name: "image file", dest: "photo.png", want: "unsupported file format"},
		{name: "directory", dest: "subdir/", want: "is a directory"},
		{name: "file URL", dest: "file:///etc/passwd", want: "unsupported link destination"},
		{name: "javascript URL", dest: "javascript:alert(1)", want: "unsupported link destination"},
		{name: "mailto URL", dest: "mailto:dev@example.com", want: "unsupported link destination"},
		{name: "ftp URL", dest: "ftp://example.com/a", want: "unsupported link destination"},
		{name: "http URL without host", dest: "http://", want: "unsupported link destination"},
		{name: "https URL without host", dest: "https:nohost", want: "unsupported link destination"},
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
			linkWriteFile(t, filepath.Join(dir, "photo.png"), "png\n")
			linkWriteFile(t, filepath.Join(dir, "other.md"), "# Other\n")
			if err := os.Mkdir(filepath.Join(dir, "subdir"), 0o755); err != nil {
				t.Fatalf("Mkdir(subdir) error = %v", err)
			}

			recorder := &linkOpenerRecorder{}
			s := linkNewSession(dir, "README.md", fmt.Sprintf("[link](%s)\n", tt.dest), 200)
			s.SetExternalOpener(recorder.open)
			before := s.VisibleLines()
			s.HandleClick(50, 0)
			linkWantOpenerCalls(t, recorder, nil)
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

type linkOpenerRecorder struct {
	calls []string
	err   error
}

func (r *linkOpenerRecorder) open(target string) error {
	r.calls = append(r.calls, target)
	return r.err
}

func linkWantOpenerCalls(t *testing.T, recorder *linkOpenerRecorder, want []string) {
	t.Helper()
	if !reflect.DeepEqual(recorder.calls, want) {
		t.Errorf("external opener calls = %q, want %q", recorder.calls, want)
	}
}

func TestExternalPreviewDoesNotInvokeOpener(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	linkWriteFile(t, filepath.Join(dir, "guide.pdf"), "%PDF-1.4\n")

	recorder := &linkOpenerRecorder{}
	s := linkNewSession(dir, "README.md", "[web](https://example.com/a?x=1#top) [pdf](guide.pdf) https://bare.example\n", 80)
	s.SetExternalOpener(recorder.open)
	_ = s.VisibleLines()
	s.HandleKey("j")
	linkWantOpenerCalls(t, recorder, nil)
}

func TestExternalClickHTTPAndHTTPSURLs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		content string
		width   int
		x       int
		y       int
		want    string
	}{
		{
			name:    "https with query and fragment",
			content: "[docs](https://example.com/path?a=1&b=2#sec)\n",
			width:   80,
			x:       0,
			y:       0,
			want:    "https://example.com/path?a=1&b=2#sec",
		},
		{
			name:    "http uppercase scheme",
			content: "[site](HTTP://example.com)\n",
			width:   80,
			x:       0,
			y:       0,
			want:    "HTTP://example.com",
		},
		{
			name:    "bare autolink",
			content: "Visit https://gfm.example/page now\n",
			width:   80,
			x:       6,
			y:       0,
			want:    "https://gfm.example/page",
		},
		{
			name:    "wrapped external link first fragment",
			content: "日本語 é [alpha beta](https://example.com/w)\n",
			width:   14,
			x:       9,
			y:       0,
			want:    "https://example.com/w",
		},
		{
			name:    "wrapped external link second fragment",
			content: "日本語 é [alpha beta](https://example.com/w)\n",
			width:   14,
			x:       0,
			y:       1,
			want:    "https://example.com/w",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			recorder := &linkOpenerRecorder{}
			s := linkNewSession(dir, "README.md", tt.content, tt.width)
			s.SetExternalOpener(recorder.open)
			before := s.VisibleLines()
			s.HandleClick(tt.x, tt.y)
			linkWantOpenerCalls(t, recorder, []string{tt.want})
			linkWantUnchanged(t, s, before)
			if tt.width >= 40 {
				linkWantStatusContains(t, s, "README.md")
			}
			if status := s.StatusLine(); strings.Contains(status, "unsupported") {
				t.Errorf("StatusLine() = %q, want no error after successful external open", status)
			}
		})
	}
}

func TestExternalClickLocalPDF(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		dest       string
		files      []string
		baseSubdir string
		wantParts  []string
	}{
		{
			name:      "relative pdf",
			dest:      "docs/manual.pdf",
			files:     []string{"docs/manual.pdf"},
			wantParts: []string{"docs", "manual.pdf"},
		},
		{
			name:      "uppercase PDF extension",
			dest:      "REPORT.PDF",
			files:     []string{"REPORT.PDF"},
			wantParts: []string{"REPORT.PDF"},
		},
		{
			name:       "parent-dir pdf",
			dest:       "../spec.pdf",
			files:      []string{"spec.pdf"},
			baseSubdir: "sub",
			wantParts:  []string{"spec.pdf"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			for _, file := range tt.files {
				linkWriteFile(t, filepath.Join(dir, file), "%PDF-1.4\n")
			}
			baseDir := dir
			if tt.baseSubdir != "" {
				baseDir = filepath.Join(dir, tt.baseSubdir)
				if err := os.MkdirAll(baseDir, 0o755); err != nil {
					t.Fatalf("MkdirAll(baseDir) error = %v", err)
				}
			}

			recorder := &linkOpenerRecorder{}
			s := linkNewSession(baseDir, "README.md", fmt.Sprintf("[manual](%s)\n", tt.dest), 80)
			s.SetExternalOpener(recorder.open)
			before := s.VisibleLines()
			s.HandleClick(0, 0)
			want := filepath.Join(append([]string{dir}, tt.wantParts...)...)
			linkWantOpenerCalls(t, recorder, []string{want})
			linkWantUnchanged(t, s, before)
			linkWantStatusContains(t, s, "README.md")
		})
	}
}

// Chdir mutates process-wide state, so this test must not run in parallel.
func TestExternalClickLeadingDashPDF(t *testing.T) {
	dir := t.TempDir()
	linkWriteFile(t, filepath.Join(dir, "-weird.pdf"), "%PDF-1.4\n")
	t.Chdir(dir)

	recorder := &linkOpenerRecorder{}
	s := session.New([]byte("[manual](-weird.pdf)\n"), 80, 6)
	s.SetDocumentName("README.md")
	s.SetExternalOpener(recorder.open)
	before := s.VisibleLines()
	s.HandleClick(0, 0)
	linkWantOpenerCalls(t, recorder, []string{"./-weird.pdf"})
	linkWantUnchanged(t, s, before)
	linkWantStatusContains(t, s, "README.md")
}

func TestExternalClickMissingOrDirPDFDoesNotLaunch(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		dest  string
		isDir bool
		want  string
	}{
		{name: "missing pdf", dest: "nope.pdf", want: "does not exist"},
		{name: "directory named pdf", dest: "folder.pdf", isDir: true, want: "is a directory"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			if tt.isDir {
				if err := os.Mkdir(filepath.Join(dir, "folder.pdf"), 0o755); err != nil {
					t.Fatalf("Mkdir(folder.pdf) error = %v", err)
				}
			}

			recorder := &linkOpenerRecorder{}
			s := linkNewSession(dir, "README.md", fmt.Sprintf("[link](%s)\n", tt.dest), 200)
			s.SetExternalOpener(recorder.open)
			before := s.VisibleLines()
			s.HandleClick(50, 0)
			linkWantOpenerCalls(t, recorder, nil)
			linkWantUnchanged(t, s, before)
			linkWantStatusContains(t, s, "README.md", tt.want)
		})
	}
}

func TestExternalOpenPreservesDocumentPositionAndHistory(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	guide := "# Guide\n\nFiller one\n\n[ext](https://example.com)\n\nTail one\n\nTail two\n\nTail three\n\nTail four\n"
	linkWriteFile(t, filepath.Join(dir, "guide.md"), guide)

	recorder := &linkOpenerRecorder{}
	s := linkNewSession(dir, "README.md", "[guide](guide.md)\n", 80)
	s.SetExternalOpener(recorder.open)
	s.HandleClick(0, 0)
	linkWantVisibleContains(t, s, "Guide")
	linkWantStatusContains(t, s, "guide.md")

	for range 4 {
		s.HandleKey("j")
	}
	before := s.VisibleLines()
	linkWantVisibleContains(t, s, "ext")

	s.HandleClick(0, 0)
	linkWantOpenerCalls(t, recorder, []string{"https://example.com"})
	linkWantUnchanged(t, s, before)
	linkWantStatusContains(t, s, "guide.md")
	if status := s.StatusLine(); strings.Contains(status, "viewer") || strings.Contains(status, "unsupported") {
		t.Errorf("StatusLine() = %q, want no error after successful external open", status)
	}

	recorder.err = errors.New("viewer exited 3")
	s.HandleClick(0, 0)
	linkWantUnchanged(t, s, before)
	linkWantStatusContains(t, s, "guide.md", "viewer exited 3")

	s.SetExternalOpener(nil)
	s.HandleClick(0, 0)
	linkWantOpenerCalls(t, recorder, []string{"https://example.com", "https://example.com"})
	linkWantUnchanged(t, s, before)
	linkWantStatusContains(t, s, "guide.md", "external viewer unavailable")

	recorder.err = nil
	s.SetExternalOpener(recorder.open)
	s.HandleClick(0, 0)
	linkWantUnchanged(t, s, before)
	if status := s.StatusLine(); strings.Contains(status, "unavailable") || strings.Contains(status, "viewer exited") {
		t.Errorf("StatusLine() = %q, want stale error cleared after successful external open", status)
	}

	s.HandleKey("h")
	linkWantVisibleContains(t, s, "guide")
	linkWantStatusContains(t, s, "README.md")

	s.HandleKey("l")
	linkWantUnchanged(t, s, before)
	linkWantStatusContains(t, s, "guide.md")
}

func TestExternalShellMetacharactersAndControlsSafe(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	recorder := &linkOpenerRecorder{}
	s := linkNewSession(dir, "README.md", "[cmd](<https://example.com/$(touch pwned);id>)\n", 80)
	s.SetExternalOpener(recorder.open)
	s.HandleClick(0, 0)
	linkWantOpenerCalls(t, recorder, []string{"https://example.com/$(touch pwned);id"})
	for _, marker := range []string{filepath.Join(dir, "pwned"), "pwned"} {
		if _, err := os.Stat(marker); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("marker %q stat error = %v, want not exists (shell must not run)", marker, err)
		}
	}

	ansiRecorder := &linkOpenerRecorder{err: errors.New("boom \x1b[31mred\x1b[0m\r\nnext")}
	ansi := linkNewSession(dir, "README.md", "[ansi](https://example.com/a)\n", 80)
	ansi.SetExternalOpener(ansiRecorder.open)
	ansi.HandleClick(0, 0)
	linkWantStatusContains(t, ansi, "boom red next")
	if status := ansi.StatusLine(); strings.ContainsAny(status, "\x1b\r\n") {
		t.Errorf("StatusLine() = %q, want no escape, CR, or newline", status)
	}
}
