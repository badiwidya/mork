package session_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/badiwidya/mdr/internal/session"
)

func anchorPress(t *testing.T, s *session.Session, keys ...string) {
	t.Helper()
	for _, key := range keys {
		if s.HandleKey(key) {
			t.Fatalf("HandleKey(%s) quit = true, want false", key)
		}
	}
}

func anchorTop(t *testing.T, s *session.Session) string {
	t.Helper()
	lines := s.VisibleLines()
	if len(lines) == 0 {
		t.Fatalf("VisibleLines() = %q, want at least one line", lines)
	}
	return lines[0]
}

func TestAnchorsSameDocumentAnchorBackAndForward(t *testing.T) {
	t.Parallel()

	content := "[go](#target)\n\nFiller one\n\nFiller two\n\n## Target\n\nSection body\n"
	s := session.New([]byte(content), 40, 4)

	if top := anchorTop(t, s); !strings.Contains(top, "go") {
		t.Fatalf("initial top line = %q, want the link line", top)
	}

	s.HandleClick(0, 0)
	if top := anchorTop(t, s); !strings.Contains(top, "Target") {
		t.Errorf("after anchor click top line = %q, want Target heading", top)
	}

	anchorPress(t, s, "h")
	if top := anchorTop(t, s); !strings.Contains(top, "go") {
		t.Errorf("after Back top line = %q, want original passage", top)
	}

	anchorPress(t, s, "l")
	if top := anchorTop(t, s); !strings.Contains(top, "Target") {
		t.Errorf("after Forward top line = %q, want Target heading", top)
	}
}

func TestAnchorsDuplicateAndFormattedHeadingSlugs(t *testing.T) {
	t.Parallel()

	content := strings.Join([]string{
		"[dup](#setup-1)",
		"[amp](#foo--bar)",
		"# Setup",
		"first",
		"# Setup",
		"second",
		"# Foo & Bar",
		"amp body",
		"Tail one",
		"Tail two",
		"Tail three",
		"Tail four",
	}, "\n\n")
	s := session.New([]byte(content), 40, 5)

	s.HandleClick(0, 0)
	if top := anchorTop(t, s); !strings.Contains(top, "Setup") {
		t.Fatalf("after #setup-1 click top line = %q, want Setup heading", top)
	}
	if got := linkJoined(s); !strings.Contains(got, "second") || strings.Contains(got, "first") {
		t.Errorf("after #setup-1 click VisibleLines() = %q, want second Setup section", got)
	}

	anchorPress(t, s, "h")
	s.HandleClick(0, 2)
	if top := anchorTop(t, s); !strings.Contains(top, "Foo & Bar") {
		t.Errorf("after #foo--bar click top line = %q, want Foo & Bar heading", top)
	}
}

func TestAnchorsURLEncodedAndMixedCaseFragments(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		dest string
	}{
		{name: "url encoded", dest: "#API%20Guide"},
		{name: "lowercase", dest: "#api-guide"},
		{name: "mixed case", dest: "#API-Guide"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			content := "[api](" + tt.dest + ")\n\nFiller\n\n## API Guide\n\nBody\n\nTail one\n\nTail two\n\nTail three\n"
			s := session.New([]byte(content), 40, 5)
			s.HandleClick(0, 0)
			if top := anchorTop(t, s); !strings.Contains(top, "API Guide") {
				t.Errorf("after %s click top line = %q, want API Guide heading", tt.dest, top)
			}
		})
	}
}

func TestAnchorsCrossDocumentAnchorAsSingleVisit(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	guide := strings.Join([]string{
		"# Guide",
		"Intro body",
		"## Database",
		"Database body",
		"Tail one",
		"Tail two",
		"Tail three",
	}, "\n\n")
	linkWriteFile(t, filepath.Join(dir, "guide.md"), guide)
	readme := "[db](guide.md#database)\n\nREADME body\n"
	s := linkNewSession(dir, "README.md", readme, 40)

	s.HandleClick(0, 0)
	if top := anchorTop(t, s); !strings.Contains(top, "Database") {
		t.Fatalf("after cross-doc anchor click top line = %q, want Database heading", top)
	}
	linkWantStatusContains(t, s, "guide.md")

	anchorPress(t, s, "h")
	linkWantStatusContains(t, s, "README.md")
	if top := anchorTop(t, s); !strings.Contains(top, "db") {
		t.Errorf("after Back top line = %q, want README link passage", top)
	}

	anchorPress(t, s, "l")
	linkWantStatusContains(t, s, "guide.md")
	if top := anchorTop(t, s); !strings.Contains(top, "Database") {
		t.Errorf("after Forward top line = %q, want Database heading", top)
	}
}

