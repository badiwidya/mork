package session_test

import (
	"strings"
	"testing"

	"github.com/badiwidya/mork/internal/config"
	"github.com/badiwidya/mork/internal/session"
)

const terminalHint = "\x1b[1;30;105m"

func TestLinkHintsSelectBeforeOpening(t *testing.T) {
	t.Parallel()

	s := newLinkedSession("", "start.md", "[web](https://a.test)", 40)
	rec := &openerRecorder{}
	s.SetExternalOpener(rec.open)
	pressKeys(t, s, "g", "l", "enter", "q", "j", "h")
	wantVisibleContains(t, s, terminalHint+"a")
	wantStatusContains(t, s, "start.md")
	pressKeys(t, s, "a")
	wantVisibleContains(t, s, terminalFocus+"web")
	wantStatusContains(t, s, "https://a.test")
	wantOpenerCalls(t, rec, nil)
	pressKeys(t, s, "enter")
	wantOpenerCalls(t, rec, []string{"https://a.test"})
}

func TestLinkHintsAdjacentOccurrences(t *testing.T) {
	t.Parallel()

	const first = "asdfghjklqwertyuiopzxcvbnmmm"
	s := session.New([]byte(strings.Repeat("[X](same.md)", len(first))), len(first), 2)
	pressKeys(t, s, "g", "l")
	initial := s.VisibleLines()
	if got := stripANSI(initial[0]); got != first {
		t.Fatalf("initial hints = %q, want %q", got, first)
	}
	pressKeys(t, s, "m", "q", "enter")
	if got := stripANSI(topLine(t, s)); got != strings.Repeat("X", 25)+"asd" {
		t.Fatalf("narrowed hints = %q", got)
	}
	pressKeys(t, s, "backspace")
	wantUnchanged(t, s, initial)
	for i, key := range first {
		pressKeys(t, s, string(key))
		if key == 'm' {
			pressKeys(t, s, string("asd"[i-25]))
		}
		line := topLine(t, s)
		before, _, ok := strings.Cut(line, terminalFocus+"X")
		if !ok || len(stripANSI(before)) != i {
			t.Fatalf("want focus on occurrence %d, got %q", i, line)
		}
		pressKeys(t, s, "g", "l")
	}
}

func TestLinkHintsPlacement(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct{ name, doc, want string }{
		{"after", "see [one](1) now", "see oneanow"},
		{"before", "see [one](1).", "seeaone."},
		{"between links", "[one](1) [two](2).", "oneaswo."},
		{"adjacent", "[界](1)[é](2)!", "a s!"},
		{"accent after link", "[e](1)\u0301 next", "e\u0301anext"},
		{"accent after bold", "**e**\u0301 [link](1)", "e\u0301 linka"},
		{"end of line", "[one](1)", "onea"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := session.New([]byte(tt.doc), 20, 3)
			original := s.VisibleLines()
			pressKeys(t, s, "g", "l")
			if got := strings.TrimRight(stripANSI(topLine(t, s)), " "); got != tt.want {
				t.Errorf("hinted line = %q, want %q", got, tt.want)
			}
			pressKeys(t, s, "esc")
			wantUnchanged(t, s, original)
		})
	}
}

func TestLinkHintsKeepPositionWhileNarrowing(t *testing.T) {
	t.Parallel()

	doc := strings.Repeat("[X](x)", 25) + "[Y](y)[Z](z)"
	s := session.New([]byte(doc), 30, 2)
	pressKeys(t, s, "g", "l")
	wantTopContains(t, s, terminalHint+"ms")
	pressKeys(t, s, "m")
	if got := strings.TrimSpace(stripANSI(topLine(t, s))); got != strings.Repeat("X", 25)+"aZs" {
		t.Errorf("narrowed hints moved: %q", got)
	}
}

func TestLinkHintsSearchAndFocus(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name              string
		theme             config.Theme
		hint, dim, active string
	}{
		{"terminal", config.ThemeTerminal, terminalHint, "\x1b[2m", "\x1b[1;43;30m"},
		{"dark", config.ThemeDark, "\x1b[1;38;2;24;26;31;48;2;198;120;221m", "38;2;127;132;142m", "48;2;229;192;123"},
		{"light", config.ThemeLight, "\x1b[1;38;2;250;250;248;48;2;191;57;137m", "38;2;110;119;129m", "48;2;245;166;35"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			doc := "# Title\n\nfind [find](a.md) " + strings.Repeat("[X](x)", 26) + "\n\n```\ncode\n```"
			s := session.New([]byte(doc), 48, 10)
			s.SetTheme(tt.theme)
			original := s.VisibleLines()
			typeSearch(t, s, "find")
			pressKeys(t, s, "enter")
			search := s.VisibleLines()
			wantVisibleContains(t, s, tt.active)
			pressKeys(t, s, "tab")
			focus := s.VisibleLines()
			status := s.StyledStatusLine()
			pressKeys(t, s, "g", "l")
			wantVisibleContains(t, s, tt.hint+"a")
			if strings.Contains(joinedVisible(s), tt.active) || s.StyledStatusLine() != status {
				t.Errorf("hint mode should hide search styles and keep status %q, got %q", status, s.StyledStatusLine())
			}
			pressKeys(t, s, "m")
			for _, text := range []string{"Title", "find", "│ code"} {
				wantVisibleContains(t, s, tt.dim+text)
			}
			pressKeys(t, s, "esc")
			wantUnchanged(t, s, focus)
			pressKeys(t, s, "esc")
			wantUnchanged(t, s, search)
			pressKeys(t, s, "esc")
			wantUnchanged(t, s, original)
		})
	}
}

