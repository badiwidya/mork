package session_test

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rivo/uniseg"

	"github.com/badiwidya/mork/internal/config"
	"github.com/badiwidya/mork/internal/session"
)

func wantPlainTopContains(t *testing.T, s *session.Session, want string) {
	t.Helper()
	if top := stripANSI(topLine(t, s)); !strings.Contains(top, want) {
		t.Errorf("plain top line = %q, want containing %q (raw %q)", top, want, topLine(t, s))
	}
}

func typeSearch(t *testing.T, s *session.Session, query string) {
	t.Helper()
	pressKeys(t, s, "/")
	for _, r := range query {
		pressKeys(t, s, string(r))
	}
}

func TestSearchIncrementalMatchesOffScreenAndQIsLiteral(t *testing.T) {
	t.Parallel()

	doc := strings.Join([]string{
		"Intro line one",
		"Intro line two",
		"Intro line three",
		"Intro line four",
		"Intro line five",
		"Find the quiet quail here",
		"Trailing line",
	}, "\n\n")
	s := session.New([]byte(doc), 40, 4)

	if s.HandleKey("/") {
		t.Fatal("HandleKey(/) quit = true, want false")
	}
	wantStatusContains(t, s, "/")

	for _, ch := range []string{"q", "u", "i", "e", "t", " ", "q", "u", "a", "i", "l"} {
		if s.HandleKey(ch) {
			t.Fatalf("HandleKey(%q) while searching quit = true, want false", ch)
		}
	}

	wantStatusContains(t, s, "/quiet quail", "1/1")
	got := stripANSI(joinedVisible(s))
	if !strings.Contains(got, "quiet quail") {
		t.Fatalf("VisibleLines() = %q, want off-screen match revealed", got)
	}
	if !strings.Contains(joinedVisible(s), "\x1b[") {
		t.Errorf("VisibleLines() = %q, want match highlighted with ANSI styling", joinedVisible(s))
	}
}

func TestSearchMatchesAcrossSoftWraps(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("alpha beta gamma delta"), 10, 6)

	typeSearch(t, s, "beta gamma")
	lines := s.VisibleLines()
	if len(lines) < 2 {
		t.Fatalf("VisibleLines() = %q, want wrapped lines", lines)
	}
	if !strings.Contains(lines[0], "\x1b[1;43;30mbeta\x1b[0m") {
		t.Errorf("line 0 = %q, want highlighted fragment for beta", lines[0])
	}
	if !strings.Contains(lines[1], "\x1b[1;43;30mgamma\x1b[0m") {
		t.Errorf("line 1 = %q, want highlighted fragment for gamma", lines[1])
	}

	s.Resize(40, 6)
	wantStatusContains(t, s, "/beta gamma", "1/1")
}

func TestSearchCodeBlockSoftWrapAndBorderExclusion(t *testing.T) {
	t.Parallel()

	doc := "```go\nlongCommandArgOne longCommandArgTwo\n```"
	s := session.New([]byte(doc), 22, 8)

	typeSearch(t, s, "ArgOne longCommandArgTwo")
	wantStatusContains(t, s, "1/1")
	lines := s.VisibleLines()
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "↳") {
		t.Fatalf("VisibleLines() = %q, want wrapped code continuation marker", joined)
	}
	if !strings.Contains(joined, "\x1b[1;43;30mArgOne") {
		t.Errorf("VisibleLines() = %q, want first wrapped fragment highlighted", joined)
	}
	if !strings.Contains(joined, "ArgTwo\x1b[0m") {
		t.Errorf("VisibleLines() = %q, want second wrapped fragment highlighted", joined)
	}

	pressKeys(t, s, "esc")
	typeSearch(t, s, "↳")
	wantStatusContains(t, s, "0/0")
}

