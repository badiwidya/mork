package session

import (
	"bytes"
	"slices"
	"strings"

	"github.com/yuin/goldmark/ast"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/badiwidya/mork/internal/sanitize"
)

type htmlFrame struct {
	tag    atom.Atom
	style  inlineStyle
	target *linkTarget
	skip   bool
}

type htmlState struct {
	stack []htmlFrame
}

func (s *htmlState) skipping() bool {
	for _, frame := range s.stack {
		if frame.skip {
			return true
		}
	}
	return false
}

func (s *htmlState) activeStyle(base inlineStyle) inlineStyle {
	st := base
	for _, frame := range s.stack {
		st |= frame.style
	}
	if s.activeTarget(nil) != nil {
		st |= styleLink
	}
	return st
}

func (s *htmlState) activeTarget(base *linkTarget) *linkTarget {
	for _, frame := range slices.Backward(s.stack) {
		if frame.target != nil {
			return frame.target
		}
	}
	return base
}

func (s *htmlState) push(tag atom.Atom, target *linkTarget) {
	switch tag {
	case atom.Table:
		s.stack = append(s.stack, htmlFrame{tag: tag})
	case atom.Script, atom.Style:
		s.stack = append(s.stack, htmlFrame{tag: tag, skip: true})
	case atom.Strong, atom.B, atom.Summary:
		s.stack = append(s.stack, htmlFrame{tag: tag, style: styleBold})
	case atom.Em, atom.I:
		s.stack = append(s.stack, htmlFrame{tag: tag, style: styleItalic})
	case atom.Code:
		s.stack = append(s.stack, htmlFrame{tag: tag, style: styleCode})
	case atom.A:
		s.stack = append(s.stack, htmlFrame{tag: tag, target: target})
	default:
	}
}

func (s *htmlState) pop(tag atom.Atom) {
	if s.skipping() {
		if top := s.stack[len(s.stack)-1]; top.skip && top.tag == tag {
			s.stack = s.stack[:len(s.stack)-1]
		}
		return
	}
	for i, frame := range slices.Backward(s.stack) {
		if frame.tag == tag {
			s.stack = s.stack[:i]
			return
		}
	}
}

func readHTMLAttrs(z *html.Tokenizer) (target *linkTarget, src, alt string) {
	for {
		key, val, more := z.TagAttr()
		switch string(key) {
		case "href":
			target = newLinkTarget(strings.TrimSpace(string(val)))
		case "src":
			src = string(val)
		case "alt":
			alt = string(val)
		}
		if !more {
			return target, src, alt
		}
	}
}

func (e *inlineExtractor) appendRawHTML(n *ast.RawHTML, st inlineStyle, target *linkTarget) {
	if n.Segments == nil {
		return
	}
	z := html.NewTokenizer(bytes.NewReader(n.Segments.Value(e.src)))
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			return
		}
		switch tt {
		case html.StartTagToken, html.SelfClosingTagToken:
			if _, span, ok := e.html.applyStartTag(z, tt, st, target); ok {
				e.spans = append(e.spans, span)
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			e.html.pop(atom.Lookup(name))
		case html.TextToken:
			if e.html.skipping() {
				continue
			}
			txt := sanitize.Text(string(z.Text()))
			e.appendSpan(txt, e.html.activeStyle(st), e.html.activeTarget(target))
		default:
		}
	}
}

func (s *htmlState) applyStartTag(
	z *html.Tokenizer,
	tt html.TokenType,
	baseStyle inlineStyle,
	baseTarget *linkTarget,
) (tag atom.Atom, span inlineSpan, ok bool) {
	name, hasAttr := z.TagName()
	tag = atom.Lookup(name)
	if s.skipping() {
		return tag, inlineSpan{}, false
	}
	var target *linkTarget
	var src, alt string
	if hasAttr {
		target, src, alt = readHTMLAttrs(z)
	}
	switch {
	case tag == atom.Br:
		return tag, inlineSpan{hardBreak: true}, true
	case tag == atom.Img:
		cleanAlt := strings.Join(strings.Fields(sanitize.Text(alt)), " ")
		span := makeImageSpan(src, cleanAlt, s.activeStyle(baseStyle), s.activeTarget(baseTarget))
		return tag, s.markImageContext(span), true
	case tt == html.StartTagToken:
		s.push(tag, target)
	}
	return tag, inlineSpan{}, false
}

