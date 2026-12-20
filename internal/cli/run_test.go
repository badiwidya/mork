package cli_test

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/badiwidya/mork/internal/cli"
	"github.com/badiwidya/mork/internal/config"
	"github.com/badiwidya/mork/internal/sanitize"
	"github.com/badiwidya/mork/internal/session"
	"github.com/badiwidya/mork/internal/source"
	"github.com/badiwidya/mork/internal/tui"
)

const (
	stdinFd  = 10
	stdoutFd = 11
	ttyFd    = 12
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

type testEnv struct {
	deps     cli.Deps
	stdin    *fakeStream
	tty      *fakeStream
	stdout   *fakeStream
	stderr   *bytes.Buffer
	captured *sessionCapture
}

func newTestEnv(stdinTTY, stdoutTTY bool) *testEnv {
	env := &testEnv{
		stdin:    &fakeStream{fd: stdinFd},
		stdout:   &fakeStream{fd: stdoutFd},
		stderr:   &bytes.Buffer{},
		captured: &sessionCapture{},
	}
	env.deps = cli.Deps{
		Stdin:  env.stdin,
		Stdout: env.stdout,
		Stderr: env.stderr,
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
		RunSession: env.captured.runner,
	}
	return env
}

func newPipedTestEnv(stdin io.Reader, getwd func() (string, error)) *testEnv {
	env := &testEnv{
		tty:      &fakeStream{fd: ttyFd},
		stdout:   &fakeStream{fd: stdoutFd},
		stderr:   &bytes.Buffer{},
		captured: &sessionCapture{},
	}
	env.deps = cli.Deps{
		Stdin:  stdin,
		Stdout: env.stdout,
		Stderr: env.stderr,
		IsTerminal: func(fd uintptr) bool {
			return fd == stdoutFd || fd == ttyFd
		},
		OpenTTY:    func() (io.ReadCloser, error) { return env.tty, nil },
		Getwd:      getwd,
		RunSession: env.captured.runner,
	}
	return env
}

func (e *testEnv) setXDG(xdg string) {
	e.deps.Getenv = func(key string) string {
		if key == "XDG_CONFIG_HOME" {
			return xdg
		}
		return ""
	}
	e.deps.UserHomeDir = func() (string, error) { return "", nil }
}

func (e *testEnv) assertSucceeds(t *testing.T, args []string) {
	t.Helper()

	if code := cli.Run(args, e.deps); code != 0 {
		t.Fatalf("Run(%q) = %d, want 0; stderr=%q", args, code, e.stderr.String())
	}
	if !e.captured.called || e.captured.session == nil {
		t.Fatal("RunSession was not called with a session")
	}
	if e.stderr.Len() != 0 {
		t.Errorf("stderr = %q, want empty", e.stderr.String())
	}
	if e.stdout.buf.Len() != 0 {
		t.Errorf("stdout = %q, want empty", e.stdout.buf.String())
	}
}

func (e *testEnv) assertFails(t *testing.T, args []string) string {
	t.Helper()

	if code := cli.Run(args, e.deps); code != 1 {
		t.Fatalf("Run(%q) = %d, want 1; stderr=%q", args, code, e.stderr.String())
	}
	if e.captured.called {
		t.Error("RunSession called, want not called")
	}
	if e.stdout.buf.Len() != 0 {
		t.Errorf("stdout = %q, want empty", e.stdout.buf.String())
	}
	if e.stderr.Len() == 0 {
		t.Error("stderr empty, want error message")
	}
	return e.stderr.String()
}

func writeFile(t *testing.T, path, content string) string {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeDoc(t *testing.T, name, content string) string {
	t.Helper()
	return writeFile(t, filepath.Join(t.TempDir(), name), content)
}

func writeConfig(t *testing.T, xdg, content string) {
	t.Helper()
	writeFile(t, filepath.Join(xdg, "mork", "config.toml"), content)
}

func TestRunOpensExplicitMarkdownFile(t *testing.T) {
	t.Parallel()

	path := writeDoc(t, "doc.MARKDOWN", "# Hi\nBody text\n")
	env := newTestEnv(true, true)

	env.assertSucceeds(t, []string{path})
	lines := strings.Join(env.captured.session.VisibleLines(), "\n")
	if !strings.Contains(lines, "Hi") || !strings.Contains(lines, "Body text") {
		t.Errorf("VisibleLines = %q, want document text", lines)
	}
}

func TestRunSetsSessionDocumentBasename(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "nested")
	path := writeFile(t, filepath.Join(dir, "guide.md"), "# Guide\n\nBody\n")
	env := newTestEnv(true, true)
	env.assertSucceeds(t, []string{path})

	status := env.captured.session.StatusLine()
	if !strings.Contains(status, "guide.md") {
		t.Errorf("StatusLine() = %q, want containing guide.md", status)
	}
	if strings.Contains(status, dir) || strings.Contains(status, "nested") {
		t.Errorf("StatusLine() = %q, want basename only without directory path", status)
	}
	if strings.Contains(status, path) {
		t.Errorf("StatusLine() = %q, want basename only without full path", status)
	}
}

func TestRunSetsSessionBaseDir(t *testing.T) {
	t.Parallel()

	t.Run("piped stdin uses launch directory", func(t *testing.T) {
		t.Parallel()

		launchDir := t.TempDir()
		writeFile(t, filepath.Join(launchDir, "linked.md"), "# From Launch Dir\n")
		env := newPipedTestEnv(strings.NewReader("[go](linked.md)\n"), func() (string, error) { return launchDir, nil })
		env.assertSucceeds(t, nil)

		sess := env.captured.session
		if status := sess.StatusLine(); strings.Join(strings.Fields(status), " ") != "stdin All" {
			t.Errorf("StatusLine() = %q, want stdin with All progress", status)
		}
		sess.HandleClick(0, 0)
		if lines := strings.Join(sess.VisibleLines(), "\n"); !strings.Contains(lines, "From Launch Dir") {
			t.Errorf("VisibleLines() = %q, want From Launch Dir", lines)
		}
	})

	t.Run("explicit path uses file parent directory", func(t *testing.T) {
		t.Parallel()

		launchDir := t.TempDir()
		docDir := filepath.Join(t.TempDir(), "nested")
		writeFile(t, filepath.Join(launchDir, "sibling.md"), "# From Launch Dir\n")
		docPath := writeFile(t, filepath.Join(docDir, "guide.md"), "[go](sibling.md)\n")
		writeFile(t, filepath.Join(docDir, "sibling.md"), "# From Doc Dir\n")
		env := newPipedTestEnv(strings.NewReader("# Ignored\n"), func() (string, error) { return launchDir, nil })
		env.assertSucceeds(t, []string{docPath})

		sess := env.captured.session
		sess.HandleClick(0, 0)
		lines := strings.Join(sess.VisibleLines(), "\n")
		if !strings.Contains(lines, "From Doc Dir") || strings.Contains(lines, "From Launch Dir") {
			t.Errorf("VisibleLines() = %q, want document from the file's parent directory", lines)
		}
	})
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
			env := newTestEnv(tt.stdinTTY, tt.stdoutTTY)
			out := env.assertFails(t, []string{path})
			if !strings.Contains(out, "interactive terminal") || !strings.Contains(out, tt.wantStream) {
				t.Errorf("stderr = %q, want interactive terminal / %s explanation", out, tt.wantStream)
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

	env := newTestEnv(true, true)
	env.deps.RunSession = tui.Run
	env.stdin.buf.WriteString("q")

	if code := cli.Run([]string{path}, env.deps); code != 0 {
		t.Fatalf("Run() = %d, want 0; stderr=%q", code, env.stderr.String())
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
		name       string
		args       func(t *testing.T) []string
		wantStderr string
	}{
		{
			name: "too many args",
			args: func(t *testing.T) []string {
				t.Helper()
				return []string{"a.md", "b.md"}
			},
			wantStderr: "mork: usage: mork [file.md | dir] (at most one path)\n",
		},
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

			env := newTestEnv(true, true)
			stderr := env.assertFails(t, tt.args(t))
			if tt.wantStderr != "" && stderr != tt.wantStderr {
				t.Errorf("stderr = %q, want %q", stderr, tt.wantStderr)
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

			env := newTestEnv(true, true)
			out := env.assertFails(t, []string{path})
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
		{name: "generic sanitized", runErr: errors.New("boom\x1b[31m\nnext"), wantStderr: "mork: boom next\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			path := writeDoc(t, "doc.md", "# Hi\n")
			env := newTestEnv(true, true)
			env.deps.RunSession = func(_ *session.Session, _ io.Reader, _ io.Writer, _ ...tui.Option) error { return tt.runErr }

			if code := cli.Run([]string{path}, env.deps); code != 1 {
				t.Fatalf("Run() = %d, want 1", code)
			}
			if env.stderr.String() != tt.wantStderr {
				t.Errorf("stderr = %q, want %q", env.stderr.String(), tt.wantStderr)
			}
			if env.stdout.buf.Len() != 0 {
				t.Errorf("stdout = %q, want empty", env.stdout.buf.String())
			}
		})
	}
}

func TestRunNoPathOpensWorkingDirREADME(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "README.md"), "# Working Dir\n\nHello\n")

	env := newTestEnv(true, true)
	env.deps.Getwd = func() (string, error) { return dir, nil }

	env.assertSucceeds(t, nil)
	lines := strings.Join(env.captured.session.VisibleLines(), "\n")
	if !strings.Contains(lines, "Working Dir") {
		t.Errorf("VisibleLines = %q, want Working Dir", lines)
	}
	if !strings.Contains(env.captured.session.StatusLine(), "README.md") {
		t.Errorf("StatusLine() = %q, want README.md", env.captured.session.StatusLine())
	}
}

