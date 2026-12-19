package session

import (
	"slices"
	"strings"

	"github.com/rivo/uniseg"

	"github.com/badiwidya/mdr/internal/config"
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
	dest     string
}

type laidLine struct {
	text          string
	textOffset    int
	visualWidth   int
	links         []linkRegion
	search        []searchFrag
	isTableBorder bool
}

type layout struct {
	width         int
	maxWidth      int
	theme         config.Theme
	lines         []string
	anchors       []lineAnchor
	links         [][]linkRegion
	search        [][]searchFrag
	searchStreams []string
}

func (l layout) linkAt(lineIdx, col int) (string, bool) {
	if lineIdx < 0 || lineIdx >= len(l.links) || col < 0 {
		return "", false
	}
	for _, r := range l.links[lineIdx] {
		if r.startCol <= col && col < r.endCol {
			return r.dest, true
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
	dest    string
	offset  int
}

type tokenKind uint8

const (
	tokBreak tokenKind = iota
	tokSpace
	tokWord
)

type wrapToken struct {
	kind   tokenKind
	segs   []styledSeg
	offset int // logical byte offset for tokBreak
}

func buildLayout(doc document, width, maxWidth int, theme config.Theme) layout {
	if theme == config.ThemeUnknown {
		theme = config.ThemeTerminal
	}
	if width <= 0 || len(doc.blocks) == 0 {
		return layout{width: width, maxWidth: maxWidth, theme: theme}
	}

	pal := paletteForTheme(theme)
	contentWidth := width
	if maxWidth > 0 {
		contentWidth = min(width, maxWidth)
	}
	leftMargin := (width - contentWidth) / 2
	margin := strings.Repeat(" ", leftMargin)

	si := &searchIndex{}
	lay := layout{width: width, maxWidth: maxWidth, theme: theme}
	for i, b := range doc.blocks {
		if i > 0 && !b.tight {
			lay.lines = append(lay.lines, pal.emptyRow(width))
			lay.appendAnchor(lineAnchor{blockIdx: i, textOffset: -1})
			lay.links = append(lay.links, nil)
			lay.search = append(lay.search, nil)
		}
		for _, ll := range layoutBlock(b, contentWidth, pal, si) {
			if ll.text == "" {
				lay.lines = append(lay.lines, pal.emptyRow(width))
				lay.links = append(lay.links, nil)
				lay.search = append(lay.search, nil)
			} else {
				line := pal.padSurfaceLine(margin+ll.text, leftMargin+ll.visualWidth, width)
				lay.lines = append(lay.lines, line)
				lay.links = append(lay.links, shiftLinkRegions(ll.links, leftMargin))
				lay.search = append(lay.search, shiftSearchFrags(ll.search, leftMargin))
			}
			lay.appendAnchor(lineAnchor{blockIdx: i, textOffset: ll.textOffset, isTableBorder: ll.isTableBorder})
		}
	}
	lay.searchStreams = si.streams
	return lay
}

func layoutBlock(b block, width int, pal palette, si *searchIndex) []laidLine {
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
		return append(lines, layoutBlock(b, width, pal, si)...)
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
	out := make([]laidLine, 0, len(wrapped))
	for i, ll := range wrapped {
		ll.text = prefixForLine(firstPrefix, contPrefix, i == 0) + ll.text
		ll.visualWidth += prefixWidth
		ll.links = shiftLinkRegions(ll.links, prefixWidth)
		ll.search = shiftSearchFrags(ll.search, prefixWidth)
		out = append(out, ll)
	}
	return out
}

func shiftLinkRegions(regions []linkRegion, delta int) []linkRegion {
	if len(regions) == 0 || delta == 0 {
		return regions
	}
	out := make([]linkRegion, len(regions))
	for i, r := range regions {
		out[i] = linkRegion{startCol: r.startCol + delta, endCol: r.endCol + delta, dest: r.dest}
	}
	return out
}

func collectLinkRegions(segs []styledSeg) []linkRegion {
	var regions []linkRegion
	col := 0
	for _, seg := range segs {
		w := uniseg.StringWidth(seg.text)
		if seg.dest != "" && w > 0 {
			if n := len(regions); n > 0 && regions[n-1].endCol == col && regions[n-1].dest == seg.dest {
				regions[n-1].endCol += w
			} else {
				regions = append(regions, linkRegion{startCol: col, endCol: col + w, dest: seg.dest})
			}
		}
		col += w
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
	return wrapTokens(tokenizeSpans(spans, headingLevel, pal), availWidth, pal, si)
}

type tokenizer struct {
	tokens []wrapToken
	word   []styledSeg
	offset int
	pal    palette
}

func (t *tokenizer) flushWord() {
	if len(t.word) > 0 {
		t.tokens = append(t.tokens, wrapToken{kind: tokWord, segs: t.word})
		t.word = nil
	}
}

func (t *tokenizer) addSpan(span inlineSpan, headingLevel int) {
	if span.hardBreak {
		t.flushWord()
		t.tokens = append(t.tokens, wrapToken{kind: tokBreak, offset: t.offset})
		t.offset++
		return
	}
	sgrOpen := t.pal.spanSGR(headingLevel, span.style, span.dest != "")
	for i := 0; i < len(span.text); {
		j := i + 1
		isSpace := isASCIISpaceByte(span.text[i])
		for j < len(span.text) && isASCIISpaceByte(span.text[j]) == isSpace {
			j++
		}
		if isSpace {
			t.flushWord()
			t.tokens = append(t.tokens, wrapToken{
				kind: tokSpace,
				segs: []styledSeg{{text: " ", sgrOpen: sgrOpen, dest: span.dest, offset: t.offset + i}},
			})
		} else {
			t.word = append(t.word, styledSeg{text: span.text[i:j], sgrOpen: sgrOpen, dest: span.dest, offset: t.offset + i})
		}
		i = j
	}
	t.offset += len(span.text)
}

func isASCIISpaceByte(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

func tokenizeSpans(spans []inlineSpan, headingLevel int, pal palette) []wrapToken {
	tok := &tokenizer{pal: pal}
	for _, span := range spans {
		tok.addSpan(span, headingLevel)
	}
	tok.flushWord()
	return tok.tokens
}

type wrapState struct {
	availWidth   int
	lines        []laidLine
	cur          []styledSeg
	curSearch    []searchFrag
	curWidth     int
	pendingSpace *styledSeg
	pal          palette
	searchIdx    *searchIndex
	streamIdx    int
	streamBuf    strings.Builder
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
	if s.pendingSpace != nil && s.curWidth > 0 && s.streamIdx >= 0 {
		s.streamBuf.WriteString(s.pendingSpace.text)
	}
}

func (s *wrapState) flushLine(fallbackOffset int) {
	lineOffset := fallbackOffset
	if len(s.cur) > 0 {
		lineOffset = s.cur[0].offset
	}
	s.lines = append(s.lines, laidLine{
		text:        renderLine(s.cur, s.pal),
		textOffset:  lineOffset,
		visualWidth: s.curWidth,
		links:       collectLinkRegions(s.cur),
		search:      s.curSearch,
	})
	s.cur, s.curSearch, s.curWidth, s.pendingSpace = nil, nil, 0, nil
}

func (s *wrapState) addSpace(tok wrapToken) {
	if s.curWidth <= 0 || s.pendingSpace != nil || len(tok.segs) == 0 {
		return
	}
	seg := tok.segs[0]
	s.pendingSpace = &seg
}

func (s *wrapState) addWord(segs []styledSeg) {
	wordW := wordWidth(segs)
	spaceW := 0
	if s.pendingSpace != nil && s.curWidth > 0 {
		spaceW = 1
	}
	switch {
	case s.curWidth+spaceW+wordW <= s.availWidth:
		s.appendFits(segs, spaceW, wordW)
	case wordW <= s.availWidth:
		s.appendFresh(segs, wordW)
	default:
		s.appendOversized(segs)
	}
}

func (s *wrapState) appendSearchSegs(segs []styledSeg, startCol int) {
	col := startCol
	for _, seg := range segs {
		w := uniseg.StringWidth(seg.text)
		s.appendSearchText(seg.text, col, w)
		col += w
	}
}

func (s *wrapState) appendFits(segs []styledSeg, spaceW, wordW int) {
	if spaceW == 1 && s.pendingSpace != nil {
		s.appendSearchText(s.pendingSpace.text, s.curWidth, 1)
		s.cur = append(s.cur, *s.pendingSpace)
		s.curWidth++
	}
	s.appendSearchSegs(segs, s.curWidth)
	s.cur = append(s.cur, segs...)
	s.curWidth += wordW
	s.pendingSpace = nil
}

func (s *wrapState) appendFresh(segs []styledSeg, wordW int) {
	s.flushPendingStreamSpace()
	s.flushLine(0)
	s.appendSearchSegs(segs, 0)
	s.cur = slices.Clone(segs)
	s.curWidth = wordW
}

func (s *wrapState) appendOversized(segs []styledSeg) {
	if s.curWidth > 0 {
		s.flushPendingStreamSpace()
		s.flushLine(0)
	}
	s.pendingSpace = nil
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
			s.appendSearchText(cluster, s.curWidth, w)
			s.cur = append(s.cur, styledSeg{text: cluster, sgrOpen: seg.sgrOpen, dest: seg.dest, offset: pos})
			s.curWidth += w
			pos += len(cluster)
			rem = rest
		}
	}
}

func (s *wrapState) finish() []laidLine {
	if len(s.cur) > 0 {
		s.flushLine(0)
	}
	if s.streamIdx >= 0 {
		s.searchIdx.setStream(s.streamIdx, s.streamBuf.String())
	}
	return s.lines
}

func wrapTokens(tokens []wrapToken, availWidth int, pal palette, si *searchIndex) []laidLine {
	streamIdx := -1
	if len(tokens) > 0 {
		streamIdx = si.addStream("")
	}
	state := &wrapState{availWidth: availWidth, pal: pal, searchIdx: si, streamIdx: streamIdx}
	for _, tok := range tokens {
		switch tok.kind {
		case tokBreak:
			state.flushLine(tok.offset)
			if state.streamIdx >= 0 {
				state.streamBuf.WriteByte('\n')
			}
		case tokSpace:
			state.addSpace(tok)
		case tokWord:
			state.addWord(tok.segs)
		default:
		}
	}
	return state.finish()
}

func wordWidth(segs []styledSeg) int {
	width := 0
	for _, seg := range segs {
		width += uniseg.StringWidth(seg.text)
	}
	return width
}

func renderLine(segs []styledSeg, pal palette) string {
	if len(segs) == 0 {
		return ""
	}
	var b strings.Builder
	group := segs[0]
	var groupText strings.Builder
	groupText.WriteString(group.text)
	for _, seg := range segs[1:] {
		if seg.sgrOpen == group.sgrOpen {
			groupText.WriteString(seg.text)
			continue
		}
		b.WriteString(pal.apply(group.sgrOpen, groupText.String()))
		group, groupText = seg, strings.Builder{}
		groupText.WriteString(seg.text)
	}
	b.WriteString(pal.apply(group.sgrOpen, groupText.String()))
	return b.String()
}
