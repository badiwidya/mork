package session_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/badiwidya/mork/internal/session"
)

// navDocContent builds n content lines separated by blank lines so the
// displayed lines are Line 01, "", Line 02, ... (2n-1 lines) under both the
// plain-line layout and any paragraph-based layout.
func navDocContent(n int) []byte {
	parts := make([]string, 0, n)
	for i := 1; i <= n; i++ {
		parts = append(parts, fmt.Sprintf("Line %02d", i))
	}
	return []byte(strings.Join(parts, "\n\n"))
}

func navDisplayedLines(n int) []string {
	lines := make([]string, 0, 2*n-1)
	for i := 1; i <= n; i++ {
		if i > 1 {
			lines = append(lines, "")
		}
		lines = append(lines, fmt.Sprintf("Line %02d", i))
	}
	return lines
}

func navWantVisible(t *testing.T, s *session.Session, want []string) {
	t.Helper()
	if got := s.VisibleLines(); !slices.Equal(got, want) {
		t.Errorf("VisibleLines() = %q, want %q", got, want)
	}
}

func TestSessionLineScrollJK(t *testing.T) {
	t.Parallel()

	s := session.New(navDocContent(8), 40, 6)
	navWantVisible(t, s, navDisplayedLines(8)[:5])

	pressKeys(t, s, "j")
	pressKeys(t, s, "j")
	navWantVisible(t, s, navDisplayedLines(8)[2:7])

	pressKeys(t, s, "k")
	navWantVisible(t, s, navDisplayedLines(8)[1:6])
}

func TestWheelAtLimitPreservesReadingPositionAcrossResize(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("aaa bbb ccc ddd eee fff ggg hhh"), 4, 4)
	s.HandleWheel(0, 0, 1)
	wantTopContains(t, s, "ddd")
	s.Resize(40, 4)
	s.HandleWheel(0, 0, 1)
	s.Resize(4, 4)
	wantTopContains(t, s, "ddd")
}

func TestSessionHalfPageCtrlDU(t *testing.T) {
	t.Parallel()

	s := session.New(navDocContent(11), 40, 7)
	navWantVisible(t, s, navDisplayedLines(11)[:6])

	pressKeys(t, s, "ctrl+d")
	navWantVisible(t, s, navDisplayedLines(11)[3:9])

	pressKeys(t, s, "ctrl+u")
	navWantVisible(t, s, navDisplayedLines(11)[:6])
}

func TestSessionHalfPageOddAndHeightTwo(t *testing.T) {
	t.Parallel()

	s := session.New(navDocContent(6), 40, 6)
	pressKeys(t, s, "ctrl+d")
	navWantVisible(t, s, navDisplayedLines(6)[2:7])

	short := session.New(navDocContent(6), 40, 2)
	pressKeys(t, short, "ctrl+d")
	navWantVisible(t, short, []string{navDisplayedLines(6)[1]})
	pressKeys(t, short, "ctrl+d")
	navWantVisible(t, short, []string{navDisplayedLines(6)[2]})
}

func TestSessionFullPageFBAndCtrl(t *testing.T) {
	t.Parallel()

	s := session.New(navDocContent(13), 40, 6)
	steps := []struct {
		key    string
		offset int
	}{
		{key: "f", offset: 5},
		{key: "ctrl+f", offset: 10},
		{key: "b", offset: 5},
		{key: "ctrl+b", offset: 0},
	}
	for _, step := range steps {
		pressKeys(t, s, step.key)
		navWantVisible(t, s, navDisplayedLines(13)[step.offset:step.offset+5])
	}
}