func TestRunExplicitDirectoryOpensREADME(t *testing.T) {
	t.Parallel()

	launchDir := t.TempDir()
	targetDir := filepath.Join(t.TempDir(), "other-repo")
	writeFile(t, filepath.Join(targetDir, "README.md"), "# Other Repo\n")

	env := newTestEnv(true, true)
	env.deps.Getwd = func() (string, error) { return launchDir, nil }

	env.assertSucceeds(t, []string{targetDir})
	lines := strings.Join(env.captured.session.VisibleLines(), "\n")
	if !strings.Contains(lines, "Other Repo") {
		t.Errorf("VisibleLines = %q, want Other Repo", lines)
	}
	status := env.captured.session.StatusLine()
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
			env := newTestEnv(true, true)
			env.deps.Getwd = func() (string, error) { return dir, nil }
			out := env.assertFails(t, tt.args(dir))
			if !strings.Contains(out, wantAttempt) {
				t.Errorf("stderr = %q, want attempted location %q", out, wantAttempt)
			}
		})
	}
}

func TestRunDashPrefixedPath(t *testing.T) {
	t.Chdir(t.TempDir())
	path := writeFile(t, "-draft.md", "Draft\n")
	env := newTestEnv(true, true)
	env.assertSucceeds(t, []string{"--images", "never", "--", path})
	if got := env.captured.session.StatusLine(); !strings.Contains(got, path) {
		t.Errorf("StatusLine() = %q, want %q", got, path)
	}
}

