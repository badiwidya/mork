package session

import (
	"fmt"
	"net/url"
	"path"
	"slices"
	"strings"
	"unicode"

	"github.com/rivo/uniseg"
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
	blockTable
)

type inlineSpan struct {
	text       string
	dest       string
	imageSrc   string // non-empty only for image placeholder spans
	imageLabel string // sanitized alt text or filename fallback
	style      inlineStyle
	hardBreak  bool
}

type block struct {
	kind           blockKind
	headingID      string
	level          int
	quoteDepth     int
	listPrefix     []prefixPart
	listContPrefix string
	listPrefixW    int
	tight          bool
	spans          []inlineSpan
	rawLines       []string
	table          *tableData
}

type prefixKind uint8

const (
	prefixPlain prefixKind = iota
	prefixListMarker
	prefixTaskUnchecked
	prefixTaskChecked
)

type prefixPart struct {
	text string
	kind prefixKind
}

type document struct {
	blocks []block
}

func (d document) headingBlockIndex(fragment string) (int, bool) {
	want := strings.ToLower(strings.TrimSpace(fragment))
	want = strings.ReplaceAll(want, " ", "-")
	if want == "" {
		return 0, false
	}
	for i, b := range d.blocks {
		if b.kind == blockHeading && b.headingID == want {
			return i, true
		}
	}
	return 0, false
}

func slugifyHeading(text string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(text) {
		switch {
		case unicode.IsLetter(r), unicode.IsNumber(r), r == '_', r == '-':
			b.WriteRune(r)
		case r == ' ':
			b.WriteRune('-')
		}
	}
	return b.String()
}

var markdownParser = goldmark.New(
	goldmark.WithExtensions(
		extension.Strikethrough,
		extension.Linkify,
		extension.TaskList,
		extension.Table,
	),
)

func parseDocument(content []byte) document {
	clean := sanitize.Text(string(content))
	if strings.TrimSpace(clean) == "" {
		return document{}
	}
	src := []byte(clean)
	root := markdownParser.Parser().Parse(text.NewReader(src))

	extractor := &blockExtractor{src: src, headingCounts: map[string]int{}}
	extractor.extractBlocks(root, 0)
	return document{blocks: extractor.blocks}
}

type blockExtractor struct {
	src           []byte
	blocks        []block
	headingCounts map[string]int
}

func (e *blockExtractor) extractBlocks(parent ast.Node, quoteDepth int) {
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		e.extractBlock(child, quoteDepth)
	}
}

func (e *blockExtractor) extractBlock(child ast.Node, quoteDepth int) {
	switch n := child.(type) {
	case *ast.Heading:
		spans := extractInlines(n, e.src)
		e.blocks = append(e.blocks, block{
			kind:       blockHeading,
			headingID:  e.headingID(spans),
			level:      min(6, max(1, n.Level)),
			quoteDepth: quoteDepth,
			spans:      spans,
		})
	case *ast.Paragraph, *ast.TextBlock:
		e.blocks = append(e.blocks, block{
			kind:       blockParagraph,
			quoteDepth: quoteDepth,
			spans:      extractInlines(child, e.src),
		})
	case *ast.List:
		e.extractList(n, listContext{quoteDepth: quoteDepth})
	case *ast.Blockquote:
		e.extractBlocks(n, quoteDepth+1)
	case *ast.ThematicBreak:
		e.blocks = append(e.blocks, block{kind: blockSeparator, quoteDepth: quoteDepth})
	case *extast.Table:
		e.extractTable(n, quoteDepth)
	case *ast.FencedCodeBlock:
		e.appendRawBlock(quoteDepth, e.fencedCodeLines(n))
	case *ast.CodeBlock:
		e.appendRawBlock(quoteDepth, e.segmentLines(child.Lines()))
	case *ast.HTMLBlock:
		e.extractHTMLBlock(n, quoteDepth)
	case *ast.LinkReferenceDefinition:
		// Hidden destination definitions are not prose.
	default:
		e.extractUnknownBlock(child, quoteDepth)
	}
}

