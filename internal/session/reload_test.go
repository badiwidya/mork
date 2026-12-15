package session_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/badiwidya/mdr/internal/session"
)

func TestSessionReload(t *testing.T) {
	t.Parallel()

	t.Run("reload updates preview and clamps offset", func(t *testing.T) {
		t.Parallel()

		parts := make([]string, 0, 20)
		for i := 1; i <= 20; i++ {
			parts = append(parts, fmt.Sprintf("Paragraph %02d", i))
		}
		s := session.New([]byte(strings.Join(parts, "\n\n")), 40, 6)
		s.SetDocumentName("doc.md")
		if s.HandleKey("G") {
			t.Fatal("HandleKey(G) quit = true, want false")
		}

		s.Reload([]byte("Alpha\n\nBeta\n"))

		want := []string{"Alpha", "", "Beta"}
		if got := s.VisibleLines(); !equalLines(got, want) {
			t.Errorf("VisibleLines() = %q, want %q", got, want)
		}
		status := s.StatusLine()
		if !strings.Contains(status, "All") {
			t.Errorf("StatusLine() = %q, want containing All", status)
		}
		if !strings.Contains(status, "doc.md") {
			t.Errorf("StatusLine() = %q, want docName doc.md preserved", status)
		}
	})

	t.Run("incomplete markdown unclosed fence", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("# V1\n"), 60, 10)
		s.Reload([]byte("Intro\n\n```go\nfmt.Println(\"hi\")\n"))

		joined := strings.Join(s.VisibleLines(), "\n")
		if !strings.Contains(joined, "Intro") {
			t.Errorf("VisibleLines() = %q, want containing Intro", joined)
		}
		if !strings.Contains(joined, "fmt.Println(\"hi\")") {
			t.Errorf("VisibleLines() = %q, want containing code line", joined)
		}
	})
}

func equalLines(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}
