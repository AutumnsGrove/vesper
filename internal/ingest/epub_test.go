package ingest

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

// bookOpts keeps the fixture builder honest: every test says which of the two shapes it wants.
type bookOpts struct {
	noNav  bool // the manifest has no nav item at all
	omit   []string
	navDoc string // override the contents document
}

// buildBook writes a three-chapter epub in memory. It is a few hundred bytes of string literals, which
// is what docs/TESTING.md asks for: a fixture is text in the repository, not a recording.
func buildBook(t *testing.T, chapters [][2]string, o bookOpts) []byte {
	t.Helper()

	manifest := []string{
		`<item id="c1" href="ch1.xhtml" media-type="application/xhtml+xml"/>`,
	}
	spine := []string{`<itemref idref="c1"/>`}
	files := map[string]string{
		"OEBPS/ch1.xhtml": xhtml(chapters[0][0], chapters[0][1]),
	}
	for i, ch := range chapters[1:] {
		id := string(rune('c' + i + 2))
		file := "ch" + string(rune('1'+i+1)) + ".xhtml"
		manifest = append(manifest, `<item id="`+id+`" href="`+file+`" media-type="application/xhtml+xml"/>`)
		spine = append(spine, `<itemref idref="`+id+`"/>`)
		files["OEBPS/"+file] = xhtml(ch[0], ch[1])
	}

	if !o.noNav {
		manifest = append(manifest, `<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>`)
		navDoc := o.navDoc
		if navDoc == "" {
			navDoc = navFor(chapters)
		}
		files["OEBPS/nav.xhtml"] = navDoc
	}

	for _, name := range o.omit {
		delete(files, name)
	}

	opf := `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="bookid">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title>The Tide Book</dc:title>
    <dc:creator>Example Author</dc:creator>
    <dc:identifier id="bookid">urn:uuid:0</dc:identifier>
  </metadata>
  <manifest>
    ` + strings.Join(manifest, "\n    ") + `
  </manifest>
  <spine>
    ` + strings.Join(spine, "\n    ") + `
  </spine>
</package>`

	container := `<?xml version="1.0" encoding="utf-8"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles>
    <rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/>
  </rootfiles>
</container>`

	return zipOf(t, map[string]string{
		"mimetype":               "application/epub+zip",
		"META-INF/container.xml": container,
		"OEBPS/content.opf":      opf,
		"OEBPS/ch1.xhtml":        files["OEBPS/ch1.xhtml"],
		"OEBPS/ch2.xhtml":        files["OEBPS/ch2.xhtml"],
		"OEBPS/ch3.xhtml":        files["OEBPS/ch3.xhtml"],
		"OEBPS/nav.xhtml":        files["OEBPS/nav.xhtml"],
	})
}

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		if body == "" {
			continue
		}
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create %q: %v", name, err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatalf("write %q: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

func xhtml(title, body string) string {
	return `<?xml version="1.0" encoding="utf-8"?>
<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml">
<head><title>` + title + `</title>
<style>p { margin: 0 }</style></head>
<body>
  <h1>` + title + `</h1>
  ` + body + `
</body></html>`
}

