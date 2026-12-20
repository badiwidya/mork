package session_test

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rivo/uniseg"

	"github.com/badiwidya/mork/internal/config"
	"github.com/badiwidya/mork/internal/sanitize"
	"github.com/badiwidya/mork/internal/session"
)

func sanitizedLines(lines []string) []string {
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = sanitize.Text(line)
	}
	return out
}

func visualColumn(t *testing.T, line, substr string) int {
	t.Helper()
	clean := sanitize.Text(line)
	idx := strings.Index(clean, substr)
	if idx < 0 {
		t.Fatalf("line %q does not contain %q", clean, substr)
	}
	return uniseg.StringWidth(clean[:idx])
}

func columnPositions(line string) []int {
	clean := sanitize.Text(line)
	var cols []int
	col := 0
	state := -1
	rem := clean
	for rem != "" {
		cluster, rest, w, newState := uniseg.FirstGraphemeClusterInString(rem, state)
		state = newState
		if cluster == "│" {
			cols = append(cols, col)
		}
		col += w
		rem = rest
	}
	return cols
}

func tableCells(line string) []string {
	clean := sanitize.Text(line)
	parts := strings.Split(clean, "│")
	if len(parts) < 3 {
		return nil
	}
	cells := make([]string, 0, len(parts)-2)
	for _, part := range parts[1 : len(parts)-1] {
		part = strings.TrimPrefix(part, " ")
		part = strings.TrimSuffix(part, " ")
		cells = append(cells, part)
	}
	return cells
}

func TestTableWideAlignmentUnicode(t *testing.T) {
	t.Parallel()

	content := "| Name | Note |\n" +
		"| --- | --- |\n" +
		"| café (e\u0301) | 日本語 |\n" +
		"| rocket | 🚀 ok |\n"
	s := session.New([]byte(content), 60, 20)
	lines := sanitizedLines(s.VisibleLines())
	if len(lines) == 0 {
		t.Fatal("VisibleLines() empty, want a table")
	}

	wantWidth := 21
	wantBorders := []int{0, 11, 20}
	sawBorders := false
	for _, line := range lines {
		if got := uniseg.StringWidth(line); got != wantWidth {
			t.Errorf("line %q width = %d, want %d", line, got, wantWidth)
		}
		if cols := columnPositions(line); len(cols) > 0 {
			sawBorders = true
			if len(cols) != len(wantBorders) {
				t.Errorf("line %q border columns = %v, want %v", line, cols, wantBorders)
				continue
			}
			for i := range cols {
				if cols[i] != wantBorders[i] {
					t.Errorf("line %q border columns = %v, want %v", line, cols, wantBorders)
					break
				}
			}
		}
	}
	if !sawBorders {
		t.Fatal("VisibleLines() has no vertical table borders")
	}
	joined := strings.Join(lines, "\n")
	for _, want := range []string{"Name", "Note", "café (e\u0301)", "日本語", "rocket", "🚀 ok"} {
		if !strings.Contains(joined, want) {
			t.Errorf("VisibleLines() = %q, want containing %q", lines, want)
		}
	}
}

func TestTableColumnAlignments(t *testing.T) {
	t.Parallel()

	content := "| L | C | R |\n" +
		"| :--- | :---: | ---: |\n" +
		"| a | b | c |\n" +
		"| left | center | right |\n"
	s := session.New([]byte(content), 60, 20)
	lines := sanitizedLines(s.VisibleLines())

	var rowA, rowLeft []string
	for _, line := range lines {
		cells := tableCells(line)
		if len(cells) != 3 {
			continue
		}
		switch strings.TrimSpace(cells[0]) {
		case "a":
			rowA = cells
		case "left":
			rowLeft = cells
		}
	}
	if rowA == nil {
		t.Fatalf("VisibleLines() = %q, want row with cells a, b, c", lines)
	}
	wantA := []string{"a   ", "  b   ", "    c"}
	for i := range wantA {
		if rowA[i] != wantA[i] {
			t.Errorf("row A cell %d = %q, want %q", i, rowA[i], wantA[i])
		}
	}
	if rowLeft == nil {
		t.Fatalf("VisibleLines() = %q, want row with cells left, center, right", lines)
	}
	wantLeft := []string{"left", "center", "right"}
	for i := range wantLeft {
		if rowLeft[i] != wantLeft[i] {
			t.Errorf("row Left cell %d = %q, want %q", i, rowLeft[i], wantLeft[i])
		}
	}
}

