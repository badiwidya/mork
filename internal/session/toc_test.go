package session_test

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rivo/uniseg"

	"github.com/badiwidya/mork/internal/config"
	"github.com/badiwidya/mork/internal/session"
)

func tocLeftCell(line string) (string, bool) {
	plain := stripANSI(line)
	left, _, ok := strings.Cut(plain, "│")
	return left, ok
}

func tocRightCell(line string) string {
	plain := stripANSI(line)
	_, right, ok := strings.Cut(plain, "│")
	if !ok {
		return plain
	}
	return right
}

func tocDividerColumn(line string) int {
	plain := stripANSI(line)
	left, _, ok := strings.Cut(plain, "│")
	if !ok {
		return -1
	}
	return uniseg.StringWidth(left)
}

func tocLabelPosition(t *testing.T, s *session.Session, label string) (int, int) {
	t.Helper()
	for row, line := range s.VisibleLines() {
		left, ok := tocLeftCell(line)
		if !ok {
			continue
		}
		if before, _, ok := strings.Cut(left, label); ok {
			return row, uniseg.StringWidth(before)
		}
	}
	t.Fatalf("VisibleLines() = %q contain no TOC label %q", s.VisibleLines(), label)
	return 0, 0
}

func TestTOCHiddenByDefaultAndTogglesNestedOutline(t *testing.T) {
	t.Parallel()

	doc := "# Intro\n\n## Setup\n\n### Details\n\n## Usage\n\nBody text.\n"
	s := session.New([]byte(doc), 80, 12)
	before := s.VisibleLines()
	for _, line := range before {
		plain := stripANSI(line)
		if strings.Contains(plain, "Contents") || strings.Contains(plain, "│") {
			t.Fatalf("initial VisibleLines() = %q, want no TOC", before)
		}
	}

	pressKeys(t, s, "t")
	open := s.VisibleLines()
	if !strings.Contains(strings.Join(open, "\n"), "Contents") {
		t.Fatalf("VisibleLines() after t = %q, want Contents header", open)
	}
	rowIntro, colIntro := tocLabelPosition(t, s, "Intro")
	rowSetup, colSetup := tocLabelPosition(t, s, "Setup")
	rowDetails, colDetails := tocLabelPosition(t, s, "Details")
	rowUsage, colUsage := tocLabelPosition(t, s, "Usage")
	if rowIntro >= rowSetup || rowSetup >= rowDetails || rowDetails >= rowUsage {
		t.Errorf("TOC rows Intro/Setup/Details/Usage = %d/%d/%d/%d, want document order", rowIntro, rowSetup, rowDetails, rowUsage)
	}
	if colIntro >= colSetup || colSetup >= colDetails {
		t.Errorf("TOC columns Intro/Setup/Details = %d/%d/%d, want increasing indentation", colIntro, colSetup, colDetails)
	}
	if colUsage != colSetup {
		t.Errorf("Usage column = %d, want Setup column %d", colUsage, colSetup)
	}

	pressKeys(t, s, "t")
	after := s.VisibleLines()
	if !slices.Equal(after, before) {
		t.Errorf("VisibleLines() after closing t = %q, want %q", after, before)
	}

	t.Run("normalizes to minimum heading level", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("## Base\n\n### Child\n"), 80, 10)
		pressKeys(t, s, "t")
		_, baseCol := tocLabelPosition(t, s, "Base")
		_, childCol := tocLabelPosition(t, s, "Child")
		if childCol-baseCol != 2 {
			t.Errorf("Base/Child columns = %d/%d, want 2-cell indentation step", baseCol, childCol)
		}
	})

	t.Run("too narrow pane ignores toggle", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("# Heading\n\nBody\n"), 3, 6)
		before := s.VisibleLines()
		pressKeys(t, s, "t")
		if got := s.VisibleLines(); !slices.Equal(got, before) {
			t.Errorf("VisibleLines() after t at width 3 = %q, want unchanged %q", got, before)
		}
	})

	t.Run("no headings shows empty message", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("Just a paragraph.\n"), 80, 10)
		pressKeys(t, s, "t")
		if got := strings.Join(s.VisibleLines(), "\n"); !strings.Contains(got, "No headings") {
			t.Fatalf("VisibleLines() = %q, want No headings", got)
		}
		pressKeys(t, s, "j", "k", "enter")
		left, ok := tocLeftCell(topLine(t, s))
		if !ok || !strings.Contains(left, "Contents") {
			t.Errorf("top line after keys = %q, want TOC still open", topLine(t, s))
		}
	})
}

