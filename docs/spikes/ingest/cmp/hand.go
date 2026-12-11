package cmp

import (
	"strings"

	"golang.org/x/net/html"
)

// Handwritten is the candidate that adds no dependency: strip the chrome, pick the densest container,
// prune what is left. Roughly the readable algorithm cut down to what a chapter needs, which is
// paragraphs in reading order and nothing else.
func Handwritten(doc *html.Node) *html.Node {
	d := Clone(doc)
	stripChrome(d)
	root := pick(d)
	prune(root)
	return root
}

// stripChrome removes the elements that are never prose, everywhere in the tree.
func stripChrome(n *html.Node) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == html.ElementNode && (chromeTag[c.Data] || junkAttrs(c)) {
			n.RemoveChild(c)
			c = next
			continue
		}
		if c.Type == html.ElementNode {
			stripChrome(c)
		}
		c = next
	}
}

var chromeTag = map[string]bool{
	"script": true, "style": true, "noscript": true, "template": true, "iframe": true,
	"svg": true, "canvas": true, "video": true, "audio": true, "object": true, "embed": true,
	"nav": true, "header": true, "footer": true, "aside": true,
	"form": true, "button": true, "input": true, "select": true, "textarea": true,
	"dialog": true, "menu": true, "link": true, "meta": true,
}

// candidate tags are the containers worth scoring. A body and a td are in the list because a page
// built from tables (Paul Graham's, and half of 1998) has no div holding its prose.
var candidateTag = map[string]bool{
	"article": true, "main": true, "div": true, "section": true, "td": true, "body": true,
}

type signed struct {
	n     *html.Node
	score float64
}

// pick returns the container the prose is in. The score is text that is not a link, plus a little for
// having real paragraphs; a semantic article or main wins when it is close, because a template that
// says "article" is usually not lying.
func pick(doc *html.Node) *html.Node {
	var all []signed
	var semantic []signed
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode && candidateTag[n.Data] {
			if s, ok := score(n); ok {
				all = append(all, signed{n, s})
				if n.Data == "article" || n.Data == "main" {
					semantic = append(semantic, signed{n, s})
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c)
		}
	}
	visit(doc)

	if len(all) == 0 {
		return doc
	}
	best := all[0]
	for _, c := range all {
		if c.score > best.score {
			best = c
		}
	}
	if len(semantic) > 0 {
		sem := semantic[0]
		for _, c := range semantic {
			if c.score > sem.score {
				sem = c
			}
		}
		// Half of the winner's score is enough: a page that wraps its prose in <article> and its
		// navigation in <div> should not be read from the div just because the div is bigger.
		if sem.score >= 0.5*best.score {
			best = sem
		}
	}

	// Climb into the child that holds nearly all of the winning score, so a page whose article column
	// sits beside three teaser columns does not narrate the teasers.
	for {
		next := best
		for c := best.n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode || !candidateTag[c.Data] {
				continue
			}
			if s, ok := score(c); ok && s >= 0.9*next.score {
				next = signed{c, s}
			}
		}
		if next.n == best.n {
			break
		}
		best = next
	}
	return best.n
}

// score is a container's claim to be the prose: characters that are not links, weighted a little by
// paragraph count so that ten short paragraphs beat one long blockquote. A container has to hold a
// paragraph to score at all.
func score(n *html.Node) (float64, bool) {
	var text, link, paras int
	for _, b := range Blocks(n) {
		t := len(b.Text)
		if t == 0 {
			continue
		}
		text += t
		link += b.Link
		if t >= 40 {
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
	bonus := 1 + 0.05*float64(min(paras, 20))
	return float64(text) * (1 - density) * bonus, true
}

// prune removes what is left behind inside the winner: junk-classed furniture, link lists, and empty
// containers they leave.
func prune(n *html.Node) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == html.ElementNode {
			if chromeTag[c.Data] || junkAttrs(c) || junkName(c) {
				n.RemoveChild(c)
				c = next
				continue
			}
			if isLinkList(c) {
				n.RemoveChild(c)
				c = next
				continue
			}
			prune(c)
		}
		c = next
	}
}

// junkName matches the class and id tokens that name chrome. It is a token list rather than a regexp
// so a false positive is one word away from being fixed.
var junkName = func() func(*html.Node) bool {
	tokens := map[string]bool{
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
	// The class is split on spaces only. Splitting a hyphenated class turns "page-content-header",
	// which wraps a recipe, into "header", which is chrome: the whole class has to be the word.
	split := func(s string) []string { return strings.Fields(strings.ToLower(s)) }
	return func(n *html.Node) bool {
		for _, key := range []string{"class", "id"} {
			for _, tok := range split(attr(n, key)) {
				if tokens[tok] {
					return true
				}
			}
		}
		return false
	}
}()

// isLinkList answers whether an element is a block of links with no prose in it, which is what a table
// of contents, a tag cloud and a "more stories" rail all look like.
func isLinkList(n *html.Node) bool {
	var text, link int
	for _, b := range Blocks(n) {
		text += len(b.Text)
		link += b.Link
	}
	return text > 0 && text < 400 && float64(link)/float64(text) > 0.5
}