func TestTableCellWrappingPreservesRowAndColumn(t *testing.T) {
	t.Parallel()

	content := "| Key | Description |\n" +
		"| --- | --- |\n" +
		"| Alpha | one two three four five six seven eight nine |\n" +
		"| Beta | short words here |\n"
	s := session.New([]byte(content), 30, 20)
	lines := sanitizedLines(s.VisibleLines())

	var alphaLines, betaLines [][]string
	row := ""
	for _, line := range lines {
		if got := uniseg.StringWidth(line); got != 30 {
			t.Errorf("line %q width = %d, want 30", line, got)
		}
		if strings.ContainsRune(line, '├') {
			row = ""
			continue
		}
		cells := tableCells(line)
		if len(cells) != 2 {
			continue
		}
		key := strings.TrimSpace(cells[0])
		switch {
		case key == "Key":
			continue
		case key == "Alpha":
			row = "alpha"
			alphaLines = append(alphaLines, cells)
		case key == "Beta":
			row = "beta"
			betaLines = append(betaLines, cells)
		case row == "alpha":
			alphaLines = append(alphaLines, cells)
		case row == "beta":
			betaLines = append(betaLines, cells)
		default:
			t.Fatalf("line %q has wrapped content outside a body row", line)
		}
	}

	if len(alphaLines) <= 1 {
		t.Errorf("Alpha row has %d line(s), want wrapped over multiple lines", len(alphaLines))
	}
	if len(betaLines) == 0 {
		t.Fatalf("VisibleLines() = %q, want Beta row", lines)
	}
	for i, cells := range alphaLines[1:] {
		if strings.TrimSpace(cells[0]) != "" {
			t.Errorf("Alpha continuation %d column 1 = %q, want empty", i, cells[0])
		}
	}
	for i, cells := range betaLines {
		wantKey := ""
		if i == 0 {
			wantKey = "Beta"
		}
		if strings.TrimSpace(cells[0]) != wantKey {
			t.Errorf("Beta row line %d column 1 = %q, want %q", i, cells[0], wantKey)
		}
	}
	var alphaWords, betaWords []string
	for _, cells := range alphaLines {
		alphaWords = append(alphaWords, strings.Fields(cells[1])...)
	}
	for _, cells := range betaLines {
		betaWords = append(betaWords, strings.Fields(cells[1])...)
	}
	if got, want := strings.Join(alphaWords, " "), "one two three four five six seven eight nine"; got != want {
		t.Errorf("Alpha description = %q, want %q", got, want)
	}
	if got, want := strings.Join(betaWords, " "), "short words here"; got != want {
		t.Errorf("Beta description = %q, want %q", got, want)
	}
}

func TestTableNarrowPaneSwitchesToVerticalLayout(t *testing.T) {
	t.Parallel()

	content := "| Name | Role | Team | Location |\n" +
		"| --- | --- | --- | --- |\n" +
		"| Ada | Engineer | Core | London |\n" +
		"| Grace | Architect | Platform | New York |\n"
	s := session.New([]byte(content), 22, 20)
	lines := sanitizedLines(s.VisibleLines())
	want := []string{
		"Name: Ada",
		"Role: Engineer",
		"Team: Core",
		"Location: London",
		strings.Repeat("─", 22),
		"Name: Grace",
		"Role: Architect",
		"Team: Platform",
		"Location: New York",
	}
	if !slices.Equal(lines, want) {
		t.Fatalf("VisibleLines() = %q, want %q", lines, want)
	}
	for _, line := range lines {
		if w := uniseg.StringWidth(line); w > 22 {
			t.Errorf("line %q width = %d, want <= 22", line, w)
		}
		if strings.ContainsRune(line, '┌') || strings.ContainsRune(line, '│') {
			t.Errorf("line %q contains tabular grid border, want vertical layout", line)
		}
	}
}