func navFor(chapters [][2]string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops">
<head><title>Contents</title></head>
<body>
  <nav epub:type="toc" id="toc">
    <h1>Contents</h1>
    <ol>
`)
	for i, ch := range chapters {
		b.WriteString(`      <li><a href="ch` + string(rune('1'+i)) + `.xhtml">` + ch[0] + `</a></li>
`)
	}
	b.WriteString(`    </ol>
  </nav>
</body></html>`)
	return b.String()
}

var threeChapters = [][2]string{
	{"The First Tide", `<p>The water came in over the wall and did not stop.</p><p>Nobody had told the town.</p>`},
	{"The Second Tide", `<p>It went out again at four, taking the road with it.</p>`},
	{"The Third Tide", `<p>By then the ferry had stopped running for the winter.</p>`},
}

// Q1's test: a three-chapter book, stdlib package readers, and a real chapter list with clean text.
func TestReadEPUBThreeChapters(t *testing.T) {
	book, err := ReadEPUB(buildBook(t, threeChapters, bookOpts{}))
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}
	if book.Title != "The Tide Book" || book.Author != "Example Author" {
		t.Fatalf("metadata = %q / %q", book.Title, book.Author)
	}
	if len(book.Chapters) != 3 {
		t.Fatalf("got %d chapters, want 3: %+v", len(book.Chapters), book.Chapters)
	}
	for i, ch := range book.Chapters {
		if ch.Title != threeChapters[i][0] {
			t.Errorf("chapter %d title = %q, want %q", i, ch.Title, threeChapters[i][0])
		}
		if strings.Contains(ch.Text, "Contents") || strings.Contains(ch.Text, "margin") {
			t.Errorf("chapter %d text carries the contents page or the stylesheet: %q", i, ch.Text)
		}
		if !strings.Contains(ch.Text, strings.Fields(threeChapters[i][1])[4]) {
			t.Errorf("chapter %d lost its body: %q", i, ch.Text)
		}
	}
	if got, want := book.Chapters[0].Text, "The First Tide\n\nThe water came in over the wall and did not stop.\n\nNobody had told the town."; got != want {
		t.Errorf("chapter 0 text =\n%q\nwant\n%q", got, want)
	}
}

// The spine is the fallback when a book has no nav document, which is every epub 2 book without an NCX
// this spike reads. The heading is the next best title.
func TestReadEPUBWithoutNavFallsBackToSpine(t *testing.T) {
	book, err := ReadEPUB(buildBook(t, threeChapters, bookOpts{noNav: true}))
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}
	if len(book.Chapters) != 3 {
		t.Fatalf("got %d chapters, want 3", len(book.Chapters))
	}
	if book.Chapters[1].Title != "The Second Tide" {
		t.Errorf("title from heading = %q", book.Chapters[1].Title)
	}
}

// A spine entry the zip does not contain is a broken book, and the answer has to name it.
func TestReadEPUBMissingSpineFile(t *testing.T) {
	_, err := ReadEPUB(buildBook(t, threeChapters, bookOpts{omit: []string{"OEBPS/ch2.xhtml"}}))
	if !errors.Is(err, ErrMissingEntry) {
		t.Fatalf("err = %v, want ErrMissingEntry", err)
	}
	if !strings.Contains(err.Error(), "ch2.xhtml") {
		t.Errorf("error does not name the file: %v", err)
	}
}

// The one measurement behind "stdlib plus the tokenizer, no epub library": XHTML carries named
// entities, and encoding/xml refuses them. This is why the content documents go through x/net/html and
// only the package documents go through encoding/xml.
func TestXMLEntityIsWhyNotEncodingXML(t *testing.T) {
	doc := `<p>The tide&nbsp;came in &mdash; and stayed.</p>`

	var out struct {
		Text string `xml:",chardata"`
	}
	err := xml.Unmarshal([]byte(doc), &out)
	if err == nil {
		t.Fatalf("encoding/xml accepted an undefined entity and produced %q", out.Text)
	}
	if !strings.Contains(err.Error(), "entity") {
		t.Fatalf("unexpected failure shape: %v", err)
	}

	book, err := ReadEPUB(buildBook(t, [][2]string{
		{"Entities", `<p>The tide&nbsp;came in &mdash; and stayed.</p>`},
		{"Second", `<p>Another chapter so the book has two.</p>`},
		{"Third", `<p>A third, for symmetry.</p>`},
	}, bookOpts{}))
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}
	if got := book.Chapters[0].Text; !strings.Contains(got, "The tide came in \u2014 and stayed.") {
		t.Errorf("tokenizer lost the entity: %q", got)
	}
}

// An epub 2 chapter that declares latin-1 has to arrive as UTF-8, or every accented word is mojibake.
func TestReadEPUBLatin1Chapter(t *testing.T) {
	book, err := ReadEPUB(buildBook(t, threeChapters, bookOpts{}))
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}
	if label := declaredCharset([]byte(`<meta charset="iso-8859-1">`)); label != "iso-8859-1" {
		t.Errorf("declaredCharset = %q", label)
	}
	raw := []byte("Le caf\xe9 \xe0 Paris")
	if got := string(decodeXHTML(append([]byte(`<meta charset="iso-8859-1">`), raw...))); !strings.Contains(got, "Le café à Paris") {
		t.Errorf("latin-1 decode = %q", got)
	}
	if len(book.Chapters) != 3 {
		t.Fatalf("book changed shape: %d chapters", len(book.Chapters))
	}
}

// The case that killed the first version of this spike: Project Gutenberg's Moby-Dick has 145 contents
// entries across 12 spine files, so "one spine item is one chapter" gives twelve 100 KB chapters whose
// titles are whichever chapter happened to come first. The contents anchors are the real boundaries.
func TestNavAnchorsSplitOneSpineFile(t *testing.T) {
	body := `<div id="pgepubid00001"><h2>CHAPTER 1. Loomings.</h2><p>Call me Ishmael.</p></div>
<div id="pgepubid00002"><h2>CHAPTER 2. The Carpet-Bag.</h2><p>I stuffed a shirt or two into my old carpet-bag.</p></div>
<div id="pgepubid00003"><h2>CHAPTER 3. The Spouter-Inn.</h2><p>Entering that gable-ended Spouter-Inn.</p></div>`
	nav := `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops">
<head><title>Contents</title></head>
<body><nav epub:type="toc" id="toc"><ol>
  <li><a href="book.xhtml#pgepubid00001">CHAPTER 1. Loomings.</a></li>
  <li><a href="book.xhtml#pgepubid00002">CHAPTER 2. The Carpet-Bag.</a></li>
  <li><a href="book.xhtml#pgepubid00003">CHAPTER 3. The Spouter-Inn.</a></li>
</ol></nav></body></html>`

	book, err := ReadEPUB(buildSingleFileBook(t, body, nav))
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}
	// Four, not three, and the first one is the finding: everything before the first contents entry
	// becomes a chapter of its own, titled from its heading. In this fixture that is the wrapper's
	// <h1>; in a Gutenberg book it is the publisher's header block. Whether S2 drops that as chrome or
	// keeps it is a question for the design, not a bug in the walk.
	if len(book.Chapters) != 4 {
		t.Fatalf("got %d chapters, want 4 (front matter plus three): %+v", len(book.Chapters), book.Chapters)
	}
	if book.Chapters[0].Title != "A Book In One File" {
		t.Errorf("front matter title = %q", book.Chapters[0].Title)
	}
	wantTitles := []string{"CHAPTER 1. Loomings.", "CHAPTER 2. The Carpet-Bag.", "CHAPTER 3. The Spouter-Inn."}
	for i, want := range wantTitles {
		if book.Chapters[i+1].Title != want {
			t.Errorf("chapter %d title = %q, want %q", i+1, book.Chapters[i+1].Title, want)
		}
	}
	if got := book.Chapters[2].Text; got != "CHAPTER 2. The Carpet-Bag.\n\nI stuffed a shirt or two into my old carpet-bag." {
		t.Errorf("chapter 2 text = %q", got)
	}
	if !strings.Contains(book.Chapters[1].Text, "Ishmael") {
		t.Error("chapter 1 lost its text")
	}
}

// buildSingleFileBook is a whole book in one XHTML file, which is the shape that needs anchors.
func buildSingleFileBook(t *testing.T, body, nav string) []byte {
	t.Helper()
	opf := `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="bookid">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title>A Book In One File</dc:title>
    <dc:creator>Example Author</dc:creator>
    <dc:identifier id="bookid">urn:uuid:1</dc:identifier>
  </metadata>
  <manifest>
    <item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>
    <item id="book" href="book.xhtml" media-type="application/xhtml+xml"/>
  </manifest>
  <spine><itemref idref="book"/></spine>
</package>`
	container := `<?xml version="1.0" encoding="utf-8"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`
	return zipOf(t, map[string]string{
		"mimetype":               "application/epub+zip",
		"META-INF/container.xml": container,
		"OEBPS/content.opf":      opf,
		"OEBPS/book.xhtml":       xhtml("A Book In One File", body),
		"OEBPS/nav.xhtml":        nav,
	})
}

// One chapter boundary can carry two different ids, and the contents page names the second. Project
// Gutenberg's epubmaker writes exactly this:
//
//	<p><a id="link2HCH0009"></a></p><div><br/></div><h2 id="pgepubid00013">CHAPTER 9. The Sermon.</h2>
//
// A walker that takes the first id it meets gets link2HCH0009, never matches the contents entry, and
// turns twelve spine files into twelve chapters. Preferring the id the contents page quotes is what
// makes this book have 147 chapters instead of 19.
func TestAnchorBeatsTheFirstIDAtABoundary(t *testing.T) {
	body := `<div id="pgepubid00012"><h2>CHAPTER 8. The Pulpit.</h2><p>I had not been seated very long.</p></div>
<p><a id="link2HCH0009"></a></p>
<div style="height: 4em;"><br/><br/></div>
<h2 id="pgepubid00013">CHAPTER 9. The Sermon.</h2>
<p>Father Mapple rose, in a mild voice of unassuming authority.</p>`
	nav := `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops">
<head><title>Contents</title></head>
<body><nav epub:type="toc" id="toc"><ol>
  <li><a href="book.xhtml#pgepubid00012">CHAPTER 8. The Pulpit.</a></li>
  <li><a href="book.xhtml#pgepubid00013">CHAPTER 9. The Sermon.</a></li>
</ol></nav></body></html>`

	book, err := ReadEPUB(buildSingleFileBook(t, body, nav))
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}
	// Front matter (the wrapper's h1) plus the two anchored chapters.
	if len(book.Chapters) != 3 {
		t.Fatalf("got %d chapters, want 3: %+v", len(book.Chapters), book.Chapters)
	}
	if got := book.Chapters[2].Title; got != "CHAPTER 9. The Sermon." {
		t.Errorf("second anchored chapter title = %q", got)
	}
	if !strings.Contains(book.Chapters[2].Text, "Father Mapple rose") {
		t.Errorf("chapter 9 text = %q", book.Chapters[2].Text)
	}
	if strings.Contains(book.Chapters[2].Text, "CHAPTER 8") {
		t.Error("chapter 9 swallowed chapter 8")
	}
	if strings.Contains(book.Chapters[1].Text, "Father Mapple") {
		t.Error("chapter 8 swallowed chapter 9")
	}
}

// An epub 2 book keeps its chapter list in an NCX and has no nav document. One of the four real books
// this was tried on is exactly this, and without the NCX its chapter titles are "Chapter 1" to
// "Chapter 21" with no anchor structure visible at all.
func TestNCXSuppliesChapters(t *testing.T) {
	body := `<div id="ch1"><h2>One</h2><p>The first chapter.</p></div>
<div id="ch2"><h2>Two</h2><p>The second chapter.</p></div>
<div id="ch3"><h2>Three</h2><p>The third chapter.</p></div>`
	ncx := `<?xml version="1.0" encoding="utf-8"?>
<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" version="2005-1">
  <navMap>
    <navPoint id="n1"><navLabel><text>One</text></navLabel><content src="book.xhtml#ch1"/>
      <navPoint id="n1a"><navLabel><text>One, part one</text></navLabel><content src="book.xhtml#ch1b"/></navPoint>
    </navPoint>
    <navPoint id="n2"><navLabel><text>Two</text></navLabel><content src="book.xhtml#ch2"/></navPoint>
    <navPoint id="n3"><navLabel><text>Three</text></navLabel><content src="book.xhtml#ch3"/></navPoint>
  </navMap>
</ncx>`

	book, err := ReadEPUB(buildNCXBook(t, body, ncx))
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}
	if book.Stats.NavSource != "ncx" {
		t.Errorf("nav source = %q, want ncx", book.Stats.NavSource)
	}
	if book.Stats.NavEntries != 4 {
		t.Errorf("nav entries = %d, want 4 (the nested one included)", book.Stats.NavEntries)
	}
	// The nested "One, part one" points at an anchor the body does not have, so it never fires and does
	// not block "Two" or "Three": front matter plus three chapters, and the stats say so.
	if len(book.Chapters) != 4 {
		t.Fatalf("got %d chapters, want 4: %+v", len(book.Chapters), book.Chapters)
	}
	if book.Chapters[2].Title != "Two" {
		t.Errorf("chapter 2 title = %q, want Two", book.Chapters[2].Title)
	}
	if book.Stats.AnchorsHit != 3 {
		t.Errorf("anchors hit = %d, want 3", book.Stats.AnchorsHit)
	}
}

// A book with both a nav and an NCX uses the nav: it is the newer format and the one epub 3 readers check
// first.
func TestNavWinsOverNCX(t *testing.T) {
	body := `<div id="ch1"><h2>One</h2><p>First.</p></div><div id="ch2"><h2>Two</h2><p>Second.</p></div>`
	nav := `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops">
<body><nav epub:type="toc"><ol>
  <li><a href="book.xhtml#ch1">From the nav</a></li>
  <li><a href="book.xhtml#ch2">Also from the nav</a></li>
</ol></nav></body></html>`
	ncx := `<?xml version="1.0" encoding="utf-8"?>
<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/"><navMap>
  <navPoint><navLabel><text>From the NCX</text></navLabel><content src="book.xhtml#ch1"/></navPoint>
</navMap></ncx>`

	book, err := ReadEPUB(buildNCXBook(t, body, ncx, withNav(nav)))
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}
	if book.Stats.NavSource != "nav" {
		t.Errorf("nav source = %q, want nav", book.Stats.NavSource)
	}
	if got := book.Chapters[1].Title; got != "From the nav" {
		t.Errorf("chapter title = %q, want the nav's", got)
	}
}

type ncxBookOpt struct{ nav string }

func withNav(nav string) ncxBookOpt { return ncxBookOpt{nav: nav} }

// buildNCXBook is a one-file book whose chapter list lives in an NCX, optionally with a nav as well.
func buildNCXBook(t *testing.T, body, ncx string, opts ...ncxBookOpt) []byte {
	t.Helper()
	navItem, navSpine := "", ""
	if len(opts) > 0 && opts[0].nav != "" {
		navItem = `<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>`
	}
	opf := `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="bookid">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title>An Older Book</dc:title>
    <dc:creator>Example Author</dc:creator>
    <dc:identifier id="bookid">urn:uuid:2</dc:identifier>
  </metadata>
  <manifest>
    ` + navItem + `
    <item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>
    <item id="book" href="book.xhtml" media-type="application/xhtml+xml"/>
  </manifest>
  <spine toc="ncx">` + navSpine + `<itemref idref="book"/></spine>
</package>`
	container := `<?xml version="1.0" encoding="utf-8"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`
	files := map[string]string{
		"mimetype":               "application/epub+zip",
		"META-INF/container.xml": container,
		"OEBPS/content.opf":      opf,
		"OEBPS/book.xhtml":       xhtml("An Older Book", body),
		"OEBPS/toc.ncx":          ncx,
	}
	if navItem != "" {
		files["OEBPS/nav.xhtml"] = opts[0].nav
	}
	return zipOf(t, files)
}

// Calibre cuts a book into text/part0000_split_013.html, gives every piece the same garbage <title>, and
// gives the pieces no headings. Each one is a continuation of the chapter before it, not a chapter: the
// real book that showed this came out as 30 chapters called "Chapter 1" to "Chapter 30".
func TestSplitFilesContinueTheChapterBefore(t *testing.T) {
	body1 := `<p>The chapter starts here.</p>`
	body2 := `<p>and carries on in another file.</p>`
	nav := `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops">
<body><nav epub:type="toc"><ol>
  <li><a href="part1.xhtml">The Only Chapter</a></li>
</ol></nav></body></html>`
	book, err := ReadEPUB(buildTwoPartBook(t, nav, body1, body2))
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}
	if len(book.Chapters) != 1 {
		t.Fatalf("got %d chapters, want 1: %+v", len(book.Chapters), book.Chapters)
	}
	if got := book.Chapters[0].Text; !strings.Contains(got, "carries on in another file") {
		t.Errorf("the split half was dropped: %q", got)
	}
	if book.Stats.Continued != 1 {
		t.Errorf("continued = %d, want 1", book.Stats.Continued)
	}
}

// buildTwoPartBook is one contents entry, two files, and no heading in the second.
func buildTwoPartBook(t *testing.T, nav, body1, body2 string) []byte {
	t.Helper()
	opf := `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="bookid">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title>Split Book</dc:title>
    <dc:creator>Example Author</dc:creator>
    <dc:identifier id="bookid">urn:uuid:3</dc:identifier>
  </metadata>
  <manifest>
    <item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>
    <item id="p1" href="part1.xhtml" media-type="application/xhtml+xml"/>
    <item id="p2" href="part2.xhtml" media-type="application/xhtml+xml"/>
  </manifest>
  <spine><itemref idref="p1"/><itemref idref="p2"/></spine>
</package>`
	container := `<?xml version="1.0" encoding="utf-8"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`
	return zipOf(t, map[string]string{
		"mimetype":               "application/epub+zip",
		"META-INF/container.xml": container,
		"OEBPS/content.opf":      opf,
		"OEBPS/nav.xhtml":        nav,
		"OEBPS/part1.xhtml":      `<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml"><head><title>part0000_split_001</title></head><body>` + body1 + `</body></html>`,
		"OEBPS/part2.xhtml":      `<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml"><head><title>part0000_split_002</title></head><body>` + body2 + `</body></html>`,
	})
}

