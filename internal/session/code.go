package session

import (
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/rivo/uniseg"
	"github.com/yuin/goldmark/ast"

	"github.com/badiwidya/mdr/internal/sanitize"
)

type codeData struct {
	language string
	lines    []string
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
	e.addBlock(block{
		kind: blockCode,
		code: &codeData{language: lang, lines: e.segmentLines(n.Lines())},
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
		for i, part := range strings.Split(tok.Value, "\n") {
			if i > 0 {
				lineIdx++
			}
			if lineIdx >= lineCount {
				break
			}
			if part != "" {
				out[lineIdx] = append(out[lineIdx], codeSpan{text: part, tokenType: tok.Type})
			}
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
	highlighted := highlightCodeLines(c.language, c.lines)
	streamIdx := -1
	if len(c.lines) > 0 {
		streamIdx = si.addStream(strings.Join(c.lines, "\n"))
	}

	offset := 1
	searchOffset := 0
	for i, line := range c.lines {
		chunks := wrapCodeLine(
			highlighted[i],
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
	var chunks []codeChunk
	var cur []styledSeg
	curW := 0
	limit := limits.first
	isCont := false
	pos := baseOffset
	chunkOffset := baseOffset
	searchPos := searchOffset
	chunkSearch := searchOffset
	state := -1
	flush := func() {
		chunks = append(chunks, codeChunk{
			text:        renderLine(cur, pal),
			textOffset:  chunkOffset,
			visualWidth: curW,
			search: appendSearchFrag(nil, searchFrag{
				streamIdx: streamIdx,
				startByte: chunkSearch,
				endByte:   searchPos,
				startCol:  0,
				endCol:    curW,
			}),
			isCont: isCont,
		})
		cur, curW = nil, 0
	}
	for _, span := range spans {
		sgrOpen := pal.codeSGR(codeTokenFG(span.tokenType, pal))
		rem := span.text
		for rem != "" {
			cluster, rest, w, newState := uniseg.FirstGraphemeClusterInString(rem, state)
			state = newState
			if curW > 0 && curW+w > limit {
				flush()
				isCont = true
				limit = limits.cont
				chunkOffset = pos
				chunkSearch = searchPos
			}
			cur = append(cur, styledSeg{text: cluster, sgrOpen: sgrOpen, offset: pos})
			curW += w
			pos += len(cluster)
			searchPos += len(cluster)
			rem = rest
		}
	}
	flush()
	return chunks
}
