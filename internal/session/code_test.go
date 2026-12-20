package session_test

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/badiwidya/mork/internal/config"
	"github.com/badiwidya/mork/internal/session"
)

func codePlainLines(s *session.Session) []string {
	out := make([]string, 0, len(s.VisibleLines()))
	for _, line := range s.VisibleLines() {
		out = append(out, stripANSI(line))
	}
	return out
}

func hasJoinedCodeBorders(lines []string, width int) bool {
	top := "┌" + strings.Repeat("─", width-1)
	bottom := "└" + strings.Repeat("─", width-1)
	return slices.Contains(lines, top) && slices.Contains(lines, bottom)
}

func TestCodeFencedAndIndentedIndentationAndLabel(t *testing.T) {
	t.Parallel()

	content := "```go\nfunc f() {\n    return\n}\n```\n\n    top\n        nested\n"
	s := session.New([]byte(content), 40, 20)
	lines := codePlainLines(s)

	goTop := -1
	for i, line := range lines {
		if strings.HasPrefix(line, "┌─ go ") {
			goTop = i
			break
		}
	}
	if goTop < 0 {
		t.Fatalf("VisibleLines() = %q, want fenced go language label", lines)
	}
	if want := "│     return"; lines[goTop+2] != want {
		t.Errorf("fenced return line = %q, want %q with 4-space indent", lines[goTop+2], want)
	}
	if want := "└" + strings.Repeat("─", 39); lines[goTop+4] != want {
		t.Errorf("fenced bottom border = %q, want %q", lines[goTop+4], want)
	}

	topIdx := slices.Index(lines, "│ top")
	if topIdx <= 0 {
		t.Fatalf("VisibleLines() = %q, want indented code line │ top", lines)
	}
	if prev, want := lines[topIdx-1], "┌"+strings.Repeat("─", 39); prev != want {
		t.Errorf("indented code top border = %q, want %q", prev, want)
	}
	if !slices.Contains(lines, "│     nested") {
		t.Errorf("VisibleLines() = %q, want nested indented line with 4 preserved spaces", lines)
	}
	if bottom, want := lines[topIdx+2], "└"+strings.Repeat("─", 39); bottom != want {
		t.Errorf("indented code bottom border = %q, want %q", bottom, want)
	}
	for _, line := range lines {
		if strings.HasPrefix(line, "│ 1 ") || strings.HasPrefix(line, "│ 2 ") {
			t.Errorf("code line %q shows line numbers", line)
		}
	}
}

func TestCodeThemesBordersAndBackgrounds(t *testing.T) {
	t.Parallel()

	content := "```go\npackage main\n```\n"
	tests := []struct {
		name   string
		theme  config.Theme
		wantBG []string
	}{
		{name: "terminal", theme: config.ThemeTerminal},
		{name: "light", theme: config.ThemeLight, wantBG: []string{"48;2;240;242;245", "48;2;250;250;248"}},
		{name: "dark", theme: config.ThemeDark, wantBG: []string{"48;2;33;37;43", "48;2;24;26;31"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := session.New([]byte(content), 40, 10)
			s.SetTheme(tt.theme)
			lines := s.VisibleLines()
			if len(lines) == 0 {
				t.Fatal("VisibleLines() = [], want rendered code block")
			}
			joined := strings.Join(lines, "\n")
			if tt.theme == config.ThemeTerminal {
				if strings.Contains(joined, "38;2;") || strings.Contains(joined, "48;2;") || strings.Contains(joined, "48;") {
					t.Errorf("terminal VisibleLines() = %q, want no truecolor or background fill", joined)
				}
				return
			}
			for _, bg := range tt.wantBG {
				if !strings.Contains(joined, bg) {
					t.Errorf("VisibleLines() = %q, want containing %q", joined, bg)
				}
			}
			for _, line := range lines {
				if w := prefVisualWidth(line); w != 40 {
					t.Errorf("line %q visual width = %d, want 40", line, w)
				}
			}
		})
	}
}

