package session

import (
	"slices"
	"strings"
	"unicode/utf8"
)

type layout struct {
	width int
	lines []string
}

type styledSeg struct {
	text    string
	sgrOpen string
}

type tokenKind uint8

const (
	tokBreak tokenKind = iota
	tokSpace
	tokWord
)

type wrapToken struct {
	kind tokenKind
	segs []styledSeg
}

func buildLayout(doc document, width int) layout {
	if width <= 0 || len(doc.blocks) == 0 {
		return layout{width: width}
	}

	lay := layout{width: width}
	for i, b := range doc.blocks {
		if i > 0 {
			lay.lines = append(lay.lines, "")
		}
		lay.lines = appendBlockLines(lay.lines, b, width)
	}
	return lay
}

func appendBlockLines(lines []string, b block, width int) []string {
	// Clamp quote depth so availWidth is always >= 1 for width >= 1.
	effDepth := min(b.quoteDepth, (width-1)/2)
	availWidth := width - effDepth*2
	prefix := strings.Repeat(quotePrefix, effDepth)

	switch b.kind {
	case blockHeading:
		return appendPrefixedLines(lines, prefix, wrapSpans(b.spans, availWidth, b.level))
	case blockParagraph:
		return appendPrefixedLines(lines, prefix, wrapSpans(b.spans, availWidth, 0))
	case blockSeparator:
		return append(lines, prefix+ruleOpen+strings.Repeat("─", availWidth)+sgrReset)
	case blockRaw:
		return appendRawBlockLines(lines, prefix, b.rawLines, availWidth)
	default:
		return lines
	}
}

func appendPrefixedLines(lines []string, prefix string, wrapped []string) []string {
	for _, line := range wrapped {
		lines = append(lines, prefix+line)
	}
	return lines
}

func appendRawBlockLines(lines []string, prefix string, rawLines []string, availWidth int) []string {
	for _, raw := range rawLines {
		for _, line := range wrapRawLine(raw, availWidth) {
			lines = append(lines, prefix+line)
		}
	}
	return lines
}

func wrapRawLine(line string, width int) []string {
	if line == "" {
		return []string{""}
	}
	runes := []rune(line)
	var chunks []string
	for i := 0; i < len(runes); i += width {
		end := min(i+width, len(runes))
		chunks = append(chunks, string(runes[i:end]))
	}
	return chunks
}

func wrapSpans(spans []inlineSpan, availWidth, headingLevel int) []string {
	if availWidth <= 0 {
		return nil
	}
	return wrapTokens(tokenizeSpans(spans, headingLevel), availWidth)
}

type tokenizer struct {
	tokens []wrapToken
	word   []styledSeg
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
		t.tokens = append(t.tokens, wrapToken{kind: tokBreak})
		return
	}
	sgrOpen := spanSGR(headingLevel, span.style, span.dest != "")
	runes := []rune(span.text)
	for i := 0; i < len(runes); {
		j := i + 1
		isSpace := isASCIISpace(runes[i])
		for j < len(runes) && isASCIISpace(runes[j]) == isSpace {
			j++
		}
		if isSpace {
			t.flushWord()
			t.tokens = append(t.tokens, wrapToken{
				kind: tokSpace,
				segs: []styledSeg{{text: " ", sgrOpen: sgrOpen}},
			})
		} else {
			t.word = append(t.word, styledSeg{text: string(runes[i:j]), sgrOpen: sgrOpen})
		}
		i = j
	}
}

func isASCIISpace(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\r'
}

func tokenizeSpans(spans []inlineSpan, headingLevel int) []wrapToken {
	tok := &tokenizer{}
	for _, span := range spans {
		tok.addSpan(span, headingLevel)
	}
	tok.flushWord()
	return tok.tokens
}

type wrapState struct {
	availWidth   int
	lines        []string
	cur          []styledSeg
	curWidth     int
	pendingSpace *styledSeg
}

func (s *wrapState) flushLine() {
	s.lines = append(s.lines, renderLine(s.cur))
	s.cur, s.curWidth, s.pendingSpace = nil, 0, nil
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

func (s *wrapState) appendFits(segs []styledSeg, spaceW, wordW int) {
	if spaceW == 1 && s.pendingSpace != nil {
		s.cur = append(s.cur, *s.pendingSpace)
		s.curWidth++
	}
	s.cur = append(s.cur, segs...)
	s.curWidth += wordW
	s.pendingSpace = nil
}

func (s *wrapState) appendFresh(segs []styledSeg, wordW int) {
	s.flushLine()
	s.cur = slices.Clone(segs)
	s.curWidth = wordW
}

func (s *wrapState) appendOversized(segs []styledSeg) {
	if s.curWidth > 0 {
		s.flushLine()
	}
	s.pendingSpace = nil
	for _, seg := range segs {
		for _, r := range seg.text {
			if s.curWidth == s.availWidth {
				s.flushLine()
			}
			s.cur = append(s.cur, styledSeg{text: string(r), sgrOpen: seg.sgrOpen})
			s.curWidth++
		}
	}
}

func (s *wrapState) finish() []string {
	if len(s.cur) > 0 {
		s.lines = append(s.lines, renderLine(s.cur))
	}
	return s.lines
}

func wrapTokens(tokens []wrapToken, availWidth int) []string {
	state := &wrapState{availWidth: availWidth}
	for _, tok := range tokens {
		switch tok.kind {
		case tokBreak:
			state.flushLine()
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
		width += utf8.RuneCountInString(seg.text)
	}
	return width
}

func renderLine(segs []styledSeg) string {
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
		b.WriteString(applySGR(group.sgrOpen, groupText.String()))
		group, groupText = seg, strings.Builder{}
		groupText.WriteString(seg.text)
	}
	b.WriteString(applySGR(group.sgrOpen, groupText.String()))
	return b.String()
}