func TestTOCViewportExcludesPanelAndPreservesReflowAnchor(t *testing.T) {
	t.Parallel()

	words := make([]string, 0, 120)
	for i := 1; i <= 120; i++ {
		words = append(words, fmt.Sprintf("w%03d", i))
	}
	tails := make([]string, 0, 12)
	for i := 1; i <= 12; i++ {
		tails = append(tails, fmt.Sprintf("Tail paragraph %d.", i))
	}
	doc := "# Reflow Header\n\nFirst paragraph intro.\n\n" + strings.Join(words, " ") + "\n\n" + strings.Join(tails, "\n\n") + "\n"
	s := session.New([]byte(doc), 80, 10)
	scrollUntilTopContains(t, s, "w060")
	before := s.VisibleLines()
	beforeTop := stripANSI(before[0])
	firstWord := strings.Fields(beforeTop)[0]

	pressKeys(t, s, "t")
	open := s.VisibleLines()
	if len(open) != s.ViewportHeight() {
		t.Fatalf("open VisibleLines() length = %d, want viewport %d", len(open), s.ViewportHeight())
	}
	for row, line := range open {
		if got := tocDividerColumn(line); got != 20 {
			t.Errorf("row %d divider column = %d, want 20", row, got)
		}
	}
	if right := tocRightCell(open[0]); !strings.Contains(right, firstWord) {
		t.Errorf("top right pane = %q, want containing reflow anchor token %q", right, firstWord)
	}

	pressKeys(t, s, "t")
	after := s.VisibleLines()
	if !slices.Equal(after, before) {
		t.Errorf("VisibleLines() after closing t = %q, want %q", after, before)
	}

	t.Run("link click translates past panel and divider", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "target.md"), "# Target\n")
		s := newLinkedSession(dir, "README.md", "# Section\n\n[guide](target.md)\n", 80)
		pressKeys(t, s, "t")
		open := s.VisibleLines()
		row := -1
		for y, line := range open {
			if strings.Contains(tocRightCell(line), "guide") {
				row = y
				break
			}
		}
		if row < 0 {
			t.Fatalf("VisibleLines() = %q, want visible guide link", open)
		}

		s.HandleClick(20, row)
		wantUnchanged(t, s, open)

		s.HandleClick(21, row)
		wantStatusContains(t, s, "target.md")
		wantVisibleContains(t, s, "Target")
	})

	t.Run("narrow pane caps panel width", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("# Narrow Heading\n\nbody text with some words to wrap around the narrow reading area here\n"), 30, 10)
		pressKeys(t, s, "t")
		for row, line := range s.VisibleLines() {
			if got := tocDividerColumn(line); got != 14 {
				t.Errorf("row %d divider column = %d, want 14", row, got)
			}
			right := tocRightCell(line)
			if got := uniseg.StringWidth(right); got > 15 {
				t.Errorf("row %d right pane width = %d, want <= 15", row, got)
			}
			if got := uniseg.StringWidth(stripANSI(line)); got > 30 {
				t.Errorf("row %d visual width = %d, want <= 30", row, got)
			}
		}
	})

	t.Run("light theme pads short document rows", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("# Short\n"), 80, 12)
		s.SetTheme(config.ThemeLight)
		pressKeys(t, s, "t")
		lines := s.VisibleLines()
		if len(lines) != s.ViewportHeight() {
			t.Fatalf("VisibleLines() length = %d, want viewport %d", len(lines), s.ViewportHeight())
		}
		for row, line := range lines {
			if !strings.Contains(line, "48;2;250;250;248") {
				t.Errorf("row %d = %q, want light background SGR", row, line)
			}
			if got := uniseg.StringWidth(stripANSI(line)); got != 80 {
				t.Errorf("row %d visual width = %d, want 80", row, got)
			}
		}
		if !strings.Contains(lines[0], "38;2;36;41;47") {
			t.Errorf("row 0 = %q, want light foreground SGR", lines[0])
		}

		empty := session.New([]byte("Just a paragraph.\n"), 80, 12)
		empty.SetTheme(config.ThemeLight)
		pressKeys(t, empty, "t")
		if got := empty.VisibleLines(); !strings.Contains(got[1], "38;2;36;41;47") {
			t.Errorf("row 1 = %q, want light foreground SGR", got[1])
		}
	})
}

func tocSelectionDoc() string {
	blocks := []string{
		"# Top",
		"Filler one.",
		"Filler two.",
		"MiddleBravo marker paragraph.",
		"Filler three.",
		"Filler four.",
		"## Target",
		"AfterTarget paragraph.",
		"Tail one.",
		"Tail two.",
		"Tail three.",
		"Tail four.",
		"Tail five.",
		"Tail six.",
		"Tail seven.",
		"Tail eight.",
	}
	return strings.Join(blocks, "\n\n")
}

