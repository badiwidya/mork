package session_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/badiwidya/mork/internal/session"
)

func TestHTMLInlineBreaksAndEmphasis(t *testing.T) {
	t.Parallel()

	content := "Line one<br>Line two<br/>Line three\n\n" +
		"<strong>bold</strong> <b>also bold</b> <em>ital</em> <i>also ital</i> <code>fn()</code>\n"
	got := visibleLines(t, content, 80)
	seen := map[int]bool{}
	for _, want := range []string{"Line one", "Line two", "Line three"} {
		idx := -1
		for i, line := range got {
			if strings.Contains(line, want) {
				idx = i
				break
			}
		}
		if idx < 0 {
			t.Errorf("VisibleLines() = %q, want line containing %q", got, want)
			continue
		}
		if seen[idx] {
			t.Errorf("VisibleLines() = %q, want %q on its own line", got, want)
		}
		seen[idx] = true
	}
	joined := strings.Join(got, " ")
	for _, want := range []string{
		"\x1b[1mbold\x1b[0m",
		"\x1b[1malso bold\x1b[0m",
		"\x1b[3mital\x1b[0m",
		"\x1b[3malso ital\x1b[0m",
		"\x1b[33mfn()\x1b[0m",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("VisibleLines() = %q, want substring %q", got, want)
		}
	}
	for _, raw := range []string{"<br>", "<br/>", "<strong>", "<b>", "<em>", "<i>", "<code>", "</"} {
		if strings.Contains(joined, raw) {
			t.Errorf("VisibleLines() = %q, contains raw HTML %q", got, raw)
		}
	}
}

func TestHTMLInlineStylesWrapMarkdownNodes(t *testing.T) {
	t.Parallel()

	got := joinedLines(t, "<strong>bold and *italic*</strong>\n", 80)
	if !strings.Contains(got, "\x1b[1;3mitalic\x1b[0m") {
		t.Errorf("VisibleLines() = %q, want bold+italic for Markdown emphasis inside HTML strong", got)
	}
	if strings.Contains(got, "<strong>") || strings.Contains(got, "*") {
		t.Errorf("VisibleLines() = %q, contains raw markup", got)
	}
}

func TestHTMLDetailsExpanded(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		content string
		want    []string
		summary string
	}{
		{
			name:    "single html block",
			content: "<details><summary>More</summary><p>Hidden body with <code>x</code></p></details>\n",
			want:    []string{"More", "Hidden body with x"},
			summary: "More",
		},
		{
			name:    "blank line split markdown",
			content: "<details>\n<summary>Notes</summary>\n\nParagraph with **bold**.\n\n</details>\n",
			want:    []string{"Notes", "Paragraph with bold."},
			summary: "Notes",
		},
		{
			name:    "div and span containers",
			content: "<div class=\"box\">Outer <span>inner text</span></div>\n",
			want:    []string{"Outer inner text"},
			summary: "",
		},
		{
			name:    "text around nested block tags",
			content: "<div>Outer <p>para</p> tail</div>\n",
			want:    []string{"Outer", "para", "tail"},
			summary: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := visibleLines(t, tt.content, 80)
			joined := strings.Join(got, " ")
			plain := stripANSI(joined)
			for _, want := range tt.want {
				if !strings.Contains(plain, want) {
					t.Errorf("VisibleLines() = %q, want readable text %q", got, want)
				}
			}
			if tt.summary != "" && !strings.Contains(joined, "\x1b[1m"+tt.summary+"\x1b[0m") {
				t.Errorf("VisibleLines() = %q, want bold summary %q", got, tt.summary)
			}
			for _, raw := range []string{"<details>", "</details>", "<summary>", "</summary>", "<div", "<span>", "</span>", "<p>", "<code>"} {
				if strings.Contains(plain, raw) {
					t.Errorf("VisibleLines() = %q, contains raw HTML %q", got, raw)
				}
			}
			for _, want := range tt.want {
				if count := strings.Count(plain, want); count != 1 {
					t.Errorf("VisibleLines() = %q, %q appears %d times, want once", got, want, count)
				}
			}
		})
	}
}

func newHTMLSession(dir, name, content string, width, height int) *session.Session {
	s := session.New([]byte(content), width, height)
	s.SetBaseDir(dir)
	s.SetDocumentName(name)
	return s
}

func TestHTMLAnchorsFollowMarkdownRules(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	guide := "# Guide\n\n" + strings.Repeat("Filler line\n\n", 12) + "## Install\n\nRun it.\n\n" + strings.Repeat("Tail line\n\n", 6)
	writeFile(t, filepath.Join(dir, "guide.md"), guide)
	writeFile(t, filepath.Join(dir, "README.md"), "")
	content := strings.Join([]string{
		`<a href="guide.md#install">Install</a>`,
		"",
		`<a href="#local">Local</a>`,
		"",
		`<a href="https://example.com/docs">Web</a>`,
		"",
		`<a href="missing.md">Broken</a>`,
		"",
		`<a href="javascript:alert(1)">Bad</a>`,
		"",
		"Filler one",
		"",
		"Filler two",
		"",
		"## Local",
		"",
		"Local body",
		"",
		"Tail one",
		"",
		"Tail two",
		"",
		"Tail three",
		"",
		"Tail four",
		"",
		"Tail five",
		"",
		"Tail six",
	}, "\n")
	recorder := &openerRecorder{}
	s := newHTMLSession(dir, "README.md", content, 200, 12)
	s.SetMaxWidth(0)
	s.SetExternalOpener(recorder.open)

	clickVisibleLink(t, s, "Install")
	wantTopContains(t, s, "Install")
	wantStatusContains(t, s, "guide.md")
	pressKeys(t, s, "h")
	wantStatusContains(t, s, "README.md")
	wantVisibleContains(t, s, "Install")

	clickVisibleLink(t, s, "Local")
	wantTopContains(t, s, "Local")
	wantVisibleContains(t, s, "Local body")
	pressKeys(t, s, "h")
	wantStatusContains(t, s, "README.md")
	if strings.Contains(joinedVisible(s), "Local body") {
		t.Errorf("after Back VisibleLines() = %q, want pre-jump position", s.VisibleLines())
	}

	before := s.VisibleLines()
	beforeStatus := s.StatusLine()
	clickVisibleLink(t, s, "Web")
	wantOpenerCalls(t, recorder, []string{"https://example.com/docs"})
	wantUnchanged(t, s, before)
	wantStatusUnchanged(t, s, beforeStatus)

	before = s.VisibleLines()
	clickVisibleLink(t, s, "Broken")
	wantUnchanged(t, s, before)
	wantStatusContains(t, s, "README.md", "missing.md", "does not exist")

	before = s.VisibleLines()
	clickVisibleLink(t, s, "Bad")
	wantUnchanged(t, s, before)
	wantStatusContains(t, s, "README.md", "unsupported link destination")
	pressKeys(t, s, "h")
	wantUnchanged(t, s, before)
}