// The title page before a file's first anchor is often headed with the chapter's own words. Standing
// alone it becomes a second chapter called "Chapter 1", which reads as a contents-list bug: four of the
// forty-five books this was tried on did exactly that.
func TestFrontMatterWithTheChapterTitleFolds(t *testing.T) {
	body := `<h1>CHAPTER ONE</h1>
<div id="ch1"><h2>CHAPTER ONE</h2><p>The chapter itself.</p></div>
<div id="ch2"><h2>CHAPTER TWO</h2><p>The next one.</p></div>`
	nav := `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops">
<body><nav epub:type="toc"><ol>
  <li><a href="body.xhtml#ch1">CHAPTER ONE</a></li>
  <li><a href="body.xhtml#ch2">CHAPTER TWO</a></li>
</ol></nav></body></html>`

	book, err := ReadEPUB(buildBodyOnlyBook(t, body, nav))
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}
	if len(book.Chapters) != 2 {
		t.Fatalf("got %d chapters, want 2: %+v", len(book.Chapters), book.Chapters)
	}
	if book.Chapters[0].Title != "CHAPTER ONE" || book.Chapters[1].Title != "CHAPTER TWO" {
		t.Errorf("titles = %q, %q", book.Chapters[0].Title, book.Chapters[1].Title)
	}
	if !strings.Contains(book.Chapters[0].Text, "The chapter itself") {
		t.Errorf("chapter one lost its text: %q", book.Chapters[0].Text)
	}
}

