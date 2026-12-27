package session

import (
	"image"
	"slices"
	"strings"

	"github.com/rivo/uniseg"

	"github.com/badiwidya/mork/internal/config"
)

type lineAnchor struct {
	blockIdx      int
	textOffset    int // byte offset in block's logical text; -1 for inter-block blank line before blockIdx
	offsetLine    int // distinguishes displayed lines that share an offset
	isTableBorder bool
}

func (a lineAnchor) sameOffset(other lineAnchor) bool {
	return a.blockIdx == other.blockIdx && a.textOffset == other.textOffset && a.isTableBorder == other.isTableBorder
}

type linkRegion struct {
	startCol int // inclusive 0-based terminal column
	endCol   int // exclusive 0-based terminal column
	target   *linkTarget
}

type laidLine struct {
	text          string
	textOffset    int
	visualWidth   int
	links         []linkRegion
	search        []searchFrag
	isTableBorder bool
}

type laidImage struct {
	placement InlineImage
	cell      image.Point
}

type layout struct {
	width         int
	maxWidth      int
	theme         config.Theme
	lines         []string
	anchors       []lineAnchor
	links         [][]linkRegion
	occurrences   []linkOccurrence
	search        [][]searchFrag
	searchStreams []string
	pendingCode   []pendingCodeBlock
	images        []InlineImage
}

func (l *layout) contentWidth() int {
	if l.maxWidth > 0 {
		return min(l.width, l.maxWidth)
	}
	return l.width
}

func (l layout) linkAt(lineIdx, col int) (string, bool) {
	if lineIdx < 0 || lineIdx >= len(l.links) || col < 0 {
		return "", false
	}
	for _, r := range l.links[lineIdx] {
		if r.startCol <= col && col < r.endCol {
			return r.target.dest, true
		}
	}
	return "", false
}

func (l layout) lineForAnchor(target lineAnchor) int {
	best := -1
	firstInBlock := -1
	for i, a := range l.anchors {
		if a.blockIdx != target.blockIdx {
			continue
		}
		if firstInBlock < 0 {
			firstInBlock = i
		}
		if target.textOffset < 0 {
			if a.textOffset < 0 {
				return i
			}
			continue
		}
		if a.sameOffset(target) && a.offsetLine == target.offsetLine {
			return i
		}
		if a.textOffset >= 0 && a.textOffset <= target.textOffset {
			best = i
		}
	}
	if best >= 0 {
		return best
	}
	if firstInBlock >= 0 {
		return firstInBlock
	}
	return 0
}

func (l *layout) appendAnchor(anchor lineAnchor) {
	if n := len(l.anchors); n > 0 {
		previous := l.anchors[n-1]
		if previous.sameOffset(anchor) {
			anchor.offsetLine = previous.offsetLine + 1
		}
	}
	l.anchors = append(l.anchors, anchor)
}

type styledSeg struct {
	text    string
	sgrOpen string
	target  *linkTarget
	offset  int
	width   int
}

func buildLayout(doc document, width, maxWidth int, theme config.Theme, cell image.Point, images map[int]*decodedImage) layout {
	if theme == config.ThemeUnknown {
		theme = config.ThemeTerminal
	}
	if width <= 0 || len(doc.blocks) == 0 {
		return layout{width: width, maxWidth: maxWidth, theme: theme}
	}

	pal := paletteForTheme(theme)
	capacity := len(doc.blocks) * 2
	lay := layout{
		width: width, maxWidth: maxWidth, theme: theme,
		lines:   make([]string, 0, capacity),
		anchors: make([]lineAnchor, 0, capacity),
		links:   make([][]linkRegion, 0, capacity),
		search:  make([][]searchFrag, 0, capacity),
	}
	contentWidth := lay.contentWidth()
	leftMargin := (width - contentWidth) / 2
	margin := strings.Repeat(" ", leftMargin)
	emptyRow := pal.emptyRow(width)
	si := &searchIndex{}
	indices := make(map[*linkTarget]int)
	for i, b := range doc.blocks {
		if i > 0 && !b.tight {
			lay.lines = append(lay.lines, emptyRow)
			lay.appendAnchor(lineAnchor{blockIdx: i, textOffset: -1})
			lay.links = append(lay.links, nil)
			lay.search = append(lay.search, nil)
		}
		start := len(lay.lines)
		var placed *laidImage
		decoded := images[i]
		if decoded != nil {
			placed = &laidImage{
				placement: InlineImage{Image: decoded.img, Key: decoded.key, X: leftMargin, Y: start, target: decoded.target},
				cell:      cell,
			}
		}
		lines := layoutBlock(b, contentWidth, pal, si, placed)
		for _, ll := range lines {
			lay.appendLine(i, ll, pal, margin, emptyRow)
		}
		lay.indexBlockLinks(start, indices)
		if placed != nil {
			lay.images = append(lay.images, placed.placement)
			lay.occurrences[indices[decoded.target]].imageLabel = truncateCells(decoded.label, placed.placement.Width)
		}
		if b.code != nil && b.code.deferHighlight && b.code.highlighted == nil {
			lay.pendingCode = append(lay.pendingCode, pendingCodeBlock{blockIdx: i, start: start, end: len(lay.lines)})
		}
	}
	lay.searchStreams = si.streams
	return lay
}

