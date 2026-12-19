package session

import (
	"image"
	"slices"
	"sort"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/rivo/uniseg"
	"github.com/yuin/goldmark/ast"

	"github.com/badiwidya/mdr/internal/sanitize"
)

type codeData struct {
	language       string
	lines          []string
	highlighted    [][]codeSpan
	deferHighlight bool
}

type codeSpan struct {
	text      string
	tokenType chroma.TokenType
}

type codeChunk struct {
	text        string
	textOffset  int
	visualWidth int
	search      []searchFrag
	isCont      bool
}

type codeWrapLimits struct {
	first int
	cont  int
}

type codeFrame struct {
	border    string
	borderW   int
	contMark  string
	contMarkW int
	codeW     int
	contW     int
}

func (e *blockExtractor) extractFencedCodeBlock(n *ast.FencedCodeBlock) {
	lang := strings.TrimSpace(sanitize.Diagnostic(string(n.Language(e.src))))
	lines := e.segmentLines(n.Lines())
	// Token boundaries can split grapheme clusters. For these lines, keep the
	// token-aware layout so a later style change cannot move any cell.
	deferHighlight := lang != "" && len(lines) > 0 && !slices.ContainsFunc(lines, func(line string) bool {
		return !isPrintableASCII(line)
	})
	e.addBlock(block{
		kind: blockCode,
		code: &codeData{language: lang, lines: lines, deferHighlight: deferHighlight},
	})
}

func (e *blockExtractor) extractIndentedCodeBlock(n *ast.CodeBlock) {
	e.addBlock(block{
		kind: blockCode,
		code: &codeData{lines: e.segmentLines(n.Lines())},
	})
}

func highlightCodeLines(lang string, lines []string) [][]codeSpan {
	if len(lines) == 0 {
		return nil
	}
	if lang == "" {
		return plainCodeLines(lines)
	}
	lexer := lexers.Get(lang)
	if lexer == nil {
		return plainCodeLines(lines)
	}
	it, err := chroma.Coalesce(lexer).Tokenise(nil, strings.Join(lines, "\n"))
	if err != nil {
		return plainCodeLines(lines)
	}
	return collectCodeSpans(it, len(lines))
}

func plainCodeLines(lines []string) [][]codeSpan {
	out := make([][]codeSpan, len(lines))
	for i, line := range lines {
		if line != "" {
			out[i] = []codeSpan{{text: line, tokenType: chroma.None}}
		}
	}
	return out
}

func collectCodeSpans(it chroma.Iterator, lineCount int) [][]codeSpan {
	out := make([][]codeSpan, lineCount)
	lineIdx := 0
	for tok := it(); tok != chroma.EOF; tok = it() {
		if lineIdx >= lineCount {
			break
		}
		rest := tok.Value
		for lineIdx < lineCount {
			part, tail, newline := strings.Cut(rest, "\n")
			if part != "" {
				out[lineIdx] = append(out[lineIdx], codeSpan{text: part, tokenType: tok.Type})
			}
			if !newline {
				break
			}
			lineIdx++
			rest = tail
		}
	}
	return out
}

func codeTokenFG(tt chroma.TokenType, pal palette) string {
	switch {
	case tt == chroma.KeywordType:
		return pal.codeTypeParam
	case tt == chroma.NameFunction || tt == chroma.NameFunctionMagic || tt == chroma.NameClass:
		return pal.codeFuncParam
	case tt == chroma.NameBuiltin || tt == chroma.NameBuiltinPseudo || tt == chroma.NameNamespace:
		return pal.codeTypeParam
	case tt.SubCategory() == chroma.LiteralString:
		return pal.codeStringParam
	case tt.SubCategory() == chroma.LiteralNumber:
		return pal.codeNumberParam
	case tt.Category() == chroma.Comment:
		return pal.codeCommentParam
	case tt.Category() == chroma.Keyword:
		return pal.codeKeywordParam
	case tt.Category() == chroma.Operator:
		return pal.codeOperatorParam
	default:
		return ""
	}
}

