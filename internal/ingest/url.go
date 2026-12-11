package ingest

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/AutumnsGrove/vesper/internal/fetch"
	"golang.org/x/net/html"
)

// ReadURL reads one pasted link into a document: one chapter of the page's prose, named by the page itself.
//
// One chapter on purpose. A web page hands us paragraphs, not chapters, and inventing chapter boundaries from
// headings would put offsets in the database that nothing else in the system could vouch for. Paragraphs are
// joined with a blank line, which is the shape text.Normalise keeps.
func ReadURL(ctx context.Context, raw string, f fetch.Fetcher) (Doc, error) {
	if f == nil {
		f = fetch.New()
	}
	link, err := f.Fetch(ctx, raw)
	if err != nil {
		return Doc{}, err
	}
	page, err := html.Parse(bytes.NewReader(decodeBody(link.Body, link.ContentType)))
	if err != nil {
		return Doc{}, fmt.Errorf("%w: %w", ErrNotBook, err)
	}
	// The title is read before the page is stripped, because the social card that carries it is a <meta>, and
	// stripping the page removes it.
	title, from := pageTitle(page, raw)
	text := strings.Join(proseBlocks(extractArticle(page)), "\n\n")
	if strings.TrimSpace(text) == "" {
		return Doc{}, fmt.Errorf("%w: there is no text in it once the page furniture is gone", ErrNotBook)
	}
	return Doc{
		Title:    title,
		Source:   "url",
		Chapters: []Chapter{{Title: title, Text: text, Level: 1}},
		Stats:    Stats{TitleSource: from},
	}, nil
}

// extractArticle strips what is never prose, picks the container the prose is in, and prunes what is left of
// the page's furniture inside it.
//
// This is a small, tested copy of what a readability library does, chosen after measuring three extractors on
// ten real pages (docs/spikes/2026-12-11-ingest-feasibility.md, section 6): the hand pass kept as many
// passages as either port, kept less chrome, and adds no dependency on a fork of a fork.
func extractArticle(doc *html.Node) *html.Node {
	root := stripChrome(doc)
	return prune(chosen(root))
}

var notProse = map[string]bool{
	"script": true, "style": true, "noscript": true, "template": true, "iframe": true,
	"svg": true, "canvas": true, "video": true, "audio": true, "object": true, "embed": true,
	"nav": true, "header": true, "footer": true, "aside": true,
	"form": true, "button": true, "input": true, "select": true, "textarea": true,
	"dialog": true, "menu": true, "link": true, "meta": true,
}

// stripChrome removes the elements that are never prose, everywhere in the tree, and returns the node it was
// given so the call reads as one expression.
func stripChrome(n *html.Node) *html.Node {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == html.ElementNode && (notProse[c.Data] || hidden(c)) {
			n.RemoveChild(c)
			c = next
			continue
		}
		if c.Type == html.ElementNode {
			stripChrome(c)
		}
		c = next
	}
	return n
}

