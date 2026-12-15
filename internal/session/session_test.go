package session_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/badiwidya/mdr/internal/session"
)

func TestSessionFirstViewport(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("# Title\n\nLine 1\nLine 2\nLine 3\n"), 20, 4)
	want := []string{"\x1b[1;4;36mTitle\x1b[0m", "", "Line 1 Line 2 Line 3"}
	if got := s.VisibleLines(); !reflect.DeepEqual(got, want) {
		t.Errorf("VisibleLines() = %q, want %q", got, want)
	}
}

func TestSessionWrapsLongLines(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("abcdefghij"), 4, 3)
	want := []string{"abcd", "efgh"}
	if got := s.VisibleLines(); !reflect.DeepEqual(got, want) {
		t.Errorf("VisibleLines() = %q, want %q", got, want)
	}
}

func TestSessionWidthOne(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("abcd"), 1, 5)
	want := []string{"a", "b", "c", "d"}
	if got := s.VisibleLines(); !reflect.DeepEqual(got, want) {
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
	if got := s.VisibleLines(); !reflect.DeepEqual(got, want) {
		t.Errorf("after Resize(10,3) VisibleLines() = %q, want %q", got, want)
	}

	s.Resize(10, 2)
	if got := s.VisibleLines(); !reflect.DeepEqual(got, []string{"abcdefghij"}) {
		t.Errorf("after Resize(10,2) VisibleLines() = %q, want [abcdefghij]", got)
	}

	s.Resize(10, 1)
	if got := s.VisibleLines(); got != nil {
		t.Errorf("after Resize(10,1) VisibleLines() = %q, want nil", got)
	}

	s.Resize(4, 4)
	want = []string{"abcd", "efgh", "ij"}
	if got := s.VisibleLines(); !reflect.DeepEqual(got, want) {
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
	if !reflect.DeepEqual(got, want) {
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
