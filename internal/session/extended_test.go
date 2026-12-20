package session_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/badiwidya/mork/internal/config"
	"github.com/badiwidya/mork/internal/session"
)

func TestExtendedFootnotes(t *testing.T) {
	t.Parallel()

	content := "Claim one[^a] and two[^b].\n\n" +
		"[^a]: First note with [link](guide.md).\n" +
		"[^b]: Second note\n\n    Continuation paragraph.\n"
	lines := visibleLines(t, content, 60)
	got := strings.Join(lines, "\n")
	for _, want := range []string{
		"Claim one\x1b[2m[1]\x1b[0m and two\x1b[2m[2]\x1b[0m.\n",
		"─\x1b[0m\n\n\x1b[2m[1] \x1b[0mFirst note with \x1b[4;36mlink\x1b[0m.",
		"\x1b[2m[2] \x1b[0mSecond note\n\n    Continuation paragraph.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("VisibleLines() = %q, want substring %q", lines, want)
		}
	}
	if strings.Contains(got, "[^") || strings.Contains(got, "↩") {
		t.Errorf("VisibleLines() = %q, want numbered notes without backlinks", lines)
	}
}

func TestExtendedFootnoteEndingWithCode(t *testing.T) {
	t.Parallel()

	content := "Ref[^code].\n\n[^code]: Note:\n\n    ```go\n    x := 1\n    ```\n"
	lines := sanitizedLines(visibleLines(t, content, 40))
	got := strings.Join(lines, "\n")
	for _, want := range []string{"Ref[1].", "[1] Note:", "x := 1"} {
		if !strings.Contains(got, want) {
			t.Errorf("VisibleLines() = %q, want substring %q", lines, want)
		}
	}
	if strings.Contains(got, "↩") {
		t.Errorf("VisibleLines() = %q, want no backlink", lines)
	}
}

func TestExtendedGitHubAlerts(t *testing.T) {
	t.Parallel()

	alerts := []struct {
		title                 string
		terminal, light, dark string
	}{
		{title: "NOTE", terminal: "34", light: "38;2;9;105;218", dark: "38;2;97;175;239"},
		{title: "TIP", terminal: "32", light: "38;2;26;127;55", dark: "38;2;152;195;121"},
		{title: "IMPORTANT", terminal: "35", light: "38;2;130;80;223", dark: "38;2;198;120;221"},
		{title: "WARNING", terminal: "33", light: "38;2;154;103;0", dark: "38;2;229;192;123"},
		{title: "CAUTION", terminal: "31", light: "38;2;207;34;46", dark: "38;2;224;108;117"},
	}
	for _, alert := range alerts {
		t.Run(alert.title, func(t *testing.T) {
			t.Parallel()

			themes := []struct {
				theme          config.Theme
				surface, color string
			}{
				{theme: config.ThemeTerminal, color: alert.terminal},
				{theme: config.ThemeLight, surface: "48;2;250;250;248;", color: alert.light},
				{theme: config.ThemeDark, surface: "48;2;24;26;31;", color: alert.dark},
			}
			for _, theme := range themes {
				input := "> [!" + strings.ToLower(alert.title) + "]\n> Do **not** skip checks.\n"
				s := session.New([]byte(input), 40, 20)
				s.SetTheme(theme.theme)
				lines := s.VisibleLines()
				want := []string{"│ " + alert.title, "│ Do not skip checks."}
				got := sanitizedLines(lines)
				for i := range got {
					got[i] = strings.TrimRight(got[i], " ")
				}
				if !slices.Equal(got, want) {
					t.Fatalf("theme %v: VisibleLines() = %q, want %q", theme.theme, got, want)
				}
				bar := "\x1b[" + theme.surface + theme.color + "m│ "
				title := "\x1b[" + theme.surface + "1;" + theme.color + "m" + alert.title
				if !strings.Contains(lines[0], bar) || !strings.Contains(lines[0], title) ||
					!strings.Contains(lines[1], bar) {
					t.Errorf("theme %v: VisibleLines() = %q, want colored bars and bold title", theme.theme, lines)
				}
				if theme.theme == config.ThemeTerminal && !strings.Contains(lines[1], "\x1b[1mnot\x1b[0m") {
					t.Errorf("VisibleLines() = %q, want bold body text", lines)
				}
			}
		})
	}
}

