package session

import (
	"crypto/sha256"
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

	"github.com/badiwidya/mork/internal/sanitize"
)

type blockKind uint8

const (
	blockHeading blockKind = iota
	blockParagraph
	blockSeparator
	blockRaw
	blockTable
	blockCode
	blockAlertHeader
)

// A target is shared by all spans of one source link, even across style changes.
type linkTarget struct {
	dest string
}

func newLinkTarget(dest string) *linkTarget {
	return &linkTarget{dest: sanitize.Diagnostic(dest)}
}

type inlineSpan struct {
	text         string
	target       *linkTarget
	imageSrc     string // original source of an image placeholder
	imageLinked  bool
	imageInTable bool
	imageLabel   string // sanitized alt text or filename fallback
	style        inlineStyle
	hardBreak    bool
}

type block struct {
	kind           blockKind
	headingID      string
	level          int
	quoteBars      *quoteBar
	itemKind       itemKind
	listPrefix     []prefixPart
	listContPrefix string
	listPrefixW    int
	tight          bool
	spans          []inlineSpan
	rawLines       []string
	table          *tableData
	code           *codeData
}

type prefixKind uint8

const (
	prefixPlain prefixKind = iota
	prefixListMarker
	prefixTaskUnchecked
	prefixTaskChecked
	prefixFootnoteMarker
)

type prefixPart struct {
	text string
	kind prefixKind
}

type document struct {
	blocks   []block
	revision [sha256.Size]byte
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
		extension.Footnote,
		mathSourceExtension{},
	),
)

func parseDocument(content []byte) document {
	doc := document{revision: sha256.Sum256(content)}
	clean := sanitize.Text(string(content))
	clean = stripYAMLFrontMatter(clean)
	if strings.TrimSpace(clean) == "" {
		return doc
	}
	src := []byte(clean)
	root := markdownParser.Parser().Parse(text.NewReader(src))

	extractor := &blockExtractor{src: src, headingCounts: map[string]int{}}
	extractor.extractBlocks(root)
	doc.blocks = extractor.blocks
	return doc
}

type blockExtractor struct {
	src           []byte
	blocks        []block
	quoteBars     *quoteBar
	headingCounts map[string]int
}

func (e *blockExtractor) addBlock(b block) {
	b.quoteBars = e.quoteBars
	e.blocks = append(e.blocks, b)
}

func (e *blockExtractor) extractBlocks(parent ast.Node) {
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		e.extractBlock(child)
	}
}

func (e *blockExtractor) extractBlock(child ast.Node) {
	switch n := child.(type) {
	case *ast.Heading:
		spans := extractInlines(n, e.src)
		e.addBlock(block{
			kind:      blockHeading,
			headingID: e.headingID(spans),
			level:     min(6, max(1, n.Level)),
			spans:     spans,
		})
	case *ast.Paragraph, *ast.TextBlock:
		e.addBlock(block{
			kind:  blockParagraph,
			spans: extractInlines(child, e.src),
		})
	case *ast.List:
		e.extractList(n, listContext{})
	case *ast.Blockquote:
		e.extractBlockquote(n)
	case *ast.ThematicBreak:
		e.addBlock(block{kind: blockSeparator})
	case *extast.FootnoteList:
		e.extractFootnoteList(n)
	case *extast.FootnoteBacklink:
	case *mathBlock:
		e.appendRawBlock(e.segmentLines(n.Lines()))
	case *extast.Table:
		e.extractTable(n)
	case *ast.FencedCodeBlock:
		e.extractFencedCodeBlock(n)
	case *ast.CodeBlock:
		e.extractIndentedCodeBlock(n)
	case *ast.HTMLBlock:
		e.extractHTMLBlock(n)
	case *ast.LinkReferenceDefinition:
		// Hidden destination definitions are not prose.
	default:
		e.extractUnknownBlock(child)
	}
}

type listContext struct {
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
	idx := 0
	for child := n.FirstChild(); child != nil; child = child.NextSibling() {
		item, ok := child.(*ast.ListItem)
		if !ok {
			continue
		}
		e.extractListItem(n, item, idx, ctx)
		idx++
	}
}