func TestTableVeryNarrowPaneDoesNotPanic(t *testing.T) {
	t.Parallel()

	content := "| 名前 | 状態 | メモ |\n" +
		"| --- | --- | --- |\n" +
		"| 太郎 | 🚀 | 日本語テスト |\n" +
		"| 花子 | ok | 🚀 完了 |\n"
	values := []string{"名前", "状態", "メモ", "太郎", "🚀", "日本語テスト", "花子", "ok", "🚀 完了"}
	for _, width := range []int{1, 4, 8} {
		t.Run(fmt.Sprintf("width %d", width), func(t *testing.T) {
			t.Parallel()

			s := session.New([]byte(content), width, 40)
			lines := sanitizedLines(s.VisibleLines())
			if len(lines) == 0 {
				t.Fatal("VisibleLines() empty, want table content")
			}
			joined := strings.Join(lines, "")
			compact := strings.Join(strings.Fields(joined), "")
			for _, value := range values {
				want := strings.Join(strings.Fields(value), "")
				if !strings.Contains(compact, want) {
					t.Errorf("width %d VisibleLines() = %q, want containing %q", width, lines, want)
				}
			}
			for _, line := range lines {
				if strings.ContainsRune(line, '┌') || strings.ContainsRune(line, '│') {
					t.Errorf("width %d line %q contains tabular grid border, want vertical layout", width, line)
				}
				w := uniseg.StringWidth(line)
				if w <= width {
					continue
				}
				if width == 1 && w == 2 && uniseg.GraphemeClusterCount(line) == 1 {
					continue
				}
				t.Errorf("width %d line %q visual width = %d, want <= %d", width, line, w, width)
			}
		})
	}
}

func TestTableResizeNarrowAndWidenPreservesValues(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "london.md"), "# London\n\nCapital body\n")
	content := "| Name | Role | Team | Location |\n" +
		"| --- | --- | --- | --- |\n" +
		"| Ada | Engineer | Core | [London](london.md) |\n" +
		"| Grace | Architect | Platform | New York |\n"
	s := session.New([]byte(content), 80, 20)
	s.SetBaseDir(dir)
	s.SetDocumentName("README.md")

	wideBefore := sanitizedLines(s.VisibleLines())
	wideJoined := strings.Join(wideBefore, "\n")
	for _, want := range []string{"┌", "│", "Name", "Role", "Team", "Location", "Ada", "Engineer", "Core", "London", "Grace", "Architect", "Platform", "New York"} {
		if !strings.Contains(wideJoined, want) {
			t.Errorf("wide VisibleLines() = %q, want containing %q", wideBefore, want)
		}
	}
	if strings.Index(wideJoined, "Ada") > strings.Index(wideJoined, "Grace") {
		t.Errorf("wide VisibleLines() = %q, want Ada before Grace", wideBefore)
	}

	s.Resize(20, 20)
	narrow := sanitizedLines(s.VisibleLines())
	wantNarrow := []string{
		"Name: Ada",
		"Role: Engineer",
		"Team: Core",
		"Location: London",
		strings.Repeat("─", 20),
		"Name: Grace",
		"Role: Architect",
		"Team: Platform",
		"Location: New York",
	}
	if !slices.Equal(narrow, wantNarrow) {
		t.Fatalf("narrow VisibleLines() = %q, want %q", narrow, wantNarrow)
	}
	if strings.Contains(strings.Join(narrow, ""), "┌") || strings.Contains(strings.Join(narrow, ""), "│") {
		t.Errorf("narrow VisibleLines() = %q, want no tabular grid", narrow)
	}

	s.Resize(80, 20)
	wideAfter := sanitizedLines(s.VisibleLines())
	if !slices.Equal(wideAfter, wideBefore) {
		t.Fatalf("widened VisibleLines() = %q, want %q", wideAfter, wideBefore)
	}

	clickTableText(t, s, "London")
	wantVisibleContains(t, s, "Capital body")
	wantStatusContains(t, s, "london.md")
	pressKeys(t, s, "h")
	s.Resize(20, 20)
	clickTableText(t, s, "London")
	wantVisibleContains(t, s, "Capital body")
	wantStatusContains(t, s, "london.md")
}