// buildBodyOnlyBook puts the body in without a wrapper heading, so the leading text is what the test says.
func buildBodyOnlyBook(t *testing.T, body, nav string) []byte {
	t.Helper()
	opf := `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="bookid">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title>A Book</dc:title>
    <dc:creator>Example Author</dc:creator>
    <dc:identifier id="bookid">urn:uuid:4</dc:identifier>
  </metadata>
  <manifest>
    <item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>
    <item id="body" href="body.xhtml" media-type="application/xhtml+xml"/>
  </manifest>
  <spine><itemref idref="body"/></spine>
</package>`
	container := `<?xml version="1.0" encoding="utf-8"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`
	return zipOf(t, map[string]string{
		"mimetype":               "application/epub+zip",
		"META-INF/container.xml": container,
		"OEBPS/content.opf":      opf,
		"OEBPS/nav.xhtml":        nav,
		"OEBPS/body.xhtml":       `<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml"><head><title>A Book</title></head><body>` + body + `</body></html>`,
	})
}

// A book that says it is iso-8859-1 is really windows-1252, which is how every browser has read the
// label: 0x93 and 0x94 are curly quotes, 0x96 is an en dash, 0x92 an apostrophe. Decoding it as strict
// latin-1 turns those into C1 control characters, and they would travel on to the reading pane and the
// voice chain as invisible junk.
func TestLatin1ChapterIsWindows1252(t *testing.T) {
	// Raw bytes, not escapes: this is what the file on disk holds.
	body := "<meta charset=\"iso-8859-1\"><p>He said \x93hello\x94 \x96 it\x92s fine, caf\xe9.</p>"
	nav := `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops">
<body><nav epub:type="toc"><ol><li><a href="body.xhtml">Only</a></li></ol></nav></body></html>`

	book, err := ReadEPUB(buildBodyOnlyBook(t, body, nav))
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}
	got := book.Chapters[0].Text
	want := "He said \u201chello\u201d \u2013 it\u2019s fine, caf\u00e9."
	if got != want {
		t.Fatalf("text = %q, want %q", got, want)
	}
	for _, r := range got {
		if r >= 0x80 && r <= 0x9F {
			t.Fatalf("a C1 control character survived: %q", got)
		}
	}
}

// House of Leaves is a book whose converter threw the structure away: 252 spine files, a contents page
// with one entry in it, no headings, and no ids but Calibre's page breaks. What is left is the book's own
// habit of putting a chapter number alone in a paragraph, I to XXIII. Without this the whole novel is one
// chapter of 1.1 MB.
func TestDegenerateContentsSplitsOnNumerals(t *testing.T) {
	body := `<p>Front matter about the house.</p>
<p>I</p><p>Once there was a film.</p>
<p>II</p><p>Zampano writes on the wall.</p>
<p>XXXXX</p><p>The book's own mistake, and not a chapter.</p>
<p>III</p><p>Johnny goes back to the tattoo parlour.</p>`
	nav := `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops">
<body><nav epub:type="toc"><ol><li><a href="body.xhtml">Unnamed</a></li></ol></nav></body></html>`

	book, err := ReadEPUB(buildManyFilesBook(t, body, nav))
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}
	if book.Stats.Numerals != 3 {
		t.Fatalf("numerals found = %d, want 3 (XXXXX is not a numeral)", book.Stats.Numerals)
	}
	want := []string{"Front matter", "I", "II", "III"}
	if len(book.Chapters) != len(want) {
		t.Fatalf("got %d chapters, want %d: %+v", len(book.Chapters), len(want), book.Chapters)
	}
	for i, w := range want {
		if i == 0 {
			continue // the front matter is numbered, not named
		}
		if book.Chapters[i].Title != w {
			t.Errorf("chapter %d title = %q, want %q", i, book.Chapters[i].Title, w)
		}
	}
	if !strings.Contains(book.Chapters[1].Text, "Once there was a film") {
		t.Errorf("chapter I lost its text: %q", book.Chapters[1].Text)
	}
	if strings.Contains(book.Chapters[1].Text, "Zampano writes") {
		t.Error("chapter I swallowed chapter II")
	}
	if !strings.Contains(book.Chapters[2].Text, "The book's own mistake") {
		t.Errorf("XXXXX's paragraph was dropped rather than joined: %q", book.Chapters[2].Text)
	}
}

// romanValue is the guard that keeps near-misses out. The sequence has to start at I and count up, so
// page numbers and stray numerals never start a chapter.
func TestRomanValue(t *testing.T) {
	for s, want := range map[string]int{
		"I": 1, "II": 2, "IV": 4, "IX": 9, "XIV": 14, "XXIII": 23, "XL": 40, "MCMXCIV": 1994,
	} {
		if got, ok := romanValue(s); !ok || got != want {
			t.Errorf("romanValue(%q) = %d, %v; want %d, true", s, got, ok, want)
		}
	}
	for _, s := range []string{"", "XXXXX", "IIII", "VV", "IC", "hello", "I I", "XVII.", "12"} {
		if got, ok := romanValue(s); ok {
			t.Errorf("romanValue(%q) accepted it as %d", s, got)
		}
	}
	if got := numeralMarkers([]segment{{text: "I"}, {text: "page 7"}, {text: "II"}, {text: "IV"}}, 1); len(got) != 2 {
		t.Errorf("markers = %+v, want I and II only (IV is out of order)", got)
	}
}

// An unnamed chapter is numbered against every title in the book, because the collision that matters is
// with a chapter further down the spine.
func TestUnnamedChaptersAreNumberedAroundRealTitles(t *testing.T) {
	chapters := []Chapter{
		{Title: "", Text: "front matter"},
		{Title: "Chapter 1", Text: "the real one"},
		{Title: "", Text: "back matter"},
	}
	numberUnnamed(chapters)
	if chapters[0].Title != "Chapter 2" {
		t.Errorf("front matter = %q, want Chapter 2", chapters[0].Title)
	}
	if chapters[2].Title != "Chapter 3" {
		t.Errorf("back matter = %q, want Chapter 3", chapters[2].Title)
	}
}

// buildManyFilesBook is a book of many spine files with a one-entry contents page: the shape that makes
// the numeral rule apply.
func buildManyFilesBook(t *testing.T, body, nav string) []byte {
	t.Helper()
	opf := `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="bookid">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title>Degenerate</dc:title>
    <dc:creator>Example Author</dc:creator>
    <dc:identifier id="bookid">urn:uuid:5</dc:identifier>
  </metadata>
  <manifest>
    <item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>
    <item id="b1" href="b1.xhtml" media-type="application/xhtml+xml"/>
    <item id="b2" href="b2.xhtml" media-type="application/xhtml+xml"/>
    <item id="b3" href="b3.xhtml" media-type="application/xhtml+xml"/>
    <item id="b4" href="b4.xhtml" media-type="application/xhtml+xml"/>
    <item id="b5" href="b5.xhtml" media-type="application/xhtml+xml"/>
  </manifest>
  <spine toc="ncx">
    <itemref idref="b1"/><itemref idref="b2"/><itemref idref="b3"/>
    <itemref idref="b4"/><itemref idref="b5"/>
  </spine>
</package>`
	ncx := `<?xml version="1.0" encoding="utf-8"?>
<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/"><navMap>
  <navPoint><navLabel><text>Whole Book</text></navLabel><content src="b1.xhtml"/></navPoint>
</navMap></ncx>`
	container := `<?xml version="1.0" encoding="utf-8"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`
	html := func(inner string) string {
		return `<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml"><head><title>unnamed</title></head><body>` + inner + `</body></html>`
	}
	_ = nav
	return zipOf(t, map[string]string{
		"mimetype":               "application/epub+zip",
		"META-INF/container.xml": container,
		"OEBPS/content.opf":      opf,
		"OEBPS/toc.ncx":          ncx,
		"OEBPS/b1.xhtml":         html(body),
		"OEBPS/b2.xhtml":         html(`<p>Middle of the book, no numeral.</p>`),
		"OEBPS/b3.xhtml":         html(`<p>More of the same file.</p>`),
		"OEBPS/b4.xhtml":         html(`<p>Still no numeral here.</p>`),
		"OEBPS/b5.xhtml":         html(`<p>The last page.</p>`),
	})
}

