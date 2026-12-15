package cli_test

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/badiwidya/mdr/internal/cli"
	"github.com/badiwidya/mdr/internal/session"
	"github.com/badiwidya/mdr/internal/tui"
)

type runNameCapture struct {
	called  bool
	session *session.Session
}

func (c *runNameCapture) runner(s *session.Session, _ io.Reader, _ io.Writer, _ ...tui.Option) error {
	c.called = true
	c.session = s
	s.Resize(40, 6)
	return nil
}

func TestRunSetsSessionDocumentBasename(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "nested")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "guide.md")
	if err := os.WriteFile(path, []byte("# Guide\n\nBody\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	captured := &runNameCapture{}
	deps, _, stderr := testDeps(true, true, captured.runner)

	if code := cli.Run([]string{path}, deps); code != 0 {
		t.Fatalf("Run() = %d, want 0; stderr=%q", code, stderr.String())
	}
	if !captured.called || captured.session == nil {
		t.Fatal("RunSession was not called with a session")
	}

	status := captured.session.StatusLine()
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
