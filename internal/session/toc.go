package session

import (
	"strings"

	"github.com/rivo/uniseg"
)

const (
	tocMinWidth = 20
	tocMaxWidth = 32
)

type tocEntry struct {
	blockIdx int
	level    int
	text     string
}

func tocEntries(doc document) []tocEntry {
	var entries []tocEntry
	for i, b := range doc.blocks {
		if b.kind != blockHeading {
			continue
		}
		var text strings.Builder
		for _, span := range b.spans {
			text.WriteString(span.text)
		}
		joined := strings.Join(strings.Fields(text.String()), " ")
		if joined == "" {
			continue
		}
		entries = append(entries, tocEntry{blockIdx: i, level: b.level, text: joined})
	}
	return entries
}

func tocLayoutWidths(totalWidth int) (panelW, sepW, vpW int) {
	if totalWidth <= 0 {
		return 0, 0, 0
	}
	if totalWidth < 4 {
		return 0, 0, totalWidth
	}
	panelW = min(tocMaxWidth, max(tocMinWidth, totalWidth/4))
	panelW = min(panelW, (totalWidth-1)/2)
	sepW = 1
	vpW = totalWidth - panelW - sepW
	return panelW, sepW, vpW
}

func truncateCells(s string, maxCells int) string {
	if uniseg.StringWidth(s) <= maxCells {
		return s
	}
	if maxCells <= 0 {
		return ""
	}
	if maxCells == 1 {
		return "…"
	}
	var b strings.Builder
	width := 0
	state := -1
	rem := s
	for rem != "" {
		cluster, rest, clusterW, newState := uniseg.FirstGraphemeClusterInString(rem, state)
		state = newState
		if width+clusterW > maxCells-1 {
			break
		}
		b.WriteString(cluster)
		width += clusterW
		rem = rest
	}
	return b.String() + "…"
}

func clampTOCScroll(cursor, scroll, count, listRows int) int {
	if count == 0 || listRows <= 0 {
		return 0
	}
	scroll = min(max(0, scroll), max(0, count-listRows))
	scroll = min(scroll, cursor)
	if cursor >= scroll+listRows {
		scroll = cursor - listRows + 1
	}
	return scroll
}

func tocHeaderRows(vh int) int {
	if vh > 1 {
		return 1
	}
	return 0
}

type tocView struct {
	entries []tocEntry
	cursor  int
	scroll  int
	panelW  int
	vpW     int
	vh      int
	pal     palette
}

func (v tocView) render(docLines []string) []string {
	minLevel := 1
	if len(v.entries) > 0 {
		minLevel = v.entries[0].level
		for _, entry := range v.entries[1:] {
			minLevel = min(minLevel, entry.level)
		}
	}
	sep := v.pal.apply(v.pal.sgr(v.pal.ruleParam), "│")
	rows := make([]string, 0, v.vh)
	for r := range v.vh {
		left := v.leftCell(r, minLevel)
		right := v.pal.emptyRow(v.vpW)
		if r < len(docLines) {
			right = docLines[r]
		}
		rows = append(rows, left+sep+right)
	}
	return rows
}

func (v tocView) leftCell(row, minLevel int) string {
	headerRows := tocHeaderRows(v.vh)
	if headerRows > 0 && row == 0 {
		return formatTOCPlainCell(" Contents", v.panelW, v.pal, "1")
	}
	entryRow := row - headerRows
	if len(v.entries) == 0 && entryRow == 0 {
		return formatTOCPlainCell(" No headings", v.panelW, v.pal, "2")
	}
	idx := v.scroll + entryRow
	if idx < len(v.entries) {
		return v.entryCell(v.entries[idx], idx == v.cursor, minLevel)
	}
	return v.pal.padSurfaceLine(strings.Repeat(" ", v.panelW), v.panelW, v.panelW)
}

func (v tocView) entryCell(entry tocEntry, selected bool, minLevel int) string {
	indent := strings.Repeat(" ", (entry.level-minLevel)*2)
	prefix := "  "
	if selected {
		prefix = "▸ "
	}
	padded := padTOCPlain(truncateCells(prefix+indent+entry.text, v.panelW), v.panelW)
	if selected {
		if v.panelW == 1 && !v.pal.hasSurface() {
			padded = "▸"
		}
		return v.pal.tocCursorOpen + padded + sgrReset
	}
	return v.pal.padSurfaceLine(padded, v.panelW, v.panelW)
}

