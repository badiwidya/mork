package session

import (
	"slices"
	"strings"

	"github.com/rivo/uniseg"
)

type hintMode struct {
	choices []linkHint
	prefix  string
}

type linkHint struct {
	link  *linkOccurrence
	label string
	spans []lineSpan
}

func (s *Session) startHints() {
	var mode hintMode
	bottom := s.offset + s.ViewportHeight()
	for i := range s.layout.occurrences {
		link := &s.layout.occurrences[i]
		hint := linkHint{link: link}
		for _, span := range link.spans {
			if span.lineIdx < s.offset || span.lineIdx >= bottom || span.startCol >= s.width {
				continue
			}
			span.lineIdx -= s.offset
			span.endCol = min(span.endCol, s.width)
			hint.spans = append(hint.spans, span)
			if link.imageLabel != "" {
				// Only the first visible image row carries the placeholder.
				hint.spans[0].endCol = span.startCol + cellWidth(link.imageLabel)
				break
			}
		}
		if len(hint.spans) > 0 {
			mode.choices = append(mode.choices, hint)
		}
	}
	if len(mode.choices) == 0 {
		s.feedback = noLinksInView
		return
	}
	for i, label := range hintLabels(len(mode.choices)) {
		mode.choices[i].label = label
	}
	s.hints = &mode
}

// Replacing a label with its children keeps the set prefix-free. Expand the
// last of the shortest labels first so home-row letters stay short.
func hintLabels(count int) []string {
	const letters = "asdfghjklqwertyuiopzxcvbnm"
	labels := make([]string, min(count, len(letters)), count)
	for i := range labels {
		labels[i] = letters[i : i+1]
	}
	for len(labels) < count {
		i := len(labels) - 1
		for len(labels[i]) > len(labels[0]) {
			i--
		}
		children := make([]string, min(len(letters), count-len(labels)+1))
		for j := range children {
			children[j] = labels[i] + letters[j:j+1]
		}
		labels = slices.Replace(labels, i, i+1, children...)
	}
	return labels
}

func (s *Session) handleHintKey(key string) {
	mode := s.hints
	switch key {
	case "esc":
		s.hints = nil
		return
	case "tab", "shift+tab":
		s.hints = nil
		s.handleReadingKey(key)
		return
	case "backspace":
		mode.prefix = mode.prefix[:max(0, len(mode.prefix)-1)]
		return
	}
	if len(key) != 1 {
		return
	}
	prefix := mode.prefix + key
	for _, hint := range mode.choices {
		if hint.label == prefix {
			s.focus = hint.link
			s.feedback = statusMessage{}
			s.hints = nil
			return
		}
		if strings.HasPrefix(hint.label, prefix) {
			mode.prefix = prefix
			return
		}
	}
}

type hintCell struct {
	text     string
	open     string
	occupied bool
	bright   bool
}

func hintCells(line string, width int) []hintCell {
	cells := make([]hintCell, width)
	col, lastCol := 0, 0
	open := ""
	for line != "" {
		if strings.HasPrefix(line, "\x1b[") {
			end := consumeCSISequence(line, 0)
			open = updateSGR(open, line[:end])
			line = line[end:]
			continue
		}
		cluster, rest, w, _ := uniseg.FirstGraphemeClusterInString(line, -1)
		line = rest
		// A style change can separate a combining mark from its base.
		if w == 0 && col > 0 {
			cells[lastCol].text += cluster
			continue
		}
		if col >= width {
			break
		}
		cells[col].text += cluster
		cells[col].open = open
		lastCol = col
		col += w
	}
	for ; col < width; col++ {
		cells[col].text = " "
	}
	return cells
}

func (s *Session) hintLines(lines []string) []string {
	pal := paletteForTheme(s.theme)
	rows := make([][]hintCell, len(lines))
	for i, line := range lines {
		rows[i] = hintCells(line, s.width)
	}
	for _, hint := range s.hints.choices {
		bright := strings.HasPrefix(hint.label, s.hints.prefix)
		for _, span := range hint.spans {
			row := rows[span.lineIdx]
			if label := hint.link.imageLabel; label != "" {
				text := pal.apply(pal.spanSGR(0, styleLink, true), label)
				copy(row[span.startCol:], hintCells(text, span.endCol-span.startCol))
			}
			for col := span.startCol; col < span.endCol; col++ {
				row[col].occupied = true
				row[col].bright = bright
				if hint.link == s.focus {
					row[col].open = pal.focusOpen
				}
			}
		}
	}
	for _, hint := range s.hints.choices {
		hint.place(rows, s.hints.prefix, pal.hintOpen)
	}
	return renderHintRows(rows, pal)
}

func renderHintRows(rows [][]hintCell, pal palette) []string {
	dim := "\x1b[2m"
	if pal.hasSurface() {
		dim = pal.sgr(pal.codeCommentParam)
	}
	out := make([]string, len(rows))
	for i, row := range rows {
		var line styledLine
		for _, cell := range row {
			if !cell.bright {
				cell.open = dim
			}
			line.write(cell.open, cell.text)
		}
		out[i] = line.finish()
	}
	return out
}

// Reserve space for the full label even when narrowing hides some letters.
func (h linkHint) place(rows [][]hintCell, prefix, open string) {
	span := h.position(rows)
	row := rows[span.lineIdx]
	for i := span.startCol; i < span.endCol; i++ {
		row[i].occupied = true
	}
	label, ok := strings.CutPrefix(h.label, prefix)
	if !ok {
		return
	}
	if len(label) > span.endCol-span.startCol {
		label = label[:1]
	}
	for i := range len(label) {
		row[span.startCol+i] = hintCell{text: label[i : i+1], open: open, occupied: true, bright: true}
	}
	// Erase the rest of a wide grapheme covered by the last letter.
	for i := span.startCol + len(label); i < len(row) && row[i].text == ""; i++ {
		row[i].text = " "
	}
}

func (h linkHint) position(rows [][]hintCell) lineSpan {
	n := len(h.label)
	last := h.spans[len(h.spans)-1]
	if freeCells(rows[last.lineIdx], last.endCol, n) {
		return lineSpan{last.lineIdx, last.endCol, last.endCol + n}
	}
	first := h.spans[0]
	col := first.startCol - n
	row := rows[first.lineIdx]
	if freeCells(row, col, n) && (col == 0 || !row[col-1].occupied) {
		return lineSpan{first.lineIdx, col, first.startCol}
	}
	for _, span := range h.spans {
		if span.endCol-span.startCol >= n {
			return span
		}
	}
	return first
}

func freeCells(row []hintCell, col, n int) bool {
	if col < 0 || col+n > len(row) {
		return false
	}
	for _, cell := range row[col : col+n] {
		if cell.occupied || cell.text != " " {
			return false
		}
	}
	return true
}
