package session

import "slices"

type Session struct {
	doc    document
	layout layout
	width  int
	height int
}

func New(content []byte, width, height int) *Session {
	s := &Session{doc: parseDocument(content)}
	s.Resize(width, height)
	return s
}

func (s *Session) Resize(width, height int) {
	s.width = max(0, width)
	s.height = max(0, height)
	if s.width == 0 {
		s.layout = layout{}
		return
	}
	if s.width != s.layout.width {
		s.layout = buildLayout(s.doc, s.width)
	}
}

func (s *Session) VisibleLines() []string {
	if s.width <= 0 || s.height <= 0 || len(s.layout.lines) == 0 {
		return nil
	}
	return slices.Clone(s.layout.lines[:min(s.height, len(s.layout.lines))])
}
