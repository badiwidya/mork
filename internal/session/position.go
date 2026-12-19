package session

import "strings"

// These structural markers cannot occur in sanitized span text.
const (
	positionCellEnd byte = iota
	positionRowEnd
	positionHardBreak
)

func (d document) remapAnchor(anchor lineAnchor, next document) (lineAnchor, bool) {
	if anchor.blockIdx < 0 || anchor.blockIdx >= len(d.blocks) {
		return lineAnchor{}, false
	}
	block := d.blocks[anchor.blockIdx]
	text := block.positionText()
	if d.uniqueBlock(block, text) < 0 {
		return lineAnchor{}, false
	}
	anchor.blockIdx = next.uniqueBlock(block, text)
	return anchor, anchor.blockIdx >= 0
}

func (d document) uniqueBlock(target block, text string) int {
	match := -1
	for i, block := range d.blocks {
		if !block.samePositionKind(target) || block.positionText() != text {
			continue
		}
		if match >= 0 {
			return -1
		}
		match = i
	}
	return match
}

func (b block) samePositionKind(other block) bool {
	if b.kind != other.kind || b.itemKind != other.itemKind {
		return false
	}
	left, right := b.quoteBars, other.quoteBars
	for left != nil && right != nil {
		if left.kind != right.kind {
			return false
		}
		left, right = left.outer, right.outer
	}
	return left == nil && right == nil
}

func (b block) positionText() string {
	switch b.kind {
	case blockRaw:
		return strings.Join(b.rawLines, "\n")
	case blockCode:
		return strings.Join(b.code.lines, "\n")
	case blockAlertHeader:
		return b.quoteBars.kind.title()
	case blockTable:
		return b.table.positionText()
	default:
		var text strings.Builder
		appendPositionText(&text, b.spans)
		return text.String()
	}
}

func (t *tableData) positionText() string {
	var text strings.Builder
	appendPositionRow(&text, t.headers)
	for _, row := range t.rows {
		appendPositionRow(&text, row)
	}
	return text.String()
}

func appendPositionRow(text *strings.Builder, row [][]inlineSpan) {
	for _, cell := range row {
		appendPositionText(text, cell)
		text.WriteByte(positionCellEnd)
	}
	text.WriteByte(positionRowEnd)
}

func appendPositionText(text *strings.Builder, spans []inlineSpan) {
	for _, span := range spans {
		if span.hardBreak {
			text.WriteByte(positionHardBreak)
		} else {
			text.WriteString(span.text)
		}
	}
}