// labelFromPath is the last resort before a chapter is numbered, so it has to refuse the shapes the
// <title> check already refuses, and it has to be rune-safe: resolve() percent-decodes hrefs, so a
// non-ASCII stem arrives as one.
func TestLabelFromPath(t *testing.T) {
	for href, want := range map[string]string{
		"OEBPS/01_Cover.xhtml":                "Cover",
		"OEBPS/copyright.html":                "Copyright",
		"OEBPS/titlepage.xhtml":               "Titlepage",
		"OEBPS/éloge.xhtml":                   "Éloge",
		"OEBPS/88_Acknowledgements.xhtml":     "Acknowledgements",
		"text/part0000_split_013.html":        "",
		"OEBPS/index_split_007.xhtml":         "",
		"OEBPS/zk_book1_11ft_REFLOW3_2.xhtml": "",
		"OEBPS/unnamed.xhtml":                 "",
		"OEBPS/004.xhtml":                     "",
	} {
		if got := labelFromPath(href); got != want {
			t.Errorf("labelFromPath(%q) = %q, want %q", href, got, want)
		}
	}
	if got := labelFromPath("OEBPS/éloge.xhtml"); !utf8.ValidString(got) {
		t.Errorf("labelFromPath produced invalid UTF-8: %q", got)
	}
}

// A book with no contents page at all is not degenerate: its headings are the structure, and they have to
// keep making chapters. Five headed files with no nav must stay five chapters, not become one.
func TestNoContentsButHeadingsKeepsChapters(t *testing.T) {
	book, err := ReadEPUB(buildHeadedBook(t))
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}
	if book.Stats.Numerals != 0 {
		t.Errorf("numerals = %d, want 0", book.Stats.Numerals)
	}
	if len(book.Chapters) < 5 {
		t.Fatalf("got %d chapters, want at least 5 (one per file): %+v", len(book.Chapters), book.Chapters)
	}
	if book.Chapters[0].Title != "Chapter 1" {
		t.Errorf("first title = %q", book.Chapters[0].Title)
	}
}

// A lone lower-case roman numeral is a page number, not a chapter number.
func TestLowercaseRomanDoesNotStartAChapter(t *testing.T) {
	if _, ok := romanValue("i"); ok {
		t.Error("romanValue accepted a lower-case numeral")
	}
	body := `<p>Front matter.</p><p>i</p><p>A page number.</p><p>I</p><p>The real chapter.</p>`
	book, err := ReadEPUB(buildManyFilesBook(t, body, "one entry"))
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}
	if book.Stats.Numerals != 1 {
		t.Errorf("numerals = %d, want 1 (only the upper-case I)", book.Stats.Numerals)
	}
}

// buildHeadedBook is five spine files, each with its own <h1>, and no contents page at all.
func buildHeadedBook(t *testing.T) []byte {
	t.Helper()
	opf := `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="bookid">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title>Headed</dc:title>
    <dc:creator>Example Author</dc:creator>
    <dc:identifier id="bookid">urn:uuid:6</dc:identifier>
  </metadata>
  <manifest>
    <item id="b1" href="b1.xhtml" media-type="application/xhtml+xml"/>
    <item id="b2" href="b2.xhtml" media-type="application/xhtml+xml"/>
    <item id="b3" href="b3.xhtml" media-type="application/xhtml+xml"/>
    <item id="b4" href="b4.xhtml" media-type="application/xhtml+xml"/>
    <item id="b5" href="b5.xhtml" media-type="application/xhtml+xml"/>
  </manifest>
  <spine>
    <itemref idref="b1"/><itemref idref="b2"/><itemref idref="b3"/>
    <itemref idref="b4"/><itemref idref="b5"/>
  </spine>
</package>`
	container := `<?xml version="1.0" encoding="utf-8"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`
	files := map[string]string{
		"mimetype":               "application/epub+zip",
		"META-INF/container.xml": container,
		"OEBPS/content.opf":      opf,
	}
	for i := 1; i <= 5; i++ {
		inner := fmt.Sprintf(`<h1>Chapter %d</h1><p>Text of chapter %d.</p>`, i, i)
		files[fmt.Sprintf("OEBPS/b%d.xhtml", i)] = `<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml"><head><title>unnamed</title></head><body>` + inner + `</body></html>`
	}
	return zipOf(t, files)
}

// A degenerate book's one contents entry may point at an anchor inside a middle file rather than at a
// file. Folding on "no file-level name" alone loses it: the entry never fires and every file joins the
// first chapter.
func TestDegenerateBookKeepsItsAnchoredEntry(t *testing.T) {
	book, err := ReadEPUB(buildAnchoredDegenerateBook(t))
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}
	if book.Stats.AnchorsHit != 1 {
		t.Errorf("anchors hit = %d, want 1: the book's only contents entry", book.Stats.AnchorsHit)
	}
	if len(book.Chapters) < 2 {
		t.Fatalf("got %d chapters, want at least 2: %+v", len(book.Chapters), book.Chapters)
	}
	found := false
	for _, ch := range book.Chapters {
		if ch.Title == "The Named One" {
			found = true
			if !strings.Contains(ch.Text, "named chapter") {
				t.Errorf("named chapter text = %q", ch.Text)
			}
		}
	}
	if !found {
		t.Errorf("the contents entry's title is not a chapter: %+v", book.Chapters)
	}
}

// buildAnchoredDegenerateBook is five heading-less spine files whose only contents entry is an anchor
// inside the second one.
func buildAnchoredDegenerateBook(t *testing.T) []byte {
	t.Helper()
	opf := `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="bookid">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title>Anchored</dc:title>
    <dc:creator>Example Author</dc:creator>
    <dc:identifier id="bookid">urn:uuid:7</dc:identifier>
  </metadata>
  <manifest>
    <item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>
    <item id="b1" href="b1.xhtml" media-type="application/xhtml+xml"/>
    <item id="b2" href="b2.xhtml" media-type="application/xhtml+xml"/>
    <item id="b3" href="b3.xhtml" media-type="application/xhtml+xml"/>
    <item id="b4" href="b4.xhtml" media-type="application/xhtml+xml"/>
    <item id="b5" href="b5.xhtml" media-type="application/xhtml+xml"/>
  </manifest>
  <spine toc="ncx">
    <itemref idref="b1"/><itemref idref="b2"/><itemref idref="b3"/>
    <itemref idref="b4"/><itemref idref="b5"/>
  </spine>
</package>`
	ncx := `<?xml version="1.0" encoding="utf-8"?>
<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/"><navMap>
  <navPoint><navLabel><text>The Named One</text></navLabel><content src="b2.xhtml#c2"/></navPoint>
</navMap></ncx>`
	container := `<?xml version="1.0" encoding="utf-8"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`
	html := func(inner string) string {
		return `<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml"><head><title>unnamed</title></head><body>` + inner + `</body></html>`
	}
	return zipOf(t, map[string]string{
		"mimetype":               "application/epub+zip",
		"META-INF/container.xml": container,
		"OEBPS/content.opf":      opf,
		"OEBPS/toc.ncx":          ncx,
		"OEBPS/b1.xhtml":         html(`<p>Front matter with no name.</p>`),
		"OEBPS/b2.xhtml":         html(`<div id="c2"><p>The named chapter begins here.</p></div>`),
		"OEBPS/b3.xhtml":         html(`<p>A continuation.</p>`),
		"OEBPS/b4.xhtml":         html(`<p>Another continuation.</p>`),
		"OEBPS/b5.xhtml":         html(`<p>The last page.</p>`),
	})
}