func (l *layout) appendLine(blockIdx int, line laidLine, pal palette, margin, emptyRow string) {
	if line.text == "" && len(line.links) == 0 {
		l.lines = append(l.lines, emptyRow)
		l.links = append(l.links, nil)
		l.search = append(l.search, nil)
	} else {
		l.lines = append(l.lines, renderLayoutLine(line, pal, margin, l.width))
		l.links = append(l.links, shiftLinkRegions(line.links, len(margin)))
		l.search = append(l.search, shiftSearchFrags(line.search, len(margin)))
	}
	l.appendAnchor(lineAnchor{blockIdx: blockIdx, textOffset: line.textOffset, isTableBorder: line.isTableBorder})
}

func renderLayoutLine(line laidLine, pal palette, margin string, width int) string {
	return pal.padSurfaceLine(margin+line.text, len(margin)+line.visualWidth, width)
}

func layoutBlock(b block, width int, pal palette, si *searchIndex, img *laidImage) []laidLine {
	quotePfx, barWidth := layoutQuoteBars(b.quoteBars, (width-1)/2, pal)
	afterQuote := width - barWidth

	availWidth := afterQuote
	firstPrefix := quotePfx
	contPrefix := quotePfx
	totalPrefixW := barWidth
	// Drop the list prefix when it would leave no room for text, so
	// availWidth stays >= 1 in narrow panes.
	if b.listPrefixW > 0 && b.listPrefixW < afterQuote {
		availWidth = afterQuote - b.listPrefixW
		firstPrefix = quotePfx + renderPrefixParts(b.listPrefix, pal)
		contPrefix = quotePfx + b.listContPrefix
		totalPrefixW += b.listPrefixW
	} else if label := b.footnoteLabel(); label != "" {
		marker := wrapStyledRawLine(label, afterQuote, pal.sgr(pal.footnoteParam), pal, si)
		b.listPrefixW = 0
		lines := prefixLaidLines(quotePfx, quotePfx, barWidth, marker)
		if img != nil {
			img.placement.Y += len(lines)
		}
		return append(lines, layoutBlock(b, width, pal, si, img)...)
	}

	if img != nil {
		rows := layoutImageRows(img, availWidth, totalPrefixW)
		return prefixLaidLines(firstPrefix, contPrefix, totalPrefixW, rows)
	}

	switch b.kind {
	case blockHeading, blockParagraph:
		level := 0
		if b.kind == blockHeading {
			level = b.level
		}
		wrapped := wrapSpans(b.spans, availWidth, level, pal, si)
		if len(wrapped) == 0 && b.listPrefixW > 0 {
			// Keep the marker visible for empty items (e.g. a bare task box).
			wrapped = []laidLine{{text: "", textOffset: 0}}
		}
		return prefixLaidLines(firstPrefix, contPrefix, totalPrefixW, wrapped)
	case blockAlertHeader:
		kind := b.quoteBars.kind
		sgr := pal.sgr("1", pal.alertParam(kind))
		wrapped := wrapStyledRawLine(kind.title(), availWidth, sgr, pal, si)
		return prefixLaidLines(firstPrefix, contPrefix, totalPrefixW, wrapped)
	case blockSeparator:
		rule := pal.apply(pal.sgr(pal.ruleParam), strings.Repeat("─", availWidth))
		return []laidLine{{text: firstPrefix + rule, textOffset: 0, visualWidth: totalPrefixW + availWidth}}
	case blockRaw:
		return layoutRawBlock(firstPrefix, contPrefix, totalPrefixW, b.rawLines, availWidth, si)
	case blockTable:
		if b.table == nil {
			return nil
		}
		return prefixLaidLines(firstPrefix, contPrefix, totalPrefixW, layoutTable(b.table, availWidth, pal, si))
	case blockCode:
		if b.code == nil {
			return nil
		}
		return prefixLaidLines(firstPrefix, contPrefix, totalPrefixW, layoutCodeBlock(b.code, availWidth, pal, si))
	default:
		return nil
	}
}