func layoutCodeBlock(c *codeData, availWidth int, pal palette, si *searchIndex) []laidLine {
	out := make([]laidLine, 0, len(c.lines)+2)
	out = append(out, codeTopBorder(c.language, availWidth, pal, si))
	frame := newCodeFrame(availWidth, pal)
	if c.highlighted == nil && c.language != "" && !c.deferHighlight {
		c.highlighted = highlightCodeLines(c.language, c.lines)
	}
	streamIdx := -1
	if len(c.lines) > 0 {
		streamIdx = si.addStream(strings.Join(c.lines, "\n"))
	}

	offset := 1
	searchOffset := 0
	for i, line := range c.lines {
		var spans []codeSpan
		if c.highlighted != nil {
			spans = c.highlighted[i]
		} else if line != "" {
			spans = []codeSpan{{text: line, tokenType: chroma.None}}
		}
		chunks := wrapCodeLine(
			spans,
			codeWrapLimits{first: frame.codeW, cont: frame.contW},
			offset,
			streamIdx,
			searchOffset,
			pal,
		)
		for _, chunk := range chunks {
			out = append(out, frame.laidLine(chunk, availWidth, pal))
		}
		offset += len(line) + 1
		searchOffset += len(line) + 1
	}
	bottom := strings.Repeat("─", availWidth)
	if frame.borderW > 0 {
		bottom = "└" + strings.Repeat("─", availWidth-1)
	}
	out = append(out, laidLine{
		text:        pal.apply(pal.sgr(pal.ruleParam), bottom),
		textOffset:  offset,
		visualWidth: availWidth,
	})
	return out
}

type pendingCodeBlock struct {
	blockIdx int
	start    int
	end      int
}

func (s *Session) highlightVisibleCode(start, end int) {
	l := &s.layout
	pending := l.pendingCode
	if len(pending) == 0 || start == end || end <= pending[0].start {
		return
	}
	first := sort.Search(len(pending), func(i int) bool { return pending[i].end > start })
	for _, span := range pending[first:] {
		if span.start >= end {
			break
		}
		b := s.doc.blocks[span.blockIdx]
		if b.code.highlighted == nil {
			l.highlightCodeBlock(b, span)
		}
	}
}

func (l *layout) highlightCodeBlock(b block, span pendingCodeBlock) {
	c := b.code
	c.highlighted = highlightCodeLines(c.language, c.lines)
	// A lexer must preserve the source bytes for the eager layout's offsets
	// to remain valid. Keep the plain rendering if its output differs.
	if !codeSpansMatchSource(c.highlighted, c.lines) {
		c.highlighted = plainCodeLines(c.lines)
		return
	}

	pal := paletteForTheme(l.theme)
	contentWidth := l.contentWidth()
	leftMargin := (l.width - contentWidth) / 2
	margin := strings.Repeat(" ", leftMargin)
	rows := l.lines[span.start:span.end]
	var scratch searchIndex
	for i, line := range layoutBlock(b, contentWidth, pal, &scratch, nil, image.Point{}) {
		if line.text != "" {
			rows[i] = renderLayoutLine(line, pal, margin, l.width)
		}
	}
}

func codeSpansMatchSource(highlighted [][]codeSpan, lines []string) bool {
	for i, line := range lines {
		for _, span := range highlighted[i] {
			if !strings.HasPrefix(line, span.text) {
				return false
			}
			line = line[len(span.text):]
		}
		if line != "" {
			return false
		}
	}
	return true
}

