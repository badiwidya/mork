package session_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rivo/uniseg"

	"github.com/badiwidya/mork/internal/session"
)

func TestSessionFirstViewport(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("# Title\n\nLine 1\nLine 2\nLine 3\n"), 20, 4)
	want := []string{"\x1b[1;4;36mTitle\x1b[0m", "", "Line 1 Line 2 Line 3"}
	if got := s.VisibleLines(); !slices.Equal(got, want) {
		t.Errorf("VisibleLines() = %q, want %q", got, want)
	}
}

func TestSessionWrapsLongLines(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("abcdefghij"), 4, 3)
	want := []string{"abcd", "efgh"}
	if got := s.VisibleLines(); !slices.Equal(got, want) {
		t.Errorf("VisibleLines() = %q, want %q", got, want)
	}
}

func TestSessionWidthOne(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("abcd"), 1, 5)
	want := []string{"a", "b", "c", "d"}
	if got := s.VisibleLines(); !slices.Equal(got, want) {
		t.Errorf("VisibleLines() = %q, want %q", got, want)
	}
}

func TestSessionResizeAndEmpty(t *testing.T) {
	t.Parallel()

	empty := session.New([]byte(""), 80, 24)
	if got := empty.VisibleLines(); got != nil {
		t.Errorf("empty VisibleLines() = %q, want nil", got)
	}

	s := session.New([]byte("abcdefghij\nklm"), 0, 0)
	if got := s.VisibleLines(); got != nil {
		t.Errorf("zero-size VisibleLines() = %q, want nil", got)
	}

	s.Resize(10, 3)
	want := []string{"abcdefghij", "klm"}
	if got := s.VisibleLines(); !slices.Equal(got, want) {
		t.Errorf("after Resize(10,3) VisibleLines() = %q, want %q", got, want)
	}

	s.Resize(10, 2)
	if got := s.VisibleLines(); !slices.Equal(got, []string{"abcdefghij"}) {
		t.Errorf("after Resize(10,2) VisibleLines() = %q, want [abcdefghij]", got)
	}

	s.Resize(10, 1)
	if got := s.VisibleLines(); got != nil {
		t.Errorf("after Resize(10,1) VisibleLines() = %q, want nil", got)
	}

	s.Resize(4, 4)
	want = []string{"abcd", "efgh", "ij"}
	if got := s.VisibleLines(); !slices.Equal(got, want) {
		t.Errorf("after Resize(4,4) VisibleLines() = %q, want %q", got, want)
	}

	s.Resize(-1, -1)
	if got := s.VisibleLines(); got != nil {
		t.Errorf("after Resize(-1,-1) VisibleLines() = %q, want nil", got)
	}
}

func TestSessionSanitizesContent(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("\x1b[2J# Safe\x1b]0;evil\x07\nBody\x07\r\n"), 40, 5)
	want := []string{"\x1b[1;4;36mSafe\x1b[0m", "", "Body"}
	got := s.VisibleLines()
	if !slices.Equal(got, want) {
		t.Fatalf("VisibleLines() = %q, want %q", got, want)
	}
	for _, line := range got {
		if strings.ContainsRune(line, '\x07') || strings.Contains(line, "\x1b[2J") || strings.Contains(line, "\x1b]0;") {
			t.Errorf("VisibleLines() contains smuggled escape/control in %q", line)
		}
	}
	if strings.ContainsRune(got[2], '\x1b') {
		t.Errorf("plain Body line %q contains escape", got[2])
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll(%q) error = %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile(%q) error = %v", path, err)
	}
}

func newLinkedSession(dir, name, content string, width int) *session.Session {
	s := session.New([]byte(content), width, 6)
	s.SetBaseDir(dir)
	s.SetDocumentName(name)
	return s
}

func joinedVisible(s *session.Session) string {
	return strings.Join(s.VisibleLines(), "\n")
}

func wantVisibleContains(t *testing.T, s *session.Session, want string) {
	t.Helper()
	if got := joinedVisible(s); !strings.Contains(got, want) {
		t.Errorf("VisibleLines() = %q, want containing %q", got, want)
	}
}

func wantStatusContains(t *testing.T, s *session.Session, wants ...string) {
	t.Helper()
	status := s.StatusLine()
	if strings.Contains(status, "\x1b") {
		t.Errorf("StatusLine() = %q, want no escape sequence", status)
	}
	for _, want := range wants {
		if !strings.Contains(status, want) {
			t.Errorf("StatusLine() = %q, want containing %q", status, want)
		}
	}
}

func wantUnchanged(t *testing.T, s *session.Session, before []string) {
	t.Helper()
	if got := s.VisibleLines(); (got == nil) != (before == nil) || !slices.Equal(got, before) {
		t.Errorf("VisibleLines() = %q, want unchanged %q", got, before)
	}
}

