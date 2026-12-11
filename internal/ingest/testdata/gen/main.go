// Command gen writes the epub fixtures in this directory.
//
// The fixtures are committed as files so a failure can be opened in any epub tool, and this generator is
// committed beside them so the bytes have a readable origin: regenerate with
//
//	go generate ./internal/ingest
//
// Every book here is a few hundred bytes of string literals. Each one exists because a real book in the
// 2026-12-11 corpus taught the reader something it could not do before, and the filename says what.
package main

import (
	"archive/zip"
	"bytes"
	"log"
	"os"
	"path/filepath"
	"sort"
)

const containerXML = `<?xml version="1.0" encoding="utf-8"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`

func main() {
	books := []struct {
		name  string
		files map[string]string
	}{
		{"two-ids-one-boundary.epub", twoIDs()},
		{"calibre-splits.epub", calibreSplits()},
		{"title-page-same-name.epub", titlePageSameName()},
		{"degenerate-numerals.epub", degenerateNumerals()},
		{"ncx-only.epub", ncxOnly()},
		{"no-contents-headed.epub", noContentsHeaded()},
		{"windows-1252-chapter.epub", windows1252()},
		{"hostile-archive.epub", hostileArchive()},
	}
	if err := os.MkdirAll("testdata/books", 0o755); err != nil {
		log.Fatal(err)
	}
	for _, b := range books {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		// Sorted, and mimetype first and stored: an epub is a zip whose first entry is the mimetype, uncompressed,
		// so a tool that opens the fixture finds a book. Sorted order is also what makes regenerating a no-op
		// diff rather than a new hash every run.
		names := make([]string, 0, len(b.files))
		for name := range b.files {
			if name != "mimetype" {
				names = append(names, name)
			}
		}
		sort.Strings(names)
		if body, ok := b.files["mimetype"]; ok {
			w, err := zw.CreateHeader(&zip.FileHeader{Name: "mimetype", Method: zip.Store})
			if err != nil {
				log.Fatal(err)
			}
			if _, err := w.Write([]byte(body)); err != nil {
				log.Fatal(err)
			}
		}
		for _, name := range names {
			w, err := zw.Create(name)
			if err != nil {
				log.Fatal(err)
			}
			if _, err := w.Write([]byte(b.files[name])); err != nil {
				log.Fatal(err)
			}
		}
		if err := zw.Close(); err != nil {
			log.Fatal(err)
		}
		path := filepath.Join("testdata", "books", b.name)
		if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
			log.Fatal(err)
		}
		log.Printf("wrote %s (%d bytes)", path, buf.Len())
	}
}

func xhtml(title, body string) string {
	return `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml"><head><title>` + title + `</title></head>
<body>` + body + `</body></html>`
}

func opf(manifest, spine string) string { // spine is the whole <spine> element
	return `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="bookid">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title>Fixture</dc:title><dc:creator>Nobody</dc:creator><dc:identifier id="bookid">urn:uuid:fixture</dc:identifier>
  </metadata>
  <manifest>` + manifest + `</manifest>
  ` + spine + `
</package>`
}

func nav(links string) string {
	return `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops">
<head><title>Contents</title></head>
<body><nav epub:type="toc"><ol>` + links + `</ol></nav></body></html>`
}

func base(manifest, spine, navDoc string, bodies map[string]string) map[string]string {
	files := map[string]string{
		"mimetype":               "application/epub+zip",
		"META-INF/container.xml": containerXML,
		"OEBPS/content.opf":      opf(manifest, spine),
	}
	if navDoc != "" {
		files["OEBPS/nav.xhtml"] = navDoc
	}
	for name, body := range bodies {
		files["OEBPS/"+name] = body
	}
	return files
}

