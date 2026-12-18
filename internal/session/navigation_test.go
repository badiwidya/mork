package session_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/badiwidya/mdr/internal/session"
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
	if got := s.VisibleLines(); !reflect.DeepEqual(got, want) {
		t.Errorf("VisibleLines() = %q, want %q", got, want)
	}
}

func navPress(t *testing.T, s *session.Session, keys ...string) bool {
	t.Helper()
	quit := false
	for _, key := range keys {
		quit = s.HandleKey(key)
	}
	return quit
}

func navWantStatus(t *testing.T, s *session.Session, width int, contains ...string) string {
	t.Helper()
	status := s.StatusLine()
	if got := utf8.RuneCountInString(status); got != width {
		t.Errorf("StatusLine() rune width = %d, want %d: %q", got, width, status)
	}
	if strings.ContainsAny(status, "\n\x1b") {
		t.Errorf("StatusLine() = %q, want no newline or escape", status)
	}
	for _, want := range contains {
		if !strings.Contains(status, want) {
			t.Errorf("StatusLine() = %q, want containing %q", status, want)
		}
	}
	return status
}

func TestSessionLineScrollJK(t *testing.T) {
	t.Parallel()

	s := session.New(navDocContent(8), 40, 6)
	navWantVisible(t, s, navDisplayedLines(8)[:5])

	if navPress(t, s, "j") {
		t.Fatal("HandleKey(j) quit = true, want false")
	}
	if navPress(t, s, "j") {
		t.Fatal("HandleKey(j) quit = true, want false")
	}
	navWantVisible(t, s, navDisplayedLines(8)[2:7])

	if navPress(t, s, "k") {
		t.Fatal("HandleKey(k) quit = true, want false")
	}
	navWantVisible(t, s, navDisplayedLines(8)[1:6])
}

func TestSessionHalfPageCtrlDU(t *testing.T) {
	t.Parallel()

	s := session.New(navDocContent(11), 40, 7)
	navWantVisible(t, s, navDisplayedLines(11)[:6])

	if navPress(t, s, "ctrl+d") {
		t.Fatal("HandleKey(ctrl+d) quit = true, want false")
	}
	navWantVisible(t, s, navDisplayedLines(11)[3:9])

	if navPress(t, s, "ctrl+u") {
		t.Fatal("HandleKey(ctrl+u) quit = true, want false")
	}
	navWantVisible(t, s, navDisplayedLines(11)[:6])
}

func TestSessionHalfPageOddAndHeightTwo(t *testing.T) {
	t.Parallel()

	s := session.New(navDocContent(6), 40, 6)
	if navPress(t, s, "ctrl+d") {
		t.Fatal("HandleKey(ctrl+d) quit = true, want false")
	}
	navWantVisible(t, s, navDisplayedLines(6)[2:7])

	short := session.New(navDocContent(6), 40, 2)
	if navPress(t, short, "ctrl+d") {
		t.Fatal("HandleKey(ctrl+d) at height 2 quit = true, want false")
	}
	navWantVisible(t, short, []string{navDisplayedLines(6)[1]})
	if navPress(t, short, "ctrl+d") {
		t.Fatal("second HandleKey(ctrl+d) at height 2 quit = true, want false")
	}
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
		if navPress(t, s, step.key) {
			t.Fatalf("HandleKey(%s) quit = true, want false", step.key)
		}
		navWantVisible(t, s, navDisplayedLines(13)[step.offset:step.offset+5])
	}
}