func TestSearchTablesTabularAndVertical(t *testing.T) {
	t.Parallel()

	doc := strings.Join([]string{
		"| Col | Value |",
		"| --- | --- |",
		"| alpha beta | one two |",
		"| gamma | three |",
	}, "\n")

	t.Run("tabular cell wrap matches and cross-column does not", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte(doc), 20, 12)
		if got := joinedVisible(s); !strings.Contains(got, "│") {
			t.Fatalf("VisibleLines() = %q, want tabular layout with vertical borders", got)
		}
		typeSearch(t, s, "alpha beta")
		wantStatusContains(t, s, "1/1")

		pressKeys(t, s, "esc")
		typeSearch(t, s, "beta one")
		wantStatusContains(t, s, "0/0")

		pressKeys(t, s, "esc")
		typeSearch(t, s, "│")
		wantStatusContains(t, s, "0/0")
	})

	t.Run("vertical table matches field label and wrapped value", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte(doc), 12, 12)
		if got := joinedVisible(s); strings.Contains(got, "│") {
			t.Fatalf("VisibleLines() = %q, want vertical layout without tabular borders", got)
		}
		typeSearch(t, s, "Value: one two")
		wantStatusContains(t, s, "1/1")

		pressKeys(t, s, "esc")
		typeSearch(t, s, "───")
		wantStatusContains(t, s, "0/0")
	})
}

func TestSearchExcludesDelimitersBordersAndHiddenDestinations(t *testing.T) {
	t.Parallel()

	doc := strings.Join([]string{
		"# Heading",
		"",
		"Visit [docs](https://hidden.example/secret-slug) now.",
		"",
		"This is **bold** and *italic* and `code` text.",
		"",
		"---",
		"",
		"> quoted words",
		"",
		"| Col | Val |",
		"| --- | --- |",
		"| one | two |",
		"",
		"```go",
		"fmt.Println(\"hi\")",
		"```",
	}, "\n")

	excluded := []string{
		"hidden.example",
		"secret-slug",
		"**",
		"###",
		"---",
		"───",
		"│",
		"┌",
		"└",
		"```",
		"`code`",
		"> ",
	}
	for _, query := range excluded {
		t.Run("excludes "+query, func(t *testing.T) {
			t.Parallel()

			s := session.New([]byte(doc), 50, 20)
			typeSearch(t, s, query)
			wantStatusContains(t, s, "0/0")
		})
	}

	s := session.New([]byte(doc), 50, 20)
	typeSearch(t, s, "docs")
	wantStatusContains(t, s, "1/1")
	if !strings.Contains(stripANSI(joinedVisible(s)), "docs") {
		t.Errorf("VisibleLines() = %q, want link label docs", joinedVisible(s))
	}
}

func TestSearchSmartCaseAndLiteralPunctuation(t *testing.T) {
	t.Parallel()

	doc := "foo.bar FOO.BAR Foo.Bar fooxbar [a+b]*? café CAFÉ Café"

	tests := []struct {
		name      string
		query     string
		wantCount string
	}{
		{name: "lowercase ignores case", query: "foo.bar", wantCount: "1/3"},
		{name: "uppercase matches exact case", query: "Foo.Bar", wantCount: "1/1"},
		{name: "dot is literal not regex wildcard", query: "foo.b", wantCount: "1/3"},
		{name: "regex metacharacters are literal", query: "[a+b]*?", wantCount: "1/1"},
		{name: "unicode lowercase ignores case", query: "café", wantCount: "1/3"},
		{name: "unicode uppercase matches exact case", query: "Café", wantCount: "1/1"},
		{name: "missing punctuation matches nothing", query: "foo?bar", wantCount: "0/0"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := session.New([]byte(doc), 80, 6)
			typeSearch(t, s, tt.query)
			wantStatusContains(t, s, tt.wantCount)
		})
	}
}