// One chapter boundary, two ids, and the contents page names the second: Project Gutenberg's epubmaker writes
// <a id="link2HCH…"> then <h2 id="pgepubid…">, and keeping the first id loses the entry entirely.
func twoIDs() map[string]string {
	body := `<div id="pgepubid00012"><h2>CHAPTER 8. The Pulpit.</h2><p>I had not been seated long.</p></div>
<p><a id="link2HCH0009"><!--  H2 anchor --> </a></p>
<div style="height: 4em;"><br/><br/></div>
<h2 id="pgepubid00013">CHAPTER 9. The Sermon.</h2>
<p>Father Mapple rose.</p>`
	links := `<li><a href="body.xhtml#pgepubid00012">CHAPTER 8. The Pulpit.</a></li><li><a href="body.xhtml#pgepubid00013">CHAPTER 9. The Sermon.</a></li>`
	return base(
		`<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/><item id="body" href="body.xhtml" media-type="application/xhtml+xml"/>`,
		`<spine><itemref idref="body"/></spine>`,
		nav(links),
		map[string]string{"body.xhtml": xhtml("Two ids", body)},
	)
}

// Calibre cuts a book into part0000_split_NNN.html, gives every piece the same junk <title>, and gives the
// pieces no headings. A piece the contents never names is a continuation of the chapter before it.
func calibreSplits() map[string]string {
	files := base(
		`<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/><item id="b1" href="text/part0000_split_000.html" media-type="application/xhtml+xml"/><item id="b2" href="text/part0000_split_001.html" media-type="application/xhtml+xml"/><item id="b3" href="text/part0000_split_002.html" media-type="application/xhtml+xml"/>`,
		`<spine><itemref idref="b1"/><itemref idref="b2"/><itemref idref="b3"/></spine>`,
		nav(`<li><a href="text/part0000_split_000.html">The Only Chapter</a></li>`),
		map[string]string{
			"text/part0000_split_000.html": xhtml("zk_book1_11ft_REFLOW3_2FINAL1_5", `<p>The chapter starts here.</p>`),
			"text/part0000_split_001.html": xhtml("zk_book1_11ft_REFLOW3_2FINAL1_5", `<p>and carries on.</p>`),
			"text/part0000_split_002.html": xhtml("zk_book1_11ft_REFLOW3_2FINAL1_5", `<p>And ends here.</p>`),
		},
	)
	return files
}

// The title page is headed with the chapter's own words, so it must not become a second chapter called
// "Chapter 1". Four books in the corpus did exactly that.
func titlePageSameName() map[string]string {
	body := `<h1>CHAPTER ONE</h1>
<div id="ch1"><h2>CHAPTER ONE</h2><p>The chapter itself.</p></div>
<div id="ch2"><h2>CHAPTER TWO</h2><p>The next one.</p></div>`
	links := `<li><a href="body.xhtml#ch1">CHAPTER ONE</a></li><li><a href="body.xhtml#ch2">CHAPTER TWO</a></li>`
	return base(
		`<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/><item id="body" href="body.xhtml" media-type="application/xhtml+xml"/>`,
		`<spine><itemref idref="body"/></spine>`,
		nav(links),
		map[string]string{"body.xhtml": xhtml("CHAPTER ONE", body)},
	)
}

// A contents page with one entry over five files, and the book's chapter numbers alone in paragraphs. The
// XXXXX between II and III is the book's own typo and must not become a chapter. House of Leaves is this.
func degenerateNumerals() map[string]string {
	files := base(
		`<item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/><item id="b1" href="b1.xhtml" media-type="application/xhtml+xml"/><item id="b2" href="b2.xhtml" media-type="application/xhtml+xml"/><item id="b3" href="b3.xhtml" media-type="application/xhtml+xml"/><item id="b4" href="b4.xhtml" media-type="application/xhtml+xml"/>`,
		`<spine toc="ncx"><itemref idref="b1"/><itemref idref="b2"/><itemref idref="b3"/><itemref idref="b4"/></spine>`,
		"",
		map[string]string{
			"toc.ncx":  `<?xml version="1.0" encoding="utf-8"?><ncx xmlns="http://www.daisy.org/z3986/2005/ncx/"><navMap><navPoint><navLabel><text>Whole Book</text></navLabel><content src="b1.xhtml"/></navPoint></navMap></ncx>`,
			"b1.xhtml": xhtml("unnamed", `<p>Front matter about the house.</p><p>I</p><p>Once there was a film.</p>`),
			"b2.xhtml": xhtml("unnamed", `<p>II</p><p>Zampano writes on the wall.</p>`),
			"b3.xhtml": xhtml("unnamed", `<p>XXXXX</p><p>The book's own mistake.</p><p>III</p><p>Johnny goes back.</p>`),
			"b4.xhtml": xhtml("unnamed", `<p>A continuation with no numeral of its own.</p>`),
		},
	)
	return files
}

