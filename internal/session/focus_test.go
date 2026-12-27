package session_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/badiwidya/mork/internal/config"
	"github.com/badiwidya/mork/internal/session"
)

const terminalFocus = "\x1b[1;30;46m"

func TestLinkFocusStepsThroughVisibleOccurrences(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("[a](same.md)[b](same.md) [c](other.md)."), 40, 4)
	s.SetDocumentName("readme.md")
	for _, step := range []struct{ key, label, dest string }{
		{"tab", "a", "same.md"},
		{"tab", "b", "same.md"},
		{"tab", "c", "other.md"},
		{"tab", "a", "same.md"},
		{"shift+tab", "c", "other.md"},
		{"shift+tab", "b", "same.md"},
	} {
		pressKeys(t, s, step.key)
		wantStatusContains(t, s, step.dest, "All")
		if got := topLine(t, s); !strings.Contains(got, terminalFocus+step.label+"\x1b[0m") {
			t.Fatalf("after %s, want focus on %q, got %q", step.key, step.label, got)
		}
	}
}

func TestLinkFocusStartsAtViewportAndScrollsMinimally(t *testing.T) {
	t.Parallel()

	const doc = "[one](a.md) [two](b.md)\n\nstart\n\nmiddle\n\nend\n\n[three](c.md)\n\nfooter"
	s := session.New([]byte(doc), 30, 4)
	pressKeys(t, s, "shift+tab")
	wantStatusContains(t, s, "b.md", "Top")
	pressKeys(t, s, "j", "j")
	wantTopContains(t, s, "start")
	pressKeys(t, s, "tab")
	wantStatusContains(t, s, "c.md")
	wantTopContains(t, s, "end")
	pressKeys(t, s, "tab")
	wantStatusContains(t, s, "a.md", "Top")
	pressKeys(t, s, "shift+tab")
	wantStatusContains(t, s, "c.md")
	wantTopContains(t, s, "end")
	pressKeys(t, s, "k", "k", "shift+tab")
	wantStatusContains(t, s, "b.md", "Top")
	pressKeys(t, s, "G", "tab")
	wantStatusContains(t, s, "c.md", "Bot")
	pressKeys(t, s, "h")
	wantTopContains(t, s, "three")
}

func TestLinkFocusEmptyDocument(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("prose"), 30, 4)
	s.SetDocumentName("long-name-for-the-document.md")
	pressKeys(t, s, "shift+tab")
	wantStatusContains(t, s, "No links", "All")
	s.Reload([]byte("[go](a.md)"))
	s.Resize(60, 4)
	if got := s.StatusLine(); strings.Contains(got, "No links") {
		t.Fatalf("stale feedback after reload: %q", got)
	}
}

func TestLinkFocusWrappedAndRepeatedHeaders(t *testing.T) {
	t.Parallel()

	const doc = "[日本語 **alpha** beta gamma](a) [end](b)\n\n| [H](h) | second |\n|---|---|\n| [A](x) | value |\n| [B](y) | value |\n\nfooter"
	s := session.New([]byte(doc), 10, 11)
	pressKeys(t, s, "j", "tab")
	wantTopContains(t, s, terminalFocus+"alpha")
	wantVisibleContains(t, s, terminalFocus+"gamma")
	for _, dest := range []string{"b", "h", "x", "h", "y"} {
		pressKeys(t, s, "tab")
		if got := strings.Fields(s.StatusLine())[0]; got != dest {
			t.Fatalf("destination = %q, want %q", got, dest)
		}
		if dest == "h" && strings.Count(joinedVisible(s), terminalFocus+"H") != 1 {
			t.Fatalf("want one focused header in %q", joinedVisible(s))
		}
	}
}

func TestLinkFocusEnterNavigatesAndRestoresOnlyPosition(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "next.md"), "# Next\n\n[back](#next)")
	s := newLinkedSession(dir, "start.md", "intro\n\nsecond\n\nthird\n\n[local](next.md) [anchor](#end)\n\n# End\n\nmore\n\nlast", 40)
	pressKeys(t, s, "enter", "tab")
	wantTopContains(t, s, "second")
	pressKeys(t, s, "enter")
	wantVisibleContains(t, s, "Next")
	pressKeys(t, s, "h", "enter")
	wantTopContains(t, s, "second")
	wantStatusContains(t, s, "start.md")
	pressKeys(t, s, "l")
	wantVisibleContains(t, s, "Next")
	pressKeys(t, s, "h", "shift+tab", "enter")
	wantTopContains(t, s, "End")
	wantStatusContains(t, s, "start.md")
	pressKeys(t, s, "h", "h")
	wantTopContains(t, s, "second")
}