func TestRunRejectsExtraArgsAfterTerminator(t *testing.T) {
	t.Parallel()

	path := writeDoc(t, "doc.md", "Guide\n")
	for _, tt := range []struct {
		name string
		args []string
	}{
		{"help", []string{"--", path, "--help"}},
		{"version", []string{"--theme", "dark", "--", path, "--version"}},
		{"preference", []string{"--", path, "--width=80"}},
		{"terminator after path", []string{path, "--", "-h"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newTestEnv(true, true)
			if got := env.assertFails(t, tt.args); !strings.Contains(got, "at most one path") {
				t.Errorf("stderr = %q, want extra path diagnostic", got)
			}
		})
	}
}

func TestRunHelpAndVersionWithoutTerminal(t *testing.T) {
	t.Parallel()

	xdg := t.TempDir()
	writeConfig(t, xdg, "theme = [\n")
	path := filepath.Join(xdg, "missing.md")
	tests := []struct {
		name   string
		args   []string
		prefix string
	}{
		{"long help", []string{"--help", path}, "usage: mork "},
		{"short help", []string{"-h", path}, "usage: mork "},
		{"version", []string{"--version", path}, "mork "},
		{"long help after path", []string{path, "--help"}, "usage: mork "},
		{"short help after path", []string{path, "-h"}, "usage: mork "},
		{"version after path", []string{path, "--version"}, "mork "},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newTestEnv(false, false)
			env.setXDG(xdg)
			env.deps.Getwd = func() (string, error) { return "", errors.New("no working dir") }

			if code := cli.Run(tt.args, env.deps); code != 0 {
				t.Fatalf("Run(%q) = %d, want 0; stderr=%q", tt.args, code, env.stderr.String())
			}
			if env.captured.called {
				t.Errorf("RunSession called, want not called")
			}
			if env.stderr.Len() != 0 {
				t.Errorf("stderr = %q, want empty", env.stderr.String())
			}
			out := env.stdout.buf.String()
			if !strings.HasPrefix(out, tt.prefix) {
				t.Errorf("stdout = %q, want prefix %q", out, tt.prefix)
			}
		})
	}
}

