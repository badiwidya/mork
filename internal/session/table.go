package session

import (
	"fmt"
	"strings"

	"github.com/rivo/uniseg"
	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
)

type tableAlign uint8

const (
	tableAlignLeft tableAlign = iota
	tableAlignCenter
	tableAlignRight
)

type tableData struct {
	alignments []tableAlign
	headers    [][]inlineSpan
	rows       [][][]inlineSpan
}

const minReadableColWidth = 6

func (e *blockExtractor) extractTable(n *extast.Table) {
	t := &tableData{alignments: mapTableAlignments(n.Alignments)}
	for child := n.FirstChild(); child != nil; child = child.NextSibling() {
		switch row := child.(type) {
		case *extast.TableHeader:
			t.headers = extractTableCells(row, e.src)
		case *extast.TableRow:
			t.rows = append(t.rows, extractTableCells(row, e.src))
		}
	}
	colCount := len(t.headers)
	for _, row := range t.rows {
		colCount = max(colCount, len(row))
	}
	if colCount == 0 {
		return
	}
	t.normalize(colCount)
	e.addBlock(block{kind: blockTable, table: t})
}

func mapTableAlignments(alignments []extast.Alignment) []tableAlign {
	out := make([]tableAlign, len(alignments))
	for i, alignment := range alignments {
		switch alignment {
		case extast.AlignCenter:
			out[i] = tableAlignCenter
		case extast.AlignRight:
			out[i] = tableAlignRight
		default:
			out[i] = tableAlignLeft
		}
	}
	return out
}

func extractTableCells(row ast.Node, src []byte) [][]inlineSpan {
	cells := make([][]inlineSpan, 0, row.ChildCount())
	for child := row.FirstChild(); child != nil; child = child.NextSibling() {
		cells = append(cells, extractInlines(child, src))
	}
	return cells
}

func (t *tableData) normalize(colCount int) {
	t.headers = padTableRow(t.headers, colCount)
	for i := range t.rows {
		t.rows[i] = padTableRow(t.rows[i], colCount)
	}
	for len(t.alignments) < colCount {
		t.alignments = append(t.alignments, tableAlignLeft)
	}
}

func padTableRow(row [][]inlineSpan, colCount int) [][]inlineSpan {
	for len(row) < colCount {
		row = append(row, []inlineSpan{})
	}
	return row
}

func boldSpans(spans []inlineSpan) []inlineSpan {
	out := make([]inlineSpan, len(spans))
	for i, span := range spans {
		span.style |= styleBold
		out[i] = span
	}
	return out
}

func layoutTable(t *tableData, availWidth int, pal palette, si *searchIndex) []laidLine {
	naturalW, minColW := tableColumnWidths(t)
	budget := availWidth - (3*len(t.headers) + 1)
	minTotal := 0
	for _, w := range minColW {
		minTotal += w
	}
	if budget < minTotal {
		return layoutTableVertical(t, availWidth, pal, si)
	}
	return layoutTableTabular(t, distributeColWidths(naturalW, minColW, budget), pal, si)
}

func layoutTableVertical(t *tableData, availWidth int, pal palette, si *searchIndex) []laidLine {
	offsets := tableOffsets(t)
	if len(t.rows) == 0 {
		return layoutTableHeaderOnly(t, availWidth, offsets, pal, si)
	}
	var out []laidLine
	for r, row := range t.rows {
		base, nextBase := offsets[r+1], offsets[r+2]
		if r > 0 {
			out = append(out, laidLine{
				text:          pal.apply(pal.sgr(pal.ruleParam), strings.Repeat("─", availWidth)),
				textOffset:    base,
				visualWidth:   availWidth,
				isTableBorder: true,
			})
		}
		out = append(out, layoutVerticalRow(t.headers, row, availWidth, base, nextBase, pal, si)...)
	}
	return out
}

func layoutTableHeaderOnly(t *tableData, availWidth int, offsets []int, pal palette, si *searchIndex) []laidLine {
	var out []laidLine
	lineIdx := 0
	base, nextBase := offsets[0], offsets[1]
	for _, header := range t.headers {
		for _, ll := range wrapSpans(boldSpans(header), availWidth, 0, pal, si) {
			ll.textOffset = rowLineOffset(base, lineIdx, nextBase)
			lineIdx++
			out = append(out, ll)
		}
	}
	return out
}

