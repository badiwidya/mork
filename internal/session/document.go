package session

import (
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/badiwidya/mdr/internal/sanitize"
)

type blockKind uint8

const (
	blockHeading blockKind = iota
	blockParagraph
	blockSeparator
	blockRaw
)

type inlineSpan struct {
	text      string
	dest      string
	style     inlineStyle
	hardBreak bool
}

type block struct {
	kind       blockKind
	level      int
	quoteDepth int
	spans      []inlineSpan
	rawLines   []string
}

type document struct {
	blocks []block
}

var markdownParser = goldmark.New(
	goldmark.WithExtensions(
		extension.Strikethrough,
		extension.Linkify,
	),
)

func parseDocument(content []byte) document {
	clean := sanitize.Text(string(content))
	if strings.TrimSpace(clean) == "" {
		return document{}
	}
	src := []byte(clean)
	root := markdownParser.Parser().Parse(text.NewReader(src))

	extractor := &blockExtractor{src: src}
	extractor.extractBlocks(root, 0)
	return document{blocks: extractor.blocks}
}

type blockExtractor struct {
	src    []byte
	blocks []block
}

func (e *blockExtractor) extractBlocks(parent ast.Node, quoteDepth int) {
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		e.extractBlock(child, quoteDepth)
	}
}

func (e *blockExtractor) extractBlock(child ast.Node, quoteDepth int) {
	switch n := child.(type) {
	case *ast.Heading:
		e.blocks = append(e.blocks, block{
			kind:       blockHeading,
			level:      min(6, max(1, n.Level)),
			quoteDepth: quoteDepth,
			spans:      extractInlines(n, e.src),
		})
	case *ast.Paragraph, *ast.TextBlock:
		e.blocks = append(e.blocks, block{
			kind:       blockParagraph,
			quoteDepth: quoteDepth,
			spans:      extractInlines(child, e.src),
		})
	case *ast.Blockquote:
		e.extractBlocks(n, quoteDepth+1)
	case *ast.ThematicBreak:
		e.blocks = append(e.blocks, block{kind: blockSeparator, quoteDepth: quoteDepth})
	case *ast.FencedCodeBlock:
		e.appendRawBlock(quoteDepth, e.fencedCodeLines(n))
	case *ast.CodeBlock, *ast.HTMLBlock:
		e.appendRawBlock(quoteDepth, e.segmentLines(child.Lines()))
	case *ast.LinkReferenceDefinition:
		// Hidden destination definitions are not prose.
	default:
		e.extractUnknownBlock(child, quoteDepth)
	}
}

func (e *blockExtractor) extractUnknownBlock(child ast.Node, quoteDepth int) {
	if lines := child.Lines(); lines != nil && lines.Len() > 0 {
		e.appendRawBlock(quoteDepth, e.segmentLines(lines))
		return
	}
	e.extractBlocks(child, quoteDepth)
}

func (e *blockExtractor) appendRawBlock(quoteDepth int, lines []string) {
	e.blocks = append(e.blocks, block{kind: blockRaw, quoteDepth: quoteDepth, rawLines: lines})
}

func (e *blockExtractor) fencedCodeLines(n *ast.FencedCodeBlock) []string {
	lines := e.segmentLines(n.Lines())
	if len(lines) == 0 && n.Info != nil {
		info := strings.TrimSuffix(string(n.Info.Segment.Value(e.src)), "\n")
		if info != "" {
			lines = []string{info}
		}
	}
	return lines
}

func (e *blockExtractor) segmentLines(segs *text.Segments) []string {
	if segs == nil {
		return nil
	}
	lines := make([]string, 0, segs.Len())
	for i := range segs.Len() {
		seg := segs.At(i)
		lines = append(lines, strings.TrimSuffix(string(seg.Value(e.src)), "\n"))
	}
	return lines
}

func extractInlines(parent ast.Node, src []byte) []inlineSpan {
	extractor := &inlineExtractor{src: src}
	extractor.appendInlines(parent, stylePlain, "")
	return extractor.spans
}

type inlineExtractor struct {
	src   []byte
	spans []inlineSpan
}