type listItemLayout struct {
	kind         itemKind
	childIndent  int
	firstPrefix  []prefixPart
	firstPrefixW int
	tightFirst   bool
}

type itemMarker uint8

const (
	itemMarkerNone itemMarker = iota
	itemMarkerBullet
	itemMarkerNumber
	itemMarkerFootnote
)

type itemKind struct {
	marker itemMarker
	isTask bool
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
	if b.itemKind.marker == itemMarkerNone {
		b.itemKind = l.kind
	}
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

func (e *blockExtractor) extractListItem(list *ast.List, item *ast.ListItem, idx int, ctx listContext) {
	rawMarker := "• "
	marker := itemMarkerBullet
	if list.IsOrdered() {
		// An ordered list can start at zero.
		rawMarker = fmt.Sprintf("%d. ", list.Start+idx)
		marker = itemMarkerNumber
	}
	markerW := uniseg.StringWidth(rawMarker)
	taskBox, taskW := listTaskBox(item)
	firstPrefix := plainPrefixPart(strings.Repeat(" ", ctx.indent))
	firstPrefix = append(firstPrefix, prefixPart{text: rawMarker, kind: prefixListMarker})
	if taskW > 0 {
		firstPrefix = append(firstPrefix, taskBox)
	}
	layout := listItemLayout{
		kind:         itemKind{marker: marker, isTask: taskW > 0},
		childIndent:  ctx.indent + markerW,
		firstPrefix:  firstPrefix,
		firstPrefixW: ctx.indent + markerW + taskW,
		tightFirst:   (idx > 0 && list.IsTight) || (idx == 0 && ctx.tightParent),
	}

	emitted := 0
	for child := item.FirstChild(); child != nil; child = child.NextSibling() {
		if nested, ok := child.(*ast.List); ok {
			if emitted == 0 {
				e.appendMarkerOnlyBlock(layout)
				emitted++
			}
			before := len(e.blocks)
			e.extractList(nested, listContext{indent: layout.childIndent, tightParent: list.IsTight})
			emitted += len(e.blocks) - before
			continue
		}
		before := len(e.blocks)
		e.extractBlock(child)
		for ; before < len(e.blocks); before++ {
			layout.apply(&e.blocks[before], emitted == 0)
			emitted++
		}
	}
	if emitted == 0 {
		e.appendMarkerOnlyBlock(layout)
	}
}

// appendMarkerOnlyBlock emits a block whose only rendered content is the item
// marker, for empty items and items whose first child is a nested list.
func (e *blockExtractor) appendMarkerOnlyBlock(layout listItemLayout) {
	b := block{kind: blockRaw, rawLines: []string{""}}
	layout.apply(&b, true)
	e.addBlock(b)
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
		case prefixFootnoteMarker:
			b.WriteString(pal.apply(pal.sgr(pal.footnoteParam), part.text))
		default:
			b.WriteString(part.text)
		}
	}
	return b.String()
}

func (e *blockExtractor) extractUnknownBlock(child ast.Node) {
	if lines := child.Lines(); lines != nil && lines.Len() > 0 {
		e.appendRawBlock(e.segmentLines(lines))
		return
	}
	e.extractBlocks(child)
}

func (e *blockExtractor) appendRawBlock(lines []string) {
	e.addBlock(block{kind: blockRaw, rawLines: lines})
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
	extractor.appendInlines(parent, stylePlain, nil)
	return extractor.spans
}

type inlineExtractor struct {
	src   []byte
	spans []inlineSpan
	html  htmlState
}

func (e *inlineExtractor) appendInlines(parent ast.Node, st inlineStyle, target *linkTarget) {
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		e.appendInline(child, st, target)
	}
}