func TestHTMLImagesFollowMarkdownRules(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "pic.png"), "img\n")
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.png")
	writeFile(t, secret, "secret\n")
	imageSymlink(t, secret, filepath.Join(dir, "escape.png"))

	content := strings.Join([]string{
		`<img src="pic.png" alt="Diagram">`,
		"",
		`<img src="missing.png" alt="Gone">`,
		"",
		`<img src="https://example.com/a.png">`,
		"",
		`<img src="escape.png" alt="Outside">`,
		"",
		`<a href="https://example.com"><img src="badge.svg" alt="CI"></a>`,
	}, "\n")
	recorder := &openerRecorder{}
	s := newHTMLSession(dir, "README.md", content, 200, 20)
	s.SetMaxWidth(0)
	s.SetExternalOpener(recorder.open)

	for _, want := range []string{
		"[image: Diagram]",
		"[image unavailable: Gone]",
		"[image: a.png]",
		"[image: Outside]",
		"[image: CI]",
	} {
		imageWantTextContains(t, s, want)
	}

	before := s.VisibleLines()
	clickVisibleLink(t, s, "[image unavailable: Gone]")
	wantOpenerCalls(t, recorder, nil)
	wantUnchanged(t, s, before)
	wantStatusContains(t, s, "README.md", "missing.png", "does not exist")

	before = s.VisibleLines()
	clickVisibleLink(t, s, "[image: Diagram]")
	wantOpenerCalls(t, recorder, []string{filepath.Join(dir, "pic.png")})
	wantUnchanged(t, s, before)

	before = s.VisibleLines()
	clickVisibleLink(t, s, "[image: a.png]")
	wantOpenerCalls(t, recorder, []string{
		filepath.Join(dir, "pic.png"),
		"https://example.com/a.png",
	})
	wantUnchanged(t, s, before)

	before = s.VisibleLines()
	clickVisibleLink(t, s, "[image: Outside]")
	wantOpenerCalls(t, recorder, []string{
		filepath.Join(dir, "pic.png"),
		"https://example.com/a.png",
	})
	wantUnchanged(t, s, before)
	wantStatusContains(t, s, "escape.png")

	before = s.VisibleLines()
	clickVisibleLink(t, s, "[image: CI]")
	wantOpenerCalls(t, recorder, []string{
		filepath.Join(dir, "pic.png"),
		"https://example.com/a.png",
		"https://example.com",
	})
	wantUnchanged(t, s, before)
}

func TestHTMLStyleScriptsSanitized(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "ok.png"), "img\n")
	content := "<style>body { color: red; }</style><p style=\"color:blue\">Safe</p><script>alert('xss')</script>\n\n" +
		"Inline <script>evil()</script> and <style>.a{}</style> text.\n\n" +
		"<a href=\"&#27;[31mhttps://example.com\">&#27;[31mEscaped</a> " +
		"<img src=\"ok.png\" alt=\"&#x1b;]52;c;abc&#x07;Label\">\n\n" +
		`<strong><script>var s = "</strong>"; leakedScript()</script></strong> ` +
		`<em><style>/*</em>*/ .leaked{color:red}</style></em> After.` + "\n\n"
	recorder := &openerRecorder{}
	s := newHTMLSession(dir, "README.md", content, 200, 20)
	s.SetMaxWidth(0)
	s.SetExternalOpener(recorder.open)

	got := imagePlainText(t, s)
	for _, want := range []string{"Safe", "Inline", "text.", "Escaped", "[image: Label]", "After."} {
		if !strings.Contains(got, want) {
			t.Errorf("VisibleLines() = %q, want readable substring %q", got, want)
		}
	}
	for _, forbidden := range []string{
		"color: red", "color:blue", "alert", "evil", "xss", "leakedScript", ".leaked",
		"\x1b", "\x07", "&#", "<style", "<script", "<p", "<a", "<img",
	} {
		if strings.Contains(got, forbidden) {
			t.Errorf("VisibleLines() = %q, contains forbidden content %q", got, forbidden)
		}
	}

	before := s.VisibleLines()
	clickVisibleLink(t, s, "Escaped")
	wantUnchanged(t, s, before)
	wantOpenerCalls(t, recorder, []string{"https://example.com"})
	status := s.StatusLine()
	if strings.ContainsAny(status, "\x1b\x07\r\n") {
		t.Errorf("StatusLine() = %q, contains terminal control", status)
	}
}
