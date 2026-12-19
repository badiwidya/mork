package session

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rivo/uniseg"

	"github.com/badiwidya/mdr/internal/sanitize"
)

type searchFrag struct {
	streamIdx int
	startByte int
	endByte   int
	startCol  int
	endCol    int
}

type searchIndex struct {
	streams []string
}

func (idx *searchIndex) addStream(text string) int {
	id := len(idx.streams)
	idx.streams = append(idx.streams, text)
	return id
}

func (idx *searchIndex) setStream(id int, text string) {
	if id < 0 || id >= len(idx.streams) {
		return
	}
	idx.streams[id] = text
}

func appendSearchFrag(frags []searchFrag, frag searchFrag) []searchFrag {
	if frag.streamIdx < 0 || frag.endByte <= frag.startByte || frag.endCol <= frag.startCol {
		return frags
	}
	if n := len(frags); n > 0 {
		prev := &frags[n-1]
		if prev.streamIdx == frag.streamIdx && prev.endByte == frag.startByte && prev.endCol == frag.startCol {
			prev.endByte = frag.endByte
			prev.endCol = frag.endCol
			return frags
		}
	}
	return append(frags, frag)
}

func shiftSearchFrags(frags []searchFrag, delta int) []searchFrag {
	if len(frags) == 0 || delta == 0 {
		return frags
	}
	out := make([]searchFrag, len(frags))
	for i, f := range frags {
		out[i] = searchFrag{
			streamIdx: f.streamIdx,
			startByte: f.startByte,
			endByte:   f.endByte,
			startCol:  f.startCol + delta,
			endCol:    f.endCol + delta,
		}
	}
	return out
}

type searchMode uint8

const (
	searchNone searchMode = iota
	searchEditing
	searchConfirmed
)

type searchSpan struct {
	lineIdx  int
	startCol int
	endCol   int
}

type searchMatch struct {
	streamIdx int
	startByte int
	endByte   int
	firstLine int
	lastLine  int
	spans     []searchSpan
}

type matchColSpan struct {
	startCol int
	endCol   int
	active   bool
}

type searchState struct {
	mode         searchMode
	query        string
	startOffset  int
	startAnchor  lineAnchor
	startHasAnch bool
	matches      []searchMatch
	current      int
}

type byteRange struct {
	start int
	end   int
}

func (st searchState) active() bool {
	return st.mode != searchNone
}

func (st searchState) editing() bool {
	return st.mode == searchEditing
}

func (st searchState) confirmed() bool {
	return st.mode == searchConfirmed
}

func (st searchState) statusText() string {
	if st.mode == searchNone {
		return ""
	}
	return "/" + sanitize.Diagnostic(st.query)
}

func (st searchState) countText() string {
	if !st.active() || st.query == "" {
		return ""
	}
	idx := 0
	if st.current >= 0 && st.current < len(st.matches) {
		idx = st.current + 1
	}
	return fmt.Sprintf("%d/%d", idx, len(st.matches))
}

func isCaseSensitiveQuery(query string) bool {
	for _, r := range query {
		if unicode.IsUpper(r) {
			return true
		}
	}
	return false
}

func findLiteralMatches(text, query string, caseSensitive bool) []byteRange {
	if query == "" || text == "" {
		return nil
	}
	if caseSensitive {
		return findExactMatches(text, query)
	}
	return findFoldedMatches(text, query)
}

func findExactMatches(text, query string) []byteRange {
	var out []byteRange
	pos := 0
	state := -1
	for pos < len(text) {
		idx := strings.Index(text[pos:], query)
		if idx < 0 {
			return out
		}
		target := pos + idx
		pos, state = advanceGraphemesTo(text, pos, state, target)
		if pos != target {
			continue
		}
		end := target + len(query)
		endPos, endState := advanceGraphemesTo(text, pos, state, end)
		if endPos != end {
			cluster, _, _, newState := uniseg.FirstGraphemeClusterInString(text[pos:], state)
			state = newState
			pos += len(cluster)
			continue
		}
		out = append(out, byteRange{start: target, end: end})
		pos, state = endPos, endState
	}
	return out
}