func TestRunRejectsUnknownFlag(t *testing.T) {
	t.Parallel()

	env := newTestEnv(true, true)
	env.assertFails(t, []string{"--unknown"})
}

func TestRunPipedStdinTakesPrecedenceOverREADMEAndOpensAfterEOF(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "README.md"), "# From README\n")

	pr, pw := io.Pipe()
	t.Cleanup(func() {
		_ = pr.Close()
		_ = pw.Close()
	})

	started := make(chan *session.Session, 1)
	env := newPipedTestEnv(pr, func() (string, error) { return dir, nil })
	env.deps.RunSession = func(s *session.Session, input io.Reader, _ io.Writer, _ ...tui.Option) error {
		if input != env.tty {
			return errors.New("expected controlling terminal input")
		}
		s.Resize(40, 5)
		started <- s
		return nil
	}

	codeCh := make(chan int, 1)
	go func() {
		codeCh <- cli.Run(nil, env.deps)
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
		t.Fatalf("Run() = %d, want 0; stderr=%q", code, env.stderr.String())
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
	stdin.buf.WriteString("# Piped Snapshot\n")
	env := newPipedTestEnv(stdin, func() (string, error) { return dir, nil })
	env.deps.RunSession = tui.Run
	env.tty.buf.WriteString("q")

	if code := cli.Run(nil, env.deps); code != 0 {
		t.Fatalf("Run() = %d, want 0; stderr=%q", code, env.stderr.String())
	}
	if env.stderr.Len() != 0 {
		t.Errorf("stderr = %q, want empty", env.stderr.String())
	}
}