func TestLinkHintsStepFromFocus(t *testing.T) {
	t.Parallel()

	doc := "[A](a.md)[B](b.md)[C](c.md)" + strings.Repeat("[X](x)", 24)
	s := session.New([]byte(doc), 40, 3)
	pressKeys(t, s, "g", "l", "m", "tab")
	wantStatusContains(t, s, "a.md")
	pressKeys(t, s, "g", "l", "s", "tab")
	wantStatusContains(t, s, "c.md")
	pressKeys(t, s, "g", "l", "m", "shift+tab")
	wantStatusContains(t, s, "b.md")
	pressKeys(t, s, "g", "l", "m", "tab")
	wantStatusContains(t, s, "c.md")
}

func TestLinkHintsDismissal(t *testing.T) {
	t.Parallel()

	doc := "[A](https://a.test)[B](https://b.test)" + strings.Repeat("[X](x)", 25) + "\n\nmiddle\n\nbottom"
	s := newLinkedSession("", "start.md", doc, 40)
	rec := &openerRecorder{}
	s.SetExternalOpener(rec.open)
	original := s.VisibleLines()
	pressKeys(t, s, "tab", "g", "l", "m")
	s.HandleClick(1, 0)
	pressKeys(t, s, "enter")
	wantOpenerCalls(t, rec, []string{"https://b.test"})
	wantUnchanged(t, s, original)

	pressKeys(t, s, "tab", "g", "l", "m")
	s.HandleClick(29, 0)
	wantUnchanged(t, s, original)
	pressKeys(t, s, "tab", "g", "l", "m")
	s.HandleWheel(0, 0, -1)
	wantUnchanged(t, s, original)
	pressKeys(t, s, "tab", "g", "l", "m")
	s.Resize(38, 4)
	wantVisibleContains(t, s, terminalFocus+"A")
	pressKeys(t, s, "g", "l", "m")
	s.Reload([]byte(doc))
	wantStatusContains(t, s, "start.md")
	pressKeys(t, s, "tab", "g", "l", "m")
	s.HandleWheel(0, 0, 1)
	wantTopContains(t, s, "middle")
	wantStatusContains(t, s, "start.md")
	wantOpenerCalls(t, rec, []string{"https://b.test"})
}

func TestLinkHintsOutsideViewport(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("first\n\n[link](a.md)"), 30, 2)
	s.SetDocumentName("long-document-name.md")
	pressKeys(t, s, "g", "l")
	wantStatusContains(t, s, "No links in view")
	wantTopContains(t, s, "first")
	s.Resize(30, 4)
	wantStatusContains(t, s, "long-document")
	s.Resize(30, 2)
	pressKeys(t, s, "G", "g", "l", "a")
	wantStatusContains(t, s, "a.md")
	pressKeys(t, s, "g", "g")
	wantTopContains(t, s, "first")
	wantStatusContains(t, s, "long-document")
}

func TestLinkHintsHelp(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("doc"), 80, 24)
	pressKeys(t, s, "?")
	for _, text := range []string{"gl", "hint", "Enter", "Esc", "cancel"} {
		wantVisibleContains(t, s, text)
	}
}

func TestLinkHintsWrappedAndRepeatedHeaders(t *testing.T) {
	t.Parallel()

	const doc = "[first second third](a.md)\n\n| [H](h.md) | second |\n|---|---|\n| A | value |\n| B | value |"
	s := session.New([]byte(doc), 10, 11)
	pressKeys(t, s, "j", "g", "l")
	wantTopContains(t, s, "second")
	if got := strings.Count(joinedVisible(s), terminalHint); got != 3 {
		t.Fatalf("got %d hints, want one wrapped link and two headers: %q", got, joinedVisible(s))
	}
	pressKeys(t, s, "d")
	wantStatusContains(t, s, "h.md")
	pressKeys(t, s, "tab")
	wantStatusContains(t, s, "a.md")
}

func TestLinkHintsPreserveForwardHistory(t *testing.T) {
	t.Parallel()

	const doc = "[Go](#next)\n\nfirst\n\nsecond\n\n# Next\n\nthird\n\nlast"
	s := session.New([]byte(doc), 40, 4)
	pressKeys(t, s, "g", "l", "a", "enter")
	wantTopContains(t, s, "Next")
	pressKeys(t, s, "h", "g", "l", "a")
	wantTopContains(t, s, terminalFocus+"Go")
	pressKeys(t, s, "l")
	wantTopContains(t, s, "Next")
}