func wantStatusUnchanged(t *testing.T, s *session.Session, before string) {
	t.Helper()
	if got := s.StatusLine(); got != before {
		t.Errorf("StatusLine() = %q, want unchanged %q", got, before)
	}
}

type openerRecorder struct {
	calls []string
	err   error
}

func (r *openerRecorder) open(target string) error {
	r.calls = append(r.calls, target)
	return r.err
}

func wantOpenerCalls(t *testing.T, recorder *openerRecorder, want []string) {
	t.Helper()
	if (recorder.calls == nil) != (want == nil) || !slices.Equal(recorder.calls, want) {
		t.Errorf("external opener calls = %q, want %q", recorder.calls, want)
	}
}

func stripANSI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
				j++
			}
			i = j + 1
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func visibleLines(t *testing.T, content string, width int) []string {
	t.Helper()

	return session.New([]byte(content), width, 20).VisibleLines()
}

func pressKeys(t *testing.T, s *session.Session, keys ...string) {
	t.Helper()
	for _, key := range keys {
		if s.HandleKey(key) {
			t.Fatalf("HandleKey(%s) quit = true, want false", key)
		}
	}
}

func clickVisibleLink(t *testing.T, s *session.Session, label string) {
	t.Helper()
	for y, line := range s.VisibleLines() {
		if strings.Contains(line, label) {
			s.HandleClick(0, y)
			return
		}
	}
	t.Fatalf("visible lines %q contain no link %q", s.VisibleLines(), label)
}

func topLine(t *testing.T, s *session.Session) string {
	t.Helper()
	lines := s.VisibleLines()
	if len(lines) == 0 {
		t.Fatalf("VisibleLines() = %q, want a top line", lines)
	}
	return lines[0]
}

func scrollUntilTopContains(t *testing.T, s *session.Session, token string) {
	t.Helper()
	for range 100 {
		if top := topLine(t, s); strings.Contains(top, token) {
			return
		}
		pressKeys(t, s, "j")
	}
	t.Fatalf("top line never contained %q; last top = %q", token, topLine(t, s))
}

func wantTopContains(t *testing.T, s *session.Session, token string) {
	t.Helper()
	if top := topLine(t, s); !strings.Contains(top, token) {
		t.Errorf("top line = %q, want containing %q", top, token)
	}
}

func wantStatusWidth(t *testing.T, s *session.Session, width int, contains ...string) string {
	t.Helper()
	status := s.StatusLine()
	if got := uniseg.StringWidth(status); got != width {
		t.Errorf("StatusLine() cell width = %d, want %d: %q", got, width, status)
	}
	if strings.ContainsAny(status, "\n\x1b") {
		t.Errorf("StatusLine() = %q, want no newline or escape", status)
	}
	for _, want := range contains {
		if !strings.Contains(status, want) {
			t.Errorf("StatusLine() = %q, want containing %q", status, want)
		}
	}
	return status
}

type externalOpenCheck struct {
	target   string
	errMsg   string
	wantErr  string
	staleErr string
}

func assertExternalOpenPreservesState(t *testing.T, s *session.Session, recorder *openerRecorder, check externalOpenCheck) {
	t.Helper()
	before := s.VisibleLines()

	s.HandleClick(0, 0)
	wantOpenerCalls(t, recorder, []string{check.target})
	wantUnchanged(t, s, before)
	wantStatusContains(t, s, "guide.md")
	if status := s.StatusLine(); strings.Contains(status, "viewer") || strings.Contains(status, "unsupported") {
		t.Errorf("StatusLine() = %q, want no error after successful external open", status)
	}

	recorder.err = errors.New(check.errMsg)
	s.HandleClick(0, 0)
	wantUnchanged(t, s, before)
	wantStatusContains(t, s, "guide.md", check.wantErr)
	if status := s.StatusLine(); strings.ContainsAny(status, "\x1b\r\n") {
		t.Errorf("StatusLine() = %q, want no escape, CR, or newline", status)
	}

	s.SetExternalOpener(nil)
	s.HandleClick(0, 0)
	wantOpenerCalls(t, recorder, []string{check.target, check.target})
	wantUnchanged(t, s, before)
	wantStatusContains(t, s, "guide.md", "external viewer unavailable")

	recorder.err = nil
	s.SetExternalOpener(recorder.open)
	s.HandleClick(0, 0)
	wantOpenerCalls(t, recorder, []string{check.target, check.target, check.target})
	wantUnchanged(t, s, before)
	if status := s.StatusLine(); strings.Contains(status, "unavailable") || strings.Contains(status, check.staleErr) {
		t.Errorf("StatusLine() = %q, want stale error cleared after successful external open", status)
	}

	pressKeys(t, s, "h")
	wantVisibleContains(t, s, "guide")
	wantStatusContains(t, s, "README.md")

	pressKeys(t, s, "l")
	wantUnchanged(t, s, before)
	wantStatusContains(t, s, "guide.md")
}
