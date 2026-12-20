package session_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/badiwidya/mork/internal/session"
)

const (
	perfSize100KB = 100 * 1024
	perfSize1MB   = 1024 * 1024
	perfSize5MB   = 5 * 1024 * 1024
)

type perfPaneSize struct {
	name   string
	width  int
	height int
}

var (
	perfPaneSizes = []perfPaneSize{
		{name: "120x40", width: 120, height: 40},
		{name: "80x24", width: 80, height: 24},
	}
	perfDocSizes = []struct {
		name  string
		bytes int
	}{
		{name: "100KB", bytes: perfSize100KB},
		{name: "1MB", bytes: perfSize1MB},
		{name: "5MB", bytes: perfSize5MB},
	}
)

func makePerfMarkdown(targetBytes int) []byte {
	var buf bytes.Buffer
	buf.Grow(targetBytes + 1024)
	buf.WriteString("# Performance Fixture\n\n")
	buf.WriteString("Deterministic Markdown input for reader latency and allocation benchmarks.\n\n")

	for sec := 1; buf.Len() < targetBytes; sec++ {
		fmt.Fprintf(&buf, "## Section %04d\n\n", sec)
		fmt.Fprintf(&buf, "### Details %04d\n\n", sec)
		fmt.Fprintf(
			&buf,
			"This paragraph mixes **strong text**, _emphasized words_, `inline code`, a [local link](guide.md#section-%04d), and a [web link](https://example.com/docs) with a footnote reference[^fn-%04d].\n\n",
			sec, sec,
		)
		buf.WriteString("- [x] Completed checklist item\n")
		buf.WriteString("  - Nested detail item for wrapping checks\n")
		buf.WriteString("- [ ] Pending checklist item\n\n")
		fmt.Fprintf(&buf, "```go\nfunc renderSection%04d(w int) int {\n\tif w <= 0 {\n\t\treturn 0\n\t}\n\treturn w + %d\n}\n```\n\n", sec, sec)
		buf.WriteString("| Column | Mode | Width | Status |\n")
		buf.WriteString("| --- | --- | ---: | --- |\n")
		fmt.Fprintf(&buf, "| sec-%04d | wrap | 120 | ready |\n", sec)
		fmt.Fprintf(&buf, "| sec-%04d | wide | 80 | check |\n\n", sec)
		fmt.Fprintf(&buf, "> Quoted note for section %04d summarizing layout invariants and scroll stability.\n\n", sec)
		fmt.Fprintf(&buf, "[^fn-%04d]: Footnote body for section %04d.\n\n", sec, sec)
	}

	return buf.Bytes()
}

func makeReloadVariant(base []byte, inserted string) []byte {
	const anchor = "\n\n"
	idx := bytes.Index(base, []byte(anchor))
	if idx < 0 {
		out := make([]byte, 0, len(base)+len(inserted)+2)
		out = append(out, base...)
		out = append(out, '\n')
		out = append(out, inserted...)
		out = append(out, '\n')
		return out
	}
	split := idx + len(anchor)
	out := make([]byte, 0, len(base)+len(inserted)+2)
	out = append(out, base[:split]...)
	out = append(out, inserted...)
	out = append(out, anchor...)
	out = append(out, base[split:]...)
	return out
}

func makeImagePerfMarkdown(tb testing.TB, localCount, remoteCount, missingCount int) (string, []byte) {
	tb.Helper()

	dir := tb.TempDir()
	var buf bytes.Buffer
	buf.WriteString("# Image Performance Fixture\n\n")

	for i := range localCount {
		filename := fmt.Sprintf("img-%02d.png", i)
		if err := os.WriteFile(filepath.Join(dir, filename), []byte{0x89, 'P', 'N', 'G'}, 0o600); err != nil {
			tb.Fatalf("WriteFile(%q) error = %v", filename, err)
		}
		fmt.Fprintf(&buf, "Local image paragraph %02d.\n\n![Local diagram %d](%s)\n\n", i, i, filename)
	}
	for i := range remoteCount {
		fmt.Fprintf(&buf, "Remote image paragraph %02d.\n\n![Remote asset %d](https://example.com/img-%02d.png)\n\n", i, i, i)
	}
	for i := range missingCount {
		fmt.Fprintf(&buf, "Missing image paragraph %02d.\n\n![Missing diagram %d](missing-%02d.png)\n\n", i, i, i)
	}

	return dir, buf.Bytes()
}

