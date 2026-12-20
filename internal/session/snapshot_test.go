package session_test

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/badiwidya/mork/internal/session"
)

func newSnapshotSession(t *testing.T, dir, content string, width int) *session.Session {
	t.Helper()

	s := session.New([]byte(content), width, 6)
	s.SetDocumentName("stdin")
	s.SetBaseDir(dir)
	s.SetSnapshot()
	return s
}

func TestSnapshotFilePathTracking(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("# Doc\n"), 40, 6)
	if got := s.FilePath(); got != "" {
		t.Errorf("FilePath() = %q, want empty for a new session", got)
	}

	s.SetFilePath(filepath.Join("docs", "..", "guide.md"))
	if got, want := s.FilePath(), "guide.md"; got != want {
		t.Errorf("FilePath() = %q, want cleaned %q", got, want)
	}

	s.SetSnapshot()
	if got := s.FilePath(); got != "" {
		t.Errorf("FilePath() after SetSnapshot() = %q, want empty", got)
	}
}

func TestSnapshotRelativeLinkFromStdinUsesLaunchDir(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "docs", "guide.md"), "# Guide\n")
	s := newSnapshotSession(t, dir, "[guide](docs/guide.md)\n", 40)

	clickVisibleLink(t, s, "guide")

	wantVisibleContains(t, s, "Guide")
	wantStatusContains(t, s, "guide.md")
	if got, want := s.FilePath(), filepath.Join(dir, "docs", "guide.md"); got != want {
		t.Errorf("FilePath() = %q, want %q", got, want)
	}
}

func TestSnapshotFurtherRelativeLinksResolveFromLinkedFileDir(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "docs", "guide.md"), "[ref](sub/ref.md)\n")
	writeFile(t, filepath.Join(dir, "docs", "sub", "ref.md"), "# Ref\n")
	s := newSnapshotSession(t, dir, "[guide](docs/guide.md)\n", 40)

	clickVisibleLink(t, s, "guide")
	clickVisibleLink(t, s, "ref")

	wantVisibleContains(t, s, "Ref")
	if got, want := s.FilePath(), filepath.Join(dir, "docs", "sub", "ref.md"); got != want {
		t.Errorf("FilePath() = %q, want %q", got, want)
	}
}

func TestSnapshotBackRestoresPassageAndIgnoresReloads(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "guide.md"), "# Guide\n\nGUIDE 02\n")

	parts := []string{"PARA 01", "PARA 02", "[guide](guide.md)"}
	for i := 4; i <= 10; i++ {
		parts = append(parts, fmt.Sprintf("PARA %02d", i))
	}
	s := newSnapshotSession(t, dir, strings.Join(parts, "\n\n"), 40)

	pressKeys(t, s, "j", "j")
	histWantTop(t, s, "PARA 02")

	clickVisibleLink(t, s, "guide")
	wantVisibleContains(t, s, "GUIDE 02")
	if s.FilePath() == "" {
		t.Fatal("FilePath() = empty, want the linked file path")
	}

	pressKeys(t, s, "j", "j")
	pressKeys(t, s, "h")
	histWantTop(t, s, "PARA 02")
	if got := s.FilePath(); got != "" {
		t.Errorf("FilePath() after Back = %q, want empty snapshot", got)
	}

	before := s.VisibleLines()
	s.Reload([]byte("# Changed\n"))
	s.ReloadFailed(errors.New("boom"))
	wantUnchanged(t, s, before)
	wantStatusContains(t, s, "stdin")
	if status := s.StatusLine(); strings.Contains(status, "reload failed") {
		t.Errorf("StatusLine() = %q, want no reload warning on a snapshot", status)
	}
}