func clickTableText(t *testing.T, s *session.Session, text string) {
	t.Helper()
	raw := s.VisibleLines()
	for y, line := range raw {
		if strings.Contains(sanitize.Text(line), text) {
			s.HandleClick(visualColumn(t, line, text)+1, y)
			return
		}
	}
	t.Fatalf("VisibleLines() = %q, want clickable text %q", sanitizedLines(raw), text)
}

func TestTableSurfaceThemesKeepAlignedWidth(t *testing.T) {
	t.Parallel()

	content := "| Name | Note |\n" +
		"| --- | --- |\n" +
		"| Ada | 日本語 |\n"
	themes := []struct {
		name  string
		theme config.Theme
	}{
		{name: "light", theme: config.ThemeLight},
		{name: "dark", theme: config.ThemeDark},
	}
	wantBorders := []int{0, 7, 16}
	for _, tt := range themes {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := session.New([]byte(content), 60, 20)
			s.SetTheme(tt.theme)
			raw := s.VisibleLines()
			lines := sanitizedLines(raw)
			if len(lines) == 0 {
				t.Fatal("VisibleLines() empty, want table")
			}
			sawBorders := false
			for i, line := range lines {
				if got := uniseg.StringWidth(line); got != 60 {
					t.Errorf("line %d %q width = %d, want 60", i, line, got)
				}
				if !strings.Contains(raw[i], "\x1b[") {
					t.Errorf("line %d %q lacks theme styling", i, raw[i])
				}
				cols := columnPositions(line)
				if len(cols) == 0 {
					continue
				}
				sawBorders = true
				if !slices.Equal(cols, wantBorders) {
					t.Errorf("line %d border columns = %v, want %v", i, cols, wantBorders)
				}
			}
			if !sawBorders {
				t.Errorf("VisibleLines() = %q, want vertical table borders", lines)
			}
		})
	}
}

func TestTableInsideBlockquote(t *testing.T) {
	t.Parallel()

	content := "> | Key | Value |\n" +
		"> | --- | --- |\n" +
		"> | Alpha | Beta |\n"
	s := session.New([]byte(content), 40, 20)
	lines := sanitizedLines(s.VisibleLines())
	if len(lines) == 0 {
		t.Fatal("VisibleLines() empty, want quoted table")
	}
	joined := strings.Join(lines, "\n")
	for _, want := range []string{"Key", "Value", "Alpha", "Beta"} {
		if !strings.Contains(joined, want) {
			t.Errorf("VisibleLines() = %q, want containing %q", lines, want)
		}
	}
	wantBorders := []int{0, 2, 10, 18}
	sawRow := false
	for _, line := range lines {
		if !strings.HasPrefix(line, "│ ") {
			t.Errorf("line %q lacks blockquote prefix", line)
		}
		if w := uniseg.StringWidth(line); w > 40 {
			t.Errorf("line %q width = %d, want <= 40", line, w)
		}
		if strings.Contains(line, "Key") || strings.Contains(line, "Alpha") {
			sawRow = true
			if cols := columnPositions(line); !slices.Equal(cols, wantBorders) {
				t.Errorf("line %q border columns = %v, want %v", line, cols, wantBorders)
			}
		}
	}
	if !sawRow {
		t.Errorf("VisibleLines() = %q, want quoted table rows", lines)
	}
}