func TestCodeSoftContinuationMarksAndResize(t *testing.T) {
	t.Parallel()

	content := "```sh\ncurl -fsSL https://example.com/install.sh --output /tmp/out\necho done\n```\n"
	s := session.New([]byte(content), 28, 20)
	narrow := codePlainLines(s)

	hasContinuation := false
	for _, line := range narrow {
		if strings.HasPrefix(line, "│ ↳ ") {
			hasContinuation = true
		}
		if strings.HasPrefix(line, "│ ↳ ") && strings.Contains(line, "echo") {
			t.Errorf("source line %q carries a continuation mark", line)
		}
	}
	if !hasContinuation {
		t.Errorf("narrow VisibleLines() = %q, want soft continuation mark", narrow)
	}
	if !slices.Contains(narrow, "│ echo done") {
		t.Errorf("narrow VisibleLines() = %q, want second source line without continuation mark", narrow)
	}
	for _, line := range narrow {
		if w := prefVisualWidth(line); w > 28 {
			t.Errorf("narrow line %q width = %d, want <= 28", line, w)
		}
	}

	s.Resize(80, 20)
	wide := codePlainLines(s)
	if joined := strings.Join(wide, "\n"); strings.Contains(joined, "↳") {
		t.Errorf("wide VisibleLines() = %q, want no continuation marks", wide)
	}
	for _, want := range []string{
		"│ curl -fsSL https://example.com/install.sh --output /tmp/out",
		"│ echo done",
	} {
		if !slices.Contains(wide, want) {
			t.Errorf("wide VisibleLines() = %q, want %q on one row", wide, want)
		}
	}

	s.Resize(28, 20)
	if back := codePlainLines(s); !slices.Equal(back, narrow) {
		t.Errorf("after resize back VisibleLines() = %q, want %q", back, narrow)
	}
}

func TestCodeWrapUnicodeAndVeryNarrow(t *testing.T) {
	t.Parallel()

	content := "```\n  日本語テスト👨‍👩‍👧‍👦end\n```\n"
	clusters := []string{"日", "本", "語", "テ", "ス", "ト", "👨‍👩‍👧‍👦", "e", "n", "d"}
	for _, width := range []int{12, 4, 2, 1} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			t.Parallel()

			s := session.New([]byte(content), width, 30)
			lines := codePlainLines(s)
			joined := strings.Join(lines, "\n")
			for _, cluster := range clusters {
				if !strings.Contains(joined, cluster) {
					t.Errorf("width %d VisibleLines() = %q, want cluster %q kept intact", width, lines, cluster)
				}
			}
			if width == 12 && !strings.Contains(joined, "↳ ") {
				t.Errorf("width 12 VisibleLines() = %q, want continuation mark", lines)
			}
		})
	}
}