func TestRunExplicitPathTakesPrecedenceOverPipedStdin(t *testing.T) {
	t.Parallel()

	path := writeDoc(t, "explicit.md", "# Explicit File\n")
	stdin := &fakeStream{fd: stdinFd}
	stdin.buf.WriteString("# Ignored Pipe\n")
	env := newPipedTestEnv(stdin, nil)
	env.assertSucceeds(t, []string{path, "--width", "80"})
	lines := strings.Join(env.captured.session.VisibleLines(), "\n")
	if !strings.Contains(lines, "Explicit File") {
		t.Errorf("VisibleLines = %q, want Explicit File", lines)
	}
	if strings.Contains(lines, "Ignored Pipe") {
		t.Errorf("VisibleLines = %q, should not read piped stdin", lines)
	}
	if !strings.Contains(env.captured.session.StatusLine(), "explicit.md") {
		t.Errorf("StatusLine() = %q, want explicit.md", env.captured.session.StatusLine())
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

	env := newPipedTestEnv(pr, func() (string, error) { return t.TempDir(), nil })

	codeCh := make(chan int, 1)
	go func() {
		codeCh <- cli.Run(nil, env.deps)
	}()

	select {
	case code := <-codeCh:
		if code != 1 {
			t.Fatalf("Run() = %d, want 1", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run() waited for EOF on over-limit stdin")
	}

	if env.captured.called {
		t.Errorf("RunSession called, want no partial preview")
	}
	if env.stdout.buf.Len() != 0 {
		t.Errorf("stdout = %q, want empty", env.stdout.buf.String())
	}
	if !strings.Contains(env.stderr.String(), "20 MiB") {
		t.Errorf("stderr = %q, want 20 MiB limit explanation", env.stderr.String())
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
			stdin.buf.WriteString("# Piped\n")
			env := newPipedTestEnv(stdin, func() (string, error) { return t.TempDir(), nil })
			env.deps.OpenTTY = tt.openTTY
			env.deps.IsTerminal = func(fd uintptr) bool {
				return fd == stdoutFd && tt.stdoutTTY || fd == ttyFd && tt.ttyIsTerm
			}

			out := env.assertFails(t, nil)
			if !strings.Contains(out, "interactive terminal") {
				t.Errorf("stderr = %q, want interactive terminal explanation", out)
			}
		})
	}
}

func keyPress(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

func updateModel(t *testing.T, model tui.Model, msg tea.Msg) (tui.Model, tea.Cmd) {
	t.Helper()

	updated, cmd := model.Update(msg)
	result, ok := updated.(tui.Model)
	if !ok {
		t.Fatalf("Update(%T) returned %T, want tui.Model", msg, updated)
	}
	return result, cmd
}

func waitReload(t *testing.T, cmd tea.Cmd) tea.Msg {
	t.Helper()

	if cmd == nil {
		t.Fatal("cmd = nil, want reload wait command")
	}
	msgCh := make(chan tea.Msg, 1)
	go func() {
		msgCh <- cmd()
	}()
	select {
	case msg := <-msgCh:
		if msg == nil {
			t.Fatal("reload cmd() = nil, want reload message")
		}
		return msg
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for hot reload")
		return nil
	}
}

type guardedReader struct {
	r        io.Reader
	done     bool
	afterEOF int
}

func (g *guardedReader) Read(p []byte) (int, error) {
	if g.done {
		g.afterEOF++
		return 0, errors.New("stdin read after EOF")
	}
	n, err := g.r.Read(p)
	if errors.Is(err, io.EOF) {
		g.done = true
	}
	return n, err
}

func runSnapshotLiveScenario(t *testing.T, s *session.Session, opts []tui.Option, guidePath string) error {
	t.Helper()

	s.Resize(40, 10)
	model := tui.NewModel(s, opts...)
	if cmd := model.Init(); cmd == nil || cmd() != tea.RequestImageSupport() {
		t.Fatal("Init() on stdin snapshot should only request terminal image support")
	}
	if content := model.View().Content; !strings.Contains(content, "Snapshot") {
		t.Fatalf("snapshot view = %q, want containing Snapshot", content)
	}

	model, cmd := updateModel(t, model, tea.MouseClickMsg{Button: tea.MouseLeft, X: 0, Y: 2})
	if cmd == nil {
		t.Fatal("click from snapshot cmd = nil, want watcher command")
	}
	if content := model.View().Content; !strings.Contains(content, "Guide V1") {
		t.Fatalf("view after click = %q, want containing Guide V1", content)
	}

	writeFile(t, guidePath, "# Guide V2\n")
	model, _ = updateModel(t, model, waitReload(t, cmd))
	if content := model.View().Content; !strings.Contains(content, "Guide V2") {
		t.Fatalf("view after reload = %q, want containing Guide V2", content)
	}

	model, backCmd := updateModel(t, model, keyPress('h'))
	if backCmd != nil {
		t.Fatalf("Back cmd = %v, want nil", backCmd)
	}
	if content := model.View().Content; !strings.Contains(content, "Snapshot") || strings.Contains(content, "Guide V2") {
		t.Fatalf("view after Back = %q, want original snapshot", content)
	}

	writeFile(t, guidePath, "# Guide Ignored\n")
	if content := model.View().Content; !strings.Contains(content, "Snapshot") || strings.Contains(content, "Ignored") {
		t.Fatalf("view after snapshot save = %q, want original snapshot", content)
	}

	model, forwardCmd := updateModel(t, model, keyPress('l'))
	if forwardCmd == nil {
		t.Fatal("Forward cmd = nil, want watcher command")
	}
	writeFile(t, guidePath, "# Guide V3\n")
	model, _ = updateModel(t, model, waitReload(t, forwardCmd))
	if content := model.View().Content; !strings.Contains(content, "Guide V3") {
		t.Fatalf("view after Forward reload = %q, want containing Guide V3", content)
	}

	_, quitCmd := updateModel(t, model, keyPress('q'))
	if quitCmd == nil {
		t.Fatal("quit cmd = nil, want tea.Quit")
	}
	return nil
}

func TestRunHotReload(t *testing.T) {
	t.Parallel()

	t.Run("active file enables hot reload by default", func(t *testing.T) {
		t.Parallel()

		path := writeDoc(t, "doc.md", "# V1\n")
		env := newTestEnv(true, true)
		env.deps.RunSession = func(s *session.Session, input io.Reader, output io.Writer, opts ...tui.Option) error {
			if err := env.captured.runner(s, input, output, opts...); err != nil {
				return err
			}
			model := tui.NewModel(s, opts...)
			if len(opts) != 1 {
				t.Fatalf("runner opts = %d, want 1 watcher option", len(opts))
			}
			if before := model.View().Content; !strings.Contains(before, "V1") {
				t.Fatalf("View() before reload = %q, want containing V1", before)
			}

			cmd := model.Init()
			if cmd == nil {
				t.Fatal("Init() = nil, want reload wait command")
			}
			t.Cleanup(func() { model.Update(keyPress('q')) })
			msgCh := make(chan tea.Msg, 2)
			go func() {
				msg := cmd()
				if batch, ok := msg.(tea.BatchMsg); ok {
					for _, task := range batch {
						go func() { msgCh <- task() }()
					}
				} else {
					msgCh <- msg
				}
			}()

			if err := os.WriteFile(path, []byte("# V2\n"), 0o644); err != nil {
				t.Fatal(err)
			}

			timeout := time.After(5 * time.Second)
			var msg tea.Msg
			for msg == nil {
				select {
				case next := <-msgCh:
					if next != tea.RequestImageSupport() {
						msg = next
					}
				case <-timeout:
					t.Fatal("timed out waiting for hot reload")
				}
			}

			updated, next := model.Update(msg)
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

			return nil
		}
		env.assertSucceeds(t, []string{path})
	})

	t.Run("piped stdin snapshot does not start watcher", func(t *testing.T) {
		t.Parallel()

		stdin := &fakeStream{fd: stdinFd}
		stdin.buf.WriteString("# Piped\n")
		env := newPipedTestEnv(stdin, func() (string, error) { return t.TempDir(), nil })
		env.assertSucceeds(t, nil)
		if len(env.captured.opts) != 1 {
			t.Fatalf("runner opts = %d, want 1 watcher option", len(env.captured.opts))
		}
		if got := env.captured.session.FilePath(); got != "" {
			t.Errorf("FilePath() = %q, want empty snapshot", got)
		}
		model := tui.NewModel(env.captured.session, env.captured.opts...)
		if cmd := model.Init(); cmd == nil || cmd() != tea.RequestImageSupport() {
			t.Error("Init() on piped stdin should only request terminal image support")
		}
		lines := strings.Join(env.captured.session.VisibleLines(), "\n")
		if !strings.Contains(lines, "Piped") {
			t.Errorf("VisibleLines() = %q, want Piped", lines)
		}
	})

	t.Run("piped stdin snapshot to live file and back end-to-end", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		guidePath := writeFile(t, filepath.Join(dir, "docs", "guide.md"), "# Guide V1\n")
		stdin := &guardedReader{r: strings.NewReader("# Snapshot\n\n[guide](docs/guide.md)\n")}
		env := newPipedTestEnv(stdin, func() (string, error) { return dir, nil })
		env.deps.RunSession = func(s *session.Session, _ io.Reader, _ io.Writer, opts ...tui.Option) error {
			return runSnapshotLiveScenario(t, s, opts, guidePath)
		}

		if code := cli.Run(nil, env.deps); code != 0 {
			t.Fatalf("Run() = %d, want 0; stderr=%q", code, env.stderr.String())
		}
		if stdin.afterEOF != 0 {
			t.Errorf("stdin reads after EOF = %d, want 0", stdin.afterEOF)
		}
		if !stdin.done {
			t.Error("stdin EOF not reached")
		}
	})
}

func TestRunWiresExternalOpener(t *testing.T) {
	t.Parallel()

	path := writeDoc(t, "doc.md", "[web](https://example.com)\n")
	env := newTestEnv(true, true)
	var calls []string
	env.deps.RunSession = func(s *session.Session, input io.Reader, output io.Writer, opts ...tui.Option) error {
		if err := env.captured.runner(s, input, output, opts...); err != nil {
			return err
		}
		s.HandleClick(0, 0)
		return nil
	}
	env.deps.OpenExternal = func(target string) error {
		calls = append(calls, target)
		return nil
	}

	env.assertSucceeds(t, []string{path})
	if len(calls) != 1 || calls[0] != "https://example.com" {
		t.Errorf("OpenExternal calls = %q, want [%q]", calls, "https://example.com")
	}
	lines := strings.Join(env.captured.session.VisibleLines(), "\n")
	if !strings.Contains(lines, "web") {
		t.Errorf("VisibleLines = %q, want unchanged document containing %q", lines, "web")
	}
	if status := env.captured.session.StatusLine(); !strings.Contains(status, "doc.md") || strings.Contains(status, "unsupported") {
		t.Errorf("StatusLine() = %q, want doc.md without error", status)
	}
	if cli.DefaultDeps().OpenExternal == nil {
		t.Error("DefaultDeps().OpenExternal = nil, want opener.Open")
	}
}

func TestRunMissingConfigCreatesNothing(t *testing.T) {
	t.Parallel()

	xdg := t.TempDir()
	path := writeDoc(t, "doc.md", "# Hi\n")
	env := newTestEnv(true, true)
	env.setXDG(xdg)

	env.assertSucceeds(t, []string{path})
	if _, err := os.Stat(filepath.Join(xdg, "mork", "config.toml")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("config stat error = %v, want not exist", err)
	}
	if _, err := os.Stat(filepath.Join(xdg, "mork")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("mork dir stat error = %v, want not exist", err)
	}
	if cli.DefaultDeps().Getenv == nil || cli.DefaultDeps().UserHomeDir == nil {
		t.Error("DefaultDeps() Getenv/UserHomeDir = nil, want os.Getenv/os.UserHomeDir")
	}
}

func TestRunFlagOrder(t *testing.T) {
	t.Parallel()

	path := writeDoc(t, "README.md", "Guide\n")
	dir := filepath.Dir(path)
	xdg := t.TempDir()
	writeConfig(t, xdg, "theme = 'dark'\nmax_width = 60\n")

	for _, tt := range []struct {
		name string
		args []string
	}{
		{"before file", []string{"--theme", "light", "--width", "80", "--images", "never", "--no-hot-reload", path}},
		{"after file", []string{path, "--theme=light", "--width=80", "--images=never", "--no-hot-reload"}},
		{"around directory", []string{"--theme", "light", "--images=never", dir, "--width", "80", "--no-hot-reload"}},
		{"last wins", []string{"--theme=dark", "--width=40", "--images=auto", path, "-theme", "light", "-width=80", "-images", "never", "-no-hot-reload"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newTestEnv(true, true)
			env.setXDG(xdg)
			env.assertSucceeds(t, tt.args)
			s := env.captured.session
			if got := s.FilePath(); got != path {
				t.Errorf("FilePath() = %q, want %q", got, path)
			}
			if got := s.ImageMode(); got != config.ImageModeNever {
				t.Errorf("ImageMode() = %v, want never", got)
			}
			if len(env.captured.opts) != 0 {
				t.Error("expected hot reload to be disabled")
			}
			s.Resize(120, 5)
			line := s.VisibleLines()[0]
			if !strings.Contains(line, "48;2;250;250;248") {
				t.Errorf("first line = %q, want light background", line)
			}
			if !strings.HasPrefix(sanitize.Text(line), strings.Repeat(" ", 20)+"Guide") {
				t.Errorf("first line = %q, want Guide with a 20-column margin", line)
			}
		})
	}
}

func TestRunWidthPrecedence(t *testing.T) {
	t.Parallel()

	xdg := t.TempDir()
	writeConfig(t, xdg, "theme = \"dark\"\nmax_width = 60\n")
	path := writeDoc(t, "doc.md", "Guide\n")
	for _, tt := range []struct {
		name   string
		args   []string
		margin int
	}{
		{"saved width", []string{"--theme", "light", path}, 30},
		{"explicit default", []string{"--theme", "light", path, "--width=100"}, 10},
		{"full width", []string{"--theme", "light", path, "--width", "0"}, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newTestEnv(true, true)
			env.setXDG(xdg)
			env.assertSucceeds(t, tt.args)

			env.captured.session.Resize(120, 5)
			line := sanitize.Text(env.captured.session.VisibleLines()[0])
			if !strings.HasPrefix(line, strings.Repeat(" ", tt.margin)+"Guide") {
				t.Errorf("first line = %q, want Guide with a %d-column margin", line, tt.margin)
			}
		})
	}
}