func TestAnchorsMissingSameDocumentHeading(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	linkWriteFile(t, filepath.Join(dir, "guide.md"), "# Guide\n\nIntro body\n")
	readme := strings.Join([]string{
		"[guide](guide.md)",
		"Filler one",
		"Filler two",
		"Filler three",
		"[bad](#nope)",
		"Tail one",
		"Tail two",
	}, "\n\n")
	s := linkNewSession(dir, "README.md", readme, 80)

	s.HandleClick(0, 0)
	linkWantStatusContains(t, s, "guide.md")

	anchorPress(t, s, "h")
	linkWantStatusContains(t, s, "README.md")

	anchorPress(t, s, "j", "j", "j", "j")
	before := s.VisibleLines()
	badLine := -1
	for y, line := range before {
		if strings.Contains(line, "bad") {
			badLine = y
			break
		}
	}
	if badLine < 0 {
		t.Fatalf("visible lines %q contain no bad link", before)
	}

	s.HandleClick(0, badLine)
	linkWantUnchanged(t, s, before)
	linkWantStatusContains(t, s, "README.md", "heading not found: #nope")

	anchorPress(t, s, "l")
	linkWantStatusContains(t, s, "guide.md")
	anchorPress(t, s, "h")
	linkWantUnchanged(t, s, before)
	linkWantStatusContains(t, s, "README.md")
}

func TestAnchorsMissingCrossDocumentHeading(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	linkWriteFile(t, filepath.Join(dir, "guide.md"), "# Guide\n\nIntro body\n")
	readme := strings.Join([]string{
		"Filler one",
		"[bad](guide.md#nope)",
		"Filler two",
		"Filler three",
		"Tail one",
		"Tail two",
	}, "\n\n")
	s := linkNewSession(dir, "README.md", readme, 80)
	anchorPress(t, s, "j")
	before := s.VisibleLines()
	badLine := -1
	for y, line := range before {
		if strings.Contains(line, "bad") {
			badLine = y
			break
		}
	}
	if badLine < 0 {
		t.Fatalf("visible lines %q contain no bad link", before)
	}

	s.HandleClick(0, badLine)
	linkWantUnchanged(t, s, before)
	linkWantStatusContains(t, s, "README.md", "heading not found: #nope")

	anchorPress(t, s, "l")
	linkWantUnchanged(t, s, before)
	linkWantStatusContains(t, s, "README.md")
	anchorPress(t, s, "h")
	linkWantUnchanged(t, s, before)
	linkWantStatusContains(t, s, "README.md")
}

func TestAnchorsMalformedOrUnsupportedFragmentsLeaveState(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		dest string
	}{
		{name: "empty fragment", dest: "#"},
		{name: "trailing hash", dest: "guide.md#"},
		{name: "pdf fragment", dest: "doc.pdf#p2"},
		{name: "query string", dest: "guide.md?x=1#sec"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			linkWriteFile(t, filepath.Join(dir, "guide.md"), "# Guide\n\n[sec](#sec)\n\n## Sec\n")
			linkWriteFile(t, filepath.Join(dir, "doc.pdf"), "%PDF-1.4\n")
			content := fmt.Sprintf("[x](%s)\n\nFiller one\n\nFiller two\n", tt.dest)
			s := linkNewSession(dir, "README.md", content, 100)
			before := s.VisibleLines()
			s.HandleClick(0, 0)
			linkWantUnchanged(t, s, before)
			linkWantStatusContains(t, s, "README.md", "unsupported link destination")
		})
	}
}

func TestAnchorsStepHeadingDocumentOrder(t *testing.T) {
	t.Parallel()

	content := strings.Join([]string{
		"# One",
		"One body",
		"## Two",
		"Two body",
		"## Three",
		"Three body",
	}, "\n\n")
	s := session.New([]byte(content), 40, 3)

	anchorPress(t, s, "]")
	anchorPress(t, s, "h")
	if top := anchorTop(t, s); !strings.Contains(top, "Two") {
		t.Errorf("after ]h top line = %q, want Two heading", top)
	}
	anchorPress(t, s, "]")
	anchorPress(t, s, "h")
	if top := anchorTop(t, s); !strings.Contains(top, "Three") {
		t.Errorf("after second ]h top line = %q, want Three heading", top)
	}
	anchorPress(t, s, "]")
	anchorPress(t, s, "h")
	if top := anchorTop(t, s); !strings.Contains(top, "Three") {
		t.Errorf("after ]h past last top line = %q, want Three heading", top)
	}
	anchorPress(t, s, "[")
	anchorPress(t, s, "h")
	if top := anchorTop(t, s); !strings.Contains(top, "Two") {
		t.Errorf("after [h top line = %q, want Two heading", top)
	}
	anchorPress(t, s, "[")
	anchorPress(t, s, "h")
	if top := anchorTop(t, s); !strings.Contains(top, "One") {
		t.Errorf("after second [h top line = %q, want One heading", top)
	}
	anchorPress(t, s, "[")
	anchorPress(t, s, "h")
	if top := anchorTop(t, s); !strings.Contains(top, "One") {
		t.Errorf("after [h before first top line = %q, want One heading", top)
	}
}

