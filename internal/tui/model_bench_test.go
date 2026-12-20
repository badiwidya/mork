package tui_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/badiwidya/mork/internal/session"
	"github.com/badiwidya/mork/internal/tui"
	"github.com/badiwidya/mork/internal/watch"
)

const tuiPerfSize100KB = 100 * 1024

func makeTUIPerfMarkdown(targetBytes int) []byte {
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

func makeTUIReloadVariant(base []byte, inserted string) []byte {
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

func BenchmarkModelFrame(b *testing.B) {
	data := makeTUIPerfMarkdown(tuiPerfSize100KB)
	panes := []struct {
		name   string
		width  int
		height int
	}{
		{name: "120x40", width: 120, height: 40},
		{name: "80x24", width: 80, height: 24},
	}
	cases := []struct {
		name string
		even tea.Msg
		odd  tea.Msg
	}{
		{name: "scroll_line", even: keyMsg('j'), odd: keyMsg('k')},
		{name: "scroll_page", even: keyMsg('f'), odd: keyMsg('b')},
		{
			name: "resize",
			even: tea.WindowSizeMsg{Width: 80, Height: 24},
			odd:  tea.WindowSizeMsg{Width: 120, Height: 40},
		},
	}

	for _, pane := range panes {
		other := panes[0]
		if pane.name == other.name {
			other = panes[1]
		}
		for _, tc := range cases {
			even, odd := tc.even, tc.odd
			if tc.name == "resize" {
				// Start by resizing away from the initial pane so step 0 does not short-circuit.
				even = tea.WindowSizeMsg{Width: other.width, Height: other.height}
				odd = tea.WindowSizeMsg{Width: pane.width, Height: pane.height}
			}
			b.Run(pane.name+"/"+tc.name, func(b *testing.B) {
				s := session.New(data, pane.width, pane.height)
				s.SetDocumentName("fixture.md")
				m := tui.NewModel(s)

				b.ReportAllocs()
				step := 0
				for b.Loop() {
					msg := odd
					if step%2 == 0 {
						msg = even
					}
					step++
					updated, _ := m.Update(msg)
					model, ok := updated.(tui.Model)
					if !ok {
						b.Fatalf("Update(%T) returned %T, want tui.Model", msg, updated)
					}
					m = model
					_ = m.View()
				}
			})
		}
	}
}

func BenchmarkWatchReload(b *testing.B) {
	dir := b.TempDir()
	docPath := filepath.Join(dir, "doc.md")
	tmpPath := filepath.Join(dir, ".doc.md.tmp")

	base := makeTUIPerfMarkdown(tuiPerfSize100KB)
	v1 := makeTUIReloadVariant(base, "Inserted reload variant alpha for watch benchmark.")
	v2 := makeTUIReloadVariant(base, "Inserted reload variant beta with extra words for watch benchmark.")
	if err := os.WriteFile(docPath, v1, 0o600); err != nil {
		b.Fatalf("WriteFile(%q) error = %v", docPath, err)
	}

	s := session.New(v1, 120, 40)
	s.SetDocumentName("doc.md")
	s.SetBaseDir(dir)
	s.SetFilePath(docPath)

	ctx, cancel := context.WithCancel(b.Context())
	b.Cleanup(cancel)

	m := tui.NewModel(s, tui.WithWatcher(func(path string) (<-chan watch.Result, func(), error) {
		fctx, fcancel := context.WithCancel(ctx)
		ch, err := watch.File(fctx, path)
		if err != nil {
			fcancel()
			return nil, nil, err
		}
		return ch, fcancel, nil
	}))

	cmd := m.Init()
	if cmd == nil {
		b.Fatal("Init() returned nil cmd, want watcher reload command")
	}

	b.ReportAllocs()
	step := 0
	for b.Loop() {
		next := v1
		if step%2 == 0 {
			next = v2
		}
		step++

		if err := os.WriteFile(tmpPath, next, 0o600); err != nil {
			b.Fatalf("WriteFile(%q) error = %v", tmpPath, err)
		}
		if err := os.Rename(tmpPath, docPath); err != nil {
			b.Fatalf("Rename(%q, %q) error = %v", tmpPath, docPath, err)
		}

		msg := cmd()
		if msg == nil {
			b.Fatal("reload cmd() returned nil message")
		}
		updated, nextCmd := m.Update(msg)
		model, ok := updated.(tui.Model)
		if !ok {
			b.Fatalf("Update(%T) returned %T, want tui.Model", msg, updated)
		}
		m = model
		cmd = nextCmd
		if cmd == nil {
			b.Fatal("Update(reloadMsg) returned nil cmd, want next watcher command")
		}
		_ = m.View()
	}
}

func TestModelPerfFrameRenders(t *testing.T) {
	t.Parallel()

	data := makeTUIPerfMarkdown(tuiPerfSize100KB)
	s := session.New(data, 120, 40)
	s.SetDocumentName("fixture.md")
	m := tui.NewModel(s)

	initial := m.View().Content
	model, _ := updateModel(t, m, keyMsg('j'))
	scrolled := model.View().Content

	if scrolled == "" {
		t.Fatal("View().Content = empty, want rendered frame with status bar")
	}
	if !strings.Contains(scrolled, "fixture.md") {
		t.Errorf("View().Content missing document name %q in status bar", "fixture.md")
	}
	if scrolled == initial {
		t.Error("View().Content did not change after pressing 'j'")
	}
}