func TestLinkFocusEnterExternalAndRetry(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "doc.pdf"), "pdf")
	const doc = "[bad](bad:scheme) <https://a.test> <a href=\"doc.pdf\">pdf</a> ![pic](https://a.test/p.png) [![img](inner.png)](https://b.test)"
	s := newLinkedSession(dir, "readme.md", doc, 60)
	rec := &openerRecorder{}
	s.SetExternalOpener(rec.open)
	pressKeys(t, s, "enter", "tab")
	wantStatusContains(t, s, "bad:scheme")
	wantOpenerCalls(t, rec, nil)
	pressKeys(t, s, "enter")
	wantStatusContains(t, s, "unsupported link destination")
	wantVisibleContains(t, s, terminalFocus+"bad")
	pressKeys(t, s, "tab")
	wantOpenerCalls(t, rec, nil)
	rec.err = errors.New("viewer failed")
	pressKeys(t, s, "enter")
	wantStatusContains(t, s, "viewer failed")
	rec.err = nil
	pressKeys(t, s, "enter")
	wantStatusContains(t, s, "https://a.test")
	pressKeys(t, s, "tab", "enter", "tab", "enter", "tab", "enter")
	wantStatusContains(t, s, "https://b.test")
	wantOpenerCalls(t, rec, []string{"https://a.test", "https://a.test", filepath.Join(dir, "doc.pdf"), "https://a.test/p.png", "https://b.test"})
}

func TestLinkFocusEscapeRevealsConfirmedSearch(t *testing.T) {
	t.Parallel()

	s := newLinkedSession("", "start.md", "[find](a.md) find", 40)
	original := s.VisibleLines()
	typeSearch(t, s, "find")
	pressKeys(t, s, "enter")
	search := s.VisibleLines()
	pressKeys(t, s, "tab")
	wantVisibleContains(t, s, terminalFocus+"find")
	wantStatusContains(t, s, "a.md", "1/2")
	pressKeys(t, s, "esc")
	wantUnchanged(t, s, search)
	wantStatusContains(t, s, "start.md", "/find", "1/2")
	pressKeys(t, s, "esc")
	wantUnchanged(t, s, original)
}

func TestLinkFocusDismissal(t *testing.T) {
	t.Parallel()

	for _, keys := range [][]string{
		{"?", "tab", "esc"},
		{"t", "shift+tab", "esc"},
		{"/", "esc"},
		{"n"},
		{"j"},
		{"ctrl+u"},
		{"g", "g"},
		{"]", "h"},
		{"h"},
		{"l"},
	} {
		t.Run(strings.Join(keys, " "), func(t *testing.T) {
			t.Parallel()

			s := newLinkedSession("", "start.md", "[web](https://a.test)\n\n# Title", 80)
			rec := &openerRecorder{}
			s.SetExternalOpener(rec.open)
			pressKeys(t, s, "tab")
			pressKeys(t, s, keys...)
			pressKeys(t, s, "enter")
			wantStatusContains(t, s, "start.md")
			wantOpenerCalls(t, rec, nil)
		})
	}
}

func TestLinkFocusPointerDismissal(t *testing.T) {
	t.Parallel()

	s := newLinkedSession("", "start.md", "[web](https://a.test), [other](https://b.test)", 50)
	rec := &openerRecorder{}
	s.SetExternalOpener(rec.open)
	pressKeys(t, s, "tab")
	s.HandleWheel(0, 0, 1)
	pressKeys(t, s, "enter", "tab")
	s.HandleClick(3, 0)
	pressKeys(t, s, "enter", "tab")
	s.HandleClick(5, 0)
	pressKeys(t, s, "enter")
	wantOpenerCalls(t, rec, []string{"https://b.test"})
	wantStatusContains(t, s, "start.md")
}

