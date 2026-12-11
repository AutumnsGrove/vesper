// Package cmp compares three ways to turn a fetched web page into the text a chapter is made of.
//
// It exists to answer Q2 of ../../2026-12-11-ingest-feasibility.md: a hand-written x/net/html pass
// against two Go ports of Mozilla Readability. Every candidate arrives as a *html.Node, and every
// candidate's text is produced by String below, so the comparison measures extraction and not the
// conversion. Nothing here is imported by internal/.
package cmp

import (
	"strings"

	"golang.org/x/net/html"
)

// Block is one paragraph: a run of inline content, which is exactly what text.Normalise will see.
type Block struct {
	Text string
	Link int // characters of Text that sat inside an anchor
}

// Result is one extractor's answer for one page.
type Result struct {
	Name string
	Node *html.Node
	Text string
	Err  error
	MS   float64
}

// Page measurements, always against the source document.
type Page struct {
	URL       string
	Bytes     int
	SourceTxt int // chars of prose blocks in the body, chrome included
	Blocks    int // prose blocks in the body, chrome included
}

// Stats is what one extractor's answer measures, with no claim about whether the words are the right
// ones: the gold snippets decide that, in the caller.
type Stats struct {
	Chars    int
	Blocks   int
	LinkDens float64 // share of output chars inside <a>
}

// Summarize measures an extractor's answer.
func Summarize(r Result) Stats {
	var s Stats
	if r.Err != nil {
		return s
	}
	for _, b := range Blocks(r.Node) {
		s.Chars += len(b.Text)
		s.LinkDens += float64(b.Link)
	}
	s.Blocks = len(Blocks(r.Node))
	if s.Chars > 0 {
		s.LinkDens /= float64(s.Chars)
	}
	return s
}

// Source measures the page.
func Source(doc *html.Node) Page {
	var p Page
	scan(doc, func(b Block) {
		p.SourceTxt += len(b.Text)
		p.Blocks++
	})
	return p
}

// Parse splits text on blank lines. It is how the harness reads back an extractor's own output, so a
// result is measured from the same string a chapter would be built from.
func Parse(text string) []Block {
	var out []Block
	for _, para := range strings.Split(text, "\n\n") {
		if t := squeeze(para); t != "" {
			out = append(out, Block{Text: t})
		}
	}
	return out
}

// Blocks is every prose paragraph under root, in document order.
func Blocks(root *html.Node) []Block {
	var out []Block
	scan(root, func(b Block) { out = append(out, b) })
	return out
}

// String is the text of an extractor's answer: every paragraph, one blank line between, whitespace
// collapsed inside. It is deliberately the shape text.Normalise keeps.
func String(root *html.Node) string {
	var b strings.Builder
	for _, p := range Blocks(root) {
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(p.Text)
	}
	return b.String()
}

var skipTag = map[string]bool{
	"script": true, "style": true, "noscript": true, "template": true,
	"svg": true, "canvas": true, "head": true, "title": true, "meta": true, "link": true,
}

// breakTag ends a paragraph: a block element, or a <br>, which is how a page with no block markup at
// all writes its paragraph breaks.
var breakTag = map[string]bool{
	"address": true, "article": true, "blockquote": true, "body": true, "caption": true, "dd": true,
	"details": true, "dialog": true, "div": true, "dl": true, "dt": true, "fieldset": true,
	"figcaption": true, "figure": true, "footer": true, "form": true, "h1": true, "h2": true,
	"h3": true, "h4": true, "h5": true, "h6": true, "header": true, "hr": true, "li": true,
	"main": true, "nav": true, "ol": true, "p": true, "pre": true, "section": true, "table": true,
	"tbody": true, "td": true, "tfoot": true, "th": true, "thead": true, "tr": true, "ul": true,
}

// scan flattens the tree into paragraphs: a run of inline content becomes one, every block element and
// every <br> ends the run.
func scan(root *html.Node, fn func(Block)) {
	var cur strings.Builder
	var link int
	var anchor int
	flush := func() {
		if t := squeeze(cur.String()); t != "" {
			if link > len(t) {
				link = len(t)
			}
			fn(Block{Text: t, Link: link})
		}
		cur.Reset()
		link = 0
	}

	var rec func(*html.Node)
	rec = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			switch c.Type {
			case html.TextNode:
				cur.WriteString(c.Data)
				if anchor > 0 {
					link += len(c.Data)
				}
				continue
			case html.ElementNode:
			default:
				continue
			}
			if skipTag[c.Data] {
				continue
			}
			switch {
			case c.Data == "br":
				flush()
			case emptyTag[c.Data]:
				// no text, no break
			case breakTag[c.Data]:
				flush()
				rec(c)
				flush()
			case c.Data == "a":
				anchor++
				rec(c)
				anchor--
			default:
				rec(c)
			}
		}
	}
	rec(root)
	flush()
}

// emptyTag carries no prose, and is not a paragraph break either.
var emptyTag = map[string]bool{
	"img": true, "input": true, "source": true, "track": true, "wbr": true,
	"map": true, "area": true, "col": true, "param": true, "embed": true,
}

// junkAttrs reports whether an element announces itself as chrome rather than content.
func junkAttrs(n *html.Node) bool {
	if _, ok := attrOK(n, "hidden"); ok {
		return true
	}
	if strings.EqualFold(attr(n, "aria-hidden"), "true") {
		return true
	}
	switch strings.ToLower(attr(n, "role")) {
	case "navigation", "banner", "contentinfo", "complementary", "dialog", "search", "menu", "menubar":
		return true
	}
	style := strings.ToLower(strings.ReplaceAll(attr(n, "style"), " ", ""))
	return strings.Contains(style, "display:none") || strings.Contains(style, "visibility:hidden")
}

// squeeze collapses runs of whitespace, which is the one normalisation every extractor gets.
func squeeze(s string) string { return strings.Join(strings.Fields(s), " ") }

func in(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// Clone is a deep copy, because the hand-written pass edits the tree it is given.
func Clone(n *html.Node) *html.Node {
	c := &html.Node{
		Type: n.Type, DataAtom: n.DataAtom, Data: n.Data, Namespace: n.Namespace,
		Attr: append([]html.Attribute(nil), n.Attr...),
	}
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		c.AppendChild(Clone(ch))
	}
	return c
}

// Attr is exported for the harness's debugging output.
func Attr(n *html.Node, key string) string { return attr(n, key) }

func attr(n *html.Node, key string) string {
	v, _ := attrOK(n, key)
	return v
}

func attrOK(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val, true
		}
	}
	return "", false
}