func codeTopBorder(language string, availWidth int, pal palette, si *searchIndex) laidLine {
	rule := func(text string) string {
		return pal.apply(pal.sgr(pal.ruleParam), text)
	}
	if language == "" {
		top := strings.Repeat("─", availWidth)
		if availWidth >= 4 {
			top = "┌" + strings.Repeat("─", availWidth-1)
		}
		return laidLine{
			text:        rule(top),
			visualWidth: availWidth,
		}
	}
	if availWidth < 5 {
		label := truncateCells(language, availWidth)
		labelW := uniseg.StringWidth(label)
		pad := max(0, availWidth-labelW)
		var frags []searchFrag
		if label != "" {
			id := si.addStream(label)
			frags = appendSearchFrag(nil, searchFrag{streamIdx: id, startByte: 0, endByte: len(label), startCol: 0, endCol: labelW})
		}
		return laidLine{
			text:        pal.apply(pal.sgr(pal.listMarkerParam), label) + rule(strings.Repeat("─", pad)),
			visualWidth: availWidth,
			search:      frags,
		}
	}
	label := truncateCells(language, availWidth-4)
	labelW := uniseg.StringWidth(label)
	rest := max(0, availWidth-4-labelW)
	var b strings.Builder
	b.WriteString(rule("┌─ "))
	b.WriteString(pal.apply(pal.sgr(pal.listMarkerParam), label))
	b.WriteString(rule(" " + strings.Repeat("─", rest)))
	var frags []searchFrag
	if label != "" {
		id := si.addStream(label)
		frags = appendSearchFrag(nil, searchFrag{streamIdx: id, startByte: 0, endByte: len(label), startCol: 3, endCol: 3 + labelW})
	}
	return laidLine{text: b.String(), visualWidth: availWidth, search: frags}
}

func newCodeFrame(availWidth int, pal palette) codeFrame {
	f := codeFrame{codeW: availWidth, contW: availWidth}
	if availWidth >= 4 {
		f.border = pal.apply(pal.codeSGR(pal.ruleParam), "│ ")
		f.borderW = 2
		f.codeW = availWidth - 2
	}
	switch {
	case f.codeW >= 3:
		f.contMark = pal.apply(pal.codeSGR(pal.ruleParam), "↳ ")
		f.contMarkW = 2
		f.contW = f.codeW - 2
	case f.codeW == 2:
		f.contMark = pal.apply(pal.codeSGR(pal.ruleParam), "↳")
		f.contMarkW = 1
		f.contW = 1
	default:
		f.contW = 1
	}
	return f
}

func (f codeFrame) laidLine(chunk codeChunk, availWidth int, pal palette) laidLine {
	prefix := f.border
	prefixW := f.borderW
	if chunk.isCont {
		prefix += f.contMark
		prefixW += f.contMarkW
	}
	contentW := prefixW + chunk.visualWidth
	text, visualWidth := pal.codeLinePad(prefix+chunk.text, contentW, availWidth)
	return laidLine{
		text:        text,
		textOffset:  chunk.textOffset,
		visualWidth: visualWidth,
		search:      shiftSearchFrags(chunk.search, prefixW),
	}
}

func wrapCodeLine(spans []codeSpan, limits codeWrapLimits, baseOffset, streamIdx, searchOffset int, pal palette) []codeChunk {
	if len(spans) == 0 {
		return []codeChunk{{text: "", textOffset: baseOffset}}
	}
	// Preserve grapheme state across token boundaries on Unicode lines.
	ascii := !slices.ContainsFunc(spans, func(span codeSpan) bool {
		return !isPrintableASCII(span.text)
	})
	var chunks []codeChunk
	line := styledLine{base: pal.baseOpen()}
	curW, limit := 0, limits.first
	pos, chunkStart := 0, 0
	state := -1
	flush := func() {
		chunks = append(chunks, codeChunk{
			text:        line.finish(),
			textOffset:  baseOffset + chunkStart,
			visualWidth: curW,
			search: appendSearchFrag(nil, searchFrag{
				streamIdx: streamIdx,
				startByte: searchOffset + chunkStart,
				endByte:   searchOffset + pos,
				startCol:  0,
				endCol:    curW,
			}),
			isCont: len(chunks) > 0,
		})
		curW, limit, chunkStart = 0, limits.cont, pos
	}
	for _, span := range spans {
		sgrOpen := pal.codeSGR(codeTokenFG(span.tokenType, pal))
		rem := span.text
		for rem != "" {
			var text string
			var w int
			if ascii {
				if curW == limit {
					flush()
				}
				w = min(len(rem), limit-curW)
				text, rem = rem[:w], rem[w:]
			} else {
				text, rem, w, state = uniseg.FirstGraphemeClusterInString(rem, state)
				if curW > 0 && curW+w > limit {
					flush()
				}
			}
			line.write(sgrOpen, text)
			curW += w
			pos += len(text)
		}
	}
	flush()
	return chunks
}
