package cli_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/badiwidya/mdr/internal/cli"
	"github.com/badiwidya/mdr/internal/session"
	"github.com/badiwidya/mdr/internal/tui"
)

const (
	stdinFd  = 10
	stdoutFd = 11
)

// fakeStream is an in-memory stream exposing an Fd so terminal checks can be
// faked per-stream.
type fakeStream struct {
	buf bytes.Buffer
	fd  uintptr
}

func (f *fakeStream) Read(p []byte) (int, error)  { return f.buf.Read(p) }
func (f *fakeStream) Write(p []byte) (int, error) { return f.buf.Write(p) }
func (f *fakeStream) Fd() uintptr                 { return f.fd }

type sessionCapture struct {
	called  bool
	session *session.Session
}

func (c *sessionCapture) runner(s *session.Session, _ io.Reader, _ io.Writer) error {
	c.called = true
	c.session = s
	s.Resize(40, 5)
	return nil
}

func testDeps(stdinTTY, stdoutTTY bool, run cli.Runner) (cli.Deps, *fakeStream, *bytes.Buffer) {
	stdin := &fakeStream{fd: stdinFd}
	stdout := &fakeStream{fd: stdoutFd}
	stderr := &bytes.Buffer{}

	deps := cli.Deps{
		Stdin:  stdin,
		Stdout: stdout,
		Stderr: stderr,
		IsTerminal: func(fd uintptr) bool {
			switch fd {
			case stdinFd:
				return stdinTTY
			case stdoutFd:
				return stdoutTTY
			default:
				return false
			}
		},
		RunSession: run,
	}
	return deps, stdout, stderr
}

func writeDoc(t *testing.T, name, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRunOpensExplicitMarkdownFile(t *testing.T) {
	t.Parallel()

	path := writeDoc(t, "doc.MARKDOWN", "# Hi\nBody text\n")
	captured := &sessionCapture{}
	deps, stdout, stderr := testDeps(true, true, captured.runner)

	if code := cli.Run([]string{path}, deps); code != 0 {
		t.Fatalf("Run() = %d, want 0; stderr=%q", code, stderr.String())
	}
	if !captured.called {
		t.Fatalf("RunSession was not called")
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want empty", stderr.String())
	}
	if stdout.buf.Len() != 0 {
		t.Errorf("stdout = %q, want empty (stub writes nothing)", stdout.buf.String())
	}
	lines := strings.Join(captured.session.VisibleLines(), "\n")
	if !strings.Contains(lines, "# Hi") || !strings.Contains(lines, "Body text") {
		t.Errorf("VisibleLines = %q, want document text", lines)
	}
}

func TestRunRequiresInteractiveTerminal(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		stdinTTY   bool
		stdoutTTY  bool
		wantStream string
	}{
		{name: "redirected stdout", stdinTTY: true, stdoutTTY: false, wantStream: "standard output"},
		{name: "non-interactive stdin", stdinTTY: false, stdoutTTY: true, wantStream: "standard input"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			path := writeDoc(t, "doc.md", "# Hi\n")
			captured := &sessionCapture{}
			deps, stdout, stderr := testDeps(tt.stdinTTY, tt.stdoutTTY, captured.runner)

			if code := cli.Run([]string{path}, deps); code != 1 {
				t.Fatalf("Run() = %d, want 1", code)
			}
			if captured.called {
				t.Errorf("RunSession called, want not called")
			}
			if stdout.buf.Len() != 0 {
				t.Errorf("stdout = %q, want empty", stdout.buf.String())
			}
			if !strings.Contains(stderr.String(), "interactive terminal") || !strings.Contains(stderr.String(), tt.wantStream) {
				t.Errorf("stderr = %q, want interactive terminal / %s explanation", stderr.String(), tt.wantStream)
			}
		})
	}
}