// The shape a real book arrived in: an NCX that lists the numbered chapters, a second contents page in
// the spine that the NCX does not name, review quotes before the first named chapter, a Prologue the
// contents page forgot, and tales marked with <h1> *inside* a numbered chapter rather than as chapters
// of their own.
//
// Read wrongly, this book opens on its own table of contents, promotes every tale to a top-level
// chapter the contents page does not have, and glues the Prologue onto the Dedication. The contents
// list is the chapter list; everything between two entries belongs to the entry before it.
func TestContentsListIsTheChapterList(t *testing.T) {
	book := buildNCXSpineBook(t, "Hyperion", []spineFile{
		{"cover", "Hyperion", `<div><img src="cover.jpeg" alt=""/></div>`},
		{"toc", "Hyperion", `<p>Table of Contents</p><p><a href="title.xhtml">Title Page</a></p><p><a href="one.xhtml">One</a></p>`},
		{"quotes", "Hyperion", `<p>&#8216;Truly astonishing&#8217; Iain M. Banks</p><p>Washington Post</p>`},
		{"title", "Hyperion", `<p>Hyperion</p><p>DAN SIMMONS</p>`},
		{"dedication", "Hyperion", `<p>This is for Ted</p>`},
		{"prologue", "Hyperion", `<div class="bold"><span>Prologue</span></div><p>The Hegemony Consul sat on the balcony of his ebony spaceship.</p>`},
		{"one", "Hyperion", `<p>One</p><p>The Consul awoke with a headache.</p>`},
		{"priest", "Hyperion", `<h1>THE PRIEST&#8217;S TALE: &#8216;The Man Who Cried God&#8217;</h1><p>&#8216;Sometimes there is a thin line separating orthodox zeal from apostasy,&#8217; said Father Hoyt.</p>`},
		{"soldier", "Hyperion", `<h1>THE SOLDIER&#8217;S TALE: The War Lovers</h1><p>It was during the Battle of Agincourt.</p>`},
		{"two", "Hyperion", `<p>Two</p><p>It had been a warm, rainy day in Keats.</p>`},
		{"epilogue", "Hyperion", `<p>Epilogue</p><p>The Consul awoke to the sound of a balalaika.</p>`},
	}, map[string]string{
		// The contents page names the front and numbered chapters, never the prologue or the tales.
		"title": "Title Page", "dedication": "Dedication", "one": "One",
		"two": "Two", "epilogue": "Epilogue",
	})
	doc, err := ReadEPUB(book)
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}
	want := []string{"Title Page", "Dedication", "Prologue", "One", "Two", "Epilogue"}
	if len(doc.Chapters) != len(want) {
		t.Fatalf("got %d chapters, want %d: %+v", len(doc.Chapters), len(want), doc.Chapters)
	}
	for i, title := range want {
		if doc.Chapters[i].Title != title {
			t.Errorf("chapter %d title = %q, want %q", i, doc.Chapters[i].Title, title)
		}
	}
	if doc.Stats.Skipped != 2 {
		t.Errorf("skipped = %d, want 2 (the second contents page and the review quotes)", doc.Stats.Skipped)
	}
	// The Prologue is its own chapter, with its body, not the tail of the Dedication.
	if got := doc.Chapters[2].Text; !strings.Contains(got, "Hegemony Consul") {
		t.Errorf("Prologue text = %q", got)
	}
	if strings.Contains(doc.Chapters[1].Text, "Hegemony Consul") {
		t.Error("the Dedication swallowed the Prologue")
	}
	// The tale is inside "One", heading and all, and is not a chapter of its own.
	if got := doc.Chapters[3].Text; !strings.Contains(got, "THE PRIEST") || !strings.Contains(got, "thin line") {
		t.Errorf("One lost the tale: %q", got)
	}
	for _, ch := range doc.Chapters {
		if strings.HasPrefix(ch.Title, "THE PRIEST") || strings.HasPrefix(ch.Title, "THE SOLDIER") {
			t.Errorf("a tale became a chapter: %q", ch.Title)
		}
		if strings.Contains(ch.Text, "Table of Contents") {
			t.Errorf("chapter %q carries the contents page", ch.Title)
		}
	}
}

// A contents list that starts after the first chapters is partial, not authoritative. The heading walk
// must keep those chapters, or a real book loses its first three silently. This is the cheap-text-loss
// case the first version of the contents rule got wrong.
func TestPartialContentsListKeepsLeadingChapters(t *testing.T) {
	book := buildNCXSpineBook(t, "A Late List", []spineFile{
		{"cover", "A Late List", `<div><img src="cover.jpeg" alt=""/></div>`},
		{"c1", "A Late List", `<h1>Chapter 1</h1><p>The first chapter.</p>`},
		{"c2", "A Late List", `<h1>Chapter 2</h1><p>The second chapter.</p>`},
		{"c3", "A Late List", `<h1>Chapter 3</h1><p>The third chapter.</p>`},
		{"notes", "A Late List", `<p>Notes on the text.</p>`},
		{"about", "A Late List", `<p>About the author.</p>`},
	}, map[string]string{"notes": "Notes", "about": "About the Author"})

	doc, err := ReadEPUB(book)
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}
	want := []string{"Chapter 1", "Chapter 2", "Chapter 3", "Notes", "About the Author"}
	if len(doc.Chapters) != len(want) {
		t.Fatalf("got %d chapters, want %d: %+v", len(doc.Chapters), len(want), doc.Chapters)
	}
	for i, title := range want {
		if doc.Chapters[i].Title != title {
			t.Errorf("chapter %d title = %q, want %q", i, doc.Chapters[i].Title, title)
		}
	}
	if doc.Stats.Skipped != 0 {
		t.Errorf("skipped = %d, want 0: a headed chapter is not furniture", doc.Stats.Skipped)
	}
}

// A contents list that stops after the title page (here it lists "Contents") is partial too. The
// chapters after it must keep their own boundaries instead of being mulched into the contents chapter.
func TestPartialContentsListKeepsTrailingChapters(t *testing.T) {
	files := []spineFile{
		{"title", "A Short List", `<p>Title Page</p>`},
		{"toc", "A Short List", `<p>Contents</p><p><a href="c1.xhtml">Chapter 1</a></p>`},
	}
	for _, n := range []string{"1", "2", "3", "4", "5"} {
		files = append(files, spineFile{"c" + n, "A Short List", `<h1>Chapter ` + n + `</h1><p>Text of chapter ` + n + `.</p>`})
	}
	book := buildNCXSpineBook(t, "A Short List", files, map[string]string{
		"title": "Title Page", "toc": "Contents",
	})

	doc, err := ReadEPUB(book)
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}
	want := []string{"Title Page", "Contents", "Chapter 1", "Chapter 2", "Chapter 3", "Chapter 4", "Chapter 5"}
	if len(doc.Chapters) != len(want) {
		t.Fatalf("got %d chapters, want %d: %+v", len(doc.Chapters), len(want), doc.Chapters)
	}
	for i, title := range want {
		if doc.Chapters[i].Title != title {
			t.Errorf("chapter %d title = %q, want %q", i, doc.Chapters[i].Title, title)
		}
	}
	if got := doc.Chapters[1].Text; strings.Contains(got, "Text of chapter") {
		t.Errorf("the contents chapter swallowed the book: %q", got)
	}
}