func findFoldedMatches(text, query string) []byteRange {
	qRunes := []rune(query)
	if len(qRunes) == 0 {
		return nil
	}
	var out []byteRange
	pos := 0
	state := -1
	for pos < len(text) {
		end, ok := matchFoldPrefix(text, pos, qRunes)
		if ok {
			endPos, endState := advanceGraphemesTo(text, pos, state, end)
			if endPos == end {
				out = append(out, byteRange{start: pos, end: end})
				pos, state = endPos, endState
				continue
			}
		}
		cluster, _, _, newState := uniseg.FirstGraphemeClusterInString(text[pos:], state)
		state = newState
		pos += len(cluster)
	}
	return out
}

func advanceGraphemesTo(text string, pos, state, target int) (int, int) {
	for pos < target {
		cluster, _, _, newState := uniseg.FirstGraphemeClusterInString(text[pos:], state)
		state = newState
		pos += len(cluster)
	}
	return pos, state
}

func matchFoldPrefix(text string, start int, qRunes []rune) (int, bool) {
	pos := start
	for _, want := range qRunes {
		if pos >= len(text) {
			return 0, false
		}
		r, size := utf8.DecodeRuneInString(text[pos:])
		if !equalFoldRune(r, want) {
			return 0, false
		}
		pos += size
	}
	return pos, true
}

func equalFoldRune(a, b rune) bool {
	if a == b {
		return true
	}
	if a > b {
		a, b = b, a
	}
	// Fast path for ASCII letters.
	if b < utf8.RuneSelf {
		return 'A' <= a && a <= 'Z' && b == a+'a'-'A'
	}
	for r := unicode.SimpleFold(a); r != a; r = unicode.SimpleFold(r) {
		if r == b {
			return true
		}
	}
	return false
}

type streamLineFrag struct {
	lineIdx int
	frag    searchFrag
}

func findLayoutMatches(lay layout, query string) []searchMatch {
	if query == "" || len(lay.searchStreams) == 0 {
		return nil
	}
	byStream := indexSearchFrags(lay)
	caseSensitive := isCaseSensitiveQuery(query)
	var matches []searchMatch
	for streamIdx, text := range lay.searchStreams {
		matches = appendStreamMatches(matches, streamIdx, text, byStream[streamIdx], query, caseSensitive)
	}
	return matches
}

func indexSearchFrags(lay layout) [][]streamLineFrag {
	byStream := make([][]streamLineFrag, len(lay.searchStreams))
	for lineIdx, frags := range lay.search {
		for _, f := range frags {
			if f.streamIdx >= 0 && f.streamIdx < len(byStream) {
				byStream[f.streamIdx] = append(byStream[f.streamIdx], streamLineFrag{lineIdx: lineIdx, frag: f})
			}
		}
	}
	return byStream
}

func appendStreamMatches(
	matches []searchMatch,
	streamIdx int,
	text string,
	lineFrags []streamLineFrag,
	query string,
	caseSensitive bool,
) []searchMatch {
	ranges := findLiteralMatches(text, query, caseSensitive)
	fragStart := 0
	for _, r := range ranges {
		for fragStart < len(lineFrags) && lineFrags[fragStart].frag.endByte <= r.start {
			fragStart++
		}
		spans := collectMatchSpans(text, lineFrags[fragStart:], r.start, r.end)
		if len(spans) == 0 {
			continue
		}
		matches = append(matches, searchMatch{
			streamIdx: streamIdx,
			startByte: r.start,
			endByte:   r.end,
			firstLine: spans[0].lineIdx,
			lastLine:  spans[len(spans)-1].lineIdx,
			spans:     spans,
		})
	}
	return matches
}