func layoutImageRows(img *laidImage, width, prefixWidth int) []laidLine {
	box := &img.placement
	box.Width, box.Height = imageBoxCells(box.Image.Bounds(), width, img.cell)
	box.X += prefixWidth
	rows := make([]laidLine, box.Height)
	for i := range rows {
		rows[i].links = []linkRegion{{endCol: box.Width, target: box.target}}
	}
	return rows
}

func layoutQuoteBars(inner *quoteBar, limit int, pal palette) (string, int) {
	// Reserve space for alerts first, favoring the innermost ones if space runs out.
	alerts := 0
	for bar := inner; bar != nil && alerts < limit; bar = bar.outer {
		if bar.kind != alertNone {
			alerts++
		}
	}
	quotes := limit - alerts

	var prefixes []string
	for bar := inner; bar != nil && len(prefixes) < limit; bar = bar.outer {
		switch {
		case bar.kind == alertNone && quotes > 0:
			prefixes = append(prefixes, pal.quotePrefix())
			quotes--
		case bar.kind != alertNone && alerts > 0:
			prefixes = append(prefixes, pal.alertPrefix(bar.kind))
			alerts--
		}
	}
	slices.Reverse(prefixes)
	return strings.Join(prefixes, ""), len(prefixes) * 2
}

func (b block) footnoteLabel() string {
	if b.listPrefixW > 0 && len(b.listPrefix) > 0 && b.listPrefix[0].kind == prefixFootnoteMarker {
		return strings.TrimSpace(b.listPrefix[0].text)
	}
	return ""
}

func wrapStyledRawLine(line string, width int, sgr string, pal palette, si *searchIndex) []laidLine {
	streamIdx := -1
	if line != "" {
		streamIdx = si.addStream(line)
	}
	wrapped := wrapRawLine(line, width, 0, streamIdx, 0)
	for i := range wrapped {
		wrapped[i].text = pal.apply(sgr, wrapped[i].text)
	}
	return wrapped
}

func prefixForLine(firstPrefix, contPrefix string, first bool) string {
	if first {
		return firstPrefix
	}
	return contPrefix
}

func prefixLaidLines(firstPrefix, contPrefix string, prefixWidth int, wrapped []laidLine) []laidLine {
	if prefixWidth == 0 && firstPrefix == "" && contPrefix == "" {
		return wrapped
	}
	for i := range wrapped {
		line := &wrapped[i]
		line.text = prefixForLine(firstPrefix, contPrefix, i == 0) + line.text
		line.visualWidth += prefixWidth
		shiftLinkRegions(line.links, prefixWidth)
		shiftSearchFrags(line.search, prefixWidth)
	}
	return wrapped
}

// shiftLinkRegions mutates link regions owned by the caller.
func shiftLinkRegions(regions []linkRegion, delta int) []linkRegion {
	if delta != 0 {
		for i := range regions {
			regions[i].startCol += delta
			regions[i].endCol += delta
		}
	}
	return regions
}

func layoutRawBlock(firstPrefix, contPrefix string, prefixWidth int, rawLines []string, availWidth int, si *searchIndex) []laidLine {
	var out []laidLine
	streamIdx := -1
	if len(rawLines) > 0 && (len(rawLines) != 1 || rawLines[0] != "") {
		streamIdx = si.addStream(strings.Join(rawLines, "\n"))
	}
	offset := 0
	for _, raw := range rawLines {
		for _, ll := range wrapRawLine(raw, availWidth, offset, streamIdx, offset) {
			prefix := prefixForLine(firstPrefix, contPrefix, len(out) == 0)
			text := ll.text
			visualWidth := ll.visualWidth
			if prefix != "" || text != "" {
				text = prefix + text
				visualWidth += prefixWidth
			}
			out = append(out, laidLine{
				text:        text,
				textOffset:  ll.textOffset,
				visualWidth: visualWidth,
				search:      shiftSearchFrags(ll.search, prefixWidth),
			})
		}
		offset += len(raw) + 1
	}
	return out
}