func TestSearchConfirmCycleAndWrap(t *testing.T) {
	t.Parallel()

	doc := strings.Join([]string{
		"mark one",
		"spacer a",
		"spacer b",
		"spacer c",
		"mark two",
		"spacer d",
		"spacer e",
		"spacer f",
		"mark three",
	}, "\n\n")
	s := session.New([]byte(doc), 40, 3)

	typeSearch(t, s, "mark")
	pressKeys(t, s, "enter")
	wantStatusContains(t, s, "/mark", "1/3")
	wantPlainTopContains(t, s, "mark one")

	pressKeys(t, s, "n")
	wantStatusContains(t, s, "2/3")
	wantPlainTopContains(t, s, "mark two")

	pressKeys(t, s, "n")
	wantStatusContains(t, s, "3/3")
	if got := stripANSI(joinedVisible(s)); !strings.Contains(got, "mark three") {
		t.Errorf("VisibleLines() = %q, want containing mark three", got)
	}

	pressKeys(t, s, "n")
	wantStatusContains(t, s, "1/3")
	wantPlainTopContains(t, s, "mark one")

	pressKeys(t, s, "N")
	wantStatusContains(t, s, "3/3")
	if got := stripANSI(joinedVisible(s)); !strings.Contains(got, "mark three") {
		t.Errorf("VisibleLines() = %q, want containing mark three", got)
	}

	pressKeys(t, s, "N")
	wantStatusContains(t, s, "2/3")
	wantPlainTopContains(t, s, "mark two")
}

func TestSearchStartsAtOrAfterCurrentPosition(t *testing.T) {
	t.Parallel()

	doc := strings.Join([]string{
		"item first",
		"gap 1",
		"gap 2",
		"middle anchor",
		"gap 3",
		"item second",
		"gap 4",
		"item third",
	}, "\n\n")
	s := session.New([]byte(doc), 40, 3)

	scrollUntilTopContains(t, s, "middle anchor")
	typeSearch(t, s, "item")
	wantStatusContains(t, s, "2/3")
	wantPlainTopContains(t, s, "item second")
}

func TestSearchEscCancelRestoresStartAndEscAfterConfirmKeepsPassage(t *testing.T) {
	t.Parallel()

	doc := strings.Join([]string{
		"Top passage",
		"Start passage",
		"spacer 1",
		"spacer 2",
		"spacer 3",
		"spacer 4",
		"Target passage",
		"End passage",
	}, "\n\n")
	s := session.New([]byte(doc), 40, 3)

	pressKeys(t, s, "j", "j")
	startLines := s.VisibleLines()
	wantPlainTopContains(t, s, "Start passage")

	typeSearch(t, s, "Target")
	wantPlainTopContains(t, s, "Target passage")

	pressKeys(t, s, "esc")
	wantUnchanged(t, s, startLines)
	if status := s.StatusLine(); strings.Contains(status, "Target") {
		t.Errorf("StatusLine() = %q, want search feedback cleared on cancel", status)
	}

	typeSearch(t, s, "Target")
	pressKeys(t, s, "enter")
	wantPlainTopContains(t, s, "Target passage")
	highlighted := s.VisibleLines()
	if !strings.Contains(joinedVisible(s), "\x1b[") {
		t.Fatalf("VisibleLines() = %q, want highlighted confirmed match", highlighted)
	}

	pressKeys(t, s, "esc")
	wantPlainTopContains(t, s, "Target passage")
	afterClear := s.VisibleLines()
	if slices.Equal(afterClear, highlighted) {
		t.Errorf("VisibleLines() = %q, want highlights cleared after Esc", afterClear)
	}
	if strings.Contains(joinedVisible(s), "\x1b[") {
		t.Errorf("VisibleLines() = %q, want no ANSI highlight after Esc", afterClear)
	}
	if status := s.StatusLine(); strings.Contains(status, "Target") {
		t.Errorf("StatusLine() = %q, want search feedback cleared after Esc", status)
	}
}

func TestSearchBackspaceAndEmptyEnter(t *testing.T) {
	t.Parallel()

	doc := strings.Join([]string{
		"Origin",
		"gap 1",
		"gap 2",
		"gap 3",
		"alpha one",
		"alpha two",
	}, "\n\n")
	s := session.New([]byte(doc), 40, 3)
	start := s.VisibleLines()

	pressKeys(t, s, "/", "enter")
	wantUnchanged(t, s, start)
	if status := s.StatusLine(); strings.Contains(status, "/") {
		t.Errorf("StatusLine() = %q, want search canceled on empty enter", status)
	}

	typeSearch(t, s, "alphz")
	wantStatusContains(t, s, "0/0")
	wantUnchanged(t, s, start)

	pressKeys(t, s, "backspace", "a")
	wantStatusContains(t, s, "/alpha", "1/2")
	wantPlainTopContains(t, s, "alpha one")

	for range 5 {
		pressKeys(t, s, "backspace")
	}
	wantUnchanged(t, s, start)
	wantStatusContains(t, s, "/")
}