func TestRunInvalidCLIValues(t *testing.T) {
	t.Parallel()

	path := writeDoc(t, "doc.md", "# Hi\n")
	for _, tt := range []struct {
		name string
		args []string
	}{
		{"invalid theme", []string{"--theme", "bad", path}},
		{"invalid images", []string{"--images", "kitty", path}},
		{"negative width equals form", []string{"--width=-1", path}},
		{"negative width space form", []string{"--width", "-1", path}},
		{"unknown after path", []string{path, "--unknown"}},
		{"missing value", []string{path, "--theme"}},
		{"invalid value", []string{path, "--images=bad"}},
		{"negative after path", []string{path, "--width", "-1"}},
		{"negative equals after path", []string{path, "--width=-1"}},
		{"extra path", []string{path, "--width=80", path}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newTestEnv(true, true)
			env.assertFails(t, tt.args)
		})
	}
}

func TestRunHelpWorksWithBrokenConfig(t *testing.T) {
	t.Parallel()

	xdg := t.TempDir()
	writeConfig(t, xdg, "theme = [\n")
	env := newTestEnv(false, false)
	env.setXDG(xdg)

	if code := cli.Run([]string{"--help"}, env.deps); code != 0 {
		t.Fatalf("Run(--help) = %d, want 0; stderr=%q", code, env.stderr.String())
	}
	out := env.stdout.buf.String()
	for _, want := range []string{
		"-h, --help", "--version", "--theme", "--no-hot-reload", "--images", "--width",
		"Examples:", "mork --theme dark guide.md --width=80", "mork -- -draft.md",
	} {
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
			writeConfig(t, xdg, tt.config)
			path := writeDoc(t, "doc.md", "# Hi\n")
			env := newTestEnv(true, true)
			env.setXDG(xdg)

			env.assertSucceeds(t, tt.args(path))
			if len(env.captured.opts) != 0 {
				t.Errorf("runner opts = %d, want 0 (no watcher option)", len(env.captured.opts))
			}
		})
	}
}

