package session_test

import (
	"errors"
	"fmt"
	"io/fs"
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

	t.Run("failed reloads retain preview and sanitize", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("# V1\n"), 80, 10)
		s.SetDocumentName("doc.md")
		s.ReloadFailed(fs.ErrNotExist)
		maliciousPath := "bad \x1b[31mpath\x1b[0m\r\n"
		s.ReloadFailed(errors.New(maliciousPath))
		s.ReloadFailed(nil)

		if s.HandleKey("?") {
			t.Fatal("HandleKey(?) quit = true, want false")
		}
		if s.HandleKey("q") {
			t.Fatal("HandleKey(q) in help quit = true, want false")
		}

		joined := strings.Join(s.VisibleLines(), "\n")
		if !strings.Contains(joined, "V1") {
			t.Errorf("VisibleLines() = %q, want containing V1", joined)
		}
		status := s.StatusLine()
		if !strings.Contains(status, "doc.md") {
			t.Errorf("StatusLine() = %q, want containing doc.md", status)
		}
		if !strings.Contains(status, "reload failed") {
			t.Errorf("StatusLine() = %q, want containing reload failed warning", status)
		}
		if !strings.Contains(status, "bad path") {
			t.Errorf("StatusLine() = %q, want containing sanitized bad path", status)
		}
		for _, r := range []rune{'\x1b', '\r', '\n'} {
			if strings.ContainsRune(status, r) {
				t.Errorf("StatusLine() = %q, want no %q", status, r)
			}
		}
	})

	t.Run("successful reload replaces preview and clears", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("# V1\n"), 80, 10)
		s.SetDocumentName("doc.md")
		s.ReloadFailed(fs.ErrNotExist)

		s.Reload([]byte("# V2\n"))

		joined := strings.Join(s.VisibleLines(), "\n")
		if !strings.Contains(joined, "V2") {
			t.Errorf("VisibleLines() = %q, want containing V2", joined)
		}
		if strings.Contains(joined, "V1") {
			t.Errorf("VisibleLines() = %q, want not containing V1", joined)
		}
		status := s.StatusLine()
		if !strings.Contains(status, "doc.md") {
			t.Errorf("StatusLine() = %q, want containing doc.md", status)
		}
		if strings.Contains(status, "reload failed") {
			t.Errorf("StatusLine() = %q, want no reload failed warning", status)
		}
	})

	t.Run("failed reload overrides stale feedback but keeps modal prompts", func(t *testing.T) {
		t.Parallel()

		s := session.New([]byte("[Broken](missing.md)\n"), 80, 10)
		s.SetDocumentName("doc.md")
		s.SetBaseDir(t.TempDir())
		s.HandleClick(0, 0)
		if !strings.Contains(s.StatusLine(), "cannot open") {
			t.Fatalf("StatusLine() = %q, want stale link error feedback", s.StatusLine())
		}

		s.ReloadFailed(fs.ErrNotExist)
		status := s.StatusLine()
		if !strings.Contains(status, "reload failed") {
			t.Errorf("StatusLine() = %q, want reload failed warning after stale feedback", status)
		}

		if s.HandleKey("g") {
			t.Fatal("HandleKey(g) quit = true, want false")
		}
		s.ReloadFailed(fs.ErrPermission)
		if got := s.StatusLine(); !strings.Contains(got, "doc.md · g") {
			t.Errorf("StatusLine() = %q, want pending g prompt preserved", got)
		}
		if s.HandleKey("esc") {
			t.Fatal("HandleKey(esc) quit = true, want false")
		}
		if got := s.StatusLine(); !strings.Contains(got, "reload failed") {
			t.Errorf("StatusLine() = %q, want reload failed warning after cancelling g", got)
		}

		if s.HandleKey("?") {
			t.Fatal("HandleKey(?) quit = true, want false")
		}
		s.ReloadFailed(fs.ErrNotExist)
		if got := s.StatusLine(); !strings.Contains(got, "Help") {
			t.Errorf("StatusLine() = %q, want help prompt preserved", got)
		}
		if s.HandleKey("esc") {
			t.Fatal("HandleKey(esc) in help quit = true, want false")
		}
		if got := s.StatusLine(); !strings.Contains(got, "reload failed") {
			t.Errorf("StatusLine() = %q, want reload failed warning after closing help", got)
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