func collectMatchSpans(streamText string, lineFrags []streamLineFrag, startByte, endByte int) []searchSpan {
	var spans []searchSpan
	for _, lf := range lineFrags {
		if lf.frag.startByte >= endByte {
			break
		}
		sc, ec, ok := fragColRange(streamText, lf.frag, startByte, endByte)
		if !ok {
			continue
		}
		if n := len(spans); n > 0 && spans[n-1].lineIdx == lf.lineIdx && spans[n-1].endCol == sc {
			spans[n-1].endCol = ec
			continue
		}
		spans = append(spans, searchSpan{lineIdx: lf.lineIdx, startCol: sc, endCol: ec})
	}
	return spans
}

func fragColRange(streamText string, frag searchFrag, matchStart, matchEnd int) (startCol, endCol int, ok bool) {
	lo := max(matchStart, frag.startByte)
	hi := min(matchEnd, frag.endByte)
	if lo >= hi {
		return 0, 0, false
	}
	if lo == frag.startByte && hi == frag.endByte {
		return frag.startCol, frag.endCol, true
	}
	if frag.startByte < 0 || frag.endByte > len(streamText) {
		return 0, 0, false
	}
	rem := streamText[frag.startByte:frag.endByte]
	pos := frag.startByte
	col := frag.startCol
	state := -1
	for rem != "" {
		cluster, rest, w, newState := uniseg.FirstGraphemeClusterInString(rem, state)
		state = newState
		nextPos := pos + len(cluster)
		if nextPos > lo && pos < hi {
			if !ok {
				startCol = col
				ok = true
			}
			endCol = col + w
		}
		pos = nextPos
		col += w
		rem = rest
	}
	return startCol, endCol, ok && endCol > startCol
}

func (s *Session) startSearch() {
	s.pendingKey = ""
	anch, hasAnch := s.currentAnchor()
	s.search = searchState{
		mode:         searchEditing,
		startOffset:  s.offset,
		startAnchor:  anch,
		startHasAnch: hasAnch,
		current:      -1,
	}
	s.feedback = s.search.statusText()
}

func (s *Session) handleSearchKey(key string) bool {
	switch key {
	case "esc":
		s.cancelSearch()
		return false
	case "enter":
		if s.search.query == "" {
			s.cancelSearch()
			return false
		}
		s.search.mode = searchConfirmed
		s.feedback = s.search.statusText()
		return false
	case "backspace":
		s.deleteSearchRune()
		return false
	case "space", " ":
		s.appendSearchText(" ")
		return false
	default:
		if isSearchableKey(key) {
			s.appendSearchText(key)
		}
		return false
	}
}

func isSearchableKey(key string) bool {
	if key == "" {
		return false
	}
	for _, r := range key {
		if unicode.IsControl(r) {
			return false
		}
	}
	if utf8.RuneCountInString(key) == 1 {
		return true
	}
	switch key {
	case "up", "down", "left", "right", "home", "end",
		"pgup", "pgdown", "tab", "delete", "insert":
		return false
	}
	if strings.HasPrefix(key, "ctrl+") || strings.HasPrefix(key, "alt+") ||
		strings.HasPrefix(key, "shift+") || strings.HasPrefix(key, "meta+") ||
		strings.HasPrefix(key, "super+") || strings.HasPrefix(key, "hyper+") {
		return false
	}
	return !isFunctionKey(key)
}

func isFunctionKey(key string) bool {
	if len(key) < 2 || len(key) > 3 || key[0] != 'f' {
		return false
	}
	for i := 1; i < len(key); i++ {
		if key[i] < '0' || key[i] > '9' {
			return false
		}
	}
	return true
}

func (s *Session) appendSearchText(text string) {
	s.search.query += text
	s.runIncrementalSearch()
}

func (s *Session) resetSearchToStart() {
	s.search.current = -1
	s.restoreSearchStart()
	s.feedback = s.search.statusText()
}

