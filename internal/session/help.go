package session

var helpEntries = []string{
	"Keyboard Shortcuts",
	"",
	"  j / k                 Scroll down / up one line",
	"  Ctrl+d / Ctrl+u       Scroll down / up half a viewport",
	"  f / b                 Scroll down / up one viewport (tmux-safe)",
	"  Ctrl+f / Ctrl+b       Scroll down / up one viewport",
	"  gg / G                Jump to start / end of document",
	"  h / l                 Go back / forward in history",
	"  ]h / [h               Jump to next / previous heading",
	"  ?                     Open this help",
	"  q / Esc               Close help (q quits while reading)",
}

func helpLines(width, height int) []string {
	if width <= 0 || height <= 0 {
		return nil
	}
	n := min(height, len(helpEntries))
	lines := make([]string, 0, n)
	for _, line := range helpEntries[:n] {
		lines = append(lines, truncateRunes(line, width))
	}
	return lines
}