func TestSearchDoesNotPolluteNavigationHistory(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	readme := strings.Join([]string{
		"README top",
		"[guide](guide.md)",
		"README tail",
	}, "\n\n")
	guide := strings.Join([]string{
		"# Guide start",
		"spacer 1",
		"spacer 2",
		"spacer 3",
		"findme one",
		"spacer 4",
		"spacer 5",
		"findme two",
		"spacer 6",
		"# Later Section",
		"later body",
	}, "\n\n")
	writeFile(t, filepath.Join(dir, "README.md"), readme)
	writeFile(t, filepath.Join(dir, "guide.md"), guide)

	s := newLinkedSession(dir, "README.md", readme, 60)
	s.Resize(60, 4)
	pressKeys(t, s, "j", "j")
	s.HandleClick(0, 0)
	wantPlainTopContains(t, s, "Guide start")

	typeSearch(t, s, "findme")
	pressKeys(t, s, "enter", "n", "N", "esc")
	wantPlainTopContains(t, s, "findme one")

	pressKeys(t, s, "t", "G", "enter", "t")
	wantPlainTopContains(t, s, "Later Section")

	pressKeys(t, s, "h")
	wantStatusContains(t, s, "guide.md")
	wantPlainTopContains(t, s, "findme one")

	pressKeys(t, s, "h")
	wantStatusContains(t, s, "README.md")
	wantPlainTopContains(t, s, "guide")

	pressKeys(t, s, "l")
	wantStatusContains(t, s, "guide.md")
	wantPlainTopContains(t, s, "findme one")

	pressKeys(t, s, "l")
	wantStatusContains(t, s, "guide.md")
	wantPlainTopContains(t, s, "Later Section")
}

func TestSearchEscCancelAfterReloadRemapsOrigin(t *testing.T) {
	t.Parallel()

	t.Run("unique starting passage is restored after insertion above", func(t *testing.T) {
		t.Parallel()

		doc := strings.Join([]string{
			"Intro paragraph",
			"Start passage unique",
			"spacer 1",
			"spacer 2",
			"spacer 3",
			"Target passage",
			"End passage",
		}, "\n\n")
		s := session.New([]byte(doc), 50, 3)

		pressKeys(t, s, "j", "j")
		wantPlainTopContains(t, s, "Start passage unique")

		typeSearch(t, s, "Target")
		wantPlainTopContains(t, s, "Target passage")

		reloaded := strings.Join([]string{
			"Inserted one",
			"Inserted two",
			"Intro paragraph",
			"Start passage unique",
			"spacer 1",
			"spacer 2",
			"spacer 3",
			"Target passage",
			"End passage",
		}, "\n\n")
		s.Reload([]byte(reloaded))
		wantPlainTopContains(t, s, "Target passage")

		pressKeys(t, s, "esc")
		wantPlainTopContains(t, s, "Start passage unique")
	})

	t.Run("ambiguous origin falls back to bounded offset", func(t *testing.T) {
		t.Parallel()

		doc := strings.Join([]string{
			"Intro paragraph",
			"Start passage",
			"spacer 1",
			"spacer 2",
			"spacer 3",
			"Target passage",
			"End passage",
		}, "\n\n")
		s := session.New([]byte(doc), 50, 3)

		pressKeys(t, s, "j", "j")
		wantPlainTopContains(t, s, "Start passage")

		typeSearch(t, s, "Target")
		wantPlainTopContains(t, s, "Target passage")

		reloaded := strings.Join([]string{
			"Start passage",
			"Line two",
			"Line three",
			"Start passage",
			"End passage",
		}, "\n\n")
		s.Reload([]byte(reloaded))
		pressKeys(t, s, "esc")
		// Original offset was 2 ("Line two"), not remapped to either duplicate block.
		wantPlainTopContains(t, s, "Line two")
	})

	t.Run("missing origin in shorter file clamps offset", func(t *testing.T) {
		t.Parallel()

		doc := strings.Join([]string{
			"Intro paragraph",
			"Start passage",
			"spacer 1",
			"spacer 2",
			"spacer 3",
			"Target passage",
			"End passage",
		}, "\n\n")
		s := session.New([]byte(doc), 50, 3)

		scrollUntilTopContains(t, s, "Target passage")
		typeSearch(t, s, "Target")

		shorter := strings.Join([]string{
			"Replacement one",
			"Replacement two",
		}, "\n\n")
		s.Reload([]byte(shorter))
		pressKeys(t, s, "esc")
		wantStatusContains(t, s, "Bot")
		if got := stripANSI(joinedVisible(s)); !strings.Contains(got, "Replacement two") {
			t.Errorf("VisibleLines() = %q, want clamped bottom page containing Replacement two", got)
		}
	})
}