func (s *htmlState) markImageContext(span inlineSpan) inlineSpan {
	for _, frame := range s.stack {
		switch frame.tag {
		case atom.A:
			span.imageLinked = true
		case atom.Table:
			span.imageInTable = true
		default:
		}
	}
	return span
}

func isHTMLBlockTag(tag atom.Atom) bool {
	switch tag {
	case atom.P, atom.Div, atom.Details, atom.Summary, atom.Section,
		atom.Article, atom.Header, atom.Footer, atom.Main, atom.Aside,
		atom.Nav, atom.Blockquote, atom.Ul, atom.Ol, atom.Li,
		atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6,
		atom.Pre, atom.Hr, atom.Table, atom.Tr:
		return true
	default:
		return false
	}
}

func collapseHTMLWhitespace(txt string, spans []inlineSpan) string {
	prevSpace := len(spans) == 0 ||
		spans[len(spans)-1].hardBreak ||
		strings.HasSuffix(spans[len(spans)-1].text, " ")
	var b strings.Builder
	for _, r := range txt {
		if r == ' ' || r == '\n' {
			if prevSpace {
				continue
			}
			prevSpace = true
			b.WriteByte(' ')
			continue
		}
		prevSpace = false
		b.WriteRune(r)
	}
	return b.String()
}

func trimHTMLSpans(spans []inlineSpan) []inlineSpan {
	start := 0
	for start < len(spans) && isWhitespaceSpan(spans[start]) {
		start++
	}
	end := len(spans)
	for end > start && isWhitespaceSpan(spans[end-1]) {
		end--
	}
	return spans[start:end]
}

func isWhitespaceSpan(span inlineSpan) bool {
	return !span.hardBreak && span.target == nil && span.imageSrc == "" &&
		span.text != "" && strings.TrimSpace(span.text) == ""
}

func (e *blockExtractor) extractHTMLBlock(n *ast.HTMLBlock) {
	var buf bytes.Buffer
	lines := n.Lines()
	for i := range lines.Len() {
		seg := lines.At(i)
		buf.Write(seg.Value(e.src))
	}
	z := html.NewTokenizer(&buf)
	state := &htmlState{}
	var spans []inlineSpan

	flush := func() {
		spans = trimHTMLSpans(spans)
		if len(spans) > 0 {
			e.addBlock(block{
				kind:  blockParagraph,
				spans: spans,
			})
			spans = nil
		}
	}

	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			flush()
			return
		}
		switch tt {
		case html.StartTagToken, html.SelfClosingTagToken:
			tag, span, ok := state.applyStartTag(z, tt, stylePlain, nil)
			if !state.skipping() && isHTMLBlockTag(tag) {
				flush()
			}
			if ok {
				spans = append(spans, span)
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			tag := atom.Lookup(name)
			if isHTMLBlockTag(tag) {
				flush()
			}
			state.pop(tag)
		case html.TextToken:
			spans = appendHTMLBlockText(state, string(z.Text()), spans)
		default:
		}
	}
}

func appendHTMLBlockText(state *htmlState, raw string, spans []inlineSpan) []inlineSpan {
	if state.skipping() {
		return spans
	}
	txt := collapseHTMLWhitespace(sanitize.Text(raw), spans)
	if txt == "" {
		return spans
	}
	return append(spans, inlineSpan{
		text:   txt,
		style:  state.activeStyle(stylePlain),
		target: state.activeTarget(nil),
	})
}