func layoutVerticalRow(headers, row [][]inlineSpan, width, base, nextBase int, pal palette, si *searchIndex) []laidLine {
	var out []laidLine
	lineIdx := 0
	for c, value := range row {
		for _, ll := range wrapSpans(verticalRowSpans(headers, c, value), width, 0, pal, si) {
			ll.textOffset = rowLineOffset(base, lineIdx, nextBase)
			lineIdx++
			out = append(out, ll)
		}
	}
	return out
}

func verticalRowSpans(headers [][]inlineSpan, col int, value []inlineSpan) []inlineSpan {
	label := boldSpans(headers[col])
	if len(label) == 0 {
		label = []inlineSpan{{text: fmt.Sprintf("Column %d", col+1), style: styleBold}}
	}
	combined := make([]inlineSpan, 0, len(label)+1+len(value))
	combined = append(combined, label...)
	combined = append(combined, inlineSpan{text: ": ", style: styleBold})
	return append(combined, value...)
}

func tableColumnWidths(t *tableData) ([]int, []int) {
	n := len(t.headers)
	natural := make([]int, n)
	for c := range n {
		w := max(1, tableCellWidth(t.headers[c]))
		for _, row := range t.rows {
			w = max(w, tableCellWidth(row[c]))
		}
		natural[c] = w
	}
	minW := make([]int, n)
	for c, w := range natural {
		minW[c] = min(w, minReadableColWidth)
	}
	return natural, minW
}

func tableCellWidth(spans []inlineSpan) int {
	maxWidth := 0
	lineWidth := 0
	for _, span := range spans {
		if span.hardBreak {
			maxWidth = max(maxWidth, lineWidth)
			lineWidth = 0
			continue
		}
		lineWidth += uniseg.StringWidth(span.text)
	}
	return max(maxWidth, lineWidth)
}

func distributeColWidths(naturalW, minColW []int, budget int) []int {
	totalNatural := 0
	for _, w := range naturalW {
		totalNatural += w
	}
	if totalNatural <= budget {
		return naturalW
	}
	m := len(naturalW)
	widths := make([]int, m)
	totalMin := 0
	totalDeficit := 0
	for c := range m {
		widths[c] = minColW[c]
		totalMin += minColW[c]
		totalDeficit += naturalW[c] - minColW[c]
	}
	extra := budget - totalMin
	if totalDeficit <= 0 || extra <= 0 {
		return widths
	}
	used := 0
	for c := range m {
		share := extra * (naturalW[c] - widths[c]) / totalDeficit
		widths[c] += share
		used += share
	}
	remaining := extra - used
	for remaining > 0 {
		best := -1
		bestDeficit := 0
		for c := range m {
			deficit := naturalW[c] - widths[c]
			if deficit > bestDeficit {
				best = c
				bestDeficit = deficit
			}
		}
		if best < 0 {
			break
		}
		widths[best]++
		remaining--
	}
	return widths
}

func layoutTableTabular(t *tableData, colWidths []int, pal palette, si *searchIndex) []laidLine {
	renderer := newTableRenderer(t, colWidths, pal)
	offsets := tableOffsets(t)
	n := len(t.headers)

	headerCells := make([][]laidLine, n)
	for c := range n {
		headerCells[c] = wrapTableCell(boldSpans(t.headers[c]), colWidths[c], pal, si)
	}
	bodyCells := make([][][]laidLine, len(t.rows))
	hasWrappedBodyRow := false
	for ri, row := range t.rows {
		cells := make([][]laidLine, n)
		for c := range n {
			cells[c] = wrapTableCell(row[c], colWidths[c], pal, si)
		}
		bodyCells[ri] = cells
		if wrappedCellsHeight(cells) > 1 {
			hasWrappedBodyRow = true
		}
	}

	out := []laidLine{renderer.borderLine("┌", "┬", "┐", offsets[0])}
	out = append(out, renderer.rowLines(headerCells, wrappedCellsHeight(headerCells), offsets[0], offsets[1])...)
	if len(bodyCells) > 0 {
		out = append(out, renderer.borderLine("├", "┼", "┤", offsets[1]))
	}
	for ri, cells := range bodyCells {
		base, nextBase := offsets[ri+1], offsets[ri+2]
		if ri > 0 && hasWrappedBodyRow {
			out = append(out, renderer.borderLine("├", "┼", "┤", base))
		}
		out = append(out, renderer.rowLines(cells, wrappedCellsHeight(cells), base, nextBase)...)
	}
	out = append(out, renderer.borderLine("└", "┴", "┘", offsets[len(t.rows)+1]))
	return out
}