func TestSearchEnforcesGraphemeBoundaries(t *testing.T) {
	t.Parallel()

	t.Run("family emoji sub-rune does not match inside cluster", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("👩‍👩‍👧‍👧"), 40, 4)
		typeSearch(t, s, "👩")
		wantStatusContains(t, s, "0/0")
	})

	t.Run("standalone grapheme matches while cluster interior is skipped", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("👩‍👩‍👧‍👧 👩"), 40, 4)
		typeSearch(t, s, "👩")
		wantStatusContains(t, s, "1/1")
		line := topLine(t, s)
		if !strings.Contains(line, "👩‍👩‍👧‍👧 \x1b[1;43;30m👩\x1b[0m") {
			t.Errorf("line = %q, want only standalone 👩 highlighted", line)
		}
	})

	t.Run("base letter does not match inside combining cluster", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("e\u0301 E\u0301 test"), 40, 4)
		typeSearch(t, s, "e")
		wantStatusContains(t, s, "1/1")
		line := topLine(t, s)
		if !strings.Contains(line, "t\x1b[1;43;30me\x1b[0mst") {
			t.Errorf("line = %q, want only standalone e in test highlighted", line)
		}

		pressKeys(t, s, "esc")
		typeSearch(t, s, "E")
		wantStatusContains(t, s, "0/0")
	})
}

func TestSearchRevealsOffscreenCodeAcrossContinuation(t *testing.T) {
	t.Parallel()

	doc := strings.Repeat("Intro\n\n", 6) + "```go\nreturn 123\n```"
	s := session.New([]byte(doc), 11, 5)
	typeSearch(t, s, "return 123")
	wantStatusContains(t, s, "1/1")

	var first, cont bool
	for _, line := range s.VisibleLines() {
		const active = "\x1b[1;43;30m"
		plain := stripANSI(line)
		first = first || strings.Contains(plain, "│ return 12") && strings.Contains(line, active)
		cont = cont || strings.Contains(plain, "│ ↳ 3") && strings.Contains(line, active)
	}
	if !first || !cont {
		t.Fatalf("want active match across both code rows, got %q", s.VisibleLines())
	}

	s.Resize(20, 5)
	wantStatusContains(t, s, "1/1")
	if got := stripANSI(joinedVisible(s)); !strings.Contains(got, "│ return 123") {
		t.Fatalf("want match on one line after resize, got %q", got)
	}
}

