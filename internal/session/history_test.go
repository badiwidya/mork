package session_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/badiwidya/mork/internal/session"
)

func histDoc(prefix string, n int) string {
	parts := make([]string, 0, n)
	for i := 1; i <= n; i++ {
		parts = append(parts, fmt.Sprintf("%s %02d", prefix, i))
	}
	return strings.Join(parts, "\n\n")
}

func histReadmeContent() string {
	parts := []string{"README 01", "README 02", "[guide](guide.md)"}
	for i := 3; i <= 9; i++ {
		parts = append(parts, fmt.Sprintf("README %02d", i))
	}
	return strings.Join(parts, "\n\n")
}

func histGuideContent() string {
	parts := []string{
		"GUIDE 01", "GUIDE 02", "GUIDE 03", "GUIDE 04",
		"[readme](README.md)",
		"GUIDE 05", "GUIDE 06", "GUIDE 07", "GUIDE 08",
	}
	return strings.Join(parts, "\n\n")
}

func histWantTop(t *testing.T, s *session.Session, want string) {
	t.Helper()
	if got := topLine(t, s); got != want {
		t.Errorf("top line = %q, want %q (visible %q)", got, want, s.VisibleLines())
	}
}

func histSetup(t *testing.T) *session.Session {
	t.Helper()
	dir := t.TempDir()
	readmePath := filepath.Join(dir, "README.md")
	writeFile(t, filepath.Join(dir, "guide.md"), histGuideContent())
	writeFile(t, readmePath, histReadmeContent())
	s := newLinkedSession(dir, "README.md", histReadmeContent(), 40)
	s.SetFilePath(readmePath)
	return s
}

func TestHistoryBackAndForwardRestorePassages(t *testing.T) {
	t.Parallel()

	s := histSetup(t)

	pressKeys(t, s, "h")
	histWantTop(t, s, "README 01")

	pressKeys(t, s, "j", "j")
	histWantTop(t, s, "README 02")

	s.HandleClick(0, 2)
	histWantTop(t, s, "GUIDE 01")
	wantStatusContains(t, s, "guide.md")

	pressKeys(t, s, "j", "j", "j", "j")
	histWantTop(t, s, "GUIDE 03")

	pressKeys(t, s, "h")
	histWantTop(t, s, "README 02")
	wantStatusContains(t, s, "README.md")

	pressKeys(t, s, "h")
	histWantTop(t, s, "README 02")

	pressKeys(t, s, "l")
	histWantTop(t, s, "GUIDE 03")
	wantStatusContains(t, s, "guide.md")

	pressKeys(t, s, "l")
	histWantTop(t, s, "GUIDE 03")
}

func TestHistoryRepeatedVisitsKeepIndependentPositions(t *testing.T) {
	t.Parallel()

	s := histSetup(t)

	pressKeys(t, s, "j", "j")
	histWantTop(t, s, "README 02")
	s.HandleClick(0, 2)
	histWantTop(t, s, "GUIDE 01")

	pressKeys(t, s, "j", "j", "j", "j", "j", "j")
	histWantTop(t, s, "GUIDE 04")
	s.HandleClick(0, 2)
	histWantTop(t, s, "README 01")
	wantStatusContains(t, s, "README.md")

	pressKeys(t, s, "j", "j", "j", "j", "j", "j")
	histWantTop(t, s, "README 03")

	pressKeys(t, s, "h")
	histWantTop(t, s, "GUIDE 04")

	pressKeys(t, s, "h")
	histWantTop(t, s, "README 02")

	pressKeys(t, s, "l")
	histWantTop(t, s, "GUIDE 04")

	pressKeys(t, s, "l")
	histWantTop(t, s, "README 03")
}

func TestHistoryNewNavigationTruncatesForwardVisits(t *testing.T) {
	t.Parallel()

	s := histSetup(t)

	pressKeys(t, s, "j", "j")
	s.HandleClick(0, 2)
	pressKeys(t, s, "j", "j", "j", "j", "j", "j")
	s.HandleClick(0, 2)
	pressKeys(t, s, "j", "j", "j", "j", "j", "j")
	histWantTop(t, s, "README 03")

	pressKeys(t, s, "h", "h")
	histWantTop(t, s, "README 02")

	pressKeys(t, s, "l")
	histWantTop(t, s, "GUIDE 04")

	s.HandleClick(0, 2)
	histWantTop(t, s, "README 01")

	pressKeys(t, s, "l")
	histWantTop(t, s, "README 01")
	wantStatusContains(t, s, "README.md")

	pressKeys(t, s, "j", "j")
	histWantTop(t, s, "README 02")

	pressKeys(t, s, "h")
	histWantTop(t, s, "GUIDE 04")

	pressKeys(t, s, "l")
	histWantTop(t, s, "README 02")
}