func (e *inlineExtractor) appendInline(child ast.Node, st inlineStyle, target *linkTarget) {
	if n, ok := child.(*ast.RawHTML); ok {
		e.appendRawHTML(n, st, target)
		return
	}
	if e.html.skipping() {
		return
	}
	st = e.html.activeStyle(st)
	target = e.html.activeTarget(target)
	switch n := child.(type) {
	case *ast.Text:
		e.appendText(n, st, target)
	case *ast.String:
		e.appendString(n, st, target)
	case *ast.Emphasis:
		e.appendInlines(n, emphasisStyle(st, n.Level), target)
	case *extast.Strikethrough:
		e.appendInlines(n, st|styleStrike, target)
	case *ast.CodeSpan:
		e.appendCodeSpan(n, st, target)
	case *ast.Link:
		linkDest := newLinkTarget(string(n.Destination))
		e.appendInlines(n, st|styleLink, linkDest)
	case *ast.Image:
		e.appendImage(n, st, target)
	case *ast.AutoLink:
		e.appendAutoLink(n, st)
	case *extast.FootnoteLink:
		e.appendSpan(fmt.Sprintf("[%d]", n.Index), st|styleFootnote, target)
	case *extast.FootnoteBacklink:
	case *extast.TaskCheckBox:
		// Rendered once as part of the list item marker, not inline prose.
	default:
		e.appendInlines(child, st, target)
	}
}

func (e *inlineExtractor) appendSpan(txt string, st inlineStyle, target *linkTarget) {
	if txt != "" {
		e.spans = append(e.spans, inlineSpan{text: txt, style: st, target: target})
	}
}

func (e *inlineExtractor) appendText(n *ast.Text, st inlineStyle, target *linkTarget) {
	e.appendSpan(decodeInlineBytes(n.Value(e.src), n.IsRaw()), st, target)
	if n.HardLineBreak() {
		e.spans = append(e.spans, inlineSpan{hardBreak: true})
	} else if n.SoftLineBreak() {
		e.spans = append(e.spans, inlineSpan{text: " ", style: st, target: target})
	}
}

func (e *inlineExtractor) appendString(n *ast.String, st inlineStyle, target *linkTarget) {
	value := decodeInlineBytes(n.Value, n.IsCode() || n.IsRaw())
	if !n.IsRaw() || !strings.Contains(value, "\n") {
		e.appendSpan(value, st, target)
		return
	}

	for {
		line, rest, more := strings.Cut(value, "\n")
		e.appendSpan(line, st, target)
		if !more {
			return
		}
		e.spans = append(e.spans, inlineSpan{hardBreak: true})
		value = rest
	}
}

func (e *inlineExtractor) appendCodeSpan(n *ast.CodeSpan, st inlineStyle, target *linkTarget) {
	codeText := sanitize.Text(e.codeSpanText(n))
	e.appendSpan(codeText, st|styleCode, target)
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
	linkDest := newLinkTarget(string(n.URL(e.src)))
	e.spans = append(e.spans, inlineSpan{text: label, style: st | styleLink, target: linkDest})
}

func (e *inlineExtractor) appendImage(n *ast.Image, st inlineStyle, outer *linkTarget) {
	imgSrc := string(n.Destination)
	span := makeImageSpan(imgSrc, e.imageAltText(n), st, outer)
	e.spans = append(e.spans, e.html.markImageContext(span))
}

func makeImageSpan(imgSrc, alt string, st inlineStyle, outer *linkTarget) inlineSpan {
	cleanSrc := sanitize.Diagnostic(strings.TrimSpace(imgSrc))
	label := imagePlaceholderLabel(alt, cleanSrc)
	clickDest := outer
	if clickDest == nil && cleanSrc != "" {
		clickDest = &linkTarget{dest: cleanSrc}
	}
	spanStyle := st
	if clickDest != nil {
		spanStyle |= styleLink
	}
	return inlineSpan{
		text:        formatImagePlaceholder(label, false),
		target:      clickDest,
		imageSrc:    imgSrc,
		imageLabel:  label,
		imageLinked: outer != nil || st&styleLink != 0,
		style:       spanStyle,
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
		if span.imageSrc == "" || span.imageLinked {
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
