package session

import "slices"

var (
	noLinks       = statusMessage{text: "No links"}
	noLinksInView = statusMessage{text: "No links in view"}
)

type linkOccurrence struct {
	target     *linkTarget
	imageLabel string
	index      int
	copyIndex  int
	spans      []lineSpan
}

func (l *layout) indexBlockLinks(start int, indices map[*linkTarget]int) {
	rowStart := 0
	for line := start; line < len(l.links); line++ {
		if l.anchors[line].isTableBorder {
			// Vertical tables repeat linked headers after each row separator.
			rowStart = line + 1
		}
		l.indexLinks(indices, rowStart, line)
	}
}

func (l *layout) indexLinks(indices map[*linkTarget]int, rowStart, line int) {
	for _, region := range l.links[line] {
		span := lineSpan{lineIdx: line, startCol: region.startCol, endCol: region.endCol}
		copyIndex := 0
		if i, ok := indices[region.target]; ok {
			prev := &l.occurrences[i]
			if prev.spans[0].lineIdx >= rowStart {
				prev.spans = append(prev.spans, span)
				continue
			}
			copyIndex = prev.copyIndex + 1
		}
		i := len(l.occurrences)
		indices[region.target] = i
		l.occurrences = append(l.occurrences, linkOccurrence{
			target: region.target, index: i, copyIndex: copyIndex, spans: []lineSpan{span},
		})
	}
}

func (l linkOccurrence) visible(top, bottom int) bool {
	for _, span := range l.spans {
		if span.lineIdx >= top && span.lineIdx <= bottom {
			return true
		}
	}
	return false
}

func (s *Session) syncFocusAfterLayout() {
	s.hints = nil
	if s.feedback == noLinksInView {
		s.feedback = s.search.statusText()
	}
	if s.focus == nil {
		return
	}
	for i, link := range s.layout.occurrences {
		if link.target == s.focus.target && link.copyIndex == s.focus.copyIndex &&
			link.visible(s.offset, s.offset+s.ViewportHeight()-1) {
			s.focus = &s.layout.occurrences[i]
			return
		}
	}
	s.clearFocus()
}

func (s *Session) hasLinkStatus() bool {
	return s.focus != nil || s.feedback == noLinks || s.feedback == noLinksInView
}

func (s *Session) clearFocus() {
	s.hints = nil
	if s.hasLinkStatus() {
		s.focus = nil
		s.feedback = s.search.statusText()
	}
}

func (s *Session) stepLink(dir int) {
	links := s.layout.occurrences
	if len(links) == 0 {
		s.feedback = noLinks
		return
	}
	if s.ViewportHeight() == 0 {
		return
	}
	s.feedback = statusMessage{}
	bottom := s.offset + s.ViewportHeight() - 1
	if s.focus == nil {
		s.focus = s.startingLink(dir, bottom)
	} else {
		i := (s.focus.index + dir + len(links)) % len(links)
		s.focus = &links[i]
	}
	if s.focus.visible(s.offset, bottom) {
		return
	}
	line := s.focus.nearestLine(s.offset, dir)
	if line < s.offset {
		s.setOffset(line)
	} else {
		s.setOffset(line - s.ViewportHeight() + 1)
	}
}

func (s *Session) startingLink(dir, bottom int) *linkOccurrence {
	links := s.layout.occurrences
	start := 0
	if dir < 0 {
		start = len(links) - 1
	}
	nearest := &links[start]
	distance := len(s.layout.lines) + 1
	for i := start; i >= 0 && i < len(links); i += dir {
		link := &links[i]
		if link.visible(s.offset, bottom) {
			return link
		}
		delta := (link.nearestLine(s.offset, dir) - s.offset) * dir
		if delta > 0 && delta < distance {
			nearest, distance = link, delta
		}
	}
	return nearest
}

// For a link on both sides of the viewport, reveal the fragment in the
// requested direction. When wrapping, reveal the closest edge.
func (l linkOccurrence) nearestLine(top, dir int) int {
	if dir > 0 {
		for _, span := range l.spans {
			if span.lineIdx >= top {
				return span.lineIdx
			}
		}
		return l.spans[len(l.spans)-1].lineIdx
	}
	for _, span := range slices.Backward(l.spans) {
		if span.lineIdx < top {
			return span.lineIdx
		}
	}
	return l.spans[0].lineIdx
}

func (s *Session) highlightFocus(lines []string, start int) []string {
	out := slices.Clone(lines)
	pal := paletteForTheme(s.theme)
	for _, span := range s.focus.spans {
		row := span.lineIdx - start
		if row < 0 || row >= len(out) {
			continue
		}
		if label := s.focus.imageLabel; label != "" {
			line := styledLine{base: pal.baseOpen()}
			for _, cell := range hintCells(out[row], span.startCol) {
				line.write(cell.open, cell.text)
			}
			line.write(pal.focusOpen, label)
			out[row] = pal.padSurfaceLine(line.finish(), span.startCol+cellWidth(label), s.width)
			break
		}
		cols := matchColSpan{startCol: span.startCol, endCol: span.endCol, open: pal.focusOpen}
		out[row] = highlightLine(out[row], []matchColSpan{cols})
	}
	return out
}
