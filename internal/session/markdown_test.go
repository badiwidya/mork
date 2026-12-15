package session_test

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/badiwidya/mdr/internal/session"
)

func visibleLines(t *testing.T, content string, width int) []string {
	t.Helper()

	return session.New([]byte(content), width, 20).VisibleLines()
}

func joinedLines(t *testing.T, content string, width int) string {
	t.Helper()

	return strings.Join(visibleLines(t, content, width), " ")
}

func TestMarkdownHeadingLevelsDistinct(t *testing.T) {
	t.Parallel()

	got := visibleLines(t, "# H1\n\n## H2\n\n### H3\n\n#### H4\n\n##### H5\n\n###### H6\n", 40)
	want := []string{
		"\x1b[1;4;36mH1\x1b[0m", "",
		"\x1b[1;34mH2\x1b[0m", "",
		"\x1b[1;32mH3\x1b[0m", "",
		"\x1b[1;33mH4\x1b[0m", "",
		"\x1b[1;35mH5\x1b[0m", "",
		"\x1b[1;2mH6\x1b[0m",
	}
	if !slices.Equal(got, want) {
		t.Errorf("VisibleLines() = %q, want %q", got, want)
	}
	for _, line := range got {
		if strings.Contains(line, "#") {
			t.Errorf("heading line %q contains raw #", line)
		}
	}
}

func TestMarkdownParagraphsAndBreaks(t *testing.T) {
	t.Parallel()

	got := visibleLines(t, "First line\ncontinues here.\n\nSecond paragraph.\n", 40)
	want := []string{"First line continues here.", "", "Second paragraph."}
	if !slices.Equal(got, want) {
		t.Errorf("VisibleLines() = %q, want %q", got, want)
	}
	for _, line := range got {
		if strings.Contains(line, "\x1b") {
			t.Errorf("plain prose line %q contains escape", line)
		}
	}
}

func TestMarkdownBlockquotesAndNested(t *testing.T) {
	t.Parallel()

	prefix := "\x1b[2m│ \x1b[0m"
	got := visibleLines(t, "> Outer quote\n>\n> > Inner quote\n", 40)
	want := []string{prefix + "Outer quote", "", prefix + prefix + "Inner quote"}
	if !slices.Equal(got, want) {
		t.Errorf("VisibleLines() = %q, want %q", got, want)
	}
}

func TestMarkdownSeparator(t *testing.T) {
	t.Parallel()

	got := visibleLines(t, "Above\n\n---\n\nBelow\n", 10)
	want := []string{"Above", "", "\x1b[2m" + strings.Repeat("─", 10) + "\x1b[0m", "", "Below"}
	if !slices.Equal(got, want) {
		t.Errorf("VisibleLines() = %q, want %q", got, want)
	}
}

func TestMarkdownInlineStyles(t *testing.T) {
	t.Parallel()

	got := joinedLines(t, "Normal *em* **strong** ~~gone~~ `code` _**both**_.\n", 80)
	for _, want := range []string{
		"Normal ",
		"\x1b[3mem\x1b[0m",
		"\x1b[1mstrong\x1b[0m",
		"\x1b[9mgone\x1b[0m",
		"\x1b[33mcode\x1b[0m",
		"\x1b[1;3mboth\x1b[0m",
		".",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("VisibleLines() = %q, want substring %q", got, want)
		}
	}
	for _, delim := range []string{"*", "~", "`"} {
		if strings.Contains(got, delim) {
			t.Errorf("VisibleLines() = %q, contains raw delimiter %q", got, delim)
		}
	}
}

func TestMarkdownCodeSpanLiteral(t *testing.T) {
	t.Parallel()

	got := joinedLines(t, "Use `*not italic*` and `&amp;` literally.\n", 80)
	for _, want := range []string{
		"\x1b[33m*not italic*\x1b[0m",
		"\x1b[33m&amp;\x1b[0m",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("VisibleLines() = %q, want substring %q", got, want)
		}
	}
}

func TestMarkdownNamedLinkHidesDest(t *testing.T) {
	t.Parallel()

	got := joinedLines(t, "Read [the guide](docs/secret-target.md) now.\n", 80)
	for _, want := range []string{"Read ", "\x1b[4;36mthe guide\x1b[0m", " now."} {
		if !strings.Contains(got, want) {
			t.Errorf("VisibleLines() = %q, want substring %q", got, want)
		}
	}
	if strings.Contains(got, "docs/secret-target.md") {
		t.Errorf("VisibleLines() = %q, exposes hidden destination", got)
	}
}

func TestMarkdownReferenceLinkHidesDest(t *testing.T) {
	t.Parallel()

	got := visibleLines(t, "See [API][api-ref].\n\n[api-ref]: https://hidden.example/api\n", 80)
	want := []string{"See \x1b[4;36mAPI\x1b[0m."}
	if !slices.Equal(got, want) {
		t.Errorf("VisibleLines() = %q, want %q", got, want)
	}
	if strings.Contains(strings.Join(got, "\n"), "https://hidden.example/api") {
		t.Errorf("VisibleLines() = %q, exposes reference destination", got)
	}
}