func TestSessionJumpTopAndBottom(t *testing.T) {
	t.Parallel()

	s := session.New(navDocContent(11), 40, 6)
	s.SetDocumentName("README.md")

	pressKeys(t, s, "G")
	navWantVisible(t, s, navDisplayedLines(11)[16:21])
	wantStatusWidth(t, s, 40, "Bot")

	pressKeys(t, s, "g")
	navWantVisible(t, s, navDisplayedLines(11)[16:21])
	wantStatusWidth(t, s, 40, "Bot", "· g")

	pressKeys(t, s, "g")
	navWantVisible(t, s, navDisplayedLines(11)[:5])
	status := wantStatusWidth(t, s, 40, "Top")
	if strings.Contains(status, "· g") {
		t.Errorf("StatusLine() = %q, want pending-g feedback cleared", status)
	}
}

func TestSessionPendingGCancellation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		second     string
		wantOffset int
		wantQuit   bool
	}{
		{name: "g then esc cancels", second: "esc", wantOffset: 5},
		{name: "g then j moves", second: "j", wantOffset: 6},
		{name: "g then q quits", second: "q", wantOffset: 5, wantQuit: true},
		{name: "g then G jumps to end", second: "G", wantOffset: 16},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := session.New(navDocContent(11), 40, 6)
			s.SetDocumentName("README.md")
			pressKeys(t, s, "j", "j", "j", "j", "j")
			pressKeys(t, s, "g")
			wantStatusWidth(t, s, 40, "· g")

			if got := s.HandleKey(tt.second); got != tt.wantQuit {
				t.Fatalf("HandleKey(%s) after g quit = %v, want %v", tt.second, got, tt.wantQuit)
			}
			navWantVisible(t, s, navDisplayedLines(11)[tt.wantOffset:tt.wantOffset+5])
			if status := s.StatusLine(); strings.Contains(status, "· g") {
				t.Errorf("StatusLine() = %q, want pending-g feedback cleared", status)
			}
		})
	}
}

func TestSessionBoundsSingleScreenAndEmpty(t *testing.T) {
	t.Parallel()

	keys := []string{"j", "k", "ctrl+d", "ctrl+u", "f", "b", "ctrl+f", "ctrl+b", "G", "g", "g"}

	small := session.New(navDocContent(2), 40, 10)
	for _, key := range keys {
		if small.HandleKey(key) {
			t.Fatalf("HandleKey(%s) on single-screen doc quit = true, want false", key)
		}
		navWantVisible(t, small, navDisplayedLines(2))
	}
	wantStatusWidth(t, small, 40, "All")

	empty := session.New([]byte(""), 40, 10)
	for _, key := range keys {
		if empty.HandleKey(key) {
			t.Fatalf("HandleKey(%s) on empty doc quit = true, want false", key)
		}
		if got := empty.VisibleLines(); got != nil {
			t.Errorf("empty VisibleLines() after %s = %q, want nil", key, got)
		}
	}
	wantStatusWidth(t, empty, 40, "All")
}

func TestSessionBoundsClampedAtEndsAndResize(t *testing.T) {
	t.Parallel()

	s := session.New(navDocContent(6), 40, 6)
	pressKeys(t, s, "k")
	navWantVisible(t, s, navDisplayedLines(6)[:5])

	for range 10 {
		pressKeys(t, s, "f")
	}
	navWantVisible(t, s, navDisplayedLines(6)[6:11])

	s.Resize(40, 12)
	navWantVisible(t, s, navDisplayedLines(6))
}

func TestSessionStatusLineContentAndProgress(t *testing.T) {
	t.Parallel()

	s := session.New(navDocContent(11), 40, 6)
	s.SetDocumentName("README.md")
	wantStatusWidth(t, s, 40, "README.md", "Top")

	pressKeys(t, s, "f")
	wantStatusWidth(t, s, 40, "README.md", "31%")

	pressKeys(t, s, "G")
	wantStatusWidth(t, s, 40, "README.md", "Bot")

	small := session.New(navDocContent(2), 40, 6)
	small.SetDocumentName("README.md")
	wantStatusWidth(t, small, 40, "README.md", "All")
}

