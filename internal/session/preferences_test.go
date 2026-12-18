package session_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rivo/uniseg"

	"github.com/badiwidya/mdr/internal/config"
	"github.com/badiwidya/mdr/internal/session"
)

func prefVisualWidth(line string) int {
	return uniseg.StringWidth(listStripANSI(line))
}

func TestPreferencesThemesRenderDistinctSurfaces(t *testing.T) {
	t.Parallel()

	content := "# Title\n\nHello `code` and [guide](a.md)\n\n- [ ] Open task\n- [x] Done task\n\n> Quoted text\n\n---\n"
	tests := []struct {
		name      string
		theme     config.Theme
		wantBG    string
		wantFG    string
		wantCodes []string
	}{
		{name: "terminal", theme: config.ThemeTerminal},
		{
			name:      "light",
			theme:     config.ThemeLight,
			wantBG:    "48;2;250;250;248",
			wantFG:    "38;2;36;41;47",
			wantCodes: []string{"38;2;9;105;218", "38;2;26;127;55", "38;2;149;56;0"},
		},
		{
			name:      "dark",
			theme:     config.ThemeDark,
			wantBG:    "48;2;24;26;31",
			wantFG:    "38;2;220;223;228",
			wantCodes: []string{"38;2;97;175;239", "38;2;152;195;121", "38;2;229;192;123"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := session.New([]byte(content), 40, 20)
			s.SetTheme(tt.theme)
			lines := s.VisibleLines()
			if len(lines) == 0 {
				t.Fatal("VisibleLines() = [], want rendered lines")
			}
			joined := strings.Join(lines, "\n")
			for _, want := range []string{"Title", "Hello", "code", "guide", "Open task", "Done task", "Quoted text"} {
				if !strings.Contains(listStripANSI(joined), want) {
					t.Errorf("VisibleLines() stripped = %q, want containing %q", listStripANSI(joined), want)
				}
			}
			if strings.Contains(s.StatusLine(), "\x1b") {
				t.Errorf("StatusLine() = %q, want no escape", s.StatusLine())
			}

			if tt.wantBG == "" {
				if strings.Contains(joined, "48;2;") || strings.Contains(joined, "38;2;") {
					t.Errorf("terminal VisibleLines() = %q, want no truecolor bg/fg SGR", joined)
				}
				return
			}

			if !strings.Contains(joined, tt.wantBG) {
				t.Errorf("VisibleLines() = %q, want bg %q", joined, tt.wantBG)
			}
			if !strings.Contains(joined, tt.wantFG) {
				t.Errorf("VisibleLines() = %q, want fg %q", joined, tt.wantFG)
			}
			for _, code := range tt.wantCodes {
				if !strings.Contains(joined, code) {
					t.Errorf("VisibleLines() = %q, want containing %q", joined, code)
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

func TestPreferencesSurfacePaddingAccountsForTabs(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("```\n\tcode here\n```\n"), 40, 10)
	s.SetTheme(config.ThemeLight)
	for _, line := range s.VisibleLines() {
		col := 0
		for _, r := range listStripANSI(line) {
			if r == '\t' {
				col += 8 - col%8
			} else {
				col += uniseg.StringWidth(string(r))
			}
		}
		if col != 40 {
			t.Errorf("line %q terminal-expanded width = %d, want 40", line, col)
		}
	}
}

func TestPreferencesThemeUnknownFallsBackToTerminal(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("hello\n"), 40, 5)
	s.SetTheme(config.ThemeDark)
	s.SetTheme(config.ThemeUnknown)
	joined := strings.Join(s.VisibleLines(), "\n")
	if strings.Contains(joined, "48;2;") {
		t.Errorf("VisibleLines() = %q, want terminal palette without bg", joined)
	}
}

func TestPreferencesHelpLinesCarrySurface(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("hello\n"), 40, 10)
	s.SetTheme(config.ThemeLight)
	if s.HandleKey("?") {
		t.Fatal("HandleKey(?) = true, want false")
	}
	lines := s.VisibleLines()
	if len(lines) == 0 {
		t.Fatal("VisibleLines() = [], want help lines")
	}
	for _, line := range lines {
		if !strings.Contains(line, "48;2;250;250;248") {
			t.Errorf("help line %q, want light bg SGR", line)
		}
		if w := prefVisualWidth(line); w != 40 {
			t.Errorf("help line %q visual width = %d, want 40", line, w)
		}
	}
}

func TestPreferencesMaxWidthCenteringAndWrapping(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		paneWidth   int
		maxWidth    int
		setMaxWidth bool
		content     string
		want        []string
	}{
		{
			name:      "default 100 centers in 160 pane",
			paneWidth: 160,
			content:   "0123456789",
			want:      []string{strings.Repeat(" ", 30) + "0123456789"},
		},
		{
			name:      "default 100 wraps at 100 in 160 pane",
			paneWidth: 160,
			content:   strings.Repeat("a", 150),
			want: []string{
				strings.Repeat(" ", 30) + strings.Repeat("a", 100),
				strings.Repeat(" ", 30) + strings.Repeat("a", 50),
			},
		},
		{
			name:        "custom 60 centers in 100 pane",
			paneWidth:   100,
			maxWidth:    60,
			setMaxWidth: true,
			content:     strings.Repeat("a", 120),
			want: []string{
				strings.Repeat(" ", 20) + strings.Repeat("a", 60),
				strings.Repeat(" ", 20) + strings.Repeat("a", 60),
			},
		},
		{
			name:        "narrower pane than max_width uses full width",
			paneWidth:   40,
			maxWidth:    100,
			setMaxWidth: true,
			content:     strings.Repeat("a", 90),
			want: []string{
				strings.Repeat("a", 40),
				strings.Repeat("a", 40),
				strings.Repeat("a", 10),
			},
		},
		{
			name:        "zero uses full width",
			paneWidth:   140,
			maxWidth:    0,
			setMaxWidth: true,
			content:     strings.Repeat("a", 120),
			want:        []string{strings.Repeat("a", 120)},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := session.New([]byte(tt.content), tt.paneWidth, 20)
			if tt.setMaxWidth {
				s.SetMaxWidth(tt.maxWidth)
			}
			if got := s.VisibleLines(); !slices.Equal(got, tt.want) {
				t.Errorf("VisibleLines() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPreferencesClickAccuracyWithMaxWidth(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		maxWidth    int
		setMaxWidth bool
		x           int
	}{
		{name: "centered link at margin", maxWidth: 60, setMaxWidth: true, x: 40},
		{name: "full width link at zero", maxWidth: 0, setMaxWidth: true, x: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			linkWriteFile(t, filepath.Join(dir, "a.md"), "# Target\n")
			s := session.New([]byte("[guide](a.md) text\n"), 140, 6)
			s.SetBaseDir(dir)
			s.SetDocumentName("README.md")
			if tt.setMaxWidth {
				s.SetMaxWidth(tt.maxWidth)
			}
			s.HandleClick(tt.x, 0)
			linkWantVisibleContains(t, s, "Target")
			linkWantStatusContains(t, s, "a.md")
		})
	}
}