type tableRenderer struct {
	alignments []tableAlign
	colWidths  []int
	width      int
	pal        palette
}

func newTableRenderer(t *tableData, colWidths []int, pal palette) tableRenderer {
	width := 3*len(colWidths) + 1
	for _, w := range colWidths {
		width += w
	}
	return tableRenderer{alignments: t.alignments, colWidths: colWidths, width: width, pal: pal}
}

func (r tableRenderer) border(text string) string {
	return r.pal.apply(r.pal.sgr(r.pal.ruleParam), text)
}

func (r tableRenderer) borderLine(left, mid, right string, offset int) laidLine {
	var b strings.Builder
	b.WriteString(left)
	for i, w := range r.colWidths {
		if i > 0 {
			b.WriteString(mid)
		}
		b.WriteString(strings.Repeat("─", w+2))
	}
	b.WriteString(right)
	return laidLine{
		text:          r.border(b.String()),
		textOffset:    offset,
		visualWidth:   r.width,
		isTableBorder: true,
	}
}

func (r tableRenderer) rowLines(cells [][]laidLine, height, base, nextBase int) []laidLine {
	out := make([]laidLine, 0, height)
	for lineIdx := range height {
		var b strings.Builder
		var links []linkRegion
		var search []searchFrag
		colStart := 1
		b.WriteString(r.border("│"))
		for c := range r.colWidths {
			cellLine := laidLine{}
			if lineIdx < len(cells[c]) {
				cellLine = cells[c][lineIdx]
			}
			leftPad, rightPad := r.cellPadding(c, cellLine.visualWidth)
			b.WriteString(" ")
			b.WriteString(strings.Repeat(" ", leftPad))
			b.WriteString(cellLine.text)
			b.WriteString(strings.Repeat(" ", rightPad))
			b.WriteString(" ")
			b.WriteString(r.border("│"))
			shift := colStart + 1 + leftPad
			links = append(links, shiftLinkRegions(cellLine.links, shift)...)
			search = append(search, shiftSearchFrags(cellLine.search, shift)...)
			colStart += r.colWidths[c] + 3
		}
		out = append(out, laidLine{
			text:        b.String(),
			textOffset:  rowLineOffset(base, lineIdx, nextBase),
			visualWidth: r.width,
			links:       links,
			search:      search,
		})
	}
	return out
}

func (r tableRenderer) cellPadding(col, contentWidth int) (int, int) {
	pad := max(0, r.colWidths[col]-contentWidth)
	switch r.alignments[col] {
	case tableAlignCenter:
		left := pad / 2
		return left, pad - left
	case tableAlignRight:
		return pad, 0
	case tableAlignLeft:
		return 0, pad
	default:
		return 0, pad
	}
}

func wrapTableCell(spans []inlineSpan, width int, pal palette, si *searchIndex) []laidLine {
	lines := wrapSpans(spans, width, 0, pal, si)
	if len(lines) == 0 {
		return []laidLine{{text: "", visualWidth: 0}}
	}
	return lines
}

func wrappedCellsHeight(cells [][]laidLine) int {
	height := 0
	for _, cell := range cells {
		height = max(height, len(cell))
	}
	return height
}

func tableOffsets(t *tableData) []int {
	offsets := make([]int, len(t.rows)+2)
	offset := tableRowPlainLen(t.headers) + 1
	for r, row := range t.rows {
		offsets[r+1] = offset
		offset += tableRowPlainLen(row) + 1
	}
	offsets[len(t.rows)+1] = offset
	return offsets
}

func tableRowPlainLen(row [][]inlineSpan) int {
	total := 0
	for _, cell := range row {
		for _, span := range cell {
			total += len(span.text)
		}
	}
	return total
}

func rowLineOffset(base, line, nextBase int) int {
	if nextBase <= base {
		return base
	}
	return min(base+line, nextBase-1)
}