func wrapRawLine(line string, width, baseOffset, streamIdx, searchOffset int) []laidLine {
	if line == "" {
		return []laidLine{{text: "", textOffset: baseOffset}}
	}
	var chunks []laidLine
	var b strings.Builder
	curW := 0
	pos := baseOffset
	chunkOffset := pos
	chunkSearch := searchOffset
	state := -1
	rem := line
	flush := func() {
		text := b.String()
		chunks = append(chunks, laidLine{
			text:        text,
			textOffset:  chunkOffset,
			visualWidth: curW,
			search: appendSearchFrag(nil, searchFrag{
				streamIdx: streamIdx,
				startByte: chunkSearch,
				endByte:   chunkSearch + len(text),
				startCol:  0,
				endCol:    curW,
			}),
		})
		b.Reset()
		curW = 0
	}
	for rem != "" {
		cluster, rest, w, newState := uniseg.FirstGraphemeClusterInString(rem, state)
		state = newState
		if curW > 0 && curW+w > width {
			flush()
			chunkOffset = pos
			chunkSearch = searchOffset + (pos - baseOffset)
		}
		b.WriteString(cluster)
		curW += w
		pos += len(cluster)
		rem = rest
	}
	flush()
	return chunks
}

func wrapSpans(spans []inlineSpan, availWidth, headingLevel int, pal palette, si *searchIndex) []laidLine {
	if availWidth <= 0 {
		return nil
	}
	state := wrapState{
		availWidth: availWidth, pal: pal, searchIdx: si, streamIdx: -1,
		line: styledLine{base: pal.baseOpen()},
	}
	for _, span := range spans {
		if span.text == "" && !span.hardBreak {
			continue
		}
		if state.streamIdx < 0 {
			state.streamIdx = si.addStream("")
		}
		state.addSpan(span, headingLevel)
	}
	state.flushWord()
	return state.finish()
}

type wrapState struct {
	availWidth   int
	lines        []laidLine
	line         styledLine
	lineOffset   int
	curLinks     []linkRegion
	curSearch    []searchFrag
	curWidth     int
	word         []styledSeg
	offset       int
	pendingSpace styledSeg
	pal          palette
	searchIdx    *searchIndex
	streamIdx    int
	streamBuf    strings.Builder
}

func (s *wrapState) flushWord() {
	if len(s.word) > 0 {
		s.addWord(s.word)
		s.word = s.word[:0]
	}
}

func (s *wrapState) addSpan(span inlineSpan, headingLevel int) {
	if span.hardBreak {
		s.flushWord()
		s.flushLine(s.offset)
		s.streamBuf.WriteByte('\n')
		s.offset++
		return
	}
	sgrOpen := s.pal.spanSGR(headingLevel, span.style, span.target != nil)
	for i := 0; i < len(span.text); {
		j := i + 1
		isSpace := isASCIISpaceByte(span.text[i])
		for j < len(span.text) && isASCIISpaceByte(span.text[j]) == isSpace {
			j++
		}
		seg := styledSeg{sgrOpen: sgrOpen, target: span.target, offset: s.offset + i}
		if isSpace {
			s.flushWord()
			if s.curWidth > 0 && s.pendingSpace.text == "" {
				seg.text, seg.width = " ", 1
				s.pendingSpace = seg
			}
		} else {
			seg.text = span.text[i:j]
			seg.width = cellWidth(seg.text)
			s.word = append(s.word, seg)
		}
		i = j
	}
	s.offset += len(span.text)
}

