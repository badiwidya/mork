package session_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rivo/uniseg"

	"github.com/badiwidya/mdr/internal/session"
)

func listWriteFile(t *testing.T, path, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll(%q) error = %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile(%q) error = %v", path, err)
	}
}

func listStripANSI(s string) string {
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

func TestListUnorderedAndOrderedMarkers(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		content string
		want    []string
	}{
		{
			name:    "unordered",
			content: "- Alpha\n- Beta\n",
			want: []string{
				"\x1b[2m• \x1b[0mAlpha",
				"\x1b[2m• \x1b[0mBeta",
			},
		},
		{
			name:    "ordered",
			content: "1. First\n2. Second\n",
			want: []string{
				"\x1b[2m1. \x1b[0mFirst",
				"\x1b[2m2. \x1b[0mSecond",
			},
		},
		{
			name:    "custom start",
			content: "3. Third\n4. Fourth\n",
			want: []string{
				"\x1b[2m3. \x1b[0mThird",
				"\x1b[2m4. \x1b[0mFourth",
			},
		},
		{
			name:    "zero start",
			content: "0. Zero\n1. One\n",
			want: []string{
				"\x1b[2m0. \x1b[0mZero",
				"\x1b[2m1. \x1b[0mOne",
			},
		},
		{
			name:    "empty item keeps bullet",
			content: "- \n- Beta\n",
			want: []string{
				"\x1b[2m• \x1b[0m",
				"\x1b[2m• \x1b[0mBeta",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := visibleLines(t, tt.content, 40)
			if !slices.Equal(got, tt.want) {
				t.Errorf("VisibleLines() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestListMixedNesting(t *testing.T) {
	t.Parallel()

	got := visibleLines(t, "1. Top\n   - Sub bullet\n     1. Deep num\n2. Next\n", 40)
	want := []string{
		"\x1b[2m1. \x1b[0mTop",
		"   \x1b[2m• \x1b[0mSub bullet",
		"     \x1b[2m1. \x1b[0mDeep num",
		"\x1b[2m2. \x1b[0mNext",
	}
	if !slices.Equal(got, want) {
		t.Errorf("VisibleLines() = %q, want %q", got, want)
	}

	got = visibleLines(t, "-\n  - Sub\n", 40)
	want = []string{
		"\x1b[2m• \x1b[0m",
		"  \x1b[2m• \x1b[0mSub",
	}
	if !slices.Equal(got, want) {
		t.Errorf("VisibleLines() = %q, want %q", got, want)
	}
}

func TestListBlockquoteInsideItem(t *testing.T) {
	t.Parallel()

	got := visibleLines(t, "- Outer\n  > - Inner\n", 40)
	want := []string{
		"\x1b[2m• \x1b[0mOuter",
		"",
		"\x1b[2m│ \x1b[0m  \x1b[2m• \x1b[0mInner",
	}
	if !slices.Equal(got, want) {
		t.Errorf("VisibleLines() = %q, want %q", got, want)
	}
}

func TestListWrappedContinuationAlignment(t *testing.T) {
	t.Parallel()

	t.Run("unordered hanging indent", func(t *testing.T) {
		t.Parallel()

		got := visibleLines(t, "- one two three four\n", 12)
		want := []string{
			"\x1b[2m• \x1b[0mone two",
			"  three four",
		}
		if !slices.Equal(got, want) {
			t.Errorf("VisibleLines() = %q, want %q", got, want)
		}
	})

	t.Run("nested ordered hanging indent", func(t *testing.T) {
		t.Parallel()

		// A sublist starting at 10 cannot interrupt the parent paragraph
		// (CommonMark), so the blank line makes it a nested list; the
		// loose outer list keeps a blank line before the sublist.
		got := visibleLines(t, "1. parent\n\n   10. alpha beta gamma\n", 16)
		want := []string{
			"\x1b[2m1. \x1b[0mparent",
			"",
			"   \x1b[2m10. \x1b[0malpha",
			"       beta",
			"       gamma",
		}
		if !slices.Equal(got, want) {
			t.Errorf("VisibleLines() = %q, want %q", got, want)
		}
	})

	t.Run("narrow pane deeply nested", func(t *testing.T) {
		t.Parallel()

		got := visibleLines(t, "1. Top\n   - Sub bullet\n     1. Deep num\n2. Next\n", 3)
		if len(got) == 0 {
			t.Fatal("VisibleLines() = [], want rendered lines")
		}
		for _, line := range got {
			if w := uniseg.StringWidth(listStripANSI(line)); w > 3 {
				t.Errorf("line %q width = %d, want <= 3", line, w)
			}
		}
	})

	t.Run("link inside list item", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name string
			x    int
			want string
		}{
			{name: "guide start", x: 6, want: "a.md"},
			{name: "guide end", x: 10, want: "a.md"},
			{name: "bullet", x: 0, want: ""},
			{name: "bullet space", x: 1, want: ""},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				dir := t.TempDir()
				listWriteFile(t, filepath.Join(dir, "a.md"), "# Target\n")
				s := session.New([]byte("- See [guide](a.md)\n"), 40, 6)
				s.SetBaseDir(dir)
				s.SetDocumentName("README.md")
				before := s.VisibleLines()
				beforeStatus := s.StatusLine()

				s.HandleClick(tt.x, 0)

				if tt.want == "" {
					if got := s.VisibleLines(); !slices.Equal(got, before) {
						t.Errorf("VisibleLines() = %q, want unchanged %q", got, before)
					}
					if got := s.StatusLine(); got != beforeStatus {
						t.Errorf("StatusLine() = %q, want unchanged %q", got, beforeStatus)
					}
					return
				}
				if joined := strings.Join(s.VisibleLines(), "\n"); !strings.Contains(joined, "Target") {
					t.Errorf("VisibleLines() = %q, want containing Target", s.VisibleLines())
				}
				if status := s.StatusLine(); !strings.Contains(status, tt.want) {
					t.Errorf("StatusLine() = %q, want containing %q", status, tt.want)
				}
			})
		}
	})

	t.Run("wrapped link fragments in list item", func(t *testing.T) {
		t.Parallel()

		// At width 14 the label wraps: "alpha" ends line 0 (columns 6-10)
		// and "beta" continues line 1 under the hanging indent (columns 2-5).
		tests := []struct {
			name string
			x    int
			y    int
			want string
		}{
			{name: "alpha start", x: 6, y: 0, want: "a.md"},
			{name: "alpha end", x: 10, y: 0, want: "a.md"},
			{name: "beta start", x: 2, y: 1, want: "a.md"},
			{name: "beta end", x: 5, y: 1, want: "a.md"},
			{name: "bullet", x: 0, y: 0, want: ""},
			{name: "continuation indent", x: 1, y: 1, want: ""},
			{name: "word after link", x: 7, y: 1, want: ""},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				dir := t.TempDir()
				listWriteFile(t, filepath.Join(dir, "a.md"), "# Target\n")
				s := session.New([]byte("- See [alpha beta](a.md) more words here\n"), 14, 6)
				s.SetBaseDir(dir)
				s.SetDocumentName("README.md")
				before := s.VisibleLines()
				beforeStatus := s.StatusLine()

				s.HandleClick(tt.x, tt.y)

				if tt.want == "" {
					if got := s.VisibleLines(); !slices.Equal(got, before) {
						t.Errorf("VisibleLines() = %q, want unchanged %q", got, before)
					}
					if got := s.StatusLine(); got != beforeStatus {
						t.Errorf("StatusLine() = %q, want unchanged %q", got, beforeStatus)
					}
					return
				}
				if joined := strings.Join(s.VisibleLines(), "\n"); !strings.Contains(joined, "Target") {
					t.Errorf("VisibleLines() = %q, want containing Target", s.VisibleLines())
				}
				if status := s.StatusLine(); !strings.Contains(status, tt.want) {
					t.Errorf("StatusLine() = %q, want containing %q", status, tt.want)
				}
			})
		}
	})

	t.Run("resize keeps list passage", func(t *testing.T) {
		t.Parallel()

		content := "- Alpha one two three\n- Beta four five six\n- Gamma seven eight nine\n"
		s := session.New([]byte(content), 24, 3)
		reflowScrollUntilTopContains(t, s, "Beta")

		s.Resize(12, 3)
		reflowWantTopContains(t, s, "Beta")
		s.Resize(24, 3)
		reflowWantTopContains(t, s, "Beta")
	})
}