func TestCodeSyntaxHighlightingAndFallback(t *testing.T) {
	t.Parallel()

	content := "```go\n// note\nfunc main() { fmt.Println(\"hi\", 42) }\n```\n\n" +
		"```unknownlang\nalpha = 123\n```\n\n" +
		"```\nplain = 456\n```\n\n" +
		"    indented = 789\n"
	s := session.New([]byte(content), 60, 20)

	rawLines := s.VisibleLines()
	plainLines := codePlainLines(s)
	var goCommentRaw, goCodeRaw, unknownRaw, plainRaw, indentedRaw string
	for i, plain := range plainLines {
		switch plain {
		case "│ // note":
			goCommentRaw = rawLines[i]
		case "│ func main() { fmt.Println(\"hi\", 42) }":
			goCodeRaw = rawLines[i]
		case "│ alpha = 123":
			unknownRaw = rawLines[i]
		case "│ plain = 456":
			plainRaw = rawLines[i]
		case "│ indented = 789":
			indentedRaw = rawLines[i]
		}
	}
	if goCommentRaw == "" || goCodeRaw == "" {
		t.Fatalf("VisibleLines() = %q, want go highlighted lines", rawLines)
	}
	for _, want := range []string{
		"\x1b[2m// note\x1b[0m",
		"\x1b[35mfunc\x1b[0m",
		"\x1b[34mmain\x1b[0m",
		"\x1b[32m\"hi\"\x1b[0m",
		"\x1b[33m42\x1b[0m",
	} {
		joined := goCommentRaw + "\n" + goCodeRaw
		if !strings.Contains(joined, want) {
			t.Errorf("go code SGR lines = %q, want containing %q", joined, want)
		}
	}

	if !slices.ContainsFunc(plainLines, func(line string) bool {
		return strings.HasPrefix(line, "┌─ unknownlang ")
	}) {
		t.Errorf("VisibleLines() = %q, want unknownlang label", plainLines)
	}
	const plainPrefix = "\x1b[2m│ \x1b[0m"
	if unknownRaw != plainPrefix+"alpha = 123" {
		t.Errorf("unknownlang body line = %q, want plain %q", unknownRaw, plainPrefix+"alpha = 123")
	}
	if plainRaw != plainPrefix+"plain = 456" {
		t.Errorf("unlabeled body line = %q, want plain %q", plainRaw, plainPrefix+"plain = 456")
	}
	if indentedRaw != plainPrefix+"indented = 789" {
		t.Errorf("indented body line = %q, want plain %q", indentedRaw, plainPrefix+"indented = 789")
	}
	if !hasJoinedCodeBorders(plainLines, 60) {
		t.Errorf("VisibleLines() = %q, want unlabeled fenced/indented joined borders", plainLines)
	}
}

func TestCodeMermaidLabeledSource(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("```mermaid\ngraph TD\n  A --> B\n```\n"), 40, 10)
	lines := codePlainLines(s)
	if !slices.ContainsFunc(lines, func(line string) bool {
		return strings.HasPrefix(line, "┌─ mermaid ")
	}) {
		t.Errorf("VisibleLines() = %q, want mermaid label border", lines)
	}
	for _, want := range []string{"│ graph TD", "│   A --> B"} {
		if !slices.Contains(lines, want) {
			t.Errorf("VisibleLines() = %q, want mermaid source line %q", lines, want)
		}
	}
}

func TestCodeUnclosedFenceVisible(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("Intro\n\n```go\nfunc wip() {\n    x := 1\n"), 40, 12)
	lines := codePlainLines(s)
	if !slices.Contains(lines, "Intro") {
		t.Errorf("VisibleLines() = %q, want Intro", lines)
	}
	if !slices.ContainsFunc(lines, func(line string) bool {
		return strings.HasPrefix(line, "┌─ go ")
	}) {
		t.Errorf("VisibleLines() = %q, want go label border", lines)
	}
	for _, want := range []string{"│ func wip() {", "│     x := 1"} {
		if !slices.Contains(lines, want) {
			t.Errorf("VisibleLines() = %q, want %q visible during editing", lines, want)
		}
	}
}