func TestExtendedAlertBodyBlocks(t *testing.T) {
	t.Parallel()

	content := "> [!WARNING]\n>\n> Read the [guide](guide.md).\n>\n" +
		"> - Check first\n>\n> ```sh\n> run checks\n> ```\n>\n> > Nested quote\n"
	lines := visibleLines(t, content, 40)
	got := strings.Join(lines, "\n")
	bar := "\x1b[33m│ \x1b[0m"
	for _, want := range []string{
		bar + "Read the \x1b[4;36mguide\x1b[0m.",
		bar + "\x1b[2m• \x1b[0mCheck first",
		bar + "\x1b[2m│ \x1b[0mNested quote",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("VisibleLines() = %q, want substring %q", lines, want)
		}
	}
	for _, line := range lines {
		if strings.Contains(stripANSI(line), "run checks") && strings.HasPrefix(line, bar) {
			return
		}
	}
	t.Errorf("VisibleLines() = %q, want code under the alert bar", lines)
}

func TestExtendedNestedAlerts(t *testing.T) {
	t.Parallel()

	content := "> [!WARNING]\n> Outer message.\n>\n> > [!TIP]\n> > Inner message.\n>\n> Back outside.\n"
	got := visibleLines(t, content, 40)
	outer := "\x1b[33m│ \x1b[0m"
	inner := "\x1b[32m│ \x1b[0m"
	want := []string{
		outer + "\x1b[1;33mWARNING\x1b[0m",
		outer + "Outer message.",
		"",
		outer + inner + "\x1b[1;32mTIP\x1b[0m",
		outer + inner + "Inner message.",
		"",
		outer + "Back outside.",
	}
	if !slices.Equal(got, want) {
		t.Errorf("VisibleLines() = %q, want %q", got, want)
	}

	narrow := session.New([]byte(content), 4, 100).VisibleLines()
	if !slices.Contains(narrow, inner+"\x1b[1;32mTI\x1b[0m") {
		t.Errorf("VisibleLines() = %q, want the inner alert bar on the wrapped TIP title", narrow)
	}
}

func TestExtendedAlertMarkerFallbackAndNarrowPane(t *testing.T) {
	t.Parallel()

	for _, marker := range []string{"[!UNKNOWN]", "[!NOTE] inline text"} {
		got := visibleLines(t, "> "+marker+"\n> Still a quote.\n", 40)
		want := []string{"\x1b[2m│ \x1b[0m" + marker + " Still a quote."}
		if !slices.Equal(got, want) {
			t.Errorf("VisibleLines() = %q, want %q", got, want)
		}
	}
	lines := visibleLines(t, "> [!NOTE]\n> Read this.\n", 2)
	if !strings.Contains(strings.Join(sanitizedLines(lines), ""), "NOTE") {
		t.Errorf("VisibleLines() = %q, want wrapped title", lines)
	}
	for _, line := range lines {
		if prefVisualWidth(line) > 2 {
			t.Errorf("VisibleLines() line %q exceeds pane width 2", line)
		}
	}
}

