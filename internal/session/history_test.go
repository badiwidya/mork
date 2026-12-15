package session_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/badiwidya/mdr/internal/session"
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
	lines := s.VisibleLines()
	if len(lines) == 0 {
		t.Fatalf("VisibleLines() = %q, want top %q", lines, want)
	}
	if lines[0] != want {
		t.Errorf("top line = %q, want %q (visible %q)", lines[0], want, lines)
	}
}

func histPress(t *testing.T, s *session.Session, keys ...string) {
	t.Helper()
	for _, key := range keys {
		if s.HandleKey(key) {
			t.Fatalf("HandleKey(%s) quit = true, want false", key)
		}
	}
}

func histSetup(t *testing.T) *session.Session {
	t.Helper()
	dir := t.TempDir()
	linkWriteFile(t, dir+"/guide.md", histGuideContent())
	linkWriteFile(t, dir+"/README.md", histReadmeContent())
	return linkNewSession(dir, "README.md", histReadmeContent(), 40)
}

func TestHistoryBackAndForwardRestorePassages(t *testing.T) {
	t.Parallel()

	s := histSetup(t)

	histPress(t, s, "h")
	histWantTop(t, s, "README 01")

	histPress(t, s, "j", "j")
	histWantTop(t, s, "README 02")

	s.HandleClick(0, 2)
	histWantTop(t, s, "GUIDE 01")
	linkWantStatusContains(t, s, "guide.md")

	histPress(t, s, "j", "j", "j", "j")
	histWantTop(t, s, "GUIDE 03")

	histPress(t, s, "h")
	histWantTop(t, s, "README 02")
	linkWantStatusContains(t, s, "README.md")

	histPress(t, s, "h")
	histWantTop(t, s, "README 02")

	histPress(t, s, "l")
	histWantTop(t, s, "GUIDE 03")
	linkWantStatusContains(t, s, "guide.md")

	histPress(t, s, "l")
	histWantTop(t, s, "GUIDE 03")
}

func TestHistoryRepeatedVisitsKeepIndependentPositions(t *testing.T) {
	t.Parallel()

	s := histSetup(t)

	histPress(t, s, "j", "j")
	histWantTop(t, s, "README 02")
	s.HandleClick(0, 2)
	histWantTop(t, s, "GUIDE 01")

	histPress(t, s, "j", "j", "j", "j", "j", "j")
	histWantTop(t, s, "GUIDE 04")
	s.HandleClick(0, 2)
	histWantTop(t, s, "README 01")
	linkWantStatusContains(t, s, "README.md")

	histPress(t, s, "j", "j", "j", "j", "j", "j")
	histWantTop(t, s, "README 03")

	histPress(t, s, "h")
	histWantTop(t, s, "GUIDE 04")

	histPress(t, s, "h")
	histWantTop(t, s, "README 02")

	histPress(t, s, "l")
	histWantTop(t, s, "GUIDE 04")

	histPress(t, s, "l")
	histWantTop(t, s, "README 03")
}

func TestHistoryNewNavigationTruncatesForwardVisits(t *testing.T) {
	t.Parallel()

	s := histSetup(t)

	histPress(t, s, "j", "j")
	s.HandleClick(0, 2)
	histPress(t, s, "j", "j", "j", "j", "j", "j")
	s.HandleClick(0, 2)
	histPress(t, s, "j", "j", "j", "j", "j", "j")
	histWantTop(t, s, "README 03")

	histPress(t, s, "h", "h")
	histWantTop(t, s, "README 02")

	histPress(t, s, "l")
	histWantTop(t, s, "GUIDE 04")

	s.HandleClick(0, 2)
	histWantTop(t, s, "README 01")

	histPress(t, s, "l")
	histWantTop(t, s, "README 01")
	linkWantStatusContains(t, s, "README.md")

	histPress(t, s, "j", "j")
	histWantTop(t, s, "README 02")

	histPress(t, s, "h")
	histWantTop(t, s, "GUIDE 04")

	histPress(t, s, "l")
	histWantTop(t, s, "README 02")
}

func TestHistoryFailedNavigationPreservesHistoryAndPosition(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	linkWriteFile(t, filepath.Join(dir, "guide.md"), histGuideContent())
	readmeParts := []string{"README 01", "[guide](guide.md)", "[missing](nope.md)"}
	for i := 2; i <= 9; i++ {
		readmeParts = append(readmeParts, fmt.Sprintf("README %02d", i))
	}
	content := strings.Join(readmeParts, "\n\n")
	s := linkNewSession(dir, "README.md", content, 200)

	s.HandleClick(50, 2)
	reflowWantTopContains(t, s, "GUIDE 01")

	histPress(t, s, "h")
	reflowWantTopContains(t, s, "README 01")

	histPress(t, s, "j", "j", "j", "j")
	if top := s.VisibleLines()[0]; !strings.Contains(top, "missing") {
		t.Fatalf("setup top line = %q, want the missing-link passage", top)
	}
	before := s.VisibleLines()

	s.HandleClick(50, 0)
	linkWantUnchanged(t, s, before)
	linkWantStatusContains(t, s, "README.md", "nope.md", "does not exist")

	histPress(t, s, "l")
	reflowWantTopContains(t, s, "GUIDE 01")
	linkWantStatusContains(t, s, "guide.md")
	if status := s.StatusLine(); strings.Contains(status, "nope.md") {
		t.Errorf("StatusLine() = %q, want navigation feedback cleared", status)
	}

	histPress(t, s, "h")
	if top := s.VisibleLines()[0]; !strings.Contains(top, "missing") {
		t.Errorf("after Back top line = %q, want the missing-link passage at the preserved offset", top)
	}
	linkWantStatusContains(t, s, "README.md")
}

