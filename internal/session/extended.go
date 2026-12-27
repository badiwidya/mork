package session

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

func (e *blockExtractor) extractFootnoteList(list *extast.FootnoteList) {
	if list.FirstChild() == nil {
		return
	}
	e.addBlock(block{kind: blockSeparator})
	for child := list.FirstChild(); child != nil; child = child.NextSibling() {
		if note, ok := child.(*extast.Footnote); ok {
			e.extractFootnote(note)
		}
	}
}

func (e *blockExtractor) extractFootnote(note *extast.Footnote) {
	marker := fmt.Sprintf("[%d] ", note.Index)
	layout := listItemLayout{
		kind:         itemKind{marker: itemMarkerFootnote},
		childIndent:  len(marker),
		firstPrefix:  []prefixPart{{text: marker, kind: prefixFootnoteMarker}},
		firstPrefixW: len(marker),
	}
	start := len(e.blocks)
	e.extractBlocks(note)
	for i := start; i < len(e.blocks); i++ {
		layout.apply(&e.blocks[i], i == start)
	}
	if start == len(e.blocks) {
		e.appendMarkerOnlyBlock(layout)
	}
}

type quoteBar struct {
	kind  alertKind
	outer *quoteBar
}

type alertKind uint8

const (
	alertNone alertKind = iota
	alertNote
	alertTip
	alertImportant
	alertWarning
	alertCaution
)

func (kind alertKind) title() string {
	switch kind {
	case alertNote:
		return "NOTE"
	case alertTip:
		return "TIP"
	case alertImportant:
		return "IMPORTANT"
	case alertWarning:
		return "WARNING"
	case alertCaution:
		return "CAUTION"
	default:
		return ""
	}
}

func parseAlertMarker(line string) alertKind {
	switch strings.ToUpper(strings.TrimSpace(line)) {
	case "[!NOTE]":
		return alertNote
	case "[!TIP]":
		return alertTip
	case "[!IMPORTANT]":
		return alertImportant
	case "[!WARNING]":
		return alertWarning
	case "[!CAUTION]":
		return alertCaution
	default:
		return alertNone
	}
}

func (e *blockExtractor) extractBlockquote(quote *ast.Blockquote) {
	first, _ := quote.FirstChild().(*ast.Paragraph)
	var kind alertKind
	var marker text.Segment
	if first != nil && first.Lines().Len() > 0 {
		marker = first.Lines().At(0)
		kind = parseAlertMarker(string(marker.Value(e.src)))
	}

	outer := e.quoteBars
	e.quoteBars = &quoteBar{kind: kind, outer: outer}
	defer func() { e.quoteBars = outer }()
	if kind == alertNone {
		e.extractBlocks(quote)
		return
	}

	e.addBlock(block{kind: blockAlertHeader})
	start := len(e.blocks)
	if first.Lines().Len() > 1 {
		spans := extractInlinesAfterOffset(first, e.src, marker.Stop)
		if len(spans) > 0 {
			e.addBlock(block{kind: blockParagraph, spans: spans})
		}
	}
	for child := first.NextSibling(); child != nil; child = child.NextSibling() {
		e.extractBlock(child)
	}
	if len(e.blocks) > start {
		e.blocks[start].tight = true
	}
}

func extractInlinesAfterOffset(parent ast.Node, src []byte, offset int) []inlineSpan {
	child := parent.FirstChild()
	// Goldmark can parse the marker as a shortcut reference link.
	for child != nil {
		pos := child.Pos()
		if pos < 0 || pos >= offset {
			break
		}
		child = child.NextSibling()
	}
	extractor := &inlineExtractor{src: src}
	for ; child != nil; child = child.NextSibling() {
		extractor.appendInline(child, stylePlain, nil)
	}
	return extractor.spans
}

func stripYAMLFrontMatter(clean string) string {
	body := strings.TrimPrefix(clean, "\uFEFF")
	opening, rest, found := strings.Cut(body, "\n")
	if !found || strings.TrimRight(opening, " ") != "---" {
		return clean
	}

	var hasContent, hasMappingKey bool
	for rest != "" {
		line, next, _ := strings.Cut(rest, "\n")
		rest = next
		if marker := strings.TrimRight(line, " "); marker == "---" || marker == "..." {
			if !hasContent || hasMappingKey {
				return rest
			}
			return clean
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		hasContent = true
		if strings.HasPrefix(line, " ") || strings.HasPrefix(trimmed, "#") ||
			strings.HasPrefix(trimmed, "- ") || trimmed == "-" {
			continue
		}
		if !isYAMLMappingKeyLine(line) {
			return clean
		}
		hasMappingKey = true
	}
	return clean
}

func isYAMLMappingKeyLine(line string) bool {
	key, _, found := strings.Cut(line, ": ")
	if !found {
		key, found = strings.CutSuffix(line, ":")
	}
	return found && strings.TrimSpace(key) != "" && !strings.HasPrefix(key, "-")
}

type mathSourceExtension struct{}

func (mathSourceExtension) Extend(m goldmark.Markdown) {
	m.Parser().AddOptions(
		parser.WithBlockParsers(util.Prioritized(mathBlockParser{}, 750)),
		parser.WithInlineParsers(util.Prioritized(mathInlineParser{}, 150)),
	)
}

var kindMathBlock = ast.NewNodeKind("MathBlock")

type mathBlock struct {
	ast.BaseBlock
}

func (n *mathBlock) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, nil, nil)
}

