package session

import (
	"strings"

	"github.com/badiwidya/mork/internal/config"
	"github.com/badiwidya/mork/internal/sanitize"
)

type statusMessage struct {
	text string
	open string
}

func statusError(text string) statusMessage {
	return statusMessage{text: sanitize.Diagnostic(text), open: "\x1b[31m"}
}

// StatusLine returns plain text with spaces in place of the decorative rule.
func (s *Session) StatusLine() string {
	return s.statusLine(false)
}

func (s *Session) StyledStatusLine() string {
	if s.theme == config.ThemeTerminal {
		return s.statusLine(true)
	}
	status := s.StatusLine()
	if status == "" {
		return ""
	}
	return paletteForTheme(s.theme).statusOpen + status + sgrReset
}

func (s *Session) statusLine(terminal bool) string {
	if s.width <= 0 || s.height <= 0 {
		return ""
	}

	progress := truncateRunes(s.progressText(), s.width)
	space := s.width - cellWidth(progress)
	count := s.search.countText()
	if s.helpOpen || s.pendingKey != "" || len(count)+1 > space {
		count = ""
	}
	if count != "" {
		space -= len(count) + 1
	}

	var line styledLine
	gap := space
	if space >= 2 {
		line.write("", " ")
		used := s.writeStatusLeft(&line, space-3, terminal)
		progress += " "
		gap = space - used - 2
	}
	var countOpen, badgeOpen string
	if terminal {
		countOpen, badgeOpen = "\x1b[36m", "\x1b[30;46m"
	}
	switch {
	case terminal && gap >= 4:
		// Leave a space on each side of the rule and one inside the badge.
		line.write("", " ")
		line.write("\x1b[2m", strings.Repeat("─", gap-3))
		line.write("", " ")
		progress = " " + progress
	case space == 1 && count == "":
		progress = " " + progress
	default:
		line.write("", strings.Repeat(" ", gap))
	}
	if count != "" {
		line.write(countOpen, count)
		line.write("", " ")
	}
	line.write(badgeOpen, progress)
	return line.finish()
}

func (s *Session) writeStatusLeft(line *styledLine, width int, terminal bool) int {
	var parts []statusMessage
	var text strings.Builder
	add := func(part statusMessage) {
		if part.text == "" {
			return
		}
		if len(parts) > 0 {
			const separator = " · "
			parts = append(parts, statusMessage{text: separator})
			text.WriteString(separator)
		}
		parts = append(parts, part)
		text.WriteString(part.text)
	}
	if s.focus == nil && s.feedback != noLinks {
		add(statusMessage{text: s.docName})
	}
	add(s.feedback)
	showSearch := s.search.active() && !s.helpOpen && s.pendingKey == ""
	if s.reloadWarning != "" && (s.feedback.text == "" || showSearch) {
		add(statusMessage{text: s.reloadWarning, open: "\x1b[33m"})
	}

	if s.focus != nil {
		add(statusMessage{text: s.focus.target.dest})
	}

	// Clip the whole label before applying styles so it gets just one ellipsis.
	visible := truncateCells(text.String(), width)
	used := cellWidth(visible)
	if !terminal {
		line.write("", visible)
		return used
	}
	for _, part := range parts {
		rest, ok := strings.CutPrefix(visible, part.text)
		if !ok {
			line.write(part.open, visible)
			break
		}
		line.write(part.open, part.text)
		visible = rest
	}
	return used
}