func (s *Session) deleteSearchRune() {
	if s.search.query == "" {
		return
	}
	_, size := utf8.DecodeLastRuneInString(s.search.query)
	s.search.query = s.search.query[:len(s.search.query)-size]
	if s.search.query == "" {
		s.search.matches = nil
		s.resetSearchToStart()
		return
	}
	s.runIncrementalSearch()
}

func (s *Session) runIncrementalSearch() {
	matches := findLayoutMatches(s.layout, s.search.query)
	s.search.matches = matches
	if len(matches) == 0 {
		s.resetSearchToStart()
		return
	}
	s.search.current = firstMatchAtOrAfter(matches, s.search.startOffset)
	s.revealSearchMatch(matches[s.search.current])
	s.feedback = s.search.statusText()
}

func firstMatchAtOrAfter(matches []searchMatch, offset int) int {
	for i, m := range matches {
		if m.firstLine >= offset {
			return i
		}
	}
	return 0
}

func (s *Session) stepSearch(dir int) {
	if s.search.mode != searchConfirmed || s.search.query == "" {
		return
	}
	n := len(s.search.matches)
	if n == 0 {
		s.feedback = s.search.statusText()
		return
	}
	if dir > 0 {
		s.search.current = (s.search.current + 1) % n
	} else {
		s.search.current = (s.search.current - 1 + n) % n
	}
	s.revealSearchMatch(s.search.matches[s.search.current])
	s.feedback = s.search.statusText()
}

func (s *Session) revealSearchMatch(match searchMatch) {
	vh := s.ViewportHeight()
	if vh <= 0 {
		return
	}
	if match.firstLine >= s.offset && match.lastLine < s.offset+vh {
		return
	}
	s.setOffset(match.firstLine)
}

func (s *Session) restoreSearchStart() {
	s.anchor = s.search.startAnchor
	s.hasAnchor = s.search.startHasAnch
	s.offset = s.search.startOffset
	s.restoreOffset()
}

func (s *Session) cancelSearch() {
	s.restoreSearchStart()
	s.clearSearch()
}

func (s *Session) clearSearch() {
	wasActive := s.search.active()
	s.search = searchState{}
	if wasActive {
		s.feedback = ""
	}
}

func (s *Session) remapSearchStart(prevDoc document) {
	if !s.search.editing() || prevDoc.revision == s.doc.revision {
		return
	}
	if s.search.startHasAnch {
		s.search.startAnchor, s.search.startHasAnch = prevDoc.remapAnchor(s.search.startAnchor, s.doc)
	}
	s.syncSearchStartOffset()
}

func (s *Session) syncSearchStartOffset() {
	if !s.search.editing() || s.ViewportHeight() <= 0 {
		return
	}
	if s.search.startHasAnch && len(s.layout.anchors) > 0 {
		s.search.startOffset = min(s.layout.lineForAnchor(s.search.startAnchor), s.maxOffset())
		return
	}
	s.search.startOffset = min(max(0, s.search.startOffset), s.maxOffset())
}

func (s *Session) syncSearchAfterLayout() {
	if !s.search.active() || s.search.query == "" {
		return
	}
	s.syncSearchStartOffset()
	matches := findLayoutMatches(s.layout, s.search.query)
	s.search.matches = matches
	switch {
	case len(matches) == 0:
		s.search.current = -1
	case s.search.current < 0:
		s.search.current = 0
	case s.search.current >= len(matches):
		s.search.current = len(matches) - 1
	}
	if !s.helpOpen && s.pendingKey == "" {
		s.feedback = s.search.statusText()
	}
}