func TestSessionStatusLineWideNameAndProgress(t *testing.T) {
	t.Parallel()

	s := session.New(navDocContent(11), 20, 6)
	s.SetDocumentName("日本語.md")
	wantStatusWidth(t, s, 20, " 日本語.md      Top ")
	pressKeys(t, s, "f")
	wantStatusWidth(t, s, 20, " 日本語.md      31% ")
	pressKeys(t, s, "G")
	wantStatusWidth(t, s, 20, " 日本語.md      Bot ")

	s.Resize(10, 24)
	wantStatusWidth(t, s, 10, " 日…  All ")
	s.Resize(20, 24)
	wantStatusWidth(t, s, 20, " 日本語.md      All ")
}

func TestSessionStatusLineSearchResizesAtGraphemeBoundaries(t *testing.T) {
	t.Parallel()

	const query = "e\u0301👩‍💻abc"
	s := session.New([]byte(query), 15, 10)
	typeSearch(t, s, query)
	wantStatusWidth(t, s, 15, " /e\u0301👩‍💻… 1/1 All ")
	wantStyledStatus(t, s, " /e\u0301👩‍💻… \x1b[36m1/1\x1b[0m \x1b[30;46mAll \x1b[0m")

	s.Resize(14, 10)
	wantStatusWidth(t, s, 14, " /e\u0301…  1/1 All ")
	wantStyledStatus(t, s, " /e\u0301…  \x1b[36m1/1\x1b[0m \x1b[30;46mAll \x1b[0m")
	s.Resize(7, 10)
	wantStatusWidth(t, s, 7, "1/1 All")
	wantStyledStatus(t, s, "\x1b[36m1/1\x1b[0m \x1b[30;46mAll\x1b[0m")
	s.Resize(4, 10)
	wantStatusWidth(t, s, 4, "All")
	wantStyledStatus(t, s, "\x1b[30;46m All\x1b[0m")
	s.Resize(1, 10)
	wantStatusWidth(t, s, 1)
	wantStyledStatus(t, s, "\x1b[30;46mA\x1b[0m")
	s.Resize(17, 10)
	wantStyledStatus(t, s, " /"+query+" \x1b[36m1/1\x1b[0m \x1b[30;46mAll \x1b[0m")
	s.Resize(20, 10)
	wantStatusWidth(t, s, 20, "/"+query, "1/1 All")
	wantStyledStatus(t, s, " /"+query+" \x1b[2m─\x1b[0m \x1b[36m1/1\x1b[0m \x1b[30;46m All \x1b[0m")
}

func wantStyledStatus(t *testing.T, s *session.Session, want string) {
	t.Helper()
	if got := s.StyledStatusLine(); got != want {
		t.Errorf("StyledStatusLine() = %q, want %q", got, want)
	}
}

func TestSessionStatusLineUnicodeDiagnostics(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("[open](https://example.com)"), 24, 5)
	err := errors.New("\x1b[31m日本語\x1b[0m\nmissing")
	s.SetExternalOpener(func(string) error { return err })
	s.HandleClick(0, 0)
	wantStatusWidth(t, s, 24, "日本語 missing", "All")
	s.SetDocumentName("a.md")
	wantStyledStatus(t, s, " a.md · \x1b[31m日本語 mis…\x1b[0m \x1b[30;46mAll \x1b[0m")

	s.SetDocumentName("")
	s.ReloadFailed(err)
	wantStatusWidth(t, s, 24, " reload failed: 日… All ")
	wantStyledStatus(t, s, " \x1b[33mreload failed: 日…\x1b[0m \x1b[30;46mAll \x1b[0m")
}

func TestSessionStatusLineNarrowAndSanitized(t *testing.T) {
	t.Parallel()

	badName := "bad\x1b[31m\nvery-long-document-name.md"

	narrow := session.New(navDocContent(2), 20, 5)
	narrow.SetDocumentName(badName)
	wantStatusWidth(t, narrow, 20, "bad very-long…", "All")

	tiny := session.New([]byte("ab"), 3, 5)
	tiny.SetDocumentName(badName)
	if got := tiny.StatusLine(); got != "All" {
		t.Errorf("width 3 StatusLine() = %q, want %q", got, "All")
	}

	oneRow := session.New(navDocContent(2), 40, 1)
	oneRow.SetDocumentName(badName)
	if got := oneRow.ViewportHeight(); got != 0 {
		t.Errorf("height 1 ViewportHeight() = %d, want 0", got)
	}
	if got := oneRow.VisibleLines(); got != nil {
		t.Errorf("height 1 VisibleLines() = %q, want nil", got)
	}
	wantStatusWidth(t, oneRow, 40, "bad very-long-document-name.md", "All")
}