func TestTOCCursorMovesWithoutScrollingPreview(t *testing.T) {
	t.Parallel()

	s := session.New([]byte(tocSelectionDoc()), 23, 10)
	pressKeys(t, s, "t")
	before := s.VisibleLines()
	if !strings.HasPrefix(before[1], "\x1b[1;36m▸ Top      \x1b[0m") {
		t.Fatalf("selected row = %q, want bold cyan cursor and heading reset before divider", before[1])
	}

	pressKeys(t, s, "j")
	after := s.VisibleLines()
	if !strings.HasPrefix(after[1], "  Top      ") {
		t.Errorf("previous row = %q, want plain heading", after[1])
	}
	if !strings.HasPrefix(after[2], "\x1b[1;36m▸   Target \x1b[0m") {
		t.Errorf("selected row = %q, want bold cyan cursor and nested heading", after[2])
	}
	for i, line := range after {
		if tocRightCell(line) != tocRightCell(before[i]) {
			t.Errorf("moving cursor changed preview row %d: %q", i, line)
		}
	}

	pressKeys(t, s, "k")
	wantUnchanged(t, s, before)
}

func TestTOCCursorPreservesGraphemesOnResize(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("# Top\n\n## 界e\u0301界 details\n"), 80, 10)
	pressKeys(t, s, "t", "j")
	before := s.VisibleLines()

	s.Resize(19, 10)
	lines := s.VisibleLines()
	if !strings.HasPrefix(lines[2], "\x1b[1;36m▸   界e\u0301… \x1b[0m") {
		t.Errorf("narrow selected row = %q, want intact accent and space before divider", lines[2])
	}
	for row, line := range lines {
		if col := tocDividerColumn(line); col != 9 {
			t.Errorf("row %d divider column = %d, want 9", row, col)
		}
	}

	s.Resize(4, 10)
	if line := s.VisibleLines()[2]; !strings.HasPrefix(line, "\x1b[1;36m▸\x1b[0m") {
		t.Errorf("one-cell panel row = %q, want just the cursor", line)
	}

	s.Resize(80, 10)
	wantUnchanged(t, s, before)
}

func TestTOCSelectionJumpsAddsVisitAndKeepsPanelOpen(t *testing.T) {
	t.Parallel()

	t.Run("keyboard selection", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte(tocSelectionDoc()), 40, 10)
		scrollUntilTopContains(t, s, "MiddleBravo")
		pressKeys(t, s, "t")
		beforeTopRight := tocRightCell(topLine(t, s))
		if !strings.Contains(beforeTopRight, "MiddleBravo") {
			t.Fatalf("pre-selection top right = %q, want MiddleBravo", beforeTopRight)
		}

		pressKeys(t, s, "j", "enter")
		if right := tocRightCell(topLine(t, s)); !strings.Contains(right, "Target") {
			t.Errorf("top right after enter = %q, want Target", right)
		}
		if col := tocDividerColumn(topLine(t, s)); col < 0 {
			t.Errorf("top line after enter = %q, want TOC still open", topLine(t, s))
		}

		pressKeys(t, s, "h")
		if got := tocRightCell(topLine(t, s)); got != beforeTopRight {
			t.Errorf("top right after Back = %q, want %q", got, beforeTopRight)
		}

		pressKeys(t, s, "l")
		if right := tocRightCell(topLine(t, s)); !strings.Contains(right, "Target") {
			t.Errorf("top right after Forward = %q, want Target", right)
		}
	})

	t.Run("near-bottom heading keeps selected cursor", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("# First\n\n## Second\n\n### Third\n"), 80, 12)
		pressKeys(t, s, "t", "j", "j", "enter")
		row, _ := tocLabelPosition(t, s, "Third")
		if left, _ := tocLeftCell(s.VisibleLines()[row]); !strings.HasPrefix(left, "▸ ") {
			t.Errorf("Third row = %q, want selected cursor prefix", left)
		}

		row, _ = tocLabelPosition(t, s, "Second")
		s.HandleClick(1, row)
		if left, _ := tocLeftCell(s.VisibleLines()[row]); !strings.HasPrefix(left, "▸ ") {
			t.Errorf("Second row = %q, want selected cursor prefix", left)
		}
	})

	t.Run("mouse selection", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte(tocSelectionDoc()), 40, 10)
		scrollUntilTopContains(t, s, "MiddleBravo")
		pressKeys(t, s, "t")
		beforeTopRight := tocRightCell(topLine(t, s))
		row, _ := tocLabelPosition(t, s, "Target")

		s.HandleClick(1, row)
		if right := tocRightCell(topLine(t, s)); !strings.Contains(right, "Target") {
			t.Errorf("top right after click = %q, want Target", right)
		}
		if col := tocDividerColumn(topLine(t, s)); col < 0 {
			t.Errorf("top line after click = %q, want TOC still open", topLine(t, s))
		}

		pressKeys(t, s, "h")
		if got := tocRightCell(topLine(t, s)); got != beforeTopRight {
			t.Errorf("top right after Back = %q, want %q", got, beforeTopRight)
		}
	})
}