func TestRunImagesModesKeepPlaceholders(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name    string
		setting string
		args    []string
		want    config.ImageMode
	}{
		{name: "default", want: config.ImageModeAuto},
		{name: "auto", args: []string{"--images", "auto"}, want: config.ImageModeAuto},
		{name: "never", args: []string{"--images", "never"}, want: config.ImageModeNever},
		{name: "sixel", args: []string{"--images", "sixel"}, want: config.ImageModeSixel},
		{name: "config", setting: "images = 'never'\n", want: config.ImageModeNever},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			path := writeFile(t, filepath.Join(dir, "doc.md"), "![alt](a.png)\n")
			writeFile(t, filepath.Join(dir, "a.png"), "img")
			env := newTestEnv(true, true)

			if tt.setting != "" {
				xdg := t.TempDir()
				writeConfig(t, xdg, tt.setting)
				env.setXDG(xdg)
			}
			env.assertSucceeds(t, append(tt.args, path))
			if got := env.captured.session.ImageMode(); got != tt.want {
				t.Errorf("ImageMode() = %v, want %v", got, tt.want)
			}
			joined := sanitize.Text(strings.Join(env.captured.session.VisibleLines(), "\n"))
			if !strings.Contains(joined, "[image: alt]") && !strings.Contains(joined, "[image unavailable: alt]") {
				t.Errorf("VisibleLines() stripped = %q, want usable image placeholder", joined)
			}
		})
	}
}