func TestSessionHelpOverlayAndDismiss(t *testing.T) {
	t.Parallel()

	for _, dismiss := range []string{"q", "esc"} {
		t.Run(dismiss, func(t *testing.T) {
			t.Parallel()

			s := session.New(navDocContent(11), 60, 11)
			s.SetDocumentName("README.md")
			pressKeys(t, s, "j", "j", "j", "j", "j", "j")
			before := s.VisibleLines()
			if !slices.Equal(before, navDisplayedLines(11)[6:16]) {
				t.Fatalf("setup VisibleLines() = %q, want offset 6 viewport", before)
			}

			if s.HandleKey("?") {
				t.Fatal("HandleKey(?) quit = true, want false")
			}
			help := s.VisibleLines()
			if len(help) == 0 || help[0] != "Keyboard Shortcuts" {
				t.Fatalf("help VisibleLines() = %q, want first line Keyboard Shortcuts", help)
			}
			joined := strings.Join(help, "\n")
			for _, want := range []string{"j / k", "Ctrl+d", "Ctrl+u", "gg / G", "Open this help"} {
				if !strings.Contains(joined, want) {
					t.Errorf("help = %q, want containing %q", joined, want)
				}
			}
			wantStatusWidth(t, s, 60, "Help — q/Esc to close")

			for _, key := range []string{"j", "G"} {
				if s.HandleKey(key) {
					t.Fatalf("HandleKey(%s) while help open quit = true, want false", key)
				}
				if got := s.VisibleLines(); !slices.Equal(got, help) {
					t.Errorf("help VisibleLines() after %s = %q, want unchanged %q", key, got, help)
				}
			}

			if s.HandleKey(dismiss) {
				t.Fatalf("HandleKey(%s) dismissing help quit = true, want false", dismiss)
			}
			if got := s.VisibleLines(); !slices.Equal(got, before) {
				t.Errorf("VisibleLines() after dismiss = %q, want original %q", got, before)
			}
			if status := s.StatusLine(); strings.Contains(status, "Help —") {
				t.Errorf("StatusLine() after dismiss = %q, want help feedback cleared", status)
			}
		})
	}
}

func TestSessionHelpNarrowAndShort(t *testing.T) {
	t.Parallel()

	s := session.New(navDocContent(11), 20, 4)
	pressKeys(t, s, "?")
	help := s.VisibleLines()
	if len(help) != 3 {
		t.Fatalf("help lines = %d, want 3: %q", len(help), help)
	}
	for _, line := range help {
		if got := utf8.RuneCountInString(line); got > 20 {
			t.Errorf("help line %q rune width = %d, want <= 20", line, got)
		}
		if strings.ContainsAny(line, "\n\x1b") {
			t.Errorf("help line %q contains newline or escape", line)
		}
	}
}

func TestSessionQQuitsOnlyWhileReading(t *testing.T) {
	t.Parallel()

	reading := session.New(navDocContent(2), 40, 10)
	if !reading.HandleKey("q") {
		t.Fatal("reading HandleKey(q) quit = false, want true")
	}

	helped := session.New(navDocContent(11), 60, 10)
	if helped.HandleKey("?") {
		t.Fatal("HandleKey(?) quit = true, want false")
	}
	if helped.HandleKey("q") {
		t.Fatal("help HandleKey(q) quit = true, want false (dismiss only)")
	}
	if !helped.HandleKey("q") {
		t.Fatal("reading after help HandleKey(q) quit = false, want true")
	}
}