func TestHistoryFailedNavigationPreservesHistoryAndPosition(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "guide.md"), histGuideContent())
	readmeParts := []string{"README 01", "[guide](guide.md)", "[missing](nope.md)"}
	for i := 2; i <= 9; i++ {
		readmeParts = append(readmeParts, fmt.Sprintf("README %02d", i))
	}
	content := strings.Join(readmeParts, "\n\n")
	s := newLinkedSession(dir, "README.md", content, 200)

	s.HandleClick(50, 2)
	wantTopContains(t, s, "GUIDE 01")

	pressKeys(t, s, "h")
	wantTopContains(t, s, "README 01")

	pressKeys(t, s, "j", "j", "j", "j")
	if top := s.VisibleLines()[0]; !strings.Contains(top, "missing") {
		t.Fatalf("setup top line = %q, want the missing-link passage", top)
	}
	before := s.VisibleLines()

	s.HandleClick(50, 0)
	wantUnchanged(t, s, before)
	wantStatusContains(t, s, "README.md", "nope.md", "does not exist")

	pressKeys(t, s, "l")
	wantTopContains(t, s, "GUIDE 01")
	wantStatusContains(t, s, "guide.md")
	if status := s.StatusLine(); strings.Contains(status, "nope.md") {
		t.Errorf("StatusLine() = %q, want navigation feedback cleared", status)
	}

	pressKeys(t, s, "h")
	if top := s.VisibleLines()[0]; !strings.Contains(top, "missing") {
		t.Errorf("after Back top line = %q, want the missing-link passage at the preserved offset", top)
	}
	wantStatusContains(t, s, "README.md")
}

func TestHistoryRestoresPassageAfterResizeWhileAway(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	guide := strings.Join([]string{
		strings.Repeat("first omega filler words wrap around the pane ", 8),
		"GammaPassage",
		strings.Repeat("third filler words wrap around the pane ", 8),
		strings.Repeat("fourth filler words wrap around the pane ", 8),
	}, "\n\n")
	writeFile(t, filepath.Join(dir, "guide.md"), guide)

	readme := strings.Join([]string{
		strings.Repeat("first alpha filler words wrap around the pane ", 8),
		"BetaPassage",
		"Short connector",
		"[guide](guide.md)",
		strings.Repeat("third filler words wrap around the pane ", 8),
		strings.Repeat("fourth filler words wrap around the pane ", 8),
	}, "\n\n")
	s := newLinkedSession(dir, "README.md", readme, 40)

	scrollUntilTopContains(t, s, "BetaPassage")
	clickVisibleLink(t, s, "guide")
	wantStatusContains(t, s, "guide.md")

	scrollUntilTopContains(t, s, "GammaPassage")

	s.Resize(20, 6)

	pressKeys(t, s, "h")
	wantTopContains(t, s, "BetaPassage")
	wantStatusContains(t, s, "README.md")

	pressKeys(t, s, "l")
	wantTopContains(t, s, "GammaPassage")
	wantStatusContains(t, s, "guide.md")

	s.Resize(40, 6)

	pressKeys(t, s, "h")
	wantTopContains(t, s, "BetaPassage")
}

func TestHistoryReloadUpdatesCurrentVisit(t *testing.T) {
	t.Parallel()

	s := histSetup(t)

	pressKeys(t, s, "j", "j")
	s.HandleClick(0, 2)
	pressKeys(t, s, "j", "j", "j", "j")
	histWantTop(t, s, "GUIDE 03")

	content := histDoc("Reloaded", 8)
	writeFile(t, s.FilePath(), content)
	s.Reload([]byte(content))
	histWantTop(t, s, "Reloaded 03")

	pressKeys(t, s, "h")
	histWantTop(t, s, "README 02")

	pressKeys(t, s, "l")
	histWantTop(t, s, "Reloaded 03")
}