// chosen is the container the prose is in. Text that is not a link is the score, a little is added for having
// real paragraphs, and a semantic article or main wins when it is close, because a template that says
// "article" is usually not lying.
func chosen(doc *html.Node) *html.Node {
	var all, semantic []candidate
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && scoresAsContainer[n.Data] {
			if s, ok := score(n); ok {
				all = append(all, candidate{n, s})
				if n.Data == "article" || n.Data == "main" {
					semantic = append(semantic, candidate{n, s})
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if len(all) == 0 {
		return doc
	}
	best := all[0]
	for _, c := range all[1:] {
		if c.score > best.score {
			best = c
		}
	}
	if len(semantic) > 0 {
		sem := semantic[0]
		for _, c := range semantic[1:] {
			if c.score > sem.score {
				sem = c
			}
		}
		// Half of the winner's score is enough: a page that wraps its prose in <article> and its navigation
		// in <div> should not be read from the div just because the div is bigger.
		if sem.score >= 0.5*best.score {
			best = sem
		}
	}
	// Climb into the child that holds nearly all of the winning score, so a page whose article column sits
	// beside three teaser columns does not narrate the teasers.
	for {
		next := best
		for c := best.n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode || !scoresAsContainer[c.Data] {
				continue
			}
			if s, ok := score(c); ok && s >= 0.9*next.score {
				next = candidate{c, s}
			}
		}
		if next.n == best.n {
			return best.n
		}
		best = next
	}
}

// scoresAsContainer is the tags worth scoring. A body and a td are in the list because a page built from
// tables, which is every page written before 2005, has no div holding its prose.
var scoresAsContainer = map[string]bool{
	"article": true, "main": true, "div": true, "section": true, "td": true, "body": true,
}

type candidate struct {
	n     *html.Node
	score float64
}

// score is a container's claim to be the prose: characters that are not links, weighted a little by paragraph
// count so that ten short paragraphs beat one long blockquote. A container has to hold a paragraph to score.
func score(n *html.Node) (float64, bool) {
	var text, link, paras int
	for _, b := range blocks(n) {
		if len(b.text) == 0 {
			continue
		}
		text += len(b.text)
		link += b.link
		if len(b.text) >= 40 {
			paras++
		}
	}
	if text < 200 || paras == 0 {
		return 0, false
	}
	density := float64(link) / float64(text)
	if density > 0.6 {
		return 0, false
	}
	return float64(text) * (1 - density) * (1 + 0.05*float64(min(paras, 20))), true
}

// prune removes what is left behind inside the winner: junk-classed furniture, link lists, and the empty
// containers they leave.
func prune(n *html.Node) *html.Node {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == html.ElementNode {
			if notProse[c.Data] || hidden(c) || namedAsChrome(c) || linkList(c) {
				n.RemoveChild(c)
				c = next
				continue
			}
			prune(c)
		}
		c = next
	}
	return n
}

// chromeNames are the class and id words that name furniture. The whole class has to be the word: splitting a
// hyphenated class turns "page-content-header", which wraps a recipe, into "header", which is chrome, and a
// recipe page was read as empty because of exactly that.
var chromeNames = map[string]bool{
	"ad": true, "ads": true, "advert": true, "adverts": true, "advertisement": true,
	"sponsor": true, "sponsored": true, "promo": true, "promoted": true, "promotion": true,
	"newsletter": true, "subscribe": true, "subscription": true, "signup": true,
	"cookie": true, "cookies": true, "consent": true, "gdpr": true, "paywall": true,
	"banner": true, "popup": true, "modal": true, "overlay": true,
	"outbrain": true, "taboola": true, "related": true, "recommended": true, "recommendations": true,
	"share": true, "sharing": true, "social": true, "toolbar": true, "breadcrumb": true,
	"breadcrumbs": true, "pagination": true, "pager": true, "sidebar": true,
	"menu": true, "nav": true, "navbar": true, "navigation": true, "footer": true,
	"header": true, "masthead": true, "skip": true, "sronly": true, "visuallyhidden": true,
}

func namedAsChrome(n *html.Node) bool {
	for _, key := range []string{"class", "id"} {
		value, _ := attr(n, key)
		for _, tok := range strings.Fields(strings.ToLower(value)) {
			if chromeNames[tok] {
				return true
			}
		}
	}
	return false
}

// linkList answers whether an element is a block of links with no prose in it, which is what a contents rail,
// a tag cloud and a "more stories" strip all look like.
func linkList(n *html.Node) bool {
	var text, link int
	for _, b := range blocks(n) {
		text += len(b.text)
		link += b.link
	}
	return text > 0 && text < 400 && float64(link)/float64(text) > 0.5
}

// hidden answers whether an element says so: hidden, aria-hidden, a chrome role, or an inline style that
// takes it off the page.
func hidden(n *html.Node) bool {
	if _, ok := attr(n, "hidden"); ok {
		return true
	}
	if v, _ := attr(n, "aria-hidden"); strings.EqualFold(v, "true") {
		return true
	}
	role, _ := attr(n, "role")
	switch strings.ToLower(role) {
	case "navigation", "banner", "contentinfo", "complementary", "dialog", "search", "menu", "menubar":
		return true
	}
	style, _ := attr(n, "style")
	style = strings.ToLower(strings.ReplaceAll(style, " ", ""))
	return strings.Contains(style, "display:none") || strings.Contains(style, "visibility:hidden")
}

// proseBlocks is the text of an extracted article: every paragraph, headings and list items included.
func proseBlocks(root *html.Node) []string {
	var out []string
	for _, b := range blocks(root) {
		out = append(out, b.text)
	}
	return out
}

// block is one paragraph: a run of inline content, which is what text.Normalise will see.
type block struct {
	text string
	link int // characters of text that sat inside an anchor
}

// blocks flattens a tree into paragraphs: a run of inline content becomes one, and every block element and
// every <br> ends the run. A page whose paragraphs are `text<br><br>` therefore reads as paragraphs, which is
// how the 1998 pages and the Japanese ones are written.
func blocks(root *html.Node) []block {
	var out []block
	var cur strings.Builder
	link, anchor := 0, 0
	flush := func() {
		if t := squeeze(cur.String()); t != "" {
			if link > len(t) {
				link = len(t)
			}
			out = append(out, block{text: t, link: link})
		}
		cur.Reset()
		link = 0
	}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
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
			if skipped[c.Data] {
				continue
			}
			switch {
			case c.Data == "br":
				flush()
			case noText[c.Data]:
				// carries no prose, and is not a paragraph break
			case breaksParagraph[c.Data]:
				flush()
				walk(c)
				flush()
			case c.Data == "a":
				anchor++
				walk(c)
				anchor--
			default:
				walk(c)
			}
		}
	}
	walk(root)
	flush()
	return out
}

