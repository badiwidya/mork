package session_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/rivo/uniseg"

	"github.com/badiwidya/mdr/internal/session"
)

func reflowTopLine(t *testing.T, s *session.Session) string {
	t.Helper()
	lines := s.VisibleLines()
	if len(lines) == 0 {
		t.Fatalf("VisibleLines() = %q, want a top line", lines)
	}
	return lines[0]
}

func reflowScrollUntilTopContains(t *testing.T, s *session.Session, token string) {
	t.Helper()
	for range 100 {
		if top := reflowTopLine(t, s); strings.Contains(top, token) {
			return
		}
		if s.HandleKey("j") {
			t.Fatal("HandleKey(j) quit = true, want false")
		}
	}
	t.Fatalf("top line never contained %q; last top = %q", token, reflowTopLine(t, s))
}

func reflowWantTopContains(t *testing.T, s *session.Session, token string) {
	t.Helper()
	if top := reflowTopLine(t, s); !strings.Contains(top, token) {
		t.Errorf("top line = %q, want containing %q", top, token)
	}
}

func TestReflow(t *testing.T) {
	t.Parallel()

	t.Run("wide pane centered at 100 cols", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte(strings.Repeat("word ", 30)), 160, 10)
		lines := s.VisibleLines()
		if len(lines) == 0 {
			t.Fatal("VisibleLines() empty, want wrapped paragraph")
		}
		for _, line := range lines {
			if line == "" {
				continue
			}
			trimmed := strings.TrimLeft(line, " ")
			if got := len(line) - len(trimmed); got != 30 {
				t.Errorf("line %q has %d leading spaces, want 30", line, got)
			}
			if got := uniseg.StringWidth(trimmed); got > 100 {
				t.Errorf("line %q trimmed width = %d, want <= 100", line, got)
			}
		}
	})

	t.Run("narrow 60-col pane uses full width", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte(strings.Repeat("word ", 18)), 60, 10)
		lines := s.VisibleLines()
		if len(lines) == 0 {
			t.Fatal("VisibleLines() empty, want wrapped paragraph")
		}
		first := lines[0]
		if strings.HasPrefix(first, " ") {
			t.Errorf("first line = %q, want 0 leading spaces", first)
		}
		if got := uniseg.StringWidth(first); got > 60 || got <= 50 {
			t.Errorf("first line %q width = %d, want 51..60", first, got)
		}
	})

	t.Run("separator centered at 160 cols", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("Above\n\n---\n\nBelow\n"), 160, 10)
		want := strings.Repeat(" ", 30) + "\x1b[2m" + strings.Repeat("─", 100) + "\x1b[0m"
		found := false
		for _, line := range s.VisibleLines() {
			if strings.Contains(line, "─") {
				found = true
				if line != want {
					t.Errorf("separator line = %q, want %q", line, want)
				}
			}
		}
		if !found {
			t.Errorf("VisibleLines() = %q, want a separator line", s.VisibleLines())
		}
	})

	t.Run("combining mark stays with base char", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("aaaae\u0301bbbb"), 5, 10)
		want := []string{"aaaae\u0301", "bbbb"}
		if got := s.VisibleLines(); !reflect.DeepEqual(got, want) {
			t.Errorf("VisibleLines() = %q, want %q", got, want)
		}
	})

	t.Run("emoji ZWJ cluster stays intact", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("ab👨‍👩‍👧‍👦cd"), 3, 10)
		// The 2-cell emoji cluster stays intact; the following 1-cell
		// "c" greedily fills the third cell, so "d" wraps alone.
		want := []string{"ab", "👨‍👩‍👧‍👦c", "d"}
		if got := s.VisibleLines(); !reflect.DeepEqual(got, want) {
			t.Errorf("VisibleLines() = %q, want %q", got, want)
		}
	})

	t.Run("wide CJK characters occupy 2 cells", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("日本語テスト"), 6, 10)
		want := []string{"日本語", "テスト"}
		if got := s.VisibleLines(); !reflect.DeepEqual(got, want) {
			t.Errorf("VisibleLines() = %q, want %q", got, want)
		}
	})

	t.Run("wide char at width 1 does not loop", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("漢a"), 1, 10)
		want := []string{"漢", "a"}
		if got := s.VisibleLines(); !reflect.DeepEqual(got, want) {
			t.Errorf("VisibleLines() = %q, want %q", got, want)
		}
	})

	t.Run("narrow and widen preserves multilingual", func(t *testing.T) {
		t.Parallel()

		doc := "# Title\n\n" +
			"Alpha café 👨‍👩‍👧‍👦 日本語テスト beta gamma delta epsilon zeta\n\n" +
			strings.Repeat("filler text to push the passage away from the end ", 4)
		s := session.New([]byte(doc), 30, 5)
		reflowScrollUntilTopContains(t, s, "beta")

		s.Resize(14, 5)
		reflowWantTopContains(t, s, "beta")
		s.Resize(40, 5)
		reflowWantTopContains(t, s, "beta")
		s.Resize(30, 5)
		reflowWantTopContains(t, s, "beta")
	})

	t.Run("zero width round-trip preserves position", func(t *testing.T) {
		t.Parallel()

		doc := strings.Repeat("First paragraph with enough words to wrap around. ", 3) + "\n\n" +
			strings.Repeat("Second paragraph marker sits here with more words. ", 3) + "\n\n" +
			strings.Repeat("Third paragraph trailing filler words follow after. ", 4)
		s := session.New([]byte(doc), 40, 5)
		reflowScrollUntilTopContains(t, s, "Second")

		s.Resize(0, 0)
		if got := s.VisibleLines(); got != nil {
			t.Errorf("VisibleLines() at (0,0) = %q, want nil", got)
		}
		s.Resize(20, 5)
		reflowWantTopContains(t, s, "Second")
	})

	t.Run("explicit scroll resets anchor", func(t *testing.T) {
		t.Parallel()

		doc := strings.Repeat("First paragraph with enough words to wrap around. ", 3) + "\n\n" +
			strings.Repeat("Second paragraph marker sits here with more words. ", 3) + "\n\n" +
			strings.Repeat("Third paragraph unique marker trailing words follow. ", 4)
		s := session.New([]byte(doc), 40, 5)
		reflowScrollUntilTopContains(t, s, "Second")

		s.Resize(20, 5)
		reflowWantTopContains(t, s, "Second")

		reflowScrollUntilTopContains(t, s, "Third")
		s.Resize(40, 5)
		reflowWantTopContains(t, s, "Third")
	})

	t.Run("resize near EOF stays in bounds", func(t *testing.T) {
		t.Parallel()

		var b strings.Builder
		for i := 1; i <= 10; i++ {
			if i > 1 {
				b.WriteString("\n\n")
			}
			fmt.Fprintf(&b, "Paragraph %d with several words to wrap at narrow width here", i)
		}
		s := session.New([]byte(b.String()), 20, 6)
		if s.HandleKey("G") {
			t.Fatal("HandleKey(G) quit = true, want false")
		}

		s.Resize(80, 6)
		if got := len(s.VisibleLines()); got > s.ViewportHeight() {
			t.Errorf("len(VisibleLines()) at (80,6) = %d, want <= ViewportHeight %d", got, s.ViewportHeight())
		}
		joined := strings.Join(s.VisibleLines(), "\n")
		if !strings.Contains(joined, "Paragraph 10") {
			t.Errorf("VisibleLines() at (80,6) = %q, want last paragraph visible", s.VisibleLines())
		}
		if status := s.StatusLine(); !strings.Contains(status, "Bot") {
			t.Errorf("StatusLine() at (80,6) = %q, want containing Bot", status)
		}

		s.Resize(80, 30)
		if got := len(s.VisibleLines()); got > s.ViewportHeight() {
			t.Errorf("len(VisibleLines()) at (80,30) = %d, want <= ViewportHeight %d", got, s.ViewportHeight())
		}
		joined = strings.Join(s.VisibleLines(), "\n")
		if !strings.Contains(joined, "Paragraph 10") {
			t.Errorf("VisibleLines() at (80,30) = %q, want document visible", s.VisibleLines())
		}
		if status := s.StatusLine(); !strings.Contains(status, "All") {
			t.Errorf("StatusLine() at (80,30) = %q, want containing All", status)
		}
	})
}
