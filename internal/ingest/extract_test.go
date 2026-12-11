package ingest

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// TestExtractionKeepsProseAndDropsChrome is the shape test for the hand-written pass, which is the only
// extractor this box ships and therefore the only one that has to be understood here rather than benchmarked.
func TestExtractionKeepsProseAndDropsChrome(t *testing.T) {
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
					<p>The second paragraph, also long enough that a container holding both wins.</p>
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
		{
			name: "a hyphenated chrome word is not a chrome class",
			html: `<html><body>
				<section class="page-content-header">
					<p>The recipe is here, under a class that merely ends in the word header, which is not the same thing.</p>
					<p>And it continues, so the section has the paragraphs a winner needs.</p>
				</section>
				<div class="header"><p>Site navigation lives here and must not be read aloud.</p></div>
			</body></html>`,
			want: []string{"The recipe is here", "And it continues"},
			drop: []string{"Site navigation"},
		},
		{
			name: "commented-out prose is not prose",
			html: `<html><body><!-- <p>A paragraph that only exists in a comment, long enough to score.</p> -->
				<p>The real paragraph, long enough that the container holding it is chosen as the article.</p>
				<p>A second real paragraph, so the winner has more than one.</p></body></html>`,
			want: []string{"The real paragraph", "A second real paragraph"},
			drop: []string{"only exists in a comment"},
		},
		{
			name: "hidden elements are not prose",
			html: `<html><body>
				<div aria-hidden="true"><p>A paragraph hidden from every reader, and long enough to matter.</p></div>
				<div style="display: none"><p>Another hidden paragraph, also long enough to score by itself.</p></div>
				<p>The visible paragraph, long enough that this page has something to read at all.</p>
				<p>And a second visible one, because a container needs a paragraph or two to win.</p>
			</body></html>`,
			want: []string{"The visible paragraph"},
			drop: []string{"hidden from every reader", "Another hidden paragraph"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			doc, err := html.Parse(strings.NewReader(c.html))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			got := strings.Join(proseBlocks(extractArticle(doc)), "\n\n")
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

// TestExtractionSurvivesHostilePages is not a quality test. It asks one question: does the pass return, rather
// than panic or hang, when the page is not a page. A fetch reaches whatever a stranger put on the other end.
func TestExtractionSurvivesHostilePages(t *testing.T) {
	cases := map[string]string{
		"empty":           ``,
		"not html":        `{"json": true}`,
		"no prose":        `<html><body><div><img src="a.png"></div></body></html>`,
		"one long word":   `<html><body><p>` + strings.Repeat("a", 2<<20) + `</p></body></html>`,
		"deep nesting":    strings.Repeat(`<div>`, 400) + `<p>deep enough to matter, and this sentence is here to be found.</p>` + strings.Repeat(`</div>`, 400),
		"many paragraphs": strings.Repeat(`<p>A paragraph on a page that has ten thousand of them.</p>`, 10000),
		"table soup":      `<html><body><table><tr><td><table><tr><td>` + strings.Repeat(`<p>Cell text.</p>`, 500) + `</td></tr></table></td></tr></table></body></html>`,
		"broken tags":     `<html><body><div><p>Unclosed <b>bold <i>italic</p><table><tr><td>stray`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			doc, err := html.Parse(strings.NewReader(src))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			_ = proseBlocks(extractArticle(doc))
		})
	}

	// x/net/html refuses an open stack deeper than 512 elements, so no fetched page can hand this pass a tree
	// deep enough to threaten a recursive walk. Pinned here because the walk is recursive and that is exactly
	// the bound a later reader should not have to rediscover.
	deep := strings.Repeat(`<div>`, 5000) + `<p>x</p>` + strings.Repeat(`</div>`, 5000)
	if _, err := html.Parse(strings.NewReader(deep)); err == nil {
		t.Error("html.Parse accepted a 5000-deep tree; the bound this test documents has moved")
	}
}

// TestDecodeBodyKeepsTheOrdersItPromises pins the order the function documents: a byte order mark, then the
// transport charset, then a declaration in the document, then the bytes. Both failure cases here were review
// findings on the slice that added this: a correct utf-8 header used to fall through to a stale meta, and a
// `<meta` inside a script used to be read as the page's declaration.
func TestDecodeBodyKeepsTheOrdersItPromises(t *testing.T) {
	staleMeta := []byte(`<html><head><meta charset="windows-1252"></head><body><p>café and naïve</p></body></html>`)
	if got := string(decodeBody(staleMeta, "text/html; charset=utf-8")); got != string(staleMeta) {
		t.Errorf("a utf-8 header was overridden by a stale meta: %q", got)
	}

	inScript := []byte(`<html><head><script>var s = '<meta charset="windows-1252">';</script><meta charset="utf-8"></head><body><p>café and naïve</p></body></html>`)
	if got := string(decodeBody(inScript, "text/html")); got != string(inScript) {
		t.Errorf("a meta inside a script was taken for the declaration: %q", got)
	}

	bom := append([]byte{0xEF, 0xBB, 0xBF}, []byte(`<html><body><p>café</p></body></html>`)...)
	if got := string(decodeBody(bom, "")); strings.HasPrefix(got, "\uFEFF") || got != string(bom[3:]) {
		t.Errorf("the byte order mark was not stripped: %q", got)
	}

	// An XHTML declaration is read even though x/net/html's own sniffing does not read it.
	sjis := []byte("<?xml version=\"1.0\" encoding=\"Shift_JIS\"?><html><body><p>\x82\xb1\x82\xf1</p></body></html>")
	if got := string(decodeBody(sjis, "text/html")); !strings.Contains(got, "こん") {
		t.Errorf("the XML declaration was not read: %q", got)
	}
}

// TestDeclaredCharsetReadsThePageNotTheScript pins the scan: a declaration is found in a meta or an XML
// declaration, and a word that merely ends in "charset" is not one.
func TestDeclaredCharsetReadsThePageNotTheScript(t *testing.T) {
	cases := []struct {
		name string
		head string
		want string
	}{
		{"xml declaration", `<?xml version="1.0" encoding="Shift_JIS"?><html>`, "Shift_JIS"},
		{"meta charset attribute", `<html><head><meta charset="windows-1252">`, "windows-1252"},
		{"meta content attribute", `<html><head><meta http-equiv="Content-Type" content="text/html; charset=koi8-r">`, "koi8-r"},
		{"not a charset attribute name", `<html><head><meta data-charset="utf-8">`, ""},
		{"a script that mentions it", `<html><head><script>var charset="utf-8";</script>`, ""},
		{"a meta inside a script is a string", `<html><head><script>var s = '<meta charset="windows-1252">';</script><meta charset="utf-8">`, "utf-8"},
		{"a meta inside a comment is a comment", `<html><head><!-- <meta charset="windows-1252"> --><meta charset="utf-8">`, "utf-8"},
		{"a meta after the body is not a declaration", `<html><body><p>hello</p><meta charset="windows-1252">`, ""},
		{"an attribute value may hold a >", `<html><head><meta name="x" content="a>b" charset="utf-8">`, "utf-8"},
		{"nothing at all", `<html><body><p>hello</p>`, ""},
		// A case-mapping byte that is not one byte long. strings.ToLower shortens a Kelvin sign (three bytes
		// to one) and an İ (two to one), and lengthens Ⱥ and Ⱦ (two to three), so a scan that indexes the
		// lowered copy and slices the original panics in one direction and misreads in the other.
		{"a shrinking rune before the meta", strings.Repeat("\u212A", 1000) + `<meta charset="windows-1252">`, "windows-1252"},
		{"another shrinking rune before the meta", strings.Repeat("\u0130", 1000) + `<meta charset="windows-1252">`, "windows-1252"},
		{"a growing rune inside a content attribute", `<meta content="` + strings.Repeat("\u023A", 8) + `charset=">`, ""},
		{"a growing rune before the charset in content", `<meta content="` + strings.Repeat("Ⱥ", 8) + `charset=windows-1252">`, "windows-1252"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := declaredPageCharset([]byte(c.head)); got != c.want {
				t.Errorf("declaredPageCharset = %q, want %q", got, c.want)
			}
		})
	}
}