// A partial list that starts late must keep the chapters before it even when their titles are not <h1>.
// headingOf reads only <h1>, so keying the furniture decision on it dropped <h2>-titled chapters and
// their prose with nothing but a counter to show it.
func TestPartialListKeepsChaptersTitledBelowH1(t *testing.T) {
	book := buildNCXSpineBook(t, "An H2 Book", []spineFile{
		{"c1", "An H2 Book", `<h2>Chapter 1</h2><p>The first chapter has a paragraph long enough to be prose, and it must survive.</p>`},
		{"c2", "An H2 Book", `<h2>Chapter 2</h2><p>The second chapter also has prose, and it must survive the partial list.</p>`},
		{"notes", "An H2 Book", `<p>Notes on the text.</p>`},
	}, map[string]string{"notes": "Notes"})

	doc, err := ReadEPUB(book)
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}
	if doc.Stats.Skipped != 0 {
		t.Errorf("skipped = %d, want 0: a headed chapter is not furniture", doc.Stats.Skipped)
	}
	if len(doc.Chapters) != 3 {
		t.Fatalf("got %d chapters, want 3 (two chapters and Notes): %+v", len(doc.Chapters), doc.Chapters)
	}
	if got := doc.Chapters[0].Text; !strings.Contains(got, "Chapter 1") || !strings.Contains(got, "must survive") {
		t.Errorf("chapter one lost its text: %q", got)
	}
	if got := doc.Chapters[1].Text; !strings.Contains(got, "Chapter 2") || !strings.Contains(got, "must survive the partial list") {
		t.Errorf("chapter two lost its text: %q", got)
	}
	if strings.Contains(doc.Chapters[0].Text, "second chapter") {
		t.Error("the two chapters were mulched into one")
	}
}

// Furniture before the first named chapter is decided from the content, not the tag: a contents page
// headed <h1>Contents</h1> is dropped, where the old heading test kept it and the book opened on it.
func TestFurnitureBeforeTheListIsDroppedByContent(t *testing.T) {
	book := buildNCXSpineBook(t, "A Contents Page", []spineFile{
		{"cover", "A Contents Page", `<div><img src="cover.jpeg" alt=""/></div>`},
		{"toc", "A Contents Page", `<h1>Contents</h1><p><a href="c1.xhtml">Chapter 1</a></p><p><a href="c2.xhtml">Chapter 2</a></p>`},
		{"quotes", "A Contents Page", `<p>&#8216;A blurb long enough to read like prose, with a full sentence and an attribution, so length alone would keep it, and the book would open here instead of at chapter one.&#8217; A Newspaper</p>`},
		{"inlinetoc", "A Contents Page", `<div><a href="c1.xhtml">Chapter 1</a> <a href="c2.xhtml">Chapter 2</a> <a href="c3.xhtml">Chapter 3</a> <a href="c4.xhtml">Chapter 4</a></div>`},
		{"c1", "A Contents Page", `<h1>Chapter 1</h1><p>Text of chapter one.</p>`},
		{"c2", "A Contents Page", `<h1>Chapter 2</h1><p>Text of chapter two.</p>`},
	}, map[string]string{"c1": "Chapter 1", "c2": "Chapter 2"})

	doc, err := ReadEPUB(book)
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}
	want := []string{"Chapter 1", "Chapter 2"}
	if len(doc.Chapters) != len(want) {
		t.Fatalf("got %d chapters, want %d: %+v", len(doc.Chapters), len(want), doc.Chapters)
	}
	for i, title := range want {
		if doc.Chapters[i].Title != title {
			t.Errorf("chapter %d title = %q, want %q", i, doc.Chapters[i].Title, title)
		}
	}
	if doc.Stats.Skipped != 3 {
		t.Errorf("skipped = %d, want 3 (two contents pages and the long blurb; the cover has no text)", doc.Stats.Skipped)
	}
	for _, ch := range doc.Chapters {
		if strings.Contains(ch.Text, "Contents") {
			t.Errorf("chapter %q carries the contents page", ch.Title)
		}
	}
}

// A dialogue-heavy chapter before a late list must not be mistaken for a page of blurbs. Quote and label
// density alone called this furniture; the dialogue tags and the narrative sentence say it is prose, so it
// stays. This is the data-loss shape the density test missed.
func TestUnheadedDialogueBeforeALateListIsKept(t *testing.T) {
	book := buildNCXSpineBook(t, "A Dialogue Book", []spineFile{
		{"dialog", "A Dialogue Book", `<p>&#8216;Where are you going?&#8217; she asked.</p>
<p>&#8216;Out,&#8217; he said. &#8216;The rain has stopped.&#8217;</p>
<p>She watched him pull on his coat.</p>
<p>&#8216;Don&#8217;t wait up.&#8217;</p>
<p>&#8216;I won&#8217;t,&#8217; she said, and turned back to the window.</p>`},
		{"notes", "A Dialogue Book", `<p>Notes on the text.</p>`},
	}, map[string]string{"notes": "Notes"})

	doc, err := ReadEPUB(book)
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}
	if doc.Stats.Skipped != 0 {
		t.Errorf("skipped = %d, want 0: dialogue is prose, not furniture", doc.Stats.Skipped)
	}
	if len(doc.Chapters) != 2 {
		t.Fatalf("got %d chapters, want 2 (the dialogue and Notes): %+v", len(doc.Chapters), doc.Chapters)
	}
	if got := doc.Chapters[0].Text; !strings.Contains(got, "Where are you going") || !strings.Contains(got, "pull on his coat") {
		t.Errorf("the dialogue chapter was lost: %q", got)
	}
}

// A praise page that attributes its blurbs with "says the ..." is still furniture. A speech verb anywhere
// used to keep it, so the book opened on its review quotes.
func TestPraiseWithSaysIsDropped(t *testing.T) {
	book := buildNCXSpineBook(t, "A Praise Book", []spineFile{
		{"praise", "A Praise Book", `<p>&#8216;A triumph of the imagination, and the finest novel of the year.&#8217; says the New York Times Book Review</p>
<p>&#8216;Unforgettable.&#8217; says the Boston Globe</p>`},
		{"c1", "A Praise Book", `<h1>Chapter 1</h1><p>The book begins here.</p>`},
	}, map[string]string{"c1": "Chapter 1"})

	doc, err := ReadEPUB(book)
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}
	if len(doc.Chapters) != 1 || doc.Chapters[0].Title != "Chapter 1" {
		t.Fatalf("chapters = %+v, want just Chapter 1", doc.Chapters)
	}
	if doc.Stats.Skipped != 1 {
		t.Errorf("skipped = %d, want 1 (the praise page)", doc.Stats.Skipped)
	}
	if strings.Contains(doc.Chapters[0].Text, "triumph") {
		t.Error("the praise page leaked into the chapter")
	}
}

// Bare quotations are tagless dialogue, not blurbs: a praise page carries attributions, dialogue does not.
// Dropping this page loses a real chapter's text.
func TestTaglessDialogueBeforeALateListIsKept(t *testing.T) {
	book := buildNCXSpineBook(t, "Tagless", []spineFile{
		{"dialog", "Tagless", `<p>&#8216;Where are you going?&#8217;</p><p>&#8216;Out.&#8217;</p>
<p>&#8216;When will you be back?&#8217;</p><p>&#8216;Later.&#8217;</p>`},
		{"notes", "Tagless", `<p>Notes on the text.</p>`},
	}, map[string]string{"notes": "Notes"})

	doc, err := ReadEPUB(book)
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}
	if doc.Stats.Skipped != 0 {
		t.Errorf("skipped = %d, want 0: tagless dialogue is prose", doc.Stats.Skipped)
	}
	if len(doc.Chapters) != 2 {
		t.Fatalf("got %d chapters, want 2: %+v", len(doc.Chapters), doc.Chapters)
	}
	if got := doc.Chapters[0].Text; !strings.Contains(got, "When will you be back") {
		t.Errorf("the tagless dialogue was lost: %q", got)
	}
}