func BenchmarkSessionOpen(b *testing.B) {
	for _, doc := range perfDocSizes {
		data := makePerfMarkdown(doc.bytes)
		for _, pane := range perfPaneSizes {
			name := fmt.Sprintf("%s/%s", doc.name, pane.name)
			b.Run(name, func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					s := session.New(data, pane.width, pane.height)
					s.SetDocumentName("fixture.md")
					_ = s.VisibleLines()
					_ = s.StatusLine()
				}
			})
		}
	}
}

func BenchmarkSessionScroll(b *testing.B) {
	moves := []struct {
		name string
		down string
		up   string
	}{
		{name: "line", down: "j", up: "k"},
		{name: "page", down: "f", up: "b"},
	}

	for _, doc := range perfDocSizes {
		data := makePerfMarkdown(doc.bytes)
		for _, pane := range perfPaneSizes {
			for _, move := range moves {
				name := fmt.Sprintf("%s/%s/%s", doc.name, pane.name, move.name)
				b.Run(name, func(b *testing.B) {
					s := session.New(data, pane.width, pane.height)
					s.SetDocumentName("fixture.md")
					b.ReportAllocs()
					step := 0
					for b.Loop() {
						if step%2 == 0 {
							s.HandleKey(move.down)
						} else {
							s.HandleKey(move.up)
						}
						step++
						_ = s.VisibleLines()
						_ = s.StatusLine()
					}
				})
			}
		}
	}
}

func BenchmarkSessionResize(b *testing.B) {
	data := makePerfMarkdown(perfSize100KB)
	s := session.New(data, 120, 40)
	s.SetDocumentName("fixture.md")

	b.ReportAllocs()
	step := 0
	for b.Loop() {
		if step%2 == 0 {
			s.Resize(80, 24)
		} else {
			s.Resize(120, 40)
		}
		step++
		_ = s.VisibleLines()
	}
}

func BenchmarkSessionReload(b *testing.B) {
	for _, doc := range perfDocSizes[:2] {
		base := makePerfMarkdown(doc.bytes)
		v1 := makeReloadVariant(base, "Inserted reload variant alpha for anchor remapping.")
		v2 := makeReloadVariant(base, "Inserted reload variant beta with extra words for anchor remapping.")

		b.Run(doc.name+"/120x40", func(b *testing.B) {
			s := session.New(v1, 120, 40)
			s.SetDocumentName("fixture.md")
			b.ReportAllocs()
			step := 0
			for b.Loop() {
				if step%2 == 0 {
					s.Reload(v2)
				} else {
					s.Reload(v1)
				}
				step++
				_ = s.VisibleLines()
			}
		})
	}
}

func BenchmarkSessionImages(b *testing.B) {
	dir, data := makeImagePerfMarkdown(b, 25, 5, 5)

	b.Run("open", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			s := session.New(data, 120, 40)
			s.SetBaseDir(dir)
			_ = s.VisibleLines()
		}
	})

	b.Run("scroll", func(b *testing.B) {
		s := session.New(data, 120, 40)
		s.SetBaseDir(dir)
		b.ReportAllocs()
		step := 0
		for b.Loop() {
			if step%2 == 0 {
				s.HandleKey("j")
			} else {
				s.HandleKey("k")
			}
			step++
			_ = s.VisibleLines()
		}
	})
}

func TestPerfFixtureSizes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		targetBytes int
	}{
		{name: "100KB", targetBytes: perfSize100KB},
		{name: "1MB", targetBytes: perfSize1MB},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			first := makePerfMarkdown(tt.targetBytes)
			second := makePerfMarkdown(tt.targetBytes)
			if len(first) < tt.targetBytes {
				t.Fatalf("len(makePerfMarkdown(%d)) = %d, want >= %d", tt.targetBytes, len(first), tt.targetBytes)
			}
			if !bytes.Equal(first, second) {
				t.Fatal("makePerfMarkdown returned non-deterministic bytes across calls")
			}

			s := session.New(first, 120, 40)
			if got := imagePlainText(t, s); !strings.Contains(got, "Performance Fixture") {
				t.Errorf("VisibleLines() = %q, want containing %q", got, "Performance Fixture")
			}
		})
	}
}

func TestImagePerfFixturePlaceholders(t *testing.T) {
	t.Parallel()

	dir, content := makeImagePerfMarkdown(t, 2, 1, 1)
	s := session.New(content, 120, 40)
	s.SetBaseDir(dir)

	got := imagePlainText(t, s)
	for _, want := range []string{
		"[image: Local diagram 0]",
		"[image: Remote asset 0]",
		"[image unavailable: Missing diagram 0]",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("VisibleLines() = %q, want containing %q", got, want)
		}
	}
}
