package session

import (
	"github.com/rivo/uniseg"
)

var helpEntries = []string{
	"Keyboard Shortcuts",
	"  j / k                 Scroll down / up one line",
	"  Ctrl+d / Ctrl+u       Scroll down / up half a viewport",
	"  f / b                 Scroll down / up one viewport (tmux-safe)",
	"  Ctrl+f / Ctrl+b       Scroll down / up one viewport",
	"  gg / G                Jump to start / end of document",
	"  h / l                 Go back / forward in history",
	"  ]h/[h, ]c/[c          Jump to next / previous heading or code block",
	"  t                     Toggle table of contents",
	"  ?                     Open this help",
	"  q / Esc               Close help or contents (q quits while reading)",
	"  /, n / N              Search text, next / previous match",
	"  Tab / Shift+Tab       Focus next / previous link",
	"  gl                    Type a hint to focus a visible link",
	"  Enter / Esc           Open focused link / cancel hints or clear focus",
	"  Mouse wheel           Scroll 3 rows under the pointer",
}

func helpLines(width, height int, pal palette) []string {
	if width <= 0 || height <= 0 {
		return nil
	}
	n := min(height, len(helpEntries))
	lines := make([]string, 0, n)
	for _, line := range helpEntries[:n] {
		truncated := truncateRunes(line, width)
		lines = append(lines, pal.padSurfaceLine(truncated, uniseg.StringWidth(truncated), width))
	}
	return lines
}