func isASCIISpaceByte(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

func (s *wrapState) appendSearchText(text string, startCol, width int) {
	if s.streamIdx < 0 || text == "" {
		return
	}
	startByte := s.streamBuf.Len()
	s.streamBuf.WriteString(text)
	if width <= 0 {
		return
	}
	s.curSearch = appendSearchFrag(s.curSearch, searchFrag{
		streamIdx: s.streamIdx,
		startByte: startByte,
		endByte:   s.streamBuf.Len(),
		startCol:  startCol,
		endCol:    startCol + width,
	})
}

func (s *wrapState) flushPendingStreamSpace() {
	if s.pendingSpace.text != "" && s.curWidth > 0 && s.streamIdx >= 0 {
		s.streamBuf.WriteString(s.pendingSpace.text)
	}
}

func (s *wrapState) flushLine(fallbackOffset int) {
	lineOffset := fallbackOffset
	if s.line.text.Len() > 0 {
		lineOffset = s.lineOffset
	}
	s.lines = append(s.lines, laidLine{
		text:        s.line.finish(),
		textOffset:  lineOffset,
		visualWidth: s.curWidth,
		links:       s.curLinks,
		search:      s.curSearch,
	})
	s.curLinks = nil
	s.curSearch = nil
	s.curWidth = 0
	s.pendingSpace = styledSeg{}
}

func (s *wrapState) addWord(segs []styledSeg) {
	wordW := wordWidth(segs)
	spaceW := 0
	if s.pendingSpace.text != "" && s.curWidth > 0 {
		spaceW = 1
	}
	switch {
	case s.curWidth+spaceW+wordW <= s.availWidth:
		if spaceW == 1 {
			s.appendSeg(s.pendingSpace)
		}
		s.appendWord(segs)
	case wordW <= s.availWidth:
		s.flushPendingStreamSpace()
		s.flushLine(0)
		s.appendWord(segs)
	default:
		s.appendOversized(segs)
	}
}

func (s *wrapState) appendWord(segs []styledSeg) {
	for _, seg := range segs {
		s.appendSeg(seg)
	}
	s.pendingSpace = styledSeg{}
}

func (s *wrapState) appendSeg(seg styledSeg) {
	if s.line.text.Len() == 0 {
		s.lineOffset = seg.offset
	}
	s.line.write(seg.sgrOpen, seg.text)
	s.appendSearchText(seg.text, s.curWidth, seg.width)
	if seg.target != nil && seg.width > 0 {
		s.appendLink(seg.target, seg.width)
	}
	s.curWidth += seg.width
}

func (s *wrapState) appendLink(target *linkTarget, width int) {
	if n := len(s.curLinks); n > 0 {
		last := &s.curLinks[n-1]
		if last.target == target && last.endCol == s.curWidth {
			last.endCol += width
			return
		}
	}
	s.curLinks = append(s.curLinks, linkRegion{startCol: s.curWidth, endCol: s.curWidth + width, target: target})
}

func (s *wrapState) appendOversized(segs []styledSeg) {
	if s.curWidth > 0 {
		s.flushPendingStreamSpace()
		s.flushLine(0)
	}
	s.pendingSpace = styledSeg{}
	for _, seg := range segs {
		state := -1
		pos := seg.offset
		rem := seg.text
		for rem != "" {
			cluster, rest, w, newState := uniseg.FirstGraphemeClusterInString(rem, state)
			state = newState
			if s.curWidth > 0 && s.curWidth+w > s.availWidth {
				s.flushLine(pos)
			}
			s.appendSeg(styledSeg{text: cluster, sgrOpen: seg.sgrOpen, target: seg.target, offset: pos, width: w})
			pos += len(cluster)
			rem = rest
		}
	}
}

func (s *wrapState) finish() []laidLine {
	if s.line.text.Len() > 0 {
		s.flushLine(0)
	}
	if s.streamIdx >= 0 {
		s.searchIdx.setStream(s.streamIdx, s.streamBuf.String())
	}
	return s.lines
}

func wordWidth(segs []styledSeg) int {
	width := 0
	for _, seg := range segs {
		width += seg.width
	}
	return width
}

func cellWidth(text string) int {
	if isPrintableASCII(text) {
		return len(text)
	}
	return uniseg.StringWidth(text)
}

func isPrintableASCII(text string) bool {
	for i := range len(text) {
		if text[i] < ' ' || text[i] >= 0x7f {
			return false
		}
	}
	return true
}

type styledLine struct {
	text strings.Builder
	open string
	base string
}

func (l *styledLine) write(open, text string) {
	if text == "" {
		return
	}
	if l.open != open {
		l.endStyle()
		l.text.WriteString(open)
		l.open = open
	}
	l.text.WriteString(text)
}

func (l *styledLine) endStyle() {
	if l.open != "" {
		l.text.WriteString(sgrReset)
		l.text.WriteString(l.base)
	}
}

func (l *styledLine) finish() string {
	l.endStyle()
	text := l.text.String()
	l.text.Reset()
	l.open = ""
	return text
}