func TestListTaskStatesDistinctAndReadOnly(t *testing.T) {
	t.Parallel()

	t.Run("checked and unchecked states", func(t *testing.T) {
		t.Parallel()

		got := visibleLines(t, "- [ ] Open task\n- [x] Done task\n- [X] Also done\n", 40)
		want := []string{
			"\x1b[2m• \x1b[0m\x1b[2m[ ]\x1b[0m Open task",
			"\x1b[2m• \x1b[0m\x1b[32m[x]\x1b[0m Done task",
			"\x1b[2m• \x1b[0m\x1b[32m[x]\x1b[0m Also done",
		}
		if !slices.Equal(got, want) {
			t.Errorf("VisibleLines() = %q, want %q", got, want)
		}
	})

	t.Run("bare task item", func(t *testing.T) {
		t.Parallel()

		got := visibleLines(t, "- [ ]\n- [x] Done\n", 40)
		want := []string{
			"\x1b[2m• \x1b[0m\x1b[2m[ ]\x1b[0m ",
			"\x1b[2m• \x1b[0m\x1b[32m[x]\x1b[0m Done",
		}
		if !slices.Equal(got, want) {
			t.Errorf("VisibleLines() = %q, want %q", got, want)
		}
	})

	t.Run("nested task", func(t *testing.T) {
		t.Parallel()

		got := visibleLines(t, "- Outer\n  - [x] Sub done\n", 40)
		want := []string{
			"\x1b[2m• \x1b[0mOuter",
			"  \x1b[2m• \x1b[0m\x1b[32m[x]\x1b[0m Sub done",
		}
		if !slices.Equal(got, want) {
			t.Errorf("VisibleLines() = %q, want %q", got, want)
		}
	})

	t.Run("wrapped task hanging indent", func(t *testing.T) {
		t.Parallel()

		got := visibleLines(t, "- [ ] one two three four\n", 16)
		want := []string{
			"\x1b[2m• \x1b[0m\x1b[2m[ ]\x1b[0m one two",
			"      three four",
		}
		if !slices.Equal(got, want) {
			t.Errorf("VisibleLines() = %q, want %q", got, want)
		}
	})

	t.Run("clicks and keys leave tasks and file unchanged", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		path := filepath.Join(dir, "tasks.md")
		content := "- [ ] Open task\n- [x] Done task\n- [X] Also done\n"
		listWriteFile(t, path, content)

		s := session.New([]byte(content), 40, 10)
		before := s.VisibleLines()

		// Bullet occupies columns 0-1, the checkbox columns 2-4.
		for _, tc := range []struct{ x, y int }{
			{x: 2, y: 0},
			{x: 3, y: 0},
			{x: 4, y: 0},
			{x: 2, y: 1},
			{x: 3, y: 1},
			{x: 4, y: 1},
			{x: 2, y: 2},
			{x: 4, y: 2},
		} {
			s.HandleClick(tc.x, tc.y)
		}
		for _, key := range []string{"enter", "space", "x"} {
			if s.HandleKey(key) {
				t.Errorf("HandleKey(%q) = true, want false", key)
			}
		}

		if got := s.VisibleLines(); !slices.Equal(got, before) {
			t.Errorf("VisibleLines() = %q, want unchanged %q", got, before)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile(%q) error = %v", path, err)
		}
		if string(raw) != content {
			t.Errorf("file content = %q, want unchanged %q", raw, content)
		}
	})
}