func TestAnchorsStepHeadingDoesNotAddHistory(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	guide := strings.Join([]string{
		"# One",
		"One body",
		"## Two",
		"Two body",
		"## Three",
		"Three body",
		"Tail one",
		"Tail two",
		"Tail three",
	}, "\n\n")
	linkWriteFile(t, filepath.Join(dir, "guide.md"), guide)
	s := linkNewSession(dir, "README.md", "[guide](guide.md)\n\nREADME body\n", 40)

	s.HandleClick(0, 0)
	linkWantStatusContains(t, s, "guide.md")
	anchorPress(t, s, "]", "h", "]", "h")
	if top := anchorTop(t, s); !strings.Contains(top, "Three") {
		t.Fatalf("after two ]h top line = %q, want Three heading", top)
	}

	anchorPress(t, s, "h")
	linkWantStatusContains(t, s, "README.md")
	if top := anchorTop(t, s); !strings.Contains(top, "guide") {
		t.Errorf("after Back top line = %q, want README link passage", top)
	}
}

func TestAnchorsPendingPrefixCancel(t *testing.T) {
	t.Parallel()

	t.Run("esc cancels without scrolling", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("Line one\n\nLine two\n\nLine three\n\nLine four\n"), 40, 4)
		anchorPress(t, s, "]")
		if status := s.StatusLine(); !strings.Contains(status, "]") {
			t.Errorf("StatusLine() = %q, want pending ] feedback", status)
		}
		before := s.VisibleLines()
		anchorPress(t, s, "esc")
		linkWantUnchanged(t, s, before)
		if status := s.StatusLine(); strings.Contains(status, "]") {
			t.Errorf("StatusLine() = %q, want pending ] cleared", status)
		}
	})

	t.Run("other key cancels and still acts", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("Line one\n\nLine two\n\nLine three\n\nLine four\n"), 40, 4)
		before := s.VisibleLines()
		anchorPress(t, s, "]", "j")
		after := s.VisibleLines()
		if len(after) == 0 || after[0] != before[1] {
			t.Errorf("after ] then j visible lines = %q, want scrolled down one", after)
		}
		if status := s.StatusLine(); strings.Contains(status, "]") {
			t.Errorf("StatusLine() = %q, want pending ] cleared", status)
		}
	})
}

func TestAnchorsStepHeadingSkipsEmptyHeadings(t *testing.T) {
	t.Parallel()

	content := strings.Join([]string{
		"# One",
		"One body",
		"#",
		"## Three",
		"Three body",
		"Tail one",
	}, "\n\n")
	s := session.New([]byte(content), 40, 3)

	anchorPress(t, s, "]", "h")
	if top := anchorTop(t, s); !strings.Contains(top, "Three") {
		t.Errorf("after ]h top line = %q, want Three heading", top)
	}
	anchorPress(t, s, "[", "h")
	if top := anchorTop(t, s); !strings.Contains(top, "One") {
		t.Errorf("after [h top line = %q, want One heading", top)
	}
}

func TestAnchorsStepHeadingVisitsNonAlphanumericHeadings(t *testing.T) {
	t.Parallel()

	content := strings.Join([]string{
		"# One",
		"One body",
		"#",
		"## ???",
		"Symbol body",
		"## 🚀",
		"Emoji body",
		"Tail one",
	}, "\n\n")
	s := session.New([]byte(content), 40, 3)

	anchorPress(t, s, "]", "h")
	if top := anchorTop(t, s); !strings.Contains(top, "???") {
		t.Fatalf("after first ]h top line = %q, want ??? heading", top)
	}
	anchorPress(t, s, "]", "h")
	if top := anchorTop(t, s); !strings.Contains(top, "🚀") {
		t.Fatalf("after second ]h top line = %q, want 🚀 heading", top)
	}
	anchorPress(t, s, "[", "h")
	if top := anchorTop(t, s); !strings.Contains(top, "???") {
		t.Fatalf("after first [h top line = %q, want ??? heading", top)
	}
	anchorPress(t, s, "[", "h")
	if top := anchorTop(t, s); !strings.Contains(top, "One") {
		t.Fatalf("after second [h top line = %q, want One heading", top)
	}
}