type listContext struct {
	quoteDepth  int
	indent      int
	tightParent bool
}

func (e *blockExtractor) headingID(spans []inlineSpan) string {
	var text strings.Builder
	for _, span := range spans {
		text.WriteString(span.text)
	}
	base := slugifyHeading(text.String())
	if base == "" {
		return ""
	}
	count := e.headingCounts[base]
	e.headingCounts[base] = count + 1
	if count == 0 {
		return base
	}
	return fmt.Sprintf("%s-%d", base, count)
}

func (e *blockExtractor) extractList(n *ast.List, ctx listContext) {
	// Ordered lists may legitimately start at 0, and the parser always
	// sets Start for them, so it is used as-is.
	num := n.Start
	idx := 0
	for child := n.FirstChild(); child != nil; child = child.NextSibling() {
		item, ok := child.(*ast.ListItem)
		if !ok {
			continue
		}
		rawMarker := "• "
		if n.IsOrdered() {
			rawMarker = fmt.Sprintf("%d. ", num)
			num++
		}
		e.extractListItem(n, item, idx, rawMarker, ctx)
		idx++
	}
}

type listItemLayout struct {
	childIndent  int
	firstPrefix  []prefixPart
	firstPrefixW int
	tightFirst   bool
}

func prependPrefixParts(prefix, parts []prefixPart) []prefixPart {
	if len(prefix) == 0 {
		return parts
	}
	out := make([]prefixPart, 0, len(prefix)+len(parts))
	out = append(out, prefix...)
	out = append(out, parts...)
	return out
}

func plainPrefixPart(text string) []prefixPart {
	if text == "" {
		return nil
	}
	return []prefixPart{{text: text, kind: prefixPlain}}
}

func (l listItemLayout) apply(b *block, first bool) {
	if first {
		if b.listPrefixW > 0 {
			// The block came from a nested structure (e.g. a list inside
			// a leading blockquote); keep its prefix after this marker.
			b.listPrefix = prependPrefixParts(l.firstPrefix, b.listPrefix)
			b.listContPrefix = strings.Repeat(" ", l.firstPrefixW) + b.listContPrefix
			b.listPrefixW += l.firstPrefixW
		} else {
			b.listPrefix = slices.Clone(l.firstPrefix)
			b.listContPrefix = strings.Repeat(" ", l.firstPrefixW)
			b.listPrefixW = l.firstPrefixW
		}
		b.tight = l.tightFirst
		return
	}
	if b.listPrefixW > 0 {
		// Keep the inner prefix, offset by this item's text column.
		indent := strings.Repeat(" ", l.childIndent)
		b.listPrefix = prependPrefixParts(plainPrefixPart(indent), b.listPrefix)
		b.listContPrefix = indent + b.listContPrefix
		b.listPrefixW += l.childIndent
		return
	}
	b.listPrefix = plainPrefixPart(strings.Repeat(" ", l.childIndent))
	b.listContPrefix = strings.Repeat(" ", l.childIndent)
	b.listPrefixW = l.childIndent
	b.tight = false
}

func (e *blockExtractor) extractListItem(list *ast.List, item *ast.ListItem, idx int, rawMarker string, ctx listContext) {
	markerW := uniseg.StringWidth(rawMarker)
	taskBox, taskW := listTaskBox(item)
	firstPrefix := plainPrefixPart(strings.Repeat(" ", ctx.indent))
	firstPrefix = append(firstPrefix, prefixPart{text: rawMarker, kind: prefixListMarker})
	if taskW > 0 {
		firstPrefix = append(firstPrefix, taskBox)
	}
	layout := listItemLayout{
		childIndent:  ctx.indent + markerW,
		firstPrefix:  firstPrefix,
		firstPrefixW: ctx.indent + markerW + taskW,
		tightFirst:   (idx > 0 && list.IsTight) || (idx == 0 && ctx.tightParent),
	}

	emitted := 0
	for child := item.FirstChild(); child != nil; child = child.NextSibling() {
		if nested, ok := child.(*ast.List); ok {
			if emitted == 0 {
				e.appendMarkerOnlyBlock(layout, ctx.quoteDepth)
				emitted++
			}
			before := len(e.blocks)
			e.extractList(nested, listContext{quoteDepth: ctx.quoteDepth, indent: layout.childIndent, tightParent: list.IsTight})
			emitted += len(e.blocks) - before
			continue
		}
		before := len(e.blocks)
		e.extractBlock(child, ctx.quoteDepth)
		for ; before < len(e.blocks); before++ {
			layout.apply(&e.blocks[before], emitted == 0)
			emitted++
		}
	}
	if emitted == 0 {
		e.appendMarkerOnlyBlock(layout, ctx.quoteDepth)
	}
}