func TestExtendedYAMLFrontMatter(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, input string
		want        []string
	}{
		{
			name:  "mapping and nested sequence",
			input: "---\ntitle: Secret Meta\ntags:\n  - go\n  - tui\n---\n\n# Heading\n\nBody.\n",
			want:  []string{"Heading", "", "Body."},
		},
		{
			name:  "BOM and alternate terminator",
			input: "\uFEFF---\nauthor: Alice\n...\nHello.\n",
			want:  []string{"Hello."},
		},
		{
			name:  "quoted key containing a colon",
			input: "---\n\"display:title\": Hidden Metadata\n---\nBody.\n",
			want:  []string{"Body."},
		},
		{name: "empty", input: "---\n---\nAfter.\n", want: []string{"After."}},
		{name: "metadata only", input: "---\ntitle: Only\n---\n"},
		{
			name:  "unclosed thematic break",
			input: "---\n\n# Heading\n",
			want:  []string{strings.Repeat("─", 40), "", "Heading"},
		},
		{
			name:  "thematic breaks around Markdown",
			input: "---\n\n# Heading\n\n---\n",
			want:  []string{strings.Repeat("─", 40), "", "Heading", "", strings.Repeat("─", 40)},
		},
		{
			name:  "middle of document",
			input: "Intro\n\n---\ntitle: Not Front Matter\n---\n",
			want:  []string{"Intro", "", strings.Repeat("─", 40), "", "title: Not Front Matter"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			lines := visibleLines(t, tc.input, 40)
			if tc.want == nil && lines != nil {
				t.Fatalf("VisibleLines() = %q, want nil", lines)
			}
			if got := sanitizedLines(lines); !slices.Equal(got, tc.want) {
				t.Errorf("VisibleLines() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestExtendedMathAndUnsupportedSyntax(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, input string
		want        []string
	}{
		{
			name:  "inline delimiters escapes and underscores",
			input: "Formula $a_1 + a_2 = \\{x\\}$ and $$x_i * y_j$$ end.\n",
			want:  []string{"Formula $a_1 + a_2 = \\{x\\}$ and $$x_i * y_j$$ end."},
		},
		{
			name:  "inline math across source lines",
			input: "Formula $a_1 + \n\\{b_2\\}$ and *prose*.\n",
			want:  []string{"Formula $a_1 + \\{b_2\\}$ and \x1b[3mprose\x1b[0m."},
		},
		{
			name:  "display math opening with content",
			input: "$$a_1 +\n\\{b_2\\}$$\n",
			want:  []string{"$$a_1 +", "\\{b_2\\}$$"},
		},
		{
			name:  "display math inside a quote keeps quote prefixes outside the expression",
			input: "> Formula $$a_1 +\n> \\{b_2\\}$$ and **prose**.\n",
			want: []string{
				"\x1b[2m│ \x1b[0mFormula $$a_1 +",
				"\x1b[2m│ \x1b[0m\\{b_2\\}$$ and \x1b[1mprose\x1b[0m.",
			},
		},
		{
			name:  "unmatched delimiter leaves following Markdown intact",
			input: "Formula $a_1 +\n*prose* remains.\n\nNext paragraph $b_2$.\n",
			want:  []string{"Formula $a_1 + \x1b[3mprose\x1b[0m remains.", "", "Next paragraph $b_2$."},
		},
		{
			name:  "unmatched double delimiter cannot become a single delimiter",
			input: "$$a +\n*b* foo$ end\n",
			want:  []string{"$$a + \x1b[3mb\x1b[0m foo$ end"},
		},
		{
			name:  "currency with a dollar in a code span on the next line",
			input: "Cost $5 **today**\nUse `$HOME` next.\n",
			want:  []string{"Cost $5 \x1b[1mtoday\x1b[0m Use \x1b[33m$HOME\x1b[0m next."},
		},
		{
			name:  "currency with a dollar at the end of inline code",
			input: "Cost $5 **today**\nUse `foo$ bar` next.\n",
			want:  []string{"Cost $5 \x1b[1mtoday\x1b[0m Use \x1b[33mfoo$ bar\x1b[0m next."},
		},
		{
			name:  "currency with a dollar in a link destination on the next line",
			input: "Cost $5 **today**\nSee [guide]($HOME).\n",
			want:  []string{"Cost $5 \x1b[1mtoday\x1b[0m See \x1b[4;36mguide\x1b[0m."},
		},
		{
			name:  "unmatched double delimiter before code on the next line",
			input: "$$a **bold**\nTry `echo $$` next.\n",
			want:  []string{"$$a \x1b[1mbold\x1b[0m Try \x1b[33mecho $$\x1b[0m next."},
		},
		{
			name:  "unmatched double delimiter before link on the next line",
			input: "$$a **bold**\nTry [docs](example.com/$$) next.\n",
			want:  []string{"$$a \x1b[1mbold\x1b[0m Try \x1b[4;36mdocs\x1b[0m next."},
		},
		{
			name:  "currency before math on the next line",
			input: "Cost $5 **today**\nRead ($x_1 + \\{n\\}$).\n",
			want:  []string{"Cost $5 \x1b[1mtoday\x1b[0m Read ($x_1 + \\{n\\}$)."},
		},
		{
			name:  "currency before a math command on the next line",
			input: "Cost $5 **today**\nRead ($\\alpha + \\{n\\}$).\n",
			want:  []string{"Cost $5 \x1b[1mtoday\x1b[0m Read ($\\alpha + \\{n\\}$)."},
		},
		{
			name:  "same-line display opener and standalone closer",
			input: "$$a +\n*b* + \\{c\\}\n$$\n**Below**\n",
			want:  []string{"$$a +", "*b* + \\{c\\}", "$$", "\x1b[1mBelow\x1b[0m"},
		},
		{
			name:  "adjacent displays with standalone closers",
			input: "$$a +\n*b* foo\n$$\n$$b +\n*c* foo\n$$  \n**fine**\n",
			want:  []string{"$$a +", "*b* foo", "$$", "$$b +", "*c* foo", "$$", "\x1b[1mfine\x1b[0m"},
		},
		{
			name:  "closed fence followed by Markdown",
			input: "Above\n$$\n\\sum_{i=1}^{n} x_i\n\n  a * b * c\n$$\n**Below**\n",
			want:  []string{"Above", "", "$$", "\\sum_{i=1}^{n} x_i", "", "  a * b * c", "$$", "", "\x1b[1mBelow\x1b[0m"},
		},
		{
			name:  "unclosed display",
			input: "$$\na_1 + b_2\n",
			want:  []string{"$$", "a_1 + b_2"},
		},
		{
			name:  "currency leaves prose styles intact",
			input: "Costs $5 and $10 with *italic* text. Compare $5* each*$10.\n",
			want:  []string{"Costs $5 and $10 with \x1b[3mitalic\x1b[0m text. Compare $5* each*$10."},
		},
		{
			name:  "backticks keep their code styling",
			input: "Run `$HOME` now with `$a_1$`.\n",
			want:  []string{"Run \x1b[33m$HOME\x1b[0m now with \x1b[33m$a_1$\x1b[0m."},
		},
		{
			name:  "unsupported container and definition list",
			input: ":::custom\nTerm\n: Definition\n:::\n",
			want:  []string{":::custom Term : Definition :::"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := visibleLines(t, tc.input, 80); !slices.Equal(got, tc.want) {
				t.Errorf("VisibleLines() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestExtendedAlertMarkerWithReferenceDefinition(t *testing.T) {
	t.Parallel()

	input := "> [!NOTE]\n> [Read this][guide].\n\n[!NOTE]: ignored.md\n[guide]: guide.md\n"
	got := visibleLines(t, input, 40)
	want := []string{
		"\x1b[34m│ \x1b[0m\x1b[1;34mNOTE\x1b[0m",
		"\x1b[34m│ \x1b[0m\x1b[4;36mRead this\x1b[0m.",
	}
	if !slices.Equal(got, want) {
		t.Errorf("VisibleLines() = %q, want %q", got, want)
	}
}

func TestExtendedFootnoteMarkerFitsNarrowPane(t *testing.T) {
	t.Parallel()

	content := "Ref[^note].\n\n[^note]: Note body.\n"
	lines := sanitizedLines(visibleLines(t, content, 4))
	rule := slices.Index(lines, "────")
	if rule < 0 {
		t.Fatalf("VisibleLines() = %q, want a separator before the notes", lines)
	}
	notes := lines[rule+1:]
	if !slices.Contains(notes, "[1]") || !strings.Contains(strings.Join(notes, " "), "Note body") {
		t.Errorf("VisibleLines() = %q, want a numbered note after the separator", lines)
	}
	for _, line := range lines {
		if prefVisualWidth(line) > 4 {
			t.Errorf("VisibleLines() line %q exceeds pane width 4", line)
		}
	}
}
