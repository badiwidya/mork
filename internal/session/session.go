package session

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/badiwidya/mdr/internal/sanitize"
	"github.com/badiwidya/mdr/internal/source"
)

type Session struct {
	doc       document
	layout    layout
	anchor    lineAnchor
	docName   string
	baseDir   string
	feedback  string
	width     int
	height    int
	offset    int
	pendingG  bool
	helpOpen  bool
	hasAnchor bool
}

func New(content []byte, width, height int) *Session {
	s := &Session{doc: parseDocument(content)}
	s.Resize(width, height)
	return s
}

func (s *Session) SetDocumentName(name string) {
	s.docName = sanitize.Diagnostic(name)
}

func (s *Session) SetBaseDir(dir string) {
	s.baseDir = dir
}

func (s *Session) HandleClick(x, y int) {
	if s.helpOpen {
		return
	}
	if x < 0 || y < 0 || y >= s.ViewportHeight() {
		return
	}
	dest, ok := s.layout.linkAt(s.offset+y, x)
	if !ok {
		return
	}
	targetPath, err := resolveLocalLink(s.baseDir, dest)
	if err != nil {
		s.feedback = sanitize.Diagnostic(err.Error())
		return
	}
	content, err := source.LoadFile(targetPath)
	if err != nil {
		s.feedback = sanitize.Diagnostic(err.Error())
		return
	}
	s.openDocument(targetPath, content)
}

func (s *Session) setDocument(content []byte) {
	s.doc = parseDocument(content)
	if s.width > 0 {
		s.layout = buildLayout(s.doc, s.width)
	} else {
		s.layout = layout{}
	}
}

func (s *Session) openDocument(targetPath string, content []byte) {
	s.setDocument(content)
	clean := filepath.Clean(targetPath)
	s.docName = sanitize.Diagnostic(filepath.Base(clean))
	s.baseDir = filepath.Dir(clean)
	s.offset = 0
	s.hasAnchor = false
	s.pendingG = false
	s.feedback = ""
}

func (s *Session) Reload(content []byte) {
	s.setDocument(content)
	s.hasAnchor = false
	s.clampOffset()
}

func (s *Session) Resize(width, height int) {
	if !s.hasAnchor && len(s.layout.anchors) > 0 {
		s.anchor = s.layout.anchors[min(s.offset, len(s.layout.anchors)-1)]
		s.hasAnchor = true
	}
	s.width = max(0, width)
	s.height = max(0, height)
	if s.width == 0 {
		s.layout = layout{}
	} else if s.width != s.layout.width {
		s.layout = buildLayout(s.doc, s.width)
	}
	if s.hasAnchor && len(s.layout.anchors) > 0 {
		s.offset = s.layout.lineForAnchor(s.anchor)
	}
	s.clampOffset()
}

func (s *Session) ViewportHeight() int {
	return max(0, s.height-1)
}

func (s *Session) VisibleLines() []string {
	vh := s.ViewportHeight()
	if s.width <= 0 || vh <= 0 {
		return nil
	}
	if s.helpOpen {
		return helpLines(s.width, vh)
	}
	if len(s.layout.lines) == 0 {
		return nil
	}
	start := min(s.offset, len(s.layout.lines))
	end := min(start+vh, len(s.layout.lines))
	return slices.Clone(s.layout.lines[start:end])
}

func (s *Session) StatusLine() string {
	if s.width <= 0 || s.height <= 0 {
		return ""
	}
	return formatStatusLine(s.width, s.leftText(), s.progressText())
}

func (s *Session) leftText() string {
	if s.docName != "" && s.feedback != "" {
		return s.docName + " · " + s.feedback
	}
	if s.feedback != "" {
		return s.feedback
	}
	return s.docName
}

func (s *Session) progressText() string {
	maxOff := s.maxOffset()
	switch {
	case len(s.layout.lines) == 0 || maxOff == 0:
		return "All"
	case s.offset == 0:
		return "Top"
	case s.offset >= maxOff:
		return "Bot"
	default:
		pct := min(99, max(1, (s.offset*100+maxOff/2)/maxOff))
		return fmt.Sprintf("%d%%", pct)
	}
}

func formatStatusLine(width int, left, right string) string {
	if width <= 0 {
		return ""
	}
	if width < 4 {
		text := right
		if text == "" {
			text = left
		}
		clipped := truncateRunes(text, width)
		return clipped + strings.Repeat(" ", width-utf8.RuneCountInString(clipped))
	}

	inner := width - 2
	rightLen := utf8.RuneCountInString(right)
	if rightLen >= inner {
		return " " + truncateRunes(right, inner) + " "
	}
	maxLeft := inner - rightLen - 1
	if left == "" || maxLeft <= 0 {
		return " " + strings.Repeat(" ", inner-rightLen) + right + " "
	}
	truncLeft := truncateRunes(left, maxLeft)
	gap := inner - utf8.RuneCountInString(truncLeft) - rightLen
	return " " + truncLeft + strings.Repeat(" ", gap) + right + " "
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	if maxRunes == 1 {
		return string(runes[:1])
	}
	return string(runes[:maxRunes-1]) + "…"
}

func (s *Session) HandleKey(key string) bool {
	if s.helpOpen {
		return s.handleHelpKey(key)
	}
	return s.handleReadingKey(key)
}

func (s *Session) handleHelpKey(key string) bool {
	if key == "q" || key == "esc" {
		s.helpOpen = false
		s.feedback = ""
	}
	return false
}

func (s *Session) handleReadingKey(key string) bool {
	if key == "g" {
		if s.pendingG {
			s.pendingG = false
			s.feedback = ""
			s.setOffset(0)
			return false
		}
		s.pendingG = true
		s.feedback = "g"
		return false
	}
	if s.pendingG {
		s.pendingG = false
		s.feedback = ""
		if key == "esc" {
			return false
		}
	}

	switch key {
	case "q":
		return true
	case "?":
		s.helpOpen = true
		s.feedback = "Help — q/Esc to close"
	case "j":
		s.scrollBy(1)
	case "k":
		s.scrollBy(-1)
	case "ctrl+d":
		s.scrollBy(s.halfPageStep())
	case "ctrl+u":
		s.scrollBy(-s.halfPageStep())
	case "f", "ctrl+f":
		s.scrollBy(s.pageStep())
	case "b", "ctrl+b":
		s.scrollBy(-s.pageStep())
	case "G", "shift+g":
		s.setOffset(s.maxOffset())
	}
	return false
}

func (s *Session) maxOffset() int {
	vh := s.ViewportHeight()
	if vh <= 0 || len(s.layout.lines) <= vh {
		return 0
	}
	return len(s.layout.lines) - vh
}

func (s *Session) clampOffset() {
	s.offset = min(max(0, s.offset), s.maxOffset())
}

func (s *Session) setOffset(offset int) {
	s.offset = offset
	s.clampOffset()
	s.hasAnchor = false
}

func (s *Session) scrollBy(delta int) {
	s.setOffset(s.offset + delta)
}

func (s *Session) halfPageStep() int {
	vh := s.ViewportHeight()
	if vh <= 0 {
		return 0
	}
	return max(1, vh/2)
}

func (s *Session) pageStep() int {
	vh := s.ViewportHeight()
	if vh <= 0 {
		return 0
	}
	return vh
}