// appendMarkerOnlyBlock emits a block whose only rendered content is the item
// marker, for empty items and items whose first child is a nested list.
func (e *blockExtractor) appendMarkerOnlyBlock(layout listItemLayout, quoteDepth int) {
	b := block{kind: blockRaw, quoteDepth: quoteDepth, rawLines: []string{""}}
	layout.apply(&b, true)
	e.blocks = append(e.blocks, b)
}

func listTaskBox(item *ast.ListItem) (prefixPart, int) {
	first := item.FirstChild()
	if first == nil {
		return prefixPart{}, 0
	}
	switch first.(type) {
	case *ast.Paragraph, *ast.TextBlock:
	default:
		return prefixPart{}, 0
	}
	cb, ok := first.FirstChild().(*extast.TaskCheckBox)
	if !ok {
		return prefixPart{}, 0
	}
	if cb.IsChecked {
		return prefixPart{text: "[x]", kind: prefixTaskChecked}, taskBoxWidth
	}
	return prefixPart{text: "[ ]", kind: prefixTaskUnchecked}, taskBoxWidth
}

func renderPrefixParts(parts []prefixPart, pal palette) string {
	var b strings.Builder
	for _, part := range parts {
		switch part.kind {
		case prefixListMarker:
			b.WriteString(pal.apply(pal.sgr(pal.listMarkerParam), part.text))
		case prefixTaskUnchecked:
			b.WriteString(pal.apply(pal.sgr(pal.taskUnchecked), part.text))
			b.WriteString(" ")
		case prefixTaskChecked:
			b.WriteString(pal.apply(pal.sgr(pal.taskChecked), part.text))
			b.WriteString(" ")
		default:
			b.WriteString(part.text)
		}
	}
	return b.String()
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
	html  htmlState
}

func (e *inlineExtractor) appendInlines(parent ast.Node, st inlineStyle, dest string) {
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		e.appendInline(child, st, dest)
	}
}

func (e *inlineExtractor) appendInline(child ast.Node, st inlineStyle, dest string) {
	if n, ok := child.(*ast.RawHTML); ok {
		e.appendRawHTML(n, st, dest)
		return
	}
	if e.html.skipping() {
		return
	}
	st = e.html.activeStyle(st)
	dest = e.html.activeDest(dest)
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
	case *ast.Image:
		e.appendImage(n, st, dest)
	case *ast.AutoLink:
		e.appendAutoLink(n, st)
	case *extast.TaskCheckBox:
		// Rendered once as part of the list item marker, not inline prose.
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
	e.appendSpan(decodeInlineBytes(n.Value(e.src), n.IsRaw()), st, dest)
	if n.HardLineBreak() {
		e.spans = append(e.spans, inlineSpan{hardBreak: true})
	} else if n.SoftLineBreak() {
		e.spans = append(e.spans, inlineSpan{text: " ", style: st, dest: dest})
	}
}