func formatTOCPlainCell(text string, width int, pal palette, styleParam string) string {
	padded := padTOCPlain(truncateCells(text, width), width)
	return pal.apply(pal.sgr(pal.fgParam, styleParam), padded)
}

func padTOCPlain(s string, width int) string {
	return s + strings.Repeat(" ", max(0, width-uniseg.StringWidth(s)))
}

func (s *Session) handleTOCClick(x, y int) (int, bool) {
	panelW, sepW, _ := tocLayoutWidths(s.width)
	if panelW <= 0 {
		return x, false
	}
	if x < panelW {
		entryRow := y - tocHeaderRows(s.ViewportHeight())
		if entryRow >= 0 {
			s.selectTOCEntry(s.tocScroll + entryRow)
		}
		return x, true
	}
	if x < panelW+sepW {
		return x, true
	}
	return x - panelW - sepW, false
}

func (s *Session) handleTOCKey(key string) bool {
	switch key {
	case "t", "q", "esc":
		s.toggleTOC(false)
	case "?":
		s.helpOpen = true
		s.feedback = "Help — q/Esc to close"
	case "j", "down":
		s.moveTOCCursor(1)
	case "k", "up":
		s.moveTOCCursor(-1)
	case "G", "shift+g":
		s.jumpTOCToEnd()
	case "enter":
		s.selectTOCEntry(s.tocCursor)
	case "h":
		s.goBack()
	case "l":
		s.goForward()
	}
	return false
}

func (s *Session) toggleTOC(open bool) {
	if s.tocOpen == open {
		return
	}
	if open {
		if panelW, _, _ := tocLayoutWidths(s.width); panelW <= 0 {
			return
		}
	}
	if anch, ok := s.currentAnchor(); ok {
		s.anchor = anch
		s.hasAnchor = true
	}
	s.tocOpen = open
	s.pendingKey = ""
	s.rebuildLayout()
	s.restoreOffset()
	s.syncSearchAfterLayout()
	if open {
		s.syncTOCCursorToViewport()
	}
}

func (s *Session) syncTOCCursorToViewport() {
	entries := tocEntries(s.doc)
	topBlockIdx := -1
	if len(s.layout.anchors) > 0 {
		topBlockIdx = s.layout.anchors[min(s.offset, len(s.layout.anchors)-1)].blockIdx
	}
	picked := 0
	for i, entry := range entries {
		if entry.blockIdx <= topBlockIdx {
			picked = i
		}
	}
	s.setTOCCursor(picked, len(entries))
}

func (s *Session) clampTOCState() {
	s.setTOCCursor(s.tocCursor, len(tocEntries(s.doc)))
}

func (s *Session) tocListRows() int {
	vh := s.ViewportHeight()
	return vh - tocHeaderRows(vh)
}

func (s *Session) scrollTOCBy(delta int) {
	rows := s.tocListRows()
	last := max(0, len(tocEntries(s.doc))-rows)
	s.tocScroll = min(max(0, s.tocScroll+delta), last)
	s.tocCursor = min(max(s.tocCursor, s.tocScroll), s.tocScroll+rows-1)
}

func (s *Session) moveTOCCursor(delta int) {
	s.setTOCCursor(s.tocCursor+delta, len(tocEntries(s.doc)))
}

func (s *Session) jumpTOCToEnd() {
	entries := tocEntries(s.doc)
	s.setTOCCursor(len(entries)-1, len(entries))
}

func (s *Session) selectTOCEntry(idx int) {
	entries := tocEntries(s.doc)
	if idx < 0 || idx >= len(entries) {
		return
	}
	s.pushVisit(visit{
		doc:       s.doc,
		docName:   s.docName,
		baseDir:   s.baseDir,
		filePath:  s.filePath,
		snapshot:  s.snapshot,
		anchor:    lineAnchor{blockIdx: entries[idx].blockIdx, textOffset: 0},
		hasAnchor: true,
	})
	s.setTOCCursor(idx, len(entries))
}

func (s *Session) setTOCCursor(cursor, count int) {
	if count == 0 {
		s.tocCursor = 0
		s.tocScroll = 0
		return
	}
	s.tocCursor = min(max(0, cursor), count-1)
	s.tocScroll = clampTOCScroll(s.tocCursor, s.tocScroll, count, s.tocListRows())
}
