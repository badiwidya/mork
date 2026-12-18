package cli_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/badiwidya/mdr/internal/cli"
	"github.com/badiwidya/mdr/internal/session"
	"github.com/badiwidya/mdr/internal/source"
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
func (f *fakeStream) Close() error                { return nil }
func (f *fakeStream) Fd() uintptr                 { return f.fd }

type sessionCapture struct {
	called  bool
	session *session.Session
	opts    []tui.Option
}

func (c *sessionCapture) runner(s *session.Session, _ io.Reader, _ io.Writer, opts ...tui.Option) error {
	c.called = true
	c.session = s
	c.opts = opts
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
	if !strings.Contains(lines, "Hi") || !strings.Contains(lines, "Body text") {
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
			runner := func(_ *session.Session, _ io.Reader, _ io.Writer, _ ...tui.Option) error { return tt.runErr }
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

func TestRunNoPathOpensWorkingDirREADME(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	readme := filepath.Join(dir, "README.md")
	if err := os.WriteFile(readme, []byte("# Working Dir\n\nHello\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	captured := &sessionCapture{}
	deps, stdout, stderr := testDeps(true, true, captured.runner)
	deps.Getwd = func() (string, error) { return dir, nil }

	if code := cli.Run(nil, deps); code != 0 {
		t.Fatalf("Run() = %d, want 0; stderr=%q", code, stderr.String())
	}
	if !captured.called {
		t.Fatalf("RunSession was not called")
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want empty", stderr.String())
	}
	if stdout.buf.Len() != 0 {
		t.Errorf("stdout = %q, want empty", stdout.buf.String())
	}
	lines := strings.Join(captured.session.VisibleLines(), "\n")
	if !strings.Contains(lines, "Working Dir") {
		t.Errorf("VisibleLines = %q, want Working Dir", lines)
	}
	if !strings.Contains(captured.session.StatusLine(), "README.md") {
		t.Errorf("StatusLine() = %q, want README.md", captured.session.StatusLine())
	}
}

func TestRunExplicitDirectoryOpensREADME(t *testing.T) {
	t.Parallel()

	launchDir := t.TempDir()
	targetDir := filepath.Join(t.TempDir(), "other-repo")
	if err := os.MkdirAll(targetDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(targetDir, "README.md"), []byte("# Other Repo\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	captured := &sessionCapture{}
	deps, stdout, stderr := testDeps(true, true, captured.runner)
	deps.Getwd = func() (string, error) { return launchDir, nil }

	if code := cli.Run([]string{targetDir}, deps); code != 0 {
		t.Fatalf("Run() = %d, want 0; stderr=%q", code, stderr.String())
	}
	if !captured.called {
		t.Fatalf("RunSession was not called")
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want empty", stderr.String())
	}
	if stdout.buf.Len() != 0 {
		t.Errorf("stdout = %q, want empty", stdout.buf.String())
	}
	lines := strings.Join(captured.session.VisibleLines(), "\n")
	if !strings.Contains(lines, "Other Repo") {
		t.Errorf("VisibleLines = %q, want Other Repo", lines)
	}
	status := captured.session.StatusLine()
	if !strings.Contains(status, "README.md") || strings.Contains(status, "other-repo") {
		t.Errorf("StatusLine() = %q, want README.md basename only", status)
	}
}

func TestRunMissingREADMEReportsAttemptedLocation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		args func(dir string) []string
	}{
		{name: "working directory", args: func(_ string) []string { return nil }},
		{name: "explicit directory", args: func(dir string) []string { return []string{dir} }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			wantAttempt := filepath.Join(dir, "README.md")
			captured := &sessionCapture{}
			deps, stdout, stderr := testDeps(true, true, captured.runner)
			deps.Getwd = func() (string, error) { return dir, nil }

			if code := cli.Run(tt.args(dir), deps); code != 1 {
				t.Fatalf("Run() = %d, want 1", code)
			}
			if captured.called {
				t.Errorf("RunSession called, want not called")
			}
			if stdout.buf.Len() != 0 {
				t.Errorf("stdout = %q, want empty", stdout.buf.String())
			}
			if !strings.Contains(stderr.String(), wantAttempt) {
				t.Errorf("stderr = %q, want attempted location %q", stderr.String(), wantAttempt)
			}
		})
	}
}

func TestRunHelpAndVersionWithoutTerminal(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		arg      string
		contains []string
	}{
		{name: "long help", arg: "--help", contains: []string{"usage:", "mdr", "--help", "--version"}},
		{name: "short help", arg: "-h", contains: []string{"usage:", "mdr", "--help", "--version"}},
		{name: "version", arg: "--version", contains: []string{"mdr"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			captured := &sessionCapture{}
			deps, stdout, stderr := testDeps(false, false, captured.runner)
			deps.Getwd = func() (string, error) { return "", errors.New("no working dir") }

			if code := cli.Run([]string{tt.arg}, deps); code != 0 {
				t.Fatalf("Run(%q) = %d, want 0; stderr=%q", tt.arg, code, stderr.String())
			}
			if captured.called {
				t.Errorf("RunSession called, want not called")
			}
			if stderr.Len() != 0 {
				t.Errorf("stderr = %q, want empty", stderr.String())
			}
			out := stdout.buf.String()
			for _, want := range tt.contains {
				if !strings.Contains(out, want) {
					t.Errorf("stdout = %q, want containing %q", out, want)
				}
			}
		})
	}
}

func TestRunRejectsUnknownFlag(t *testing.T) {
	t.Parallel()

	captured := &sessionCapture{}
	deps, stdout, stderr := testDeps(true, true, captured.runner)

	if code := cli.Run([]string{"--unknown"}, deps); code != 1 {
		t.Fatalf("Run(--unknown) = %d, want 1", code)
	}
	if captured.called {
		t.Errorf("RunSession called, want not called")
	}
	if stdout.buf.Len() != 0 {
		t.Errorf("stdout = %q, want empty", stdout.buf.String())
	}
	if stderr.Len() == 0 {
		t.Errorf("stderr empty, want error message")
	}
}

const ttyFd = 12

func pipedTestDeps(stdin io.Reader, getwd func() (string, error), run cli.Runner) (cli.Deps, *fakeStream, *fakeStream, *bytes.Buffer) {
	tty := &fakeStream{fd: ttyFd}
	stdout := &fakeStream{fd: stdoutFd}
	stderr := &bytes.Buffer{}

	deps := cli.Deps{
		Stdin:  stdin,
		Stdout: stdout,
		Stderr: stderr,
		IsTerminal: func(fd uintptr) bool {
			return fd == stdoutFd || fd == ttyFd
		},
		OpenTTY:    func() (io.ReadCloser, error) { return tty, nil },
		Getwd:      getwd,
		RunSession: run,
	}
	return deps, tty, stdout, stderr
}

func TestRunPipedStdinTakesPrecedenceOverREADMEAndOpensAfterEOF(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# From README\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	pr, pw := io.Pipe()
	t.Cleanup(func() {
		_ = pr.Close()
		_ = pw.Close()
	})

	started := make(chan *session.Session, 1)
	var tty *fakeStream
	var deps cli.Deps
	var stderr *bytes.Buffer
	deps, tty, _, stderr = pipedTestDeps(
		pr,
		func() (string, error) { return dir, nil },
		func(s *session.Session, input io.Reader, _ io.Writer, _ ...tui.Option) error {
			if input != tty {
				return errors.New("expected controlling terminal input")
			}
			s.Resize(40, 5)
			started <- s
			return nil
		},
	)

	codeCh := make(chan int, 1)
	go func() {
		codeCh <- cli.Run(nil, deps)
	}()

	if _, err := pw.Write([]byte("# From Pipe\n")); err != nil {
		t.Fatal(err)
	}

	select {
	case <-started:
		t.Fatal("RunSession started before stdin EOF")
	case <-time.After(30 * time.Millisecond):
	}

	if err := pw.Close(); err != nil {
		t.Fatal(err)
	}

	if code := <-codeCh; code != 0 {
		t.Fatalf("Run() = %d, want 0; stderr=%q", code, stderr.String())
	}
	sess := <-started
	lines := strings.Join(sess.VisibleLines(), "\n")
	if !strings.Contains(lines, "From Pipe") {
		t.Errorf("VisibleLines = %q, want From Pipe", lines)
	}
	if strings.Contains(lines, "From README") {
		t.Errorf("VisibleLines = %q, should not open README.md", lines)
	}
	if !strings.Contains(sess.StatusLine(), "stdin") {
		t.Errorf("StatusLine() = %q, want stdin", sess.StatusLine())
	}
}

func TestRunPipedStdinUsesControllingTerminalToQuit(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	stdin := &fakeStream{fd: stdinFd}
	if _, err := stdin.buf.WriteString("# Piped Snapshot\n"); err != nil {
		t.Fatal(err)
	}
	deps, tty, _, stderr := pipedTestDeps(stdin, func() (string, error) { return dir, nil }, tui.Run)
	if _, err := tty.buf.WriteString("q"); err != nil {
		t.Fatal(err)
	}

	if code := cli.Run(nil, deps); code != 0 {
		t.Fatalf("Run() = %d, want 0; stderr=%q", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want empty", stderr.String())
	}
}

func TestRunExplicitPathTakesPrecedenceOverPipedStdin(t *testing.T) {
	t.Parallel()

	path := writeDoc(t, "explicit.md", "# Explicit File\n")
	stdin := &fakeStream{fd: stdinFd}
	if _, err := stdin.buf.WriteString("# Ignored Pipe\n"); err != nil {
		t.Fatal(err)
	}
	captured := &sessionCapture{}
	deps, _, _, stderr := pipedTestDeps(stdin, nil, captured.runner)

	if code := cli.Run([]string{path}, deps); code != 0 {
		t.Fatalf("Run() = %d, want 0; stderr=%q", code, stderr.String())
	}
	if !captured.called {
		t.Fatal("RunSession was not called")
	}
	lines := strings.Join(captured.session.VisibleLines(), "\n")
	if !strings.Contains(lines, "Explicit File") {
		t.Errorf("VisibleLines = %q, want Explicit File", lines)
	}
	if strings.Contains(lines, "Ignored Pipe") {
		t.Errorf("VisibleLines = %q, should not read piped stdin", lines)
	}
	if !strings.Contains(captured.session.StatusLine(), "explicit.md") {
		t.Errorf("StatusLine() = %q, want explicit.md", captured.session.StatusLine())
	}
}

func TestRunPipedStdinRejectsOverLimitWithoutWaitingForEOF(t *testing.T) {
	t.Parallel()

	pr, pw := io.Pipe()
	t.Cleanup(func() {
		_ = pr.Close()
		_ = pw.Close()
	})
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })

	go func() {
		chunk := bytes.Repeat([]byte("a"), 64*1024)
		for written := int64(0); written < source.MaxInputBytes; {
			n := min(int64(len(chunk)), source.MaxInputBytes-written)
			if _, err := pw.Write(chunk[:n]); err != nil {
				return
			}
			written += n
		}
		_, _ = pw.Write([]byte("b"))
		<-release
	}()

	captured := &sessionCapture{}
	deps, _, stdout, stderr := pipedTestDeps(pr, func() (string, error) { return t.TempDir(), nil }, captured.runner)

	codeCh := make(chan int, 1)
	go func() {
		codeCh <- cli.Run(nil, deps)
	}()

	select {
	case code := <-codeCh:
		if code != 1 {
			t.Fatalf("Run() = %d, want 1", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run() waited for EOF on over-limit stdin")
	}

	if captured.called {
		t.Errorf("RunSession called, want no partial preview")
	}
	if stdout.buf.Len() != 0 {
		t.Errorf("stdout = %q, want empty", stdout.buf.String())
	}
	if !strings.Contains(stderr.String(), "20 MiB") {
		t.Errorf("stderr = %q, want 20 MiB limit explanation", stderr.String())
	}
}

func TestRunPipedStdinRequiresControllingTerminalAndTerminalOutput(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		stdoutTTY bool
		openTTY   func() (io.ReadCloser, error)
		ttyIsTerm bool
	}{
		{
			name:      "redirected stdout",
			stdoutTTY: false,
			openTTY:   func() (io.ReadCloser, error) { return &fakeStream{fd: ttyFd}, nil },
			ttyIsTerm: true,
		},
		{
			name:      "open tty fails",
			stdoutTTY: true,
			openTTY:   func() (io.ReadCloser, error) { return nil, errors.New("no tty") },
			ttyIsTerm: false,
		},
		{
			name:      "opened tty is not terminal",
			stdoutTTY: true,
			openTTY:   func() (io.ReadCloser, error) { return &fakeStream{fd: ttyFd}, nil },
			ttyIsTerm: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			stdin := &fakeStream{fd: stdinFd}
			_, _ = stdin.buf.WriteString("# Piped\n")
			stdout := &fakeStream{fd: stdoutFd}
			stderr := &bytes.Buffer{}
			captured := &sessionCapture{}

			deps := cli.Deps{
				Stdin:  stdin,
				Stdout: stdout,
				Stderr: stderr,
				IsTerminal: func(fd uintptr) bool {
					if fd == stdoutFd {
						return tt.stdoutTTY
					}
					if fd == ttyFd {
						return tt.ttyIsTerm
					}
					return false
				},
				OpenTTY:    tt.openTTY,
				Getwd:      func() (string, error) { return t.TempDir(), nil },
				RunSession: captured.runner,
			}

			if code := cli.Run(nil, deps); code != 1 {
				t.Fatalf("Run() = %d, want 1", code)
			}
			if captured.called {
				t.Errorf("RunSession called, want not called")
			}
			if stdout.buf.Len() != 0 {
				t.Errorf("stdout = %q, want empty", stdout.buf.String())
			}
			if !strings.Contains(stderr.String(), "interactive terminal") {
				t.Errorf("stderr = %q, want interactive terminal explanation", stderr.String())
			}
		})
	}
}

func TestRunHotReload(t *testing.T) {
	t.Parallel()

	t.Run("active file enables hot reload by default", func(t *testing.T) {
		t.Parallel()

		path := writeDoc(t, "doc.md", "# V1\n")
		type hotReloadStart struct {
			model tui.Model
			opts  []tui.Option
		}
		started := make(chan hotReloadStart, 1)
		release := make(chan struct{})
		runner := func(s *session.Session, _ io.Reader, _ io.Writer, opts ...tui.Option) error {
			s.Resize(40, 5)
			started <- hotReloadStart{model: tui.NewModel(s, opts...), opts: opts}
			<-release
			return nil
		}
		deps, _, stderr := testDeps(true, true, runner)

		codeCh := make(chan int, 1)
		go func() {
			codeCh <- cli.Run([]string{path}, deps)
		}()

		var start hotReloadStart
		select {
		case start = <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for runner to start")
		}
		if len(start.opts) != 1 {
			t.Fatalf("runner opts = %d, want 1 reload option", len(start.opts))
		}
		if before := start.model.View().Content; !strings.Contains(before, "V1") {
			t.Fatalf("View() before reload = %q, want containing V1", before)
		}

		if err := os.WriteFile(path, []byte("# V2\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		cmd := start.model.Init()
		if cmd == nil {
			t.Fatal("Init() = nil, want reload wait command")
		}
		msgCh := make(chan tea.Msg, 1)
		go func() {
			msgCh <- cmd()
		}()
		var msg tea.Msg
		select {
		case msg = <-msgCh:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for hot reload")
		}
		if msg == nil {
			t.Fatal("reload cmd() = nil, want reload message")
		}

		updated, next := start.model.Update(msg)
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

		close(release)
		select {
		case code := <-codeCh:
			if code != 0 {
				t.Fatalf("Run() = %d, want 0; stderr=%q", code, stderr.String())
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for Run to return")
		}
	})

	t.Run("piped stdin passes no reload option", func(t *testing.T) {
		t.Parallel()

		stdin := &fakeStream{fd: stdinFd}
		if _, err := stdin.buf.WriteString("# Piped\n"); err != nil {
			t.Fatal(err)
		}
		captured := &sessionCapture{}
		deps, _, _, stderr := pipedTestDeps(stdin, func() (string, error) { return t.TempDir(), nil }, captured.runner)

		if code := cli.Run(nil, deps); code != 0 {
			t.Fatalf("Run() = %d, want 0; stderr=%q", code, stderr.String())
		}
		if !captured.called {
			t.Fatal("RunSession was not called")
		}
		if len(captured.opts) != 0 {
			t.Errorf("runner opts = %d, want 0 for piped stdin snapshot", len(captured.opts))
		}
		lines := strings.Join(captured.session.VisibleLines(), "\n")
		if !strings.Contains(lines, "Piped") {
			t.Errorf("VisibleLines = %q, want Piped", lines)
		}
	})
}

func TestRunWiresExternalOpener(t *testing.T) {
	t.Parallel()

	path := writeDoc(t, "doc.md", "[web](https://example.com)\n")
	captured := &sessionCapture{}
	var calls []string
	runner := func(s *session.Session, _ io.Reader, _ io.Writer, _ ...tui.Option) error {
		captured.called = true
		captured.session = s
		s.Resize(40, 5)
		s.HandleClick(0, 0)
		return nil
	}
	deps, _, stderr := testDeps(true, true, runner)
	deps.OpenExternal = func(target string) error {
		calls = append(calls, target)
		return nil
	}

	if code := cli.Run([]string{path}, deps); code != 0 {
		t.Fatalf("Run() = %d, want 0; stderr=%q", code, stderr.String())
	}
	if !captured.called {
		t.Fatal("RunSession was not called")
	}
	if len(calls) != 1 || calls[0] != "https://example.com" {
		t.Errorf("OpenExternal calls = %q, want [%q]", calls, "https://example.com")
	}
	lines := strings.Join(captured.session.VisibleLines(), "\n")
	if !strings.Contains(lines, "web") {
		t.Errorf("VisibleLines = %q, want unchanged document containing %q", lines, "web")
	}
	if status := captured.session.StatusLine(); !strings.Contains(status, "doc.md") || strings.Contains(status, "unsupported") {
		t.Errorf("StatusLine() = %q, want doc.md without error", status)
	}
	if cli.DefaultDeps().OpenExternal == nil {
		t.Error("DefaultDeps().OpenExternal = nil, want opener.Open")
	}
}

func prefWriteConfig(t *testing.T, xdg, content string) {
	t.Helper()

	dir := filepath.Join(xdg, "mdr")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func prefDepsWithXDG(deps cli.Deps, xdg string) cli.Deps {
	deps.Getenv = func(key string) string {
		if key == "XDG_CONFIG_HOME" {
			return xdg
		}
		return ""
	}
	deps.UserHomeDir = func() (string, error) { return "", nil }
	return deps
}

func prefStripANSI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
				j++
			}
			i = j + 1
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func TestRunMissingConfigCreatesNothing(t *testing.T) {
	t.Parallel()

	xdg := t.TempDir()
	path := writeDoc(t, "doc.md", "# Hi\n")
	captured := &sessionCapture{}
	deps, _, stderr := testDeps(true, true, captured.runner)
	deps = prefDepsWithXDG(deps, xdg)

	if code := cli.Run([]string{path}, deps); code != 0 {
		t.Fatalf("Run() = %d, want 0; stderr=%q", code, stderr.String())
	}
	if !captured.called {
		t.Fatal("RunSession was not called")
	}
	if _, err := os.Stat(filepath.Join(xdg, "mdr", "config.toml")); !os.IsNotExist(err) {
		t.Errorf("config stat error = %v, want not exist", err)
	}
	if _, err := os.Stat(filepath.Join(xdg, "mdr")); !os.IsNotExist(err) {
		t.Errorf("mdr dir stat error = %v, want not exist", err)
	}
	if cli.DefaultDeps().Getenv == nil || cli.DefaultDeps().UserHomeDir == nil {
		t.Error("DefaultDeps() Getenv/UserHomeDir = nil, want os.Getenv/os.UserHomeDir")
	}
}

func TestRunCLIOverridesSingleSavedPreference(t *testing.T) {
	t.Parallel()

	xdg := t.TempDir()
	prefWriteConfig(t, xdg, "theme = \"dark\"\nmax_width = 60\n")
	path := writeDoc(t, "doc.md", strings.Repeat("a", 120)+"\n")
	captured := &sessionCapture{}
	deps, _, stderr := testDeps(true, true, captured.runner)
	deps = prefDepsWithXDG(deps, xdg)

	if code := cli.Run([]string{"--theme", "light", path}, deps); code != 0 {
		t.Fatalf("Run() = %d, want 0; stderr=%q", code, stderr.String())
	}
	if !captured.called {
		t.Fatal("RunSession was not called")
	}

	captured.session.Resize(100, 10)
	lines := captured.session.VisibleLines()
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "48;2;250;250;248") {
		t.Errorf("VisibleLines() = %q, want light bg from --theme override", joined)
	}
	stripped := prefStripANSI(joined)
	if !strings.HasPrefix(stripped, strings.Repeat(" ", 20)) {
		t.Errorf("stripped VisibleLines() = %q, want 20-space margin from saved max_width=60", stripped)
	}
	if strings.HasPrefix(stripped, strings.Repeat(" ", 30)) {
		t.Errorf("stripped VisibleLines() = %q, should not use margin 30", stripped)
	}
}

func TestRunInvalidCLIValues(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		args func(path string) []string
	}{
		{name: "invalid theme", args: func(path string) []string { return []string{"--theme", "bad", path} }},
		{name: "invalid images", args: func(path string) []string { return []string{"--images", "kitty", path} }},
		{name: "negative width equals form", args: func(path string) []string { return []string{"--width=-1", path} }},
		{name: "negative width space form", args: func(path string) []string { return []string{"--width", "-1", path} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			path := writeDoc(t, "doc.md", "# Hi\n")
			captured := &sessionCapture{}
			deps, stdout, stderr := testDeps(true, true, captured.runner)

			if code := cli.Run(tt.args(path), deps); code != 1 {
				t.Fatalf("Run() = %d, want 1; stderr=%q", code, stderr.String())
			}
			if captured.called {
				t.Error("RunSession called, want not called")
			}
			if stdout.buf.Len() != 0 {
				t.Errorf("stdout = %q, want empty", stdout.buf.String())
			}
			if stderr.Len() == 0 {
				t.Errorf("stderr empty, want clear error")
			}
		})
	}
}

func TestRunHelpWorksWithBrokenConfig(t *testing.T) {
	t.Parallel()

	xdg := t.TempDir()
	prefWriteConfig(t, xdg, "theme = [\n")
	captured := &sessionCapture{}
	deps, stdout, stderr := testDeps(false, false, captured.runner)
	deps = prefDepsWithXDG(deps, xdg)

	if code := cli.Run([]string{"--help"}, deps); code != 0 {
		t.Fatalf("Run(--help) = %d, want 0; stderr=%q", code, stderr.String())
	}
	out := stdout.buf.String()
	for _, want := range []string{"--theme", "--no-hot-reload", "--images", "--width"} {
		if !strings.Contains(out, want) {
			t.Errorf("help stdout = %q, want containing %q", out, want)
		}
	}
}

func TestRunHotReloadDisabledByPreference(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		config string
		args   func(path string) []string
	}{
		{
			name:   "saved false disables watcher",
			config: "hot_reload = false\n",
			args:   func(path string) []string { return []string{path} },
		},
		{
			name:   "flag overrides saved true",
			config: "hot_reload = true\n",
			args:   func(path string) []string { return []string{"--no-hot-reload", path} },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			xdg := t.TempDir()
			prefWriteConfig(t, xdg, tt.config)
			path := writeDoc(t, "doc.md", "# Hi\n")
			captured := &sessionCapture{}
			deps, _, stderr := testDeps(true, true, captured.runner)
			deps = prefDepsWithXDG(deps, xdg)

			if code := cli.Run(tt.args(path), deps); code != 0 {
				t.Fatalf("Run() = %d, want 0; stderr=%q", code, stderr.String())
			}
			if !captured.called {
				t.Fatal("RunSession was not called")
			}
			if len(captured.opts) != 0 {
				t.Errorf("runner opts = %d, want 0 (no WithReloads)", len(captured.opts))
			}
		})
	}
}

func TestRunImagesModesKeepPlaceholders(t *testing.T) {
	t.Parallel()

	for _, mode := range []string{"auto", "never", "sixel"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			path := filepath.Join(dir, "doc.md")
			if err := os.WriteFile(path, []byte("![alt](a.png)\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "a.png"), []byte("img"), 0o644); err != nil {
				t.Fatal(err)
			}
			captured := &sessionCapture{}
			deps, _, stderr := testDeps(true, true, captured.runner)

			if code := cli.Run([]string{"--images", mode, path}, deps); code != 0 {
				t.Fatalf("Run() = %d, want 0; stderr=%q", code, stderr.String())
			}
			if !captured.called {
				t.Fatal("RunSession was not called")
			}
			joined := prefStripANSI(strings.Join(captured.session.VisibleLines(), "\n"))
			if !strings.Contains(joined, "[image: alt]") && !strings.Contains(joined, "[image unavailable: alt]") {
				t.Errorf("VisibleLines() stripped = %q, want usable image placeholder", joined)
			}
		})
	}
}