func TestRunLeavesSourceUnchanged(t *testing.T) {
	t.Parallel()

	content := []byte("# Hi\n\nbody\n")
	path := writeDoc(t, "doc.md", string(content))
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	deps, _, stderr := testDeps(true, true, tui.Run)
	stdin, ok := deps.Stdin.(*fakeStream)
	if !ok {
		t.Fatalf("Stdin = %T, want *fakeStream", deps.Stdin)
	}
	if _, err := stdin.buf.WriteString("q"); err != nil {
		t.Fatal(err)
	}

	if code := cli.Run([]string{path}, deps); code != 0 {
		t.Fatalf("Run() = %d, want 0; stderr=%q", code, stderr.String())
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

func TestRunRejectsBadArgsAndFiles(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		args func(t *testing.T) []string
	}{
		{name: "no args", args: func(t *testing.T) []string { t.Helper(); return nil }},
		{name: "too many args", args: func(t *testing.T) []string { t.Helper(); return []string{"a.md", "b.md"} }},
		{name: "missing file", args: func(t *testing.T) []string {
			t.Helper()
			return []string{filepath.Join(t.TempDir(), "missing.md")}
		}},
		{name: "pdf", args: func(t *testing.T) []string { t.Helper(); return []string{writeDoc(t, "doc.pdf", "x")} }},
		{name: "mdx", args: func(t *testing.T) []string { t.Helper(); return []string{writeDoc(t, "page.mdx", "x")} }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			captured := &sessionCapture{}
			deps, stdout, stderr := testDeps(true, true, captured.runner)

			if code := cli.Run(tt.args(t), deps); code != 1 {
				t.Fatalf("Run() = %d, want 1", code)
			}
			if captured.called {
				t.Errorf("RunSession called, want not called")
			}
			if stdout.buf.Len() != 0 {
				t.Errorf("stdout = %q, want empty", stdout.buf.String())
			}
			if stderr.Len() == 0 {
				t.Errorf("stderr empty, want clear message")
			}
		})
	}
}

func TestRunSanitizesDiagnosticsForPaths(t *testing.T) {
	t.Parallel()

	for _, path := range []string{
		"bad\x1b[31m.md",
		"bad\x1b]0;title\x07.md",
		"bad\n\u202e.md",
	} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()

			captured := &sessionCapture{}
			deps, stdout, stderr := testDeps(true, true, captured.runner)

			if code := cli.Run([]string{path}, deps); code != 1 {
				t.Fatalf("Run(%q) = %d, want 1", path, code)
			}
			if captured.called {
				t.Errorf("RunSession called, want not called")
			}
			if stdout.buf.Len() != 0 {
				t.Errorf("stdout = %q, want empty", stdout.buf.String())
			}
			out := stderr.String()
			if strings.ContainsAny(out, "\r\t") {
				t.Errorf("stderr = %q contains CR or tab", out)
			}
			if strings.ContainsRune(out, '\x1b') || strings.ContainsRune(out, '\x07') || strings.ContainsRune(out, '\u202e') {
				t.Errorf("stderr = %q contains escape/control/bidi", out)
			}
			if strings.Count(out, "\n") != 1 || !strings.HasSuffix(out, "\n") {
				t.Errorf("stderr = %q, want exactly one trailing newline", out)
			}
		})
	}
}

func TestRunSessionErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		runErr     error
		wantStderr string
	}{
		{name: "interrupted", runErr: tea.ErrInterrupted, wantStderr: ""},
		{name: "generic sanitized", runErr: errors.New("boom\x1b[31m\nnext"), wantStderr: "mdr: boom next\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			path := writeDoc(t, "doc.md", "# Hi\n")
			runner := func(_ *session.Session, _ io.Reader, _ io.Writer) error { return tt.runErr }
			deps, stdout, stderr := testDeps(true, true, runner)

			if code := cli.Run([]string{path}, deps); code != 1 {
				t.Fatalf("Run() = %d, want 1", code)
			}
			if stderr.String() != tt.wantStderr {
				t.Errorf("stderr = %q, want %q", stderr.String(), tt.wantStderr)
			}
			if stdout.buf.Len() != 0 {
				t.Errorf("stdout = %q, want empty", stdout.buf.String())
			}
		})
	}
}