func TestMarkdownAutolinksAndBareURLs(t *testing.T) {
	t.Parallel()

	got := joinedLines(t, "Visit <https://example.com> or https://gfm.example/path and <dev@example.com>.\n", 80)
	for _, want := range []string{
		"\x1b[4;36mhttps://example.com\x1b[0m",
		"\x1b[4;36mhttps://gfm.example/path\x1b[0m",
		"\x1b[4;36mdev@example.com\x1b[0m",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("VisibleLines() = %q, want substring %q", got, want)
		}
	}
	if strings.Contains(got, "<https://") || strings.Contains(got, "<dev@") {
		t.Errorf("VisibleLines() = %q, contains angle brackets around autolink", got)
	}
}

func TestMarkdownParagraphWordWrap(t *testing.T) {
	t.Parallel()

	got := visibleLines(t, "one two three four five", 10)
	want := []string{"one two", "three four", "five"}
	if !slices.Equal(got, want) {
		t.Errorf("VisibleLines() = %q, want %q", got, want)
	}
}

func TestMarkdownHeadingWordWrap(t *testing.T) {
	t.Parallel()

	got := visibleLines(t, "## Alpha Beta Gamma Delta", 12)
	want := []string{"\x1b[1;34mAlpha Beta\x1b[0m", "\x1b[1;34mGamma Delta\x1b[0m"}
	if !slices.Equal(got, want) {
		t.Errorf("VisibleLines() = %q, want %q", got, want)
	}
}

func TestMarkdownStyledSpanPunctuation(t *testing.T) {
	t.Parallel()

	// Width 9: "docs" alone would fit after "Read ", but "docs." together
	// does not, so the cluster must move as one word to the next line.
	got := visibleLines(t, "Read [docs](a.md).", 9)
	want := []string{"Read", "\x1b[4;36mdocs\x1b[0m."}
	if !slices.Equal(got, want) {
		t.Errorf("VisibleLines() = %q, want %q", got, want)
	}
}

func TestMarkdownOversizedWordWraps(t *testing.T) {
	t.Parallel()

	got := visibleLines(t, "hi superlongword end", 6)
	want := []string{"hi", "superl", "ongwor", "d end"}
	if !slices.Equal(got, want) {
		t.Errorf("VisibleLines() = %q, want %q", got, want)
	}
}

func TestMarkdownNarrowBlockquoteWrap(t *testing.T) {
	t.Parallel()

	prefix := "\x1b[2m│ \x1b[0m"
	got := visibleLines(t, "> > hello world", 8)
	want := []string{
		prefix + prefix + "hell",
		prefix + prefix + "o",
		prefix + prefix + "worl",
		prefix + prefix + "d",
	}
	if !slices.Equal(got, want) {
		t.Errorf("width=8 VisibleLines() = %q, want %q", got, want)
	}

	got = visibleLines(t, "> > hello world", 2)
	want = []string{"he", "ll", "o", "wo", "rl", "d"}
	if !slices.Equal(got, want) {
		t.Errorf("width=2 VisibleLines() = %q, want %q", got, want)
	}
	for _, line := range got {
		if n := utf8.RuneCountInString(line); n > 2 {
			t.Errorf("width=2 line %q has %d runes, want <= 2", line, n)
		}
	}
}

func TestMarkdownUnfinishedMarkupReadable(t *testing.T) {
	t.Parallel()

	got := joinedLines(t, "Start *unfinished italic and **unfinished bold and `unfinished code and [unfinished link(url", 60)
	for _, want := range []string{
		"Start", "*unfinished", "italic", "**unfinished", "bold",
		"`unfinished", "code", "[unfinished", "link(url",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("VisibleLines() = %q, want substring %q", got, want)
		}
	}
}

func TestMarkdownUnclosedCodeFenceReadable(t *testing.T) {
	t.Parallel()

	got := joinedLines(t, "Intro\n\n```go\nfmt.Println(\"hi\")\n", 60)
	for _, want := range []string{"Intro", "fmt.Println(\"hi\")"} {
		if !strings.Contains(got, want) {
			t.Errorf("VisibleLines() = %q, want substring %q", got, want)
		}
	}
}

func TestMarkdownUnfamiliarSyntaxRetained(t *testing.T) {
	t.Parallel()

	got := joinedLines(t, "Math: $$x^2 + y^2$$ and :::note custom ::: and <span>kept</span>\n\n| A | B |\n| - | - |\n| 1 | 2 |\n", 60)
	for _, want := range []string{
		"$$x^2", "y^2$$", ":::note", "custom", ":::",
		"<span>kept</span>", "| A | B |", "| - | - |", "| 1 | 2 |",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("VisibleLines() = %q, want substring %q", got, want)
		}
	}
}

func TestMarkdownEntityEscapeSanitized(t *testing.T) {
	t.Parallel()

	got := joinedLines(t, "Safe &#27;[2J and &#x1b;]0;pwn&#7; end\n", 60)
	for _, want := range []string{"Safe ", " end"} {
		if !strings.Contains(got, want) {
			t.Errorf("VisibleLines() = %q, want substring %q", got, want)
		}
	}
	if strings.ContainsAny(got, "\x1b\x07") {
		t.Errorf("VisibleLines() = %q, contains escape or bell from numeric entity", got)
	}
}