func TestHistoryKeepsPassagesInFilesChangedWhileAway(t *testing.T) {
	t.Parallel()

	s := histSetup(t)
	readmePath := s.FilePath()

	pressKeys(t, s, "j", "j")
	s.HandleClick(0, 2)
	guidePath := s.FilePath()
	pressKeys(t, s, "j", "j", "j", "j")
	histWantTop(t, s, "GUIDE 03")

	writeFile(t, readmePath, "New README opening\n\n"+histReadmeContent())
	pressKeys(t, s, "h")
	histWantTop(t, s, "README 02")
	pressKeys(t, s, "k", "k", "k", "k")
	histWantTop(t, s, "New README opening")

	writeFile(t, guidePath, "New guide opening\n\n"+histGuideContent())
	pressKeys(t, s, "l")
	histWantTop(t, s, "GUIDE 03")
	pressKeys(t, s, "k", "k", "k", "k", "k", "k")
	histWantTop(t, s, "New guide opening")
}

func TestHistoryFallsBackToDisplayedLineOffset(t *testing.T) {
	t.Parallel()

	s := histSetup(t)
	readmePath := s.FilePath()

	pressKeys(t, s, "j", "j")
	s.HandleClick(0, 2)
	guidePath := s.FilePath()
	pressKeys(t, s, "j", "j", "j", "j")
	histWantTop(t, s, "GUIDE 03")

	writeFile(t, readmePath, "New opening\n\nFallback\n\n"+histReadmeContent()+"\n\nREADME 02")
	pressKeys(t, s, "h")
	histWantTop(t, s, "Fallback")

	writeFile(t, guidePath, "First\n\nSecond\n\nThird\n\nFourth")
	pressKeys(t, s, "l")
	histWantTop(t, s, "Second")
	wantStatusContains(t, s, "Bot")
}

func TestHistoryRestoresTableRowAfterNarrowingPane(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	readmePath := filepath.Join(dir, "README.md")
	readme := "Intro\n\n|Name|Title|\n|---|---|\n|First|Hello long title|\n|[Second](guide.md)|Man|\n\nEnd\n\nBye"
	writeFile(t, readmePath, readme)
	writeFile(t, filepath.Join(dir, "guide.md"), "Guide")
	s := newLinkedSession(dir, "README.md", readme, 40)
	s.SetFilePath(readmePath)
	s.Resize(40, 2)

	scrollUntilTopContains(t, s, "Second")
	s.HandleClick(3, 0)
	wantTopContains(t, s, "Guide")
	writeFile(t, readmePath, "New opening\n\n"+readme)
	s.Resize(20, 2)

	pressKeys(t, s, "h")
	wantTopContains(t, s, "Second")
}

func TestHistoryNewSessionStartsIndependently(t *testing.T) {
	t.Parallel()

	first := histSetup(t)
	pressKeys(t, first, "j", "j")
	first.HandleClick(0, 2)
	pressKeys(t, first, "j", "j", "j", "j")
	histWantTop(t, first, "GUIDE 03")

	second := histSetup(t)
	pressKeys(t, second, "l")
	histWantTop(t, second, "README 01")
	pressKeys(t, second, "h")
	histWantTop(t, second, "README 01")
	wantStatusContains(t, second, "README.md")

	pressKeys(t, second, "j", "j")
	second.HandleClick(0, 2)
	histWantTop(t, second, "GUIDE 01")

	pressKeys(t, second, "h")
	histWantTop(t, second, "README 02")
}

func TestHistoryKeysInOtherModes(t *testing.T) {
	t.Parallel()

	t.Run("help open ignores h and l", func(t *testing.T) {
		t.Parallel()

		s := histSetup(t)
		pressKeys(t, s, "j", "j")
		s.HandleClick(0, 2)
		pressKeys(t, s, "j", "j", "j", "j")
		histWantTop(t, s, "GUIDE 03")

		pressKeys(t, s, "?")
		pressKeys(t, s, "h", "l", "j")
		if lines := s.VisibleLines(); len(lines) == 0 || lines[0] != "Keyboard Shortcuts" {
			t.Fatalf("VisibleLines() = %q, want help still open", lines)
		}

		pressKeys(t, s, "q")
		histWantTop(t, s, "GUIDE 03")

		pressKeys(t, s, "h")
		histWantTop(t, s, "README 02")
	})

	t.Run("pending g then h goes back", func(t *testing.T) {
		t.Parallel()

		s := histSetup(t)
		pressKeys(t, s, "j", "j")
		s.HandleClick(0, 2)
		pressKeys(t, s, "j", "j", "j", "j")

		pressKeys(t, s, "g")
		wantStatusWidth(t, s, 40, "· g")

		pressKeys(t, s, "h")
		histWantTop(t, s, "README 02")
		if status := s.StatusLine(); strings.Contains(status, "· g") {
			t.Errorf("StatusLine() = %q, want pending-g feedback cleared", status)
		}
	})
}