func histClickVisibleLink(t *testing.T, s *session.Session, label string) {
	t.Helper()
	for y, line := range s.VisibleLines() {
		if strings.Contains(line, label) {
			s.HandleClick(0, y)
			return
		}
	}
	t.Fatalf("visible lines %q contain no link %q", s.VisibleLines(), label)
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
	linkWriteFile(t, filepath.Join(dir, "guide.md"), guide)

	readme := strings.Join([]string{
		strings.Repeat("first alpha filler words wrap around the pane ", 8),
		"BetaPassage",
		"Short connector",
		"[guide](guide.md)",
		strings.Repeat("third filler words wrap around the pane ", 8),
		strings.Repeat("fourth filler words wrap around the pane ", 8),
	}, "\n\n")
	s := linkNewSession(dir, "README.md", readme, 40)

	reflowScrollUntilTopContains(t, s, "BetaPassage")
	histClickVisibleLink(t, s, "guide")
	linkWantStatusContains(t, s, "guide.md")

	reflowScrollUntilTopContains(t, s, "GammaPassage")

	s.Resize(20, 6)

	histPress(t, s, "h")
	reflowWantTopContains(t, s, "BetaPassage")
	linkWantStatusContains(t, s, "README.md")

	histPress(t, s, "l")
	reflowWantTopContains(t, s, "GammaPassage")
	linkWantStatusContains(t, s, "guide.md")

	s.Resize(40, 6)

	histPress(t, s, "h")
	reflowWantTopContains(t, s, "BetaPassage")
}

func TestHistoryReloadUpdatesCurrentVisit(t *testing.T) {
	t.Parallel()

	s := histSetup(t)

	histPress(t, s, "j", "j")
	s.HandleClick(0, 2)
	histPress(t, s, "j", "j", "j", "j")
	histWantTop(t, s, "GUIDE 03")

	s.Reload([]byte(histDoc("Reloaded", 8)))
	histWantTop(t, s, "Reloaded 03")

	histPress(t, s, "h")
	histWantTop(t, s, "README 02")

	histPress(t, s, "l")
	histWantTop(t, s, "Reloaded 03")
}

func TestHistoryNewSessionStartsIndependently(t *testing.T) {
	t.Parallel()

	first := histSetup(t)
	histPress(t, first, "j", "j")
	first.HandleClick(0, 2)
	histPress(t, first, "j", "j", "j", "j")
	histWantTop(t, first, "GUIDE 03")

	second := histSetup(t)
	histPress(t, second, "l")
	histWantTop(t, second, "README 01")
	histPress(t, second, "h")
	histWantTop(t, second, "README 01")
	linkWantStatusContains(t, second, "README.md")

	histPress(t, second, "j", "j")
	second.HandleClick(0, 2)
	histWantTop(t, second, "GUIDE 01")

	histPress(t, second, "h")
	histWantTop(t, second, "README 02")
}

func TestHistoryKeysInOtherModes(t *testing.T) {
	t.Parallel()

	t.Run("help open ignores h and l", func(t *testing.T) {
		t.Parallel()

		s := histSetup(t)
		histPress(t, s, "j", "j")
		s.HandleClick(0, 2)
		histPress(t, s, "j", "j", "j", "j")
		histWantTop(t, s, "GUIDE 03")

		histPress(t, s, "?")
		histPress(t, s, "h", "l", "j")
		if lines := s.VisibleLines(); len(lines) == 0 || lines[0] != "Keyboard Shortcuts" {
			t.Fatalf("VisibleLines() = %q, want help still open", lines)
		}

		histPress(t, s, "q")
		histWantTop(t, s, "GUIDE 03")

		histPress(t, s, "h")
		histWantTop(t, s, "README 02")
	})

	t.Run("pending g then h goes back", func(t *testing.T) {
		t.Parallel()

		s := histSetup(t)
		histPress(t, s, "j", "j")
		s.HandleClick(0, 2)
		histPress(t, s, "j", "j", "j", "j")

		histPress(t, s, "g")
		navWantStatus(t, s, 40, "· g")

		histPress(t, s, "h")
		histWantTop(t, s, "README 02")
		if status := s.StatusLine(); strings.Contains(status, "· g") {
			t.Errorf("StatusLine() = %q, want pending-g feedback cleared", status)
		}
	})
}