// An epub 2 book: no nav document, chapters in an NCX, and one nested point that names an anchor the body does
// not have. The missing anchor must not block the entries after it.
func ncxOnly() map[string]string {
	files := base(
		`<item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/><item id="body" href="body.xhtml" media-type="application/xhtml+xml"/>`,
		`<spine toc="ncx"><itemref idref="body"/></spine>`,
		"",
		map[string]string{
			"toc.ncx": `<?xml version="1.0" encoding="utf-8"?><ncx xmlns="http://www.daisy.org/z3986/2005/ncx/"><navMap>
  <navPoint><navLabel><text>One</text></navLabel><content src="body.xhtml#ch1"/>
    <navPoint><navLabel><text>One, part one</text></navLabel><content src="body.xhtml#missing"/></navPoint>
  </navPoint>
  <navPoint><navLabel><text>Two</text></navLabel><content src="body.xhtml#ch2"/></navPoint>
  <navPoint><navLabel><text>Three</text></navLabel><content src="body.xhtml#ch3"/></navPoint>
</navMap></ncx>`,
			"body.xhtml": xhtml("Older Book", `<div id="ch1"><h2>One</h2><p>First.</p></div><div id="ch2"><h2>Two</h2><p>Second.</p></div><div id="ch3"><h2>Three</h2><p>Third.</p></div>`),
		},
	)
	return files
}

// No contents page at all, but every file has its own heading: five chapters, not one.
func noContentsHeaded() map[string]string {
	bodies := map[string]string{}
	manifest := ""
	spine := `<spine>`
	for _, n := range []string{"1", "2", "3", "4", "5"} {
		bodies["b"+n+".xhtml"] = xhtml("unnamed", `<h1>Chapter `+n+`</h1><p>Text of chapter `+n+`.</p>`)
		manifest += `<item id="b` + n + `" href="b` + n + `.xhtml" media-type="application/xhtml+xml"/>`
		spine += `<itemref idref="b` + n + `"/>`
	}
	return base(manifest, spine+"</spine>", "", bodies)
}

// A chapter that says it is iso-8859-1 and carries the bytes a real book uses: 0x93/0x94 curly quotes, 0x96 an
// en dash, 0x92 an apostrophe, 0xE9 an e acute. They must arrive as text, not as C1 control characters.
func windows1252() map[string]string {
	body := "<?xml version=\"1.0\" encoding=\"iso-8859-1\"?>\n<html xmlns=\"http://www.w3.org/1999/xhtml\"><head><meta charset=\"iso-8859-1\"/><title>Latin One</title></head><body><p>He said \x93hello\x94 \x96 it\x92s fine, caf\xe9.</p></body></html>"
	return base(
		`<item id="body" href="body.xhtml" media-type="application/xhtml+xml"/>`,
		`<spine><itemref idref="body"/></spine>`,
		"",
		map[string]string{"body.xhtml": body},
	)
}

// A hostile archive: an entry named with a traversal, and a second with a name the extraction root would leave.
func hostileArchive() map[string]string {
	files := base(
		`<item id="body" href="body.xhtml" media-type="application/xhtml+xml"/>`,
		`<spine><itemref idref="body"/></spine>`,
		"",
		map[string]string{"body.xhtml": xhtml("Hostile", `<p>Nothing here is read.</p>`)},
	)
	files["../../etc/passwd"] = "root:x:0:0"
	return files
}