func TestSessionJumpTopAndBottom(t *testing.T) {
	t.Parallel()

	s := session.New(navDocContent(11), 40, 6)
	s.SetDocumentName("README.md")

	if navPress(t, s, "G") {
		t.Fatal("HandleKey(G) quit = true, want false")
	}
	navWantVisible(t, s, navDisplayedLines(11)[16:21])
	navWantStatus(t, s, 40, "Bot")

	if navPress(t, s, "g") {
		t.Fatal("first HandleKey(g) quit = true, want false")
	}
	navWantVisible(t, s, navDisplayedLines(11)[16:21])
	navWantStatus(t, s, 40, "Bot", "· g")

	if navPress(t, s, "g") {
		t.Fatal("second HandleKey(g) quit = true, want false")
	}
	navWantVisible(t, s, navDisplayedLines(11)[:5])
	status := navWantStatus(t, s, 40, "Top")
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
			navPress(t, s, "j", "j", "j", "j", "j")
			navPress(t, s, "g")
			navWantStatus(t, s, 40, "· g")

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
	navWantStatus(t, small, 40, "All")

	empty := session.New([]byte(""), 40, 10)
	for _, key := range keys {
		if empty.HandleKey(key) {
			t.Fatalf("HandleKey(%s) on empty doc quit = true, want false", key)
		}
		if got := empty.VisibleLines(); got != nil {
			t.Errorf("empty VisibleLines() after %s = %q, want nil", key, got)
		}
	}
	navWantStatus(t, empty, 40, "All")
}

func TestSessionBoundsClampedAtEndsAndResize(t *testing.T) {
	t.Parallel()

	s := session.New(navDocContent(6), 40, 6)
	navPress(t, s, "k")
	navWantVisible(t, s, navDisplayedLines(6)[:5])

	for range 10 {
		navPress(t, s, "f")
	}
	navWantVisible(t, s, navDisplayedLines(6)[6:11])

	s.Resize(40, 12)
	navWantVisible(t, s, navDisplayedLines(6))
}

func TestSessionStatusLineContentAndProgress(t *testing.T) {
	t.Parallel()

	s := session.New(navDocContent(11), 40, 6)
	s.SetDocumentName("README.md")
	navWantStatus(t, s, 40, "README.md", "Top")

	navPress(t, s, "f")
	navWantStatus(t, s, 40, "README.md", "31%")

	navPress(t, s, "G")
	navWantStatus(t, s, 40, "README.md", "Bot")

	small := session.New(navDocContent(2), 40, 6)
	small.SetDocumentName("README.md")
	navWantStatus(t, small, 40, "README.md", "All")
}

func TestSessionStatusLineNarrowAndSanitized(t *testing.T) {
	t.Parallel()

	badName := "bad\x1b[31m\nvery-long-document-name.md"

	narrow := session.New(navDocContent(2), 20, 5)
	narrow.SetDocumentName(badName)
	navWantStatus(t, narrow, 20, "bad very-long…", "All")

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
	navWantStatus(t, oneRow, 40, "bad very-long-document-name.md", "All")
}

func TestSessionHelpOverlayAndDismiss(t *testing.T) {
	t.Parallel()

	for _, dismiss := range []string{"q", "esc"} {
		t.Run(dismiss, func(t *testing.T) {
			t.Parallel()

			s := session.New(navDocContent(11), 60, 11)
			s.SetDocumentName("README.md")
			navPress(t, s, "j", "j", "j", "j", "j", "j")
			before := s.VisibleLines()
			if !reflect.DeepEqual(before, navDisplayedLines(11)[6:16]) {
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
			navWantStatus(t, s, 60, "Help — q/Esc to close")

			for _, key := range []string{"j", "G"} {
				if s.HandleKey(key) {
					t.Fatalf("HandleKey(%s) while help open quit = true, want false", key)
				}
				if got := s.VisibleLines(); !reflect.DeepEqual(got, help) {
					t.Errorf("help VisibleLines() after %s = %q, want unchanged %q", key, got, help)
				}
			}

			if s.HandleKey(dismiss) {
				t.Fatalf("HandleKey(%s) dismissing help quit = true, want false", dismiss)
			}
			if got := s.VisibleLines(); !reflect.DeepEqual(got, before) {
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
	navPress(t, s, "?")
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