func (s *Session) highlightVisibleLines(docLines []string, startLine int) []string {
	if len(s.search.matches) == 0 || len(docLines) == 0 {
		return slices.Clone(docLines)
	}
	endLine := startLine + len(docLines)
	byRow := make([][]matchColSpan, len(docLines))
	hasAny := false
	for i, match := range s.search.matches {
		if match.lastLine < startLine || match.firstLine >= endLine {
			continue
		}
		active := i == s.search.current
		for _, span := range match.spans {
			if span.lineIdx < startLine || span.lineIdx >= endLine {
				continue
			}
			row := span.lineIdx - startLine
			byRow[row] = append(byRow[row], matchColSpan{
				startCol: span.startCol,
				endCol:   span.endCol,
				active:   active,
			})
			hasAny = true
		}
	}
	if !hasAny {
		return slices.Clone(docLines)
	}
	pal := paletteForTheme(s.theme)
	out := make([]string, len(docLines))
	for r, line := range docLines {
		if len(byRow[r]) == 0 {
			out[r] = line
			continue
		}
		out[r] = highlightLine(line, byRow[r], pal)
	}
	return out
}

func highlightLine(line string, spans []matchColSpan, pal palette) string {
	slices.SortFunc(spans, func(a, b matchColSpan) int {
		if a.startCol != b.startCol {
			return a.startCol - b.startCol
		}
		return a.endCol - b.endCol
	})
	var b strings.Builder
	b.Grow(len(line) + len(spans)*16)
	activeSGR := ""
	col := 0
	spanIdx := 0
	inSpan := -1
	for i := 0; i < len(line); {
		if line[i] == '\x1b' {
			var next int
			next, activeSGR = writeHighlightEscape(&b, line, i, activeSGR, inSpan)
			i = next
			continue
		}
		nextEsc := strings.IndexByte(line[i:], '\x1b')
		chunk := line[i:]
		if nextEsc >= 0 {
			chunk = line[i : i+nextEsc]
		}
		col, spanIdx, inSpan = highlightTextChunk(&b, chunk, spans, pal, activeSGR, col, spanIdx, inSpan)
		i += len(chunk)
	}
	if inSpan >= 0 {
		b.WriteString(sgrReset)
		b.WriteString(activeSGR)
	}
	return b.String()
}

func writeHighlightEscape(b *strings.Builder, line string, start int, activeSGR string, inSpan int) (int, string) {
	if start+1 >= len(line) || line[start+1] != '[' {
		b.WriteByte('\x1b')
		return start + 1, activeSGR
	}
	end := consumeCSISequence(line, start)
	seq := line[start:end]
	if seq == sgrReset || seq == "\x1b[m" {
		activeSGR = ""
	} else if line[end-1] == 'm' {
		activeSGR += seq
	}
	if inSpan < 0 {
		b.WriteString(seq)
	}
	return end, activeSGR
}

func consumeCSISequence(s string, start int) int {
	j := start + 2
	for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
		j++
	}
	if j < len(s) {
		return j + 1
	}
	return len(s)
}

func highlightTextChunk(
	b *strings.Builder,
	chunk string,
	spans []matchColSpan,
	pal palette,
	activeSGR string,
	col, spanIdx, inSpan int,
) (int, int, int) {
	state := -1
	rem := chunk
	for rem != "" {
		cluster, rest, w, newState := uniseg.FirstGraphemeClusterInString(rem, state)
		state = newState
		for spanIdx < len(spans) && spans[spanIdx].endCol <= col {
			spanIdx++
		}
		target := matchSpanAt(spans, spanIdx, col)
		if target != inSpan {
			switchHighlightSpan(b, spans, pal, activeSGR, inSpan, target)
			inSpan = target
		}
		b.WriteString(cluster)
		col += w
		rem = rest
	}
	return col, spanIdx, inSpan
}

func matchSpanAt(spans []matchColSpan, spanIdx, col int) int {
	if spanIdx < len(spans) && spans[spanIdx].startCol <= col && col < spans[spanIdx].endCol {
		return spanIdx
	}
	return -1
}

func switchHighlightSpan(b *strings.Builder, spans []matchColSpan, pal palette, activeSGR string, prev, next int) {
	if prev >= 0 {
		b.WriteString(sgrReset)
		b.WriteString(activeSGR)
	}
	if next < 0 {
		return
	}
	if spans[next].active {
		b.WriteString(pal.searchActiveOpen)
		return
	}
	b.WriteString(pal.searchMatchOpen)
}