func TestCodeStepShortcutsDocumentOrder(t *testing.T) {
	t.Parallel()

	content := strings.Join([]string{
		"Intro prose",
		"```go",
		"one := 1",
		"```",
		"Middle prose",
		"    indented two",
		"Tail prose",
		"```py",
		"three = 3",
		"```",
		"After prose one",
		"After prose two",
		"After prose three",
	}, "\n\n")
	s := session.New([]byte(content), 40, 4)

	step := func(prefix, key, want string) {
		t.Helper()
		pressKeys(t, s, prefix, key)
		if top := stripANSI(topLine(t, s)); !strings.Contains(top, want) {
			t.Errorf("after %s%s top line = %q, want %q", prefix, key, top, want)
		}
	}

	pressKeys(t, s, "]", "c")
	if top := stripANSI(topLine(t, s)); !strings.Contains(top, "go") {
		t.Fatalf("after ]c top line = %q, want first code block border", top)
	}
	pressKeys(t, s, "]", "c")
	if top, want := stripANSI(topLine(t, s)), "┌"+strings.Repeat("─", 39); top != want {
		t.Fatalf("after second ]c top line = %q, want indented code block border %q", top, want)
	}
	if body := stripANSI(s.VisibleLines()[1]); body != "│ indented two" {
		t.Errorf("second code block body = %q, want indented code line", body)
	}
	step("]", "c", "py")
	step("]", "c", "py")
	pressKeys(t, s, "[", "c")
	if top, want := stripANSI(topLine(t, s)), "┌"+strings.Repeat("─", 39); top != want {
		t.Fatalf("after [c top line = %q, want indented code block border %q", top, want)
	}
	step("[", "c", "go")
	step("[", "c", "go")

	before := s.VisibleLines()
	pressKeys(t, s, "]", "esc")
	wantUnchanged(t, s, before)
	pressKeys(t, s, "[", "esc")
	wantUnchanged(t, s, before)

	t.Run("no code blocks", func(t *testing.T) {
		t.Parallel()

		plain := session.New([]byte("Alpha\n\nBeta\n"), 40, 4)
		initial := plain.VisibleLines()
		pressKeys(t, plain, "]", "c")
		wantUnchanged(t, plain, initial)
		pressKeys(t, plain, "[", "c")
		wantUnchanged(t, plain, initial)
	})
}

func TestCodeStepDoesNotAddHistory(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	guide := strings.Join([]string{
		"# Guide",
		"```go",
		"one := 1",
		"```",
		"Between prose",
		"```py",
		"two = 2",
		"```",
		"Tail prose one",
		"Tail prose two",
		"Tail prose three",
	}, "\n\n")
	writeFile(t, filepath.Join(dir, "guide.md"), guide)
	s := newLinkedSession(dir, "README.md", "[guide](guide.md)\n\nREADME body\n", 44)

	s.HandleClick(0, 0)
	wantStatusContains(t, s, "guide.md")
	pressKeys(t, s, "]", "c", "]", "c")
	if top := stripANSI(topLine(t, s)); !strings.Contains(top, "py") {
		t.Fatalf("after two ]c top line = %q, want second code block", top)
	}

	pressKeys(t, s, "h")
	wantStatusContains(t, s, "README.md")
	if top := stripANSI(topLine(t, s)); !strings.Contains(top, "guide") {
		t.Errorf("after Back top line = %q, want README link passage", top)
	}
}

func TestCodeJoinedLeftCornersAndNarrowBorders(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		content    string
		width      int
		wantTop    string
		wantBody   string
		wantBottom string
	}{
		{
			name:       "unlabeled width 4 joins corners",
			content:    "```\nx\n```\n",
			width:      4,
			wantTop:    "┌───",
			wantBody:   "│ x",
			wantBottom: "└───",
		},
		{
			name:       "labeled width 4 keeps compact top and joined bottom",
			content:    "```go\nx\n```\n",
			width:      4,
			wantTop:    "go──",
			wantBody:   "│ x",
			wantBottom: "└───",
		},
		{
			name:       "labeled width 5 joins both corners",
			content:    "```go\nx\n```\n",
			width:      5,
			wantTop:    "┌─ … ",
			wantBody:   "│ x",
			wantBottom: "└────",
		},
		{
			name:       "unlabeled width 3 omits left border and corners",
			content:    "```\nx\n```\n",
			width:      3,
			wantTop:    "───",
			wantBody:   "x",
			wantBottom: "───",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := session.New([]byte(tt.content), tt.width, 10)
			lines := codePlainLines(s)
			if len(lines) < 3 {
				t.Fatalf("VisibleLines() = %q, want at least 3 lines", lines)
			}
			if lines[0] != tt.wantTop {
				t.Errorf("top border = %q, want %q", lines[0], tt.wantTop)
			}
			if lines[1] != tt.wantBody {
				t.Errorf("body line = %q, want %q", lines[1], tt.wantBody)
			}
			if lines[2] != tt.wantBottom {
				t.Errorf("bottom border = %q, want %q", lines[2], tt.wantBottom)
			}
		})
	}
}