func (e *inlineExtractor) appendString(n *ast.String, st inlineStyle, dest string) {
	e.appendSpan(decodeInlineBytes(n.Value, n.IsCode() || n.IsRaw()), st, dest)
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

func (e *inlineExtractor) appendImage(n *ast.Image, st inlineStyle, outerDest string) {
	imgSrc := sanitize.Diagnostic(string(n.Destination))
	e.spans = append(e.spans, makeImageSpan(imgSrc, e.imageAltText(n), st, outerDest))
}

func makeImageSpan(imgSrc, alt string, st inlineStyle, outerDest string) inlineSpan {
	label := imagePlaceholderLabel(alt, imgSrc)
	clickDest := imgSrc
	if outerDest != "" {
		clickDest = outerDest
	}
	spanStyle := st
	if clickDest != "" {
		spanStyle |= styleLink
	}
	return inlineSpan{
		text:       formatImagePlaceholder(label, false),
		dest:       clickDest,
		imageSrc:   imgSrc,
		imageLabel: label,
		style:      spanStyle,
	}
}

func (e *inlineExtractor) imageAltText(parent ast.Node) string {
	var b strings.Builder
	e.appendImageAltText(parent, &b)
	return strings.Join(strings.Fields(b.String()), " ")
}

func (e *inlineExtractor) appendImageAltText(parent ast.Node, b *strings.Builder) {
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		switch n := child.(type) {
		case *ast.Text:
			b.WriteString(decodeInlineBytes(n.Value(e.src), n.IsRaw()))
			if n.HardLineBreak() || n.SoftLineBreak() {
				b.WriteString(" ")
			}
		case *ast.String:
			b.WriteString(decodeInlineBytes(n.Value, n.IsCode() || n.IsRaw()))
		case *ast.CodeSpan:
			b.WriteString(sanitize.Text(e.codeSpanText(n)))
		default:
			e.appendImageAltText(n, b)
		}
	}
}

func imagePlaceholderLabel(alt, dest string) string {
	if alt != "" {
		return alt
	}
	if name := imageFilename(dest); name != "" {
		return name
	}
	return "image"
}

func imageFilename(dest string) string {
	trimmed := strings.TrimSpace(dest)
	if trimmed == "" {
		return ""
	}
	rawPath := trimmed
	if u, err := url.Parse(trimmed); err == nil {
		rawPath = u.Path
		if rawPath == "" {
			rawPath = u.Opaque
		}
	}
	rawPath = strings.TrimRight(rawPath, "/")
	if rawPath == "" {
		return ""
	}
	base := path.Base(strings.ReplaceAll(rawPath, "\\", "/"))
	if base == "" || base == "." || base == "/" {
		return ""
	}
	return strings.TrimSpace(sanitize.Text(base))
}

func formatImagePlaceholder(label string, unavailable bool) string {
	if unavailable {
		return "[image unavailable: " + label + "]"
	}
	return "[image: " + label + "]"
}

func resolveDocumentImages(doc *document, baseDir string) {
	for i := range doc.blocks {
		resolveSpanImages(doc.blocks[i].spans, baseDir)
		table := doc.blocks[i].table
		if table == nil {
			continue
		}
		for c := range table.headers {
			resolveSpanImages(table.headers[c], baseDir)
		}
		for r := range table.rows {
			for c := range table.rows[r] {
				resolveSpanImages(table.rows[r][c], baseDir)
			}
		}
	}
}

func resolveSpanImages(spans []inlineSpan, baseDir string) {
	for j := range spans {
		span := &spans[j]
		// Wrapped images open their outer link, so inner-file
		// availability must not mark them unavailable.
		if span.imageSrc == "" || span.dest != span.imageSrc {
			continue
		}
		span.text = formatImagePlaceholder(span.imageLabel, isLocalImageUnavailable(baseDir, span.imageSrc))
	}
}

func emphasisStyle(st inlineStyle, level int) inlineStyle {
	if level >= 2 {
		return st | styleBold
	}
	return st | styleItalic
}

func decodeInlineBytes(val []byte, raw bool) string {
	if raw {
		return sanitize.Text(string(val))
	}
	return decodeProseBytes(val)
}

// decodeProseBytes resolves markup escapes and HTML references, then
// re-sanitizes so numeric references cannot smuggle terminal controls
// past the initial sanitization of the raw input.
func decodeProseBytes(val []byte) string {
	decoded := util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations(val)))
	return sanitize.Text(string(decoded))
}
