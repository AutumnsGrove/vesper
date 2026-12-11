package cmp

import (
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"
)

// TestHandKeepsTheArticleAndDropsTheChrome is the shape test for the candidate with no dependency. It
// says nothing about the ports; it pins the three decisions the hand pass makes: a nav is not text, a
// commented-out paragraph is not text, and a page whose paragraphs are runs between <br> is still text.
func TestHandKeepsTheArticleAndDropsTheChrome(t *testing.T) {
	cases := []struct {
		name string
		html string
		want []string
		drop []string
	}{
		{
			name: "nav and footer are not prose",
			html: `<html><body>
				<nav><a href="/">Home</a><a href="/about">About</a></nav>
				<main><article>
					<h1>A title</h1>
					<p>The first paragraph of the article, long enough to be worth scoring as prose.</p>
					<p>The second paragraph, also long enough that a container holding both wins the score.</p>
				</article></main>
				<footer><p>Copyright 2026. All rights reserved.</p></footer>
			</body></html>`,
			want: []string{"The first paragraph", "The second paragraph"},
			drop: []string{"About", "Copyright"},
		},
		{
			name: "paragraphs written with br",
			html: `<html><body><table><tr><td>
				<p>A paragraph that gives the container enough score to be chosen at all.</p>
				First line of a 1998 page.<br><br>
				Second line of a 1998 page.<br><br>
				Third line of a 1998 page.
			</td></tr></table></body></html>`,
			want: []string{"First line of a 1998 page.", "Third line of a 1998 page."},
		},
		{
			name: "a rail of links is not prose",
			html: `<html><body><div id="wrap">
				<div class="rail">
					<a href="/1">One story</a><a href="/2">Two story</a>
					<a href="/3">Three story</a><a href="/4">Four story</a>
				</div>
				<div class="body">
					<p>The article is here, in the column beside the rail, and this line is long enough to win.</p>
					<p>And it continues here, with a second paragraph of real prose.</p>
				</div>
			</div></body></html>`,
			want: []string{"The article is here", "continues here"},
			drop: []string{"One story", "Four story"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			doc, err := html.Parse(strings.NewReader(c.html))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			got := String(Handwritten(doc))
			for _, w := range c.want {
				if !strings.Contains(got, w) {
					t.Errorf("missing %q in output:\n%s", w, got)
				}
			}
			for _, d := range c.drop {
				if strings.Contains(got, d) {
					t.Errorf("kept chrome %q in output:\n%s", d, got)
				}
			}
		})
	}
}

// TestExtractorsSurviveHostilePages is not a quality test. It asks one question of each candidate: does
// it return, rather than panic or hang, when the page is not a page. A fetch of a pasted link reaches
// whatever a stranger put on the other end, so this is the cheapest place to find out.
func TestExtractorsSurviveHostilePages(t *testing.T) {
	cases := map[string]string{
		"empty":           ``,
		"not html":        `{"json": true}`,
		"no prose":        `<html><body><div><img src="a.png"></div></body></html>`,
		"one long word":   `<html><body><p>` + strings.Repeat("a", 2<<20) + `</p></body></html>`,
		"deep nesting":    strings.Repeat(`<div>`, 400) + `<p>deep enough to matter, and this sentence is here to be found.</p>` + strings.Repeat(`</div>`, 400),
		"many paragraphs": strings.Repeat(`<p>A paragraph on a page that has ten thousand of them.</p>`, 10000),
		"table soup":      `<html><body><table><tr><td><table><tr><td>` + strings.Repeat(`<p>Cell text.</p>`, 500) + `</td></tr></table></td></tr></table></body></html>`,
		"broken tags":     `<html><body><div><p>Unclosed <b>bold <i>italic</p><table><tr><td>stray`,
		"comment only":    `<html><body><!-- <p>commented out prose that must not appear</p> --></body></html>`,
	}

	extractors := map[string]func(*html.Node) (Result, error){
		"hand":    Hand,
		"fowler":  func(n *html.Node) (Result, error) { return Fowler(n, "https://example.com/a") },
		"readeck": func(n *html.Node) (Result, error) { return Readeck(n, "https://example.com/a") },
	}

	// x/net/html refuses an open stack deeper than 512 elements, so no fetched page can hand an
	// extractor a tree deep enough to threaten a recursive walk. The limit is pinned here because the
	// hand pass is recursive and that is exactly the kind of bound a later reader should not have to
	// rediscover.
	t.Run("nesting deeper than 512 is the parser's refusal", func(t *testing.T) {
		deep := strings.Repeat(`<div>`, 5000) + `<p>x</p>` + strings.Repeat(`</div>`, 5000)
		if _, err := html.Parse(strings.NewReader(deep)); err == nil {
			t.Error("html.Parse accepted a 5000-deep tree; the bound this test documents has moved")
		}
	})

	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			doc, err := html.Parse(strings.NewReader(src))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			for en, run := range extractors {
				done := make(chan struct{})
				var panicked any
				go func() {
					defer func() {
						panicked = recover()
						close(done)
					}()
					_, _ = run(doc)
				}()
				select {
				case <-done:
					if panicked != nil {
						t.Errorf("%s panicked: %v", en, panicked)
					}
				case <-time.After(15 * time.Second):
					t.Errorf("%s did not return in 15 s", en)
				}
			}
		})
	}
}

// TestDecodeReadsTheDeclaration pins the two encodings a real fetch met: an XHTML document that
// declares Shift_JIS inside <?xml ...?> and a UTF-8 page whose <meta charset> sits past the 1024 bytes
// x/net/html's own sniffing reads.
func TestDecodeReadsTheDeclaration(t *testing.T) {
	xml := []byte("<?xml version=\"1.0\" encoding=\"Shift_JIS\"?><html><body><p>\x82\xb1\x82\xf1</p></body></html>")
	if got := string(Decode(xml)); !strings.Contains(got, "こん") {
		t.Errorf("xml declaration: got %q", got)
	}

	// The Shift_JIS bytes are not valid UTF-8, so a decoder that only asks "is this UTF-8?" keeps them.
	if LooksUTF8(xml) {
		t.Fatal("test input is meant to be invalid UTF-8")
	}

	utf8Body := []byte(`<html><head><script>` + strings.Repeat("var a=1;", 200) + `</script><meta charset="utf-8"></head><body><p>Fine prose in UTF-8, with a curly ’ quote.</p></body></html>`)
	if got := string(Decode(utf8Body)); got != string(utf8Body) {
		t.Errorf("valid UTF-8 was re-decoded: %q", got[:80])
	}
}
