package ingest

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"strings"
	"testing"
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