// neverText is content with no readable text in it, wherever it sits.
var neverText = map[string]bool{
	"script": true, "style": true, "noscript": true, "template": true, "svg": true, "canvas": true,
}

// skipped is content that is never part of a paragraph.
var skipped = map[string]bool{
	"script": true, "style": true, "noscript": true, "template": true,
	"svg": true, "canvas": true, "head": true, "title": true, "meta": true, "link": true,
}

// noText is an element with nothing readable in it, which is not a paragraph break either.
var noText = map[string]bool{
	"img": true, "input": true, "source": true, "track": true, "wbr": true,
	"map": true, "area": true, "col": true, "param": true, "embed": true,
}

// breaksParagraph ends the run of inline content before it and after it.
var breaksParagraph = map[string]bool{
	"address": true, "article": true, "blockquote": true, "body": true, "caption": true, "dd": true,
	"details": true, "dialog": true, "div": true, "dl": true, "dt": true, "fieldset": true,
	"figcaption": true, "figure": true, "footer": true, "form": true, "h1": true, "h2": true,
	"h3": true, "h4": true, "h5": true, "h6": true, "header": true, "hr": true, "li": true,
	"main": true, "nav": true, "ol": true, "p": true, "pre": true, "section": true, "table": true,
	"tbody": true, "td": true, "tfoot": true, "th": true, "thead": true, "tr": true, "ul": true,
}

// pageTitle is what the page calls itself, in the order that is usually right: the social card's title,
// which is the site's own short name for the page, then the page's h1, then <title>, which often carries the
// site's name after a dash, and finally the address she pasted. The second return says which one answered, so
// a log line can say why a document is called what it is called.
func pageTitle(doc *html.Node, raw string) (title, from string) {
	if t := metaContent(doc, "og:title"); t != "" {
		return t, "og:title"
	}
	if t := firstHeading(doc); t != "" {
		return t, "heading"
	}
	if t := firstTextOf(doc, "title"); t != "" {
		return t, "title"
	}
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return u.Host, "host"
	}
	return "", ""
}

// metaContent is the content of the first <meta> whose property or name is the given key.
func metaContent(doc *html.Node, key string) string {
	var found string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if found != "" {
			return
		}
		if n.Type == html.ElementNode && n.Data == "meta" {
			prop, _ := attr(n, "property")
			if prop == "" {
				prop, _ = attr(n, "name")
			}
			if strings.EqualFold(prop, key) {
				content, _ := attr(n, "content")
				found = squeeze(content)
				return
			}
		}
		for c := n.FirstChild; c != nil && found == ""; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return found
}

func firstHeading(doc *html.Node) string {
	for _, tag := range []string{"h1", "h2"} {
		if t := firstTextOf(doc, tag); t != "" && len(t) >= 3 {
			return t
		}
	}
	return ""
}

// firstTextOf is the flattened text of the first element with the given tag.
func firstTextOf(doc *html.Node, tag string) string {
	var found string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if found != "" {
			return
		}
		if n.Type == html.ElementNode && n.Data == tag {
			found = squeeze(allText(n))
			return
		}
		for c := n.FirstChild; c != nil && found == ""; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return found
}

// allText is every text node under n, excluding the things that are never prose.
func allText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		if n.Type == html.ElementNode && neverText[n.Data] {
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

// squeeze collapses runs of whitespace, which is the one normalisation a paragraph gets before the canonical
// text exists.
func squeeze(s string) string { return strings.Join(strings.Fields(s), " ") }