func (e *inlineExtractor) appendInlines(parent ast.Node, st inlineStyle, dest string) {
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		e.appendInline(child, st, dest)
	}
}

func (e *inlineExtractor) appendInline(child ast.Node, st inlineStyle, dest string) {
	switch n := child.(type) {
	case *ast.Text:
		e.appendText(n, st, dest)
	case *ast.String:
		e.appendString(n, st, dest)
	case *ast.Emphasis:
		e.appendInlines(n, emphasisStyle(st, n.Level), dest)
	case *extast.Strikethrough:
		e.appendInlines(n, st|styleStrike, dest)
	case *ast.CodeSpan:
		e.appendCodeSpan(n, st, dest)
	case *ast.Link:
		linkDest := sanitize.Diagnostic(string(n.Destination))
		e.appendInlines(n, st|styleLink, linkDest)
	case *ast.AutoLink:
		e.appendAutoLink(n, st)
	case *ast.RawHTML:
		e.appendRawHTML(n)
	default:
		e.appendInlines(child, st, dest)
	}
}

func (e *inlineExtractor) appendSpan(txt string, st inlineStyle, dest string) {
	if txt != "" {
		e.spans = append(e.spans, inlineSpan{text: txt, style: st, dest: dest})
	}
}

func (e *inlineExtractor) appendText(n *ast.Text, st inlineStyle, dest string) {
	val := n.Value(e.src)
	var txt string
	if n.IsRaw() {
		txt = sanitize.Text(string(val))
	} else {
		txt = decodeProseBytes(val)
	}
	e.appendSpan(txt, st, dest)
	if n.HardLineBreak() {
		e.spans = append(e.spans, inlineSpan{hardBreak: true})
	} else if n.SoftLineBreak() {
		e.spans = append(e.spans, inlineSpan{text: " ", style: st, dest: dest})
	}
}

func (e *inlineExtractor) appendString(n *ast.String, st inlineStyle, dest string) {
	var txt string
	if n.IsCode() || n.IsRaw() {
		txt = sanitize.Text(string(n.Value))
	} else {
		txt = decodeProseBytes(n.Value)
	}
	e.appendSpan(txt, st, dest)
}

func (e *inlineExtractor) appendCodeSpan(n *ast.CodeSpan, st inlineStyle, dest string) {
	codeText := sanitize.Text(e.codeSpanText(n))
	e.appendSpan(codeText, st|styleCode, dest)
}

func (e *inlineExtractor) codeSpanText(n *ast.CodeSpan) string {
	var b strings.Builder
	for child := n.FirstChild(); child != nil; child = child.NextSibling() {
		b.WriteString(e.codeChildText(child))
	}
	return b.String()
}

func (e *inlineExtractor) codeChildText(child ast.Node) string {
	var val []byte
	switch c := child.(type) {
	case *ast.Text:
		val = c.Value(e.src)
	case *ast.String:
		val = c.Value
	default:
		return ""
	}
	textVal := string(val)
	if before, ok := strings.CutSuffix(textVal, "\n"); ok {
		textVal = before + " "
	}
	return textVal
}

func (e *inlineExtractor) appendAutoLink(n *ast.AutoLink, st inlineStyle) {
	label := sanitize.Text(string(n.Label(e.src)))
	if label == "" {
		return
	}
	linkDest := sanitize.Diagnostic(string(n.URL(e.src)))
	e.spans = append(e.spans, inlineSpan{text: label, style: st | styleLink, dest: linkDest})
}

func (e *inlineExtractor) appendRawHTML(n *ast.RawHTML) {
	if n.Segments == nil {
		return
	}
	txt := sanitize.Text(string(n.Segments.Value(e.src)))
	e.appendSpan(txt, stylePlain, "")
}

func emphasisStyle(st inlineStyle, level int) inlineStyle {
	if level >= 2 {
		return st | styleBold
	}
	return st | styleItalic
}

// decodeProseBytes resolves markup escapes and HTML references, then
// re-sanitizes so numeric references cannot smuggle terminal controls
// past the initial sanitization of the raw input.
func decodeProseBytes(val []byte) string {
	decoded := util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations(val)))
	return sanitize.Text(string(decoded))
}