func TestSearchCodeBlockHighlightContrastAcrossThemes(t *testing.T) {
	t.Parallel()

	doc := "```go\nneedle := needle\n```"
	themes := []struct {
		name       string
		theme      config.Theme
		wantMatch  string
		wantActive string
	}{
		{
			name:       "terminal",
			theme:      config.ThemeTerminal,
			wantMatch:  "\x1b[1;4m",
			wantActive: "\x1b[1;43;30m",
		},
		{
			name:       "light",
			theme:      config.ThemeLight,
			wantMatch:  "\x1b[48;2;158;219;250;38;2;36;41;47m",
			wantActive: "\x1b[48;2;245;166;35;38;2;24;26;31;1m",
		},
		{
			name:       "dark",
			theme:      config.ThemeDark,
			wantMatch:  "\x1b[48;2;45;92;128;38;2;240;244;248m",
			wantActive: "\x1b[48;2;229;192;123;38;2;24;26;31;1m",
		},
	}

	for _, tt := range themes {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := session.New([]byte(doc), 40, 6)
			s.SetTheme(tt.theme)
			typeSearch(t, s, "needle")
			wantStatusContains(t, s, "1/2")

			lines := s.VisibleLines()
			if len(lines) < 2 {
				t.Fatalf("VisibleLines() = %q, want code block line", lines)
			}
			codeLine := lines[1]
			if strings.Contains(codeLine, "\x1b[7m") {
				t.Errorf("code line = %q, must not use reverse video", codeLine)
			}
			if !strings.Contains(codeLine, tt.wantActive+"needle\x1b[0m") {
				t.Errorf("code line = %q, want active match style %q", codeLine, tt.wantActive)
			}
			if !strings.Contains(codeLine, tt.wantMatch+"needle\x1b[0m") {
				t.Errorf("code line = %q, want inactive match style %q", codeLine, tt.wantMatch)
			}
			if tt.wantActive == tt.wantMatch {
				t.Errorf("theme %s uses identical active and inactive styles", tt.name)
			}
		})
	}
}

func TestSearchUnicodeWideAndCombiningHighlight(t *testing.T) {
	t.Parallel()

	doc := "日本語 e\u0301 test 日本語"
	s := session.New([]byte(doc), 40, 4)

	typeSearch(t, s, "本語")
	wantStatusContains(t, s, "1/2")
	line := topLine(t, s)
	if !strings.Contains(line, "\x1b[1;43;30m本語\x1b[0m") {
		t.Errorf("line = %q, want active highlight on first 本語", line)
	}
	if !strings.Contains(line, "\x1b[1;4m本語\x1b[0m") {
		t.Errorf("line = %q, want inactive highlight on second 本語", line)
	}
	if got := uniseg.StringWidth(stripANSI(line)); got != uniseg.StringWidth(doc) {
		t.Errorf("visual width = %d, want %d", got, uniseg.StringWidth(doc))
	}
}

func TestWheelIgnoresHelpAndSearchEntryButPreservesConfirmedHighlights(t *testing.T) {
	t.Parallel()

	s := session.New(navDocContent(10), 40, 6)
	typeSearch(t, s, "Line")
	before := s.VisibleLines()
	s.HandleWheel(0, 0, 1)
	wantUnchanged(t, s, before)
	pressKeys(t, s, "enter", "?")
	s.HandleWheel(0, 0, 1)
	pressKeys(t, s, "esc")
	wantUnchanged(t, s, before)
	s.HandleWheel(0, 0, 1)
	wantStatusContains(t, s, "/Line", "1/10")
	if got := s.VisibleLines()[1]; got != before[4] || !strings.Contains(got, "\x1b[") {
		t.Errorf("after wheel = %q, want highlighted Line 03", got)
	}
}