func TestLinkFocusResizeAndReload(t *testing.T) {
	t.Parallel()

	const doc = "[a](same.md) [b](same.md)\n\n[c](see.md)"
	s := newLinkedSession("", "start.md", doc, 40)
	pressKeys(t, s, "tab", "tab")
	s.Resize(36, 5)
	wantVisibleContains(t, s, terminalFocus+"b")
	pressKeys(t, s, "tab")
	s.Resize(36, 3)
	wantStatusContains(t, s, "start.md")
	pressKeys(t, s, "tab")
	s.ReloadFailed(errors.New("file gone"))
	wantStatusContains(t, s, "reload failed")
	wantVisibleContains(t, s, terminalFocus+"a")
	s.Reload([]byte(doc))
	wantStatusContains(t, s, "start.md")
	pressKeys(t, s, "shift+tab")
	wantVisibleContains(t, s, terminalFocus+"b")
}

func TestLinkFocusResizeLosesRemovedHeaderCopy(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("| [H](h) | second |\n|---|---|\n| A | value |\n| B | value |"), 10, 16)
	s.SetDocumentName("doc")
	pressKeys(t, s, "shift+tab")
	s.Resize(11, 16)
	if !strings.Contains(s.VisibleLines()[4], terminalFocus+"H") {
		t.Fatalf("lost second header on reflow: %q", s.VisibleLines())
	}
	s.Resize(50, 16)
	wantStatusContains(t, s, "doc")
}

func TestLinkFocusPresentation(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name  string
		theme config.Theme
		open  string
	}{
		{"terminal", config.ThemeTerminal, terminalFocus},
		{"dark", config.ThemeDark, "\x1b[1;38;2;24;26;31;48;2;97;175;239m"},
		{"light", config.ThemeLight, "\x1b[1;38;2;250;250;248;48;2;9;105;218m"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := session.New([]byte("[go](abc界éxyz.md)"), 13, 3)
			s.SetTheme(tt.theme)
			pressKeys(t, s, "tab")
			wantVisibleContains(t, s, tt.open+"go")
			wantStatusWidth(t, s, 13, "abc界é…", "All")
		})
	}
}

func TestLinkFocusHelp(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("doc"), 80, 24)
	pressKeys(t, s, "?")
	for _, key := range []string{"Tab / Shift+Tab", "Enter", "Esc"} {
		wantVisibleContains(t, s, key)
	}
}

func TestLinkFocusVisibleTableContinuation(t *testing.T) {
	t.Parallel()

	const doc = "| left | right |\n|---|---|\n| [first next](a.md) | [other](b.md) |"
	s := session.New([]byte(doc), 19, 2)
	scrollUntilTopContains(t, s, "next")
	pressKeys(t, s, "shift+tab")
	wantTopContains(t, s, terminalFocus+"next")
	wantStatusContains(t, s, "a.md")
	s.Resize(19, 1)
	pressKeys(t, s, "enter")
	if got := s.StatusLine(); strings.Contains(got, "a.md") || strings.Contains(got, "cannot open") {
		t.Fatalf("invisible link retained focus: %q", got)
	}
}

func TestLinkFocusSkipsGapsInHTMLAnchor(t *testing.T) {
	t.Parallel()

	s := session.New([]byte(`<a href="file.md">first<br><br>last</a>`), 30, 2)
	pressKeys(t, s, "j", "tab")
	wantTopContains(t, s, terminalFocus+"last")
	pressKeys(t, s, "k", "shift+tab")
	wantTopContains(t, s, terminalFocus+"first")
}

func TestLinkFocusSingleHTMLAnchorAcrossParagraphs(t *testing.T) {
	t.Parallel()

	s := session.New([]byte(`<div><a href="a.md"><p>one</p><p>two</p></a><a href="b.md">three</a></div>`), 30, 10)
	pressKeys(t, s, "tab")
	wantVisibleContains(t, s, terminalFocus+"one")
	wantVisibleContains(t, s, terminalFocus+"two")
	pressKeys(t, s, "tab")
	wantStatusContains(t, s, "b.md")
}

func TestLinkFocusEmptyDestinationDoesNotOpenInnerImage(t *testing.T) {
	t.Parallel()

	const doc = `[broken]() [![badge](https://a.test/a.png)]() <a href=""><img src="https://b.test/b.png"></a> <a id="here">plain</a> [end](c.md)`
	s := session.New([]byte(doc), 80, 5)
	rec := &openerRecorder{}
	s.SetExternalOpener(rec.open)
	for range 3 {
		pressKeys(t, s, "tab", "enter")
		wantStatusContains(t, s, "empty destination")
	}
	pressKeys(t, s, "tab")
	wantStatusContains(t, s, "c.md")
	s.HandleClick(8, 0)
	wantStatusContains(t, s, "empty destination")
	wantOpenerCalls(t, rec, nil)
}