func tocDismissDoc() string {
	blocks := []string{
		"# Alpha",
		"[to target](#target)",
		"OriginPassage marker paragraph.",
		"Filler one.",
		"Filler two.",
		"## Target",
		"TargetPassage marker paragraph.",
		"Tail one.",
		"Tail two.",
		"Tail three.",
		"Tail four.",
		"Tail five.",
		"Tail six.",
	}
	return strings.Join(blocks, "\n\n")
}

func TestTOCDismissClosesPanelWithoutQuitOrVisit(t *testing.T) {
	t.Parallel()

	for _, dismiss := range []string{"q", "esc"} {
		t.Run(dismiss, func(t *testing.T) {
			t.Parallel()

			s := session.New([]byte(tocDismissDoc()), 40, 10)
			clickVisibleLink(t, s, "to target")
			if top := stripANSI(topLine(t, s)); !strings.Contains(top, "Target") {
				t.Fatalf("after anchor jump top line = %q, want Target", top)
			}
			scrollUntilTopContains(t, s, "Tail two")
			before := s.VisibleLines()

			pressKeys(t, s, "t")
			pressKeys(t, s, "j")
			if s.HandleKey(dismiss) {
				t.Fatalf("TOC HandleKey(%s) quit = true, want false", dismiss)
			}
			after := s.VisibleLines()
			if !slices.Equal(after, before) {
				t.Errorf("VisibleLines() after dismissing TOC = %q, want unchanged %q", after, before)
			}
			if strings.Contains(strings.Join(after, "\n"), "Contents") || strings.Contains(strings.Join(after, "\n"), "│") {
				t.Errorf("VisibleLines() after dismiss = %q, want TOC closed", after)
			}

			pressKeys(t, s, "h")
			if top := stripANSI(topLine(t, s)); !strings.Contains(top, "Alpha") {
				t.Errorf("top line after Back = %q, want prior history visit Alpha", top)
			}

			if !s.HandleKey("q") {
				t.Errorf("reading HandleKey(q) after TOC closed quit = false, want true")
			}
		})
	}
}

func TestWheelScrollsOnlyTheAreaUnderThePointer(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("# One\n\n# Two\n\n# Three\n\n# Four\n\n# Five\n\n# Six\n\n# Seven\n\n# Eight"), 80, 6)
	pressKeys(t, s, "t")
	before := s.VisibleLines()
	divider := tocDividerColumn(before[0])
	s.HandleWheel(divider, 1, 1)
	s.HandleWheel(divider+1, s.ViewportHeight(), 1)
	s.HandleWheel(0, s.ViewportHeight(), 1)
	wantUnchanged(t, s, before)

	s.HandleWheel(divider-1, 1, 1)
	if row, _ := tocLabelPosition(t, s, "Four"); row != 1 {
		t.Fatalf("Four at row %d, want first entry", row)
	}
	s.HandleWheel(0, 1, 1)
	if row, _ := tocLabelPosition(t, s, "Five"); row != 1 {
		t.Fatalf("Five at row %d, want first entry on last page", row)
	}
	last := s.VisibleLines()
	s.HandleWheel(0, 1, 1)
	wantUnchanged(t, s, last)
	for i, line := range last {
		if tocRightCell(line) != tocRightCell(before[i]) {
			t.Fatalf("panel scroll changed preview row %d: %q", i, line)
		}
	}

	s.HandleWheel(divider+1, 1, 1)
	after := s.VisibleLines()
	if got, want := tocRightCell(after[0]), tocRightCell(before[3]); got != want {
		t.Fatalf("top of preview = %q, want %q", got, want)
	}
	for i, line := range after {
		got, _ := tocLeftCell(line)
		if want, _ := tocLeftCell(last[i]); got != want {
			t.Fatalf("preview scroll changed panel row %d: %q", i, line)
		}
	}

	s.Resize(60, 6)
	s.HandleWheel(0, 1, -1)
	row, col := tocLabelPosition(t, s, "Three")
	if row != 2 {
		t.Fatalf("Three at row %d, want second entry", row)
	}
	s.HandleClick(col, row)
	if got := tocRightCell(topLine(t, s)); !strings.Contains(got, "Three") {
		t.Fatalf("after click top of preview = %q, want Three", got)
	}
	pressKeys(t, s, "j", "enter")
	if got := tocRightCell(topLine(t, s)); !strings.Contains(got, "Four") {
		t.Fatalf("after j and Enter top of preview = %q, want Four", got)
	}
}