func TestSearchThemesReloadTOCAndHelp(t *testing.T) {
	t.Parallel()

	t.Run("dark theme restores surface background after match", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("before target after"), 40, 4)
		s.SetTheme(config.ThemeDark)
		typeSearch(t, s, "target")
		line := topLine(t, s)
		const darkBG = "48;2;24;26;31"
		wantActive := "\x1b[48;2;229;192;123;38;2;24;26;31;1mtarget\x1b[0m\x1b[" + darkBG
		if !strings.Contains(line, wantActive) {
			t.Errorf("dark line = %q, want active highlight restoring surface bg %q", line, wantActive)
		}
	})

	t.Run("reload updates matches", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("one match here"), 40, 4)
		typeSearch(t, s, "match")
		pressKeys(t, s, "enter")
		wantStatusContains(t, s, "1/1")

		s.Reload([]byte("nothing relevant left"))
		wantStatusContains(t, s, "0/0")
	})

	t.Run("help close keeps confirmed search highlights", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("hello target world"), 40, 6)
		typeSearch(t, s, "target")
		pressKeys(t, s, "enter", "?", "esc")
		wantStatusContains(t, s, "/target", "1/1")
		if !strings.Contains(topLine(t, s), "\x1b[1;43;30mtarget\x1b[0m") {
			t.Errorf("top line = %q, want highlight retained after closing help", topLine(t, s))
		}
	})

	t.Run("toc open preserves highlights without corrupting separator", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("# Heading\n\nfind target here"), 60, 6)
		typeSearch(t, s, "target")
		pressKeys(t, s, "enter", "t")
		wantStatusContains(t, s, "/target", "1/1")
		lines := s.VisibleLines()
		if len(lines) < 3 || !strings.Contains(lines[2], "\x1b[1;43;30mtarget\x1b[0m") {
			t.Errorf("lines = %q, want highlighted target in viewport beside TOC", lines)
		}
	})

	t.Run("non-printable keys ignored during search entry", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("hello world"), 40, 4)
		typeSearch(t, s, "hello")
		pressKeys(t, s, "ctrl+d", "left", "right", "up", "down", "tab", "f1", "alt+x")
		wantStatusContains(t, s, "/hello", "1/1")
	})

	t.Run("simple fold matches Greek final sigma", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("Σigma σigma ςigma"), 40, 4)
		typeSearch(t, s, "ςigma")
		wantStatusContains(t, s, "1/3")
	})

	t.Run("code fence language label is searchable", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("```python\nprint(1)\n```"), 40, 6)
		typeSearch(t, s, "python")
		wantStatusContains(t, s, "1/1")
		if !strings.Contains(topLine(t, s), "\x1b[1;43;30mpython\x1b[0m") {
			t.Errorf("top line = %q, want highlighted python label", topLine(t, s))
		}
	})

	t.Run("reload from zero matches selects first match", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("no hits here"), 40, 4)
		typeSearch(t, s, "needle")
		pressKeys(t, s, "enter")
		wantStatusContains(t, s, "0/0")

		s.Reload([]byte("needle one needle two needle three"))
		wantStatusContains(t, s, "1/3")
	})

	t.Run("reload failure keeps search prompt and warning across resize", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("find target here"), 60, 4)
		s.SetDocumentName("doc.md")
		typeSearch(t, s, "target")
		pressKeys(t, s, "enter")
		s.ReloadFailed(errors.New("disk missing"))
		wantStatusContains(t, s, "/target", "1/1", "reload failed: disk missing")
		wantStyledStatus(t, s, " doc.md · /target · \x1b[33mreload failed: disk missing\x1b[0m "+
			"\x1b[2m──\x1b[0m \x1b[36m1/1\x1b[0m \x1b[30;46m All \x1b[0m")

		s.Resize(70, 4)
		wantStatusContains(t, s, "/target", "1/1", "reload failed: disk missing")

		s.Reload([]byte("updated"))
		wantStyledStatus(t, s, " doc.md · /target \x1b[2m"+strings.Repeat("─", 42)+
			"\x1b[0m \x1b[36m0/0\x1b[0m \x1b[30;46m All \x1b[0m")
	})

	t.Run("SetBaseDir re-syncs search after image placeholder update", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		s := session.New([]byte("![diagram](missing.png)"), 60, 4)
		typeSearch(t, s, "unavailable")
		wantStatusContains(t, s, "0/0")

		s.SetBaseDir(dir)
		wantStatusContains(t, s, "1/1")
	})

	t.Run("shortcut help lists search bindings", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("hello"), 80, 15)
		pressKeys(t, s, "?")
		if got := joinedVisible(s); !strings.Contains(got, "/, n / N") {
			t.Errorf("help = %q, want search shortcuts listed", got)
		}
	})
}