func TestTableHeaderOnlyNarrowLayout(t *testing.T) {
	t.Parallel()

	content := "| Alpha | Beta |\n| --- | --- |\n"
	s := session.New([]byte(content), 4, 20)
	lines := sanitizedLines(s.VisibleLines())
	want := []string{"Alph", "a", "Beta"}
	if !slices.Equal(lines, want) {
		t.Fatalf("VisibleLines() = %q, want %q", lines, want)
	}
	for _, line := range lines {
		if w := uniseg.StringWidth(line); w > 4 {
			t.Errorf("line %q width = %d, want <= 4", line, w)
		}
	}
}

func TestTableHeaderOnlyTabularLayout(t *testing.T) {
	t.Parallel()

	content := "| Alpha | Beta |\n| --- | --- |\n"
	s := session.New([]byte(content), 40, 20)
	lines := sanitizedLines(s.VisibleLines())
	want := []string{
		"┌───────┬──────┐",
		"│ Alpha │ Beta │",
		"└───────┴──────┘",
	}
	if !slices.Equal(lines, want) {
		t.Fatalf("VisibleLines() = %q, want %q", lines, want)
	}
	for _, line := range lines {
		if strings.Contains(line, "├") {
			t.Errorf("line %q unexpectedly contains ├ separator", line)
		}
	}
}

func TestTableImagePlaceholdersResolveAvailability(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "logo.png"), "img\n")
	content := "| ![Hdr](logo.png) | Doc |\n" +
		"| --- | --- |\n" +
		"| ![Logo](logo.png) | ![Ghost](missing.png) |\n"
	s := session.New([]byte(content), 80, 20)
	s.SetBaseDir(dir)
	s.SetDocumentName("README.md")
	got := strings.Join(sanitizedLines(s.VisibleLines()), "\n")
	for _, want := range []string{"[image: Hdr]", "[image: Logo]", "[image unavailable: Ghost]"} {
		if !strings.Contains(got, want) {
			t.Errorf("VisibleLines() = %q, want containing %q", got, want)
		}
	}
}

func TestTableWrappedCellLinkClick(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "guide.md"), "# Guide\n\nTarget body\n")
	content := "| Key | Link |\n" +
		"| --- | --- |\n" +
		"| Alpha | read the [guide](guide.md) now |\n"

	tests := []struct {
		name    string
		target  string
		offset  int
		wantNav bool
	}{
		{name: "guide start", target: "guide", offset: 0, wantNav: true},
		{name: "guide end", target: "guide", offset: 4, wantNav: true},
		{name: "left border", target: "│", offset: 0},
		{name: "right border", target: "│", offset: 1},
		{name: "cell padding", target: " ", offset: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := session.New([]byte(content), 24, 20)
			s.SetBaseDir(dir)
			s.SetDocumentName("README.md")
			raw := s.VisibleLines()
			lines := sanitizedLines(raw)
			if !strings.Contains(strings.Join(lines, "\n"), "┌") {
				t.Fatalf("VisibleLines() = %q, want tabular table grid", lines)
			}
			beforeStatus := s.StatusLine()

			y := -1
			for i, line := range lines {
				if strings.Contains(line, "guide") {
					y = i
					break
				}
			}
			if y < 0 {
				t.Fatalf("VisibleLines() = %q, want a wrapped guide link line", lines)
			}
			x := -1
			switch tt.target {
			case "│":
				cols := columnPositions(lines[y])
				if tt.offset == 0 && len(cols) > 0 {
					x = cols[0]
				} else if len(cols) > 0 {
					x = cols[len(cols)-1]
				}
			case " ":
				cols := columnPositions(lines[y])
				if len(cols) > 0 {
					x = cols[len(cols)-1] - 1
				}
			default:
				x = visualColumn(t, raw[y], tt.target) + tt.offset
			}
			if y < 0 || x < 0 {
				t.Fatalf("VisibleLines() = %q, want click target %q", lines, tt.target)
			}

			s.HandleClick(x, y)
			if tt.wantNav {
				wantVisibleContains(t, s, "Target body")
				wantStatusContains(t, s, "guide.md")
			} else {
				wantUnchanged(t, s, raw)
				wantStatusUnchanged(t, s, beforeStatus)
			}
		})
	}
}