func (*mathBlock) Kind() ast.NodeKind { return kindMathBlock }
func (*mathBlock) IsRaw() bool        { return true }

type mathBlockParser struct{}

func (mathBlockParser) Trigger() []byte { return []byte{'$'} }

func (mathBlockParser) Open(parent ast.Node, reader text.Reader, pc parser.Context) (ast.Node, parser.State) {
	line, segment := reader.PeekLine()
	if !isDisplayMathFence(line, reader.LineOffset()) || closesParagraphMath(parent, reader.Source(), pc) {
		return nil, parser.NoChildren
	}
	node := &mathBlock{}
	node.Lines().Append(segment)
	reader.AdvanceToEOL()
	return node, parser.NoChildren
}

func closesParagraphMath(parent ast.Node, src []byte, pc parser.Context) bool {
	paragraph, ok := pc.LastOpenedBlock().Node.(*ast.Paragraph)
	if !ok || paragraph.Parent() != parent || paragraph.Lines().Len() == 0 {
		return false
	}

	fence := []byte("$$")
	for i := paragraph.Lines().Len() - 1; i >= 0; i-- {
		segment := paragraph.Lines().At(i)
		line := bytes.TrimSpace(segment.Value(src))
		at := findMathDelimiter(line, fence, 0)
		if at >= 0 {
			return at == 0 && len(line) > len(fence) && findMathDelimiter(line, fence, len(fence)) < 0
		}
	}
	return false
}

func (mathBlockParser) Continue(node ast.Node, reader text.Reader, _ parser.Context) parser.State {
	line, segment := reader.PeekLine()
	closing := isDisplayMathFence(line, reader.LineOffset())
	node.Lines().Append(segment)
	reader.AdvanceToEOL()
	if closing {
		return parser.Close
	}
	return parser.Continue | parser.NoChildren
}

func (mathBlockParser) Close(ast.Node, text.Reader, parser.Context) {}
func (mathBlockParser) CanInterruptParagraph() bool                 { return true }
func (mathBlockParser) CanAcceptIndentedLine() bool                 { return false }

func isDisplayMathFence(line []byte, offset int) bool {
	width, start := util.IndentWidth(line, offset)
	return width < 4 && start+2 <= len(line) &&
		line[start] == '$' && line[start+1] == '$' && util.IsBlank(line[start+2:])
}

type mathInlineParser struct{}

func (mathInlineParser) Trigger() []byte { return []byte{'$'} }

func (mathInlineParser) Parse(_ ast.Node, reader text.Reader, _ parser.Context) ast.Node {
	line, _ := reader.PeekLine()
	if len(line) < 2 || util.IsSpace(line[1]) {
		return nil
	}
	fenceWidth := 1
	if line[1] == '$' {
		fenceWidth = 2
	}
	lineNumber, position := reader.Position()
	value := readInlineMath(reader, line, fenceWidth)
	if value == nil {
		if fenceWidth == 1 {
			return nil
		}
		// A failed double opener must not retry its second dollar as a single opener.
		reader.SetPosition(lineNumber, position)
		reader.Advance(fenceWidth)
		value = []byte("$$")
	}
	if fenceWidth == 1 {
		value = bytes.ReplaceAll(value, []byte{'\n'}, []byte{' '})
	}
	node := ast.NewString(value)
	node.SetRaw(true)
	return node
}

func readInlineMath(reader text.Reader, line []byte, fenceWidth int) []byte {
	fence := line[:fenceWidth]
	start := fenceWidth
	var value []byte
	for line != nil {
		at := findMathDelimiter(line, fence, start)
		// A loose delimiter can otherwise consume a code span or link on another line.
		if (start == 0 || at < 0) && hasCodeOrLinkDelimiter(line, start, at) {
			return nil
		}
		if at >= 0 {
			if (start != 0 && at == fenceWidth) || (fenceWidth == 1 && !validSingleMathClose(line, at, start == 0)) {
				return nil
			}
			end := at + fenceWidth
			value = append(value, line[:end]...)
			if fenceWidth == 2 && start == 0 && bytes.Equal(bytes.TrimSpace(line), fence) {
				reader.AdvanceLine()
				return append(value, '\n')
			}
			reader.Advance(end)
			return value
		}
		value = append(value, line...)
		reader.AdvanceLine()
		line, _ = reader.PeekLine()
		start = 0
	}
	// Goldmark restores the reader's position when an inline parser declines a match.
	return nil
}

func findMathDelimiter(line, fence []byte, start int) int {
	for i := start; i < len(line); i++ {
		if line[i] == '\\' {
			i++
			continue
		}
		if bytes.HasPrefix(line[i:], fence) {
			return i
		}
	}
	return -1
}

func hasCodeOrLinkDelimiter(line []byte, start, end int) bool {
	if end < 0 {
		end = len(line)
	}
	before := line[start:end]
	return findMathDelimiter(before, []byte{'`'}, 0) >= 0 || findMathDelimiter(before, []byte("]("), 0) >= 0
}

func validSingleMathClose(line []byte, at int, continued bool) bool {
	if at == 0 || util.IsSpace(line[at-1]) {
		return false
	}
	if at+1 == len(line) {
		return true
	}
	after := line[at+1]
	// A later line may contain another price or an expression opening.
	return !util.IsNumeric(after) && (!continued || (!util.IsAlphaNumeric(after) && after != '\\'))
}
