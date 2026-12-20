package session

import (
	"strings"
	"testing"

	"github.com/badiwidya/mork/internal/config"
)

func TestCodeHighlightingOnFirstVisibility(t *testing.T) {
	t.Parallel()

	doc := "Intro\n\n" + strings.Repeat("Filler\n\n", 5) +
		"> ```go\n> func first() {}\n> ```\n\n" +
		strings.Repeat("Filler\n\n", 5) + "```go\nfunc second() {}\n```"
	s := New([]byte(doc), 30, 5)
	var blocks []*codeData
	for _, b := range s.doc.blocks {
		if b.code != nil {
			blocks = append(blocks, b.code)
		}
	}
	if len(blocks) != 2 {
		t.Fatalf("want two code blocks, got %d", len(blocks))
	}
	first, second := blocks[0], blocks[1]

	_ = s.VisibleLines()
	if first.highlighted != nil || second.highlighted != nil {
		t.Fatal("rendering the intro highlighted an off-screen code block")
	}

	for range 3 {
		s.HandleKey("f")
	}
	got := strings.Join(s.VisibleLines(), "\n")
	if first.highlighted == nil || second.highlighted != nil {
		t.Fatal("rendering the first block should highlight only that block")
	}
	if !strings.Contains(got, "\x1b[35mfunc\x1b[0m") {
		t.Fatalf("first block has no Go keyword style: %q", got)
	}

	s.SetTheme(config.ThemeDark)
	got = strings.Join(s.VisibleLines(), "\n")
	if !strings.Contains(got, "\x1b[48;2;33;37;43;38;2;198;120;221mfunc") {
		t.Fatalf("first block has no dark Go keyword style: %q", got)
	}
	if second.highlighted != nil {
		t.Fatal("switching themes highlighted an off-screen code block")
	}

	s.Resize(32, 5)
	got = strings.Join(s.VisibleLines(), "\n")
	if !strings.Contains(got, "first") || second.highlighted != nil {
		t.Fatalf("resize lost the current code block or highlighted a hidden block: %q", got)
	}
}