// Short verse lines look like labels (short, no sentence punctuation), but a label list names itself. A poem
// has no such heading, so it is kept.
func TestShortVerseBeforeALateListIsKept(t *testing.T) {
	book := buildNCXSpineBook(t, "Verse", []spineFile{
		{"verse", "Verse", `<p>The sea is calm tonight</p><p>The tide is full, the moon lies fair</p><p>Upon the straits</p>`},
		{"notes", "Verse", `<p>Notes on the text.</p>`},
	}, map[string]string{"notes": "Notes"})

	doc, err := ReadEPUB(book)
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}
	if doc.Stats.Skipped != 0 {
		t.Errorf("skipped = %d, want 0: verse is not a series list", doc.Stats.Skipped)
	}
	if len(doc.Chapters) != 2 {
		t.Fatalf("got %d chapters, want 2: %+v", len(doc.Chapters), doc.Chapters)
	}
	if got := doc.Chapters[0].Text; !strings.Contains(got, "moon lies fair") {
		t.Errorf("the verse was lost: %q", got)
	}
}

// Dialogue whose tags put the speech verb first and drop the final stop is still dialogue. A speech verb
// leads a tag, not a publication credit, so these lines are not blurbs and the page is kept.
func TestVerbFirstDialogueBeforeALateListIsKept(t *testing.T) {
	book := buildNCXSpineBook(t, "Verb First", []spineFile{
		{"dialog", "Verb First", `<p>&#8216;Where are you going?&#8217; asked Jane</p>
<p>&#8216;Out,&#8217; said the man</p>
<p>&#8216;When will you be back?&#8217; asked the child</p>
<p>&#8216;Later,&#8217; replied the stranger</p>`},
		{"notes", "Verb First", `<p>Notes on the text.</p>`},
	}, map[string]string{"notes": "Notes"})

	doc, err := ReadEPUB(book)
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}
	if doc.Stats.Skipped != 0 {
		t.Errorf("skipped = %d, want 0: a speech verb leads a dialogue tag", doc.Stats.Skipped)
	}
	if len(doc.Chapters) != 2 {
		t.Fatalf("got %d chapters, want 2: %+v", len(doc.Chapters), doc.Chapters)
	}
	if got := doc.Chapters[0].Text; !strings.Contains(got, "When will you be back") {
		t.Errorf("the dialogue was lost: %q", got)
	}
}

// Named publications are credits too: the plural and the magazine names must match, or the book still
// opens on its review quotes.
func TestPraiseCreditedToNamedPublicationsIsDropped(t *testing.T) {
	book := buildNCXSpineBook(t, "Named Credits", []spineFile{
		{"praise", "Named Credits", `<p>&#8216;A triumph.&#8217; &#8212; Kirkus Reviews</p><p>&#8216;Unforgettable.&#8217; &#8212; Time</p><p>&#8216;A masterpiece.&#8217; &#8212; The New Yorker</p>`},
		{"c1", "Named Credits", `<h1>Chapter 1</h1><p>The book begins here.</p>`},
	}, map[string]string{"c1": "Chapter 1"})

	doc, err := ReadEPUB(book)
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}
	if len(doc.Chapters) != 1 || doc.Chapters[0].Title != "Chapter 1" {
		t.Fatalf("chapters = %+v, want just Chapter 1", doc.Chapters)
	}
	if doc.Stats.Skipped != 1 {
		t.Errorf("skipped = %d, want 1 (the praise page)", doc.Stats.Skipped)
	}
}

// A publication word inside a dialogue tag does not make it a credit. The leading token decides: a pronoun
// or a speech verb with a person for a subject is a tag, and the quoted body is never scanned.
func TestDialogueMentioningAPublicationIsKept(t *testing.T) {
	// The first line is the one that exercises the quoted-body branch: the publication word is inside the
	// quotation and the tag is pronoun-led, so the page must be rejected as praise at that segment.
	book := buildNCXSpineBook(t, "Reading the Times", []spineFile{
		{"dialog", "Reading the Times", `<p>&#8216;Any news?&#8217; she asked</p><p>&#8216;I did,&#8217; she said, reading the Times</p>`},
		{"notes", "Reading the Times", `<p>Notes on the text.</p>`},
	}, map[string]string{"notes": "Notes"})

	doc, err := ReadEPUB(book)
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}
	if doc.Stats.Skipped != 0 {
		t.Errorf("skipped = %d, want 0: a publication in the tag does not make it a credit", doc.Stats.Skipped)
	}
	if len(doc.Chapters) != 2 {
		t.Fatalf("got %d chapters, want 2: %+v", len(doc.Chapters), doc.Chapters)
	}
	if got := doc.Chapters[0].Text; !strings.Contains(got, "reading the Times") {
		t.Errorf("the dialogue was lost: %q", got)
	}
}

// A verb-led tag whose subject is a person is a tag, even when a later comma clause names a publication
// or a publication-like common word. The subject ends at the comma, so "said the man, checking the time"
// is not a credit to Time.
func TestTagWithACommaClauseIsKept(t *testing.T) {
	book := buildNCXSpineBook(t, "Checking the Time", []spineFile{
		{"dialog", "Checking the Time", `<p>&#8216;Fine,&#8217; said the man, checking the time</p>
<p>&#8216;Ready?&#8217; said the captain, crossing the Atlantic</p>
<p>&#8216;I saw it,&#8217; said she, reading the Times</p>
<p>&#8216;Ready,&#8217; asked the man, wired on coffee</p>
<p>&#8216;Fine,&#8217; John said, checking the time</p>
<p>&#8216;Ready?&#8217; Mary said, wired on coffee</p>`},
		{"notes", "Checking the Time", `<p>Notes on the text.</p>`},
	}, map[string]string{"notes": "Notes"})

	doc, err := ReadEPUB(book)
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}
	if doc.Stats.Skipped != 0 {
		t.Errorf("skipped = %d, want 0: a person is the subject of these tags", doc.Stats.Skipped)
	}
	if len(doc.Chapters) != 2 {
		t.Fatalf("got %d chapters, want 2: %+v", len(doc.Chapters), doc.Chapters)
	}
	if got := doc.Chapters[0].Text; !strings.Contains(got, "checking the time") {
		t.Errorf("the dialogue was lost: %q", got)
	}
}

// spineFile is one document in the NCX fixture below.
type spineFile struct {
	id    string
	title string
	body  string
}

// buildNCXSpineBook writes a multi-file epub whose chapter list is an NCX, naming exactly the files in
// named (keyed by id). The files not in named are the ones the walk has to decide about.
func buildNCXSpineBook(t *testing.T, bookTitle string, files []spineFile, named map[string]string) []byte {
	t.Helper()

	var manifest, spine, navPoints strings.Builder
	for _, f := range files {
		name := f.id + ".xhtml"
		manifest.WriteString(`<item id="` + f.id + `" href="` + name + `" media-type="application/xhtml+xml"/>`)
		spine.WriteString(`<itemref idref="` + f.id + `"/>`)
		if title, ok := named[f.id]; ok {
			navPoints.WriteString(`<navPoint><navLabel><text>` + title + `</text></navLabel><content src="` + name + `"/></navPoint>`)
		}
	}
	opf := `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="2.0" unique-identifier="bookid">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title>` + bookTitle + `</dc:title><dc:creator>Example Author</dc:creator>
    <dc:identifier id="bookid">urn:uuid:8</dc:identifier>
  </metadata>
  <manifest>` + manifest.String() + `<item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/></manifest>
  <spine toc="ncx">` + spine.String() + `</spine>
</package>`
	container := `<?xml version="1.0" encoding="utf-8"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`
	ncx := `<?xml version="1.0" encoding="utf-8"?>
<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/"><navMap>` + navPoints.String() + `</navMap></ncx>`

	out := map[string]string{
		"mimetype":               "application/epub+zip",
		"META-INF/container.xml": container,
		"OEBPS/content.opf":      opf,
		"OEBPS/toc.ncx":          ncx,
	}
	for _, f := range files {
		out["OEBPS/"+f.id+".xhtml"] = `<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml"><head><title>` + f.title + `</title></head><body>` + f.body + `</body></html>`
	}
	return zipOf(t, out)
}
