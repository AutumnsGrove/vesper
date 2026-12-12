package ingest

import (
	"encoding/xml"
	"errors"
	"fmt"
	"path"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

// Stats is what the server logs about a book: which document supplied the chapter list, how many entries it
// had, and how many of those entries actually started a chapter. A book where AnchorsHit is far below
// NavEntries is a book being read wrongly, and nothing else in the system would notice.
type Stats struct {
	NavSource   string // "nav", "ncx" or "spine"
	NavEntries  int
	NavAnchors  int // entries that named an anchor rather than a whole file
	AnchorsHit  int
	SpineFiles  int
	FromNav     int
	FromHeading int
	FromTitle   int
	FromFile    int
	Fallback    int
	Continued   int // front matter and split files folded into the chapter they belong to
	Skipped     int // furniture before the contents list's first chapter, dropped rather than read
	Numerals    int // chapters found by counting numerals, only when the contents is degenerate

	// TitleSource is where a link's document title came from: "og:title", "heading", "title" or "host". Empty
	// for a file or a paste, whose title the caller gave.
	TitleSource string
}

// Q1, part one: the container is XML the standard library reads without complaint.
type containerXML struct {
	Rootfiles []struct {
		FullPath  string `xml:"full-path,attr"`
		MediaType string `xml:"media-type,attr"`
	} `xml:"rootfiles>rootfile"`
}

// Q1, part two: the OPF. Namespace prefixes are irrelevant to encoding/xml's local-name matching, so
// `dc:title` lands on Title and `opf:role` is simply not asked for.
type opfXML struct {
	Metadata struct {
		Titles   []string `xml:"title"`
		Creators []string `xml:"creator"`
	} `xml:"metadata"`
	Manifest struct {
		Items []struct {
			ID         string `xml:"id,attr"`
			Href       string `xml:"href,attr"`
			MediaType  string `xml:"media-type,attr"`
			Properties string `xml:"properties,attr"`
		} `xml:"item"`
	} `xml:"manifest"`
	Spine struct {
		Toc   string `xml:"toc,attr"`
		Items []struct {
			IDRef string `xml:"idref,attr"`
		} `xml:"itemref"`
	} `xml:"spine"`
}

// ReadEPUB is the whole epub answer in one function: container, package, spine, contents, text.
//
// epub is a zip of XHTML, so nothing here needs an epub library. The package documents (container.xml,
// the OPF, the NCX) are well-formed XML and go through encoding/xml. The content documents are not
// XML: they carry named entities and unclosed tags, which is why the tokenizer is golang.org/x/net/html
// and why TestXMLEntityIsWhyNotEncodingXML exists.
func ReadEPUB(data []byte) (Doc, error) {
	g, err := OpenGuarded(data)
	if err != nil {
		return Doc{}, err
	}

	// No container at all is not a book, whatever else the zip holds, so it is the not-a-book refusal rather
	// than a missing entry.
	if !g.Has("META-INF/container.xml") {
		return Doc{}, fmt.Errorf("%w: there is no META-INF/container.xml", ErrNotBook)
	}
	var container containerXML
	if err := unmarshalEntry(g, "META-INF/container.xml", &container); err != nil {
		return Doc{}, notBook(err)
	}
	if len(container.Rootfiles) == 0 {
		return Doc{}, fmt.Errorf("%w: container.xml names no rootfile", ErrNotBook)
	}
	opfPath := path.Clean(container.Rootfiles[0].FullPath)
	if !g.Has(opfPath) {
		return Doc{}, fmt.Errorf("%w: rootfile %q", ErrMissingEntry, opfPath)
	}

	var opf opfXML
	if err := unmarshalEntry(g, opfPath, &opf); err != nil {
		return Doc{}, notBook(err)
	}
	if len(opf.Spine.Items) == 0 {
		return Doc{}, fmt.Errorf("%w: the package has an empty spine", ErrNotBook)
	}
	base := path.Dir(opfPath)

	// The one place a book's furniture hides: the contents document is in the spine of most epubs, and
	// narrating "Contents Chapter One 3 Chapter Two 41" is the bug this skips. The NCX below is the same
	// list in the older format, and the spine order is the fallback when a book has neither.
	navPath, navEntries := "", []navEntry{}
	for _, it := range opf.Manifest.Items {
		if strings.Contains(" "+it.Properties+" ", " nav ") {
			navPath = resolve(base, it.Href)
			navEntries = readNav(g, navPath)
			break
		}
	}

	// An epub 2 book has no nav document and keeps its chapter list in an NCX, named by the spine's toc
	// attribute. Three of the four books this was tried on have one and one of them has no nav at all,
	// so the NCX is not optional: without it, that book's chapter titles are "Chapter 1" through
	// "Chapter 21" and its anchor structure is invisible.
	navSource := "nav"
	if len(navEntries) == 0 {
		ncxPath := ""
		for _, it := range opf.Manifest.Items {
			if it.ID == opf.Spine.Toc || it.MediaType == "application/x-dtbncx+xml" {
				ncxPath = resolve(base, it.Href)
				break
			}
		}
		if ncxPath != "" && g.Has(ncxPath) {
			navEntries = readNCX(g, ncxPath)
			navSource = "ncx"
		}
	}
	if len(navEntries) == 0 {
		navSource = "spine"
	}

	out := &Doc{Source: "epub"}
	stats := &out.Stats
	for _, t := range opf.Metadata.Titles {
		if s := strings.TrimSpace(t); s != "" {
			out.Title = s
			break
		}
	}
	if len(opf.Metadata.Creators) > 0 {
		out.Author = strings.TrimSpace(opf.Metadata.Creators[0])
	}

	// A contents page with one entry for a book of many files is not a contents page. House of Leaves is
	// 252 spine files and a single NCX entry, so the only structure left in it is a chapter number alone
	// in a paragraph. That is the one case where the walk reads structure out of the text itself.
	degenerate := len(navEntries) == 1 && len(opf.Spine.Items) > 3
	nextRoman := 1 // the numeral run has to start at I and count up, or it is page numbers

	byID := make(map[string]string, len(opf.Manifest.Items))
	for _, it := range opf.Manifest.Items {
		byID[it.ID] = resolve(base, it.Href)
	}

	// The contents document is grouped by the file each entry points into. A book that puts one
	// chapter in one file has one file-level entry each; a book that packs ten chapters into one file
	// has ten entries with anchors, and the anchors are the real chapter boundaries.
	fileTitles := map[string]string{}
	anchorsByFile := map[string][]navEntry{}
	for _, e := range navEntries {
		if e.id == "" {
			if fileTitles[e.file] == "" {
				fileTitles[e.file] = e.title
			}
			continue
		}
		anchorsByFile[e.file] = append(anchorsByFile[e.file], e)
	}

	// The spine positions of the first and last files the contents list names. Everything before the
	// first, and everything after the last, is *outside the list's span*: either publisher furniture or a
	// chapter the list forgot. Only files between the two are trusted to be sub-sections of the named
	// chapter they fall inside. A list that starts late or stops early is partial, and a headed file
	// outside its span keeps the chapter the old heading walk found, because text is not disposable.
	// -1 means the list named nothing at all, so there is no span and nothing is dropped.
	firstNamedSpine, lastNamedSpine := -1, -1
	for i, ref := range opf.Spine.Items {
		href := byID[ref.IDRef]
		if fileTitles[href] != "" || len(anchorsByFile[href]) > 0 {
			if firstNamedSpine < 0 {
				firstNamedSpine = i
			}
			lastNamedSpine = i
		}
	}

	for spineIdx, ref := range opf.Spine.Items {
		href, ok := byID[ref.IDRef]
		if !ok {
			return Doc{}, fmt.Errorf("%w: the spine names manifest id %q, which is not there", ErrNotBook, ref.IDRef)
		}
		if navPath != "" && href == navPath {
			continue
		}
		if !g.Has(href) {
			// A missing spine file is a broken book. Answer with the name rather than skipping it
			// silently: a chapter short is worse than a clear refusal.
			return Doc{}, fmt.Errorf("%w: spine item %q", ErrMissingEntry, href)
		}
		body, err := g.Read(href)
		if err != nil {
			return Doc{}, err
		}
		doc, err := html.Parse(strings.NewReader(string(decodeXHTML(body))))
		if err != nil {
			return Doc{}, notBook(fmt.Errorf("parse %q: %w", href, err))
		}
		anchorIDs := make(map[string]bool, len(anchorsByFile[href]))
		for _, a := range anchorsByFile[href] {
			anchorIDs[a.id] = true
		}
		segments := extractSegments(doc, anchorIDs)
		var marks []numeralMark
		if degenerate {
			marks = numeralMarkers(segments, nextRoman)
			// Only a file that is genuinely nameless continues the chapter before it, which means no
			// heading, no file-level contents name and no anchored one either. A book with no contents
			// page but real <h1> headings is not degenerate, and its headings must keep making chapters:
			// folding without this guard turned five headed files into one 200-page chapter. The anchored
			// check is the asymmetry that lost a degenerate book's single contents entry entirely.
			if len(marks) == 0 && len(out.Chapters) > 0 && headingOf(doc) == "" &&
				fileTitles[href] == "" && len(anchorsByFile[href]) == 0 {
				if text := joinSegments(segments); text != "" {
					last := &out.Chapters[len(out.Chapters)-1]
					last.Text += "\n\n" + text
					stats.Continued++
				}
				continue
			}
		}

		// A file the contents page never names is not a chapter between the list's first and last entries:
		// it is part of the chapter it falls inside, heading or not. This is what keeps a book's tales,
		// journals and other sub-sections inside the numbered chapter the contents page lists for them,
		// instead of promoting every <h1> to a top-level chapter the book's own contents does not have.
		//
		// Two exceptions. A recognised section heading that the contents page forgot (Prologue, Foreword)
		// still starts a chapter, because gluing it to the dedication before it loses where the book
		// begins. A headed file *outside* the list's span is a chapter the list forgot, not a sub-section:
		// a partial list (it starts after the first chapters or stops before the last) must not drop or
		// mulch the chapters it does not name. Only files between the named entries fold.
		//
		// A file before the list's first chapter that has no heading at all is publisher furniture (the
		// second contents page, the review quotes, the series list): dropping it is what stops a book
		// opening on its own table of contents.
		//
		// A book with no contents list at all (navSource "spine") keeps the old rule: its headings are the
		// only structure there is, and a file with no heading is a split of the chapter before it. Calibre
		// cuts books into text/part0000_split_013.html with the original filename in <title> and no heading
		// at all; giving each one a chapter of its own turns a 13-chapter book into 30.
		//
		// Not when the contents is degenerate: there the segments have to reach the numeral check below,
		// and folding them into the chapter before would hide the book's only structure.
		forcedTitle := ""
		if !degenerate && len(anchorsByFile[href]) == 0 && fileTitles[href] == "" {
			section := ""
			if navSource != "spine" {
				section = sectionHeadingOf(segments)
			}
			heading := headingOf(doc)
			switch {
			case section != "":
				forcedTitle = section
			case navSource != "spine" && spineIdx < firstNamedSpine && furnitureFile(doc, segments):
				if joinSegments(segments) != "" {
					stats.Skipped++
				}
				continue
			case navSource != "spine" && spineIdx > lastNamedSpine && heading == "":
				// Back matter after the list's last chapter, with no heading: a continuation.
				if len(out.Chapters) > 0 {
					if text := joinSegments(segments); text != "" {
						last := &out.Chapters[len(out.Chapters)-1]
						last.Text += "\n\n" + text
						stats.Continued++
					}
					continue
				}
				// No chapter to continue, so leave it to the normal title path below.
			case navSource != "spine" && spineIdx >= firstNamedSpine && spineIdx <= lastNamedSpine && len(out.Chapters) > 0:
				// Between two named chapters: a sub-section of the chapter it falls inside.
				if text := joinSegments(segments); text != "" {
					last := &out.Chapters[len(out.Chapters)-1]
					last.Text += "\n\n" + text
					stats.Continued++
				}
				continue
			case navSource == "spine" && heading == "" && len(out.Chapters) > 0:
				if text := joinSegments(segments); text != "" {
					last := &out.Chapters[len(out.Chapters)-1]
					last.Text += "\n\n" + text
					stats.Continued++
				}
				continue
			}
		}

		// The contents entries for this file, by anchor. An entry starts a chapter at the segment that
		// carries its anchor id, which is the one rule. A title match was tried and dropped: it split
		// again at a repeated heading and bought nothing once the ids were read correctly (see the note,
		// Q1). An entry whose anchor is missing from the body simply never fires, and it does not block
		// the entries after it, which is why this is a lookup and not a queue.
		titleByID := make(map[string]string, len(anchorsByFile[href]))
		for _, a := range anchorsByFile[href] {
			if _, seen := titleByID[a.id]; !seen {
				titleByID[a.id] = a.title
			}
		}

		var group []segment
		groupTitle := forcedTitle
		titleFromNav := false
		anchored := false

		flush := func() int {
			text := joinSegments(group)
			group = group[:0]
			if text == "" {
				return -1
			}
			title := groupTitle
			fromNav := titleFromNav
			if title == "" {
				title = fileTitles[href]
				fromNav = title != ""
			}
			if title == "" {
				title = headingOf(doc)
				if title != "" {
					stats.FromHeading++
				}
			}
			if title == "" {
				// The publisher's own <title> is often the only name a front-matter file has ("Cover",
				// "Title Page"). It is rejected when it is the book's own title or a filename, which is
				// what Calibre leaves behind ("zk_book1_11ft_REFLOW3_2FINAL1_5").
				if t := docTitle(doc); sensibleTitle(t, out.Title) {
					title = t
					stats.FromTitle++
				}
			}
			if title == "" {
				// The file's own name is the last thing that knows what a front-matter file is:
				// 01_Cover.xhtml, copyright.html, titlepage.xhtml. It is a fallback, not a preference.
				if t := labelFromPath(href); t != "" {
					title = t
					stats.FromFile++
				}
			}
			if title == "" {
				// Numbered at the end, against every title in the book: numbering here would collide
				// with a real "Chapter 1" that arrives later in the spine.
				stats.Fallback++
			}
			if fromNav {
				stats.FromNav++
			}
			groupTitle = ""
			titleFromNav = false
			out.Chapters = append(out.Chapters, Chapter{Title: title, Text: text, Level: 1})
			return len(out.Chapters) - 1
		}
		// Text before the first numeral in a file is the tail of the chapter before it, not a chapter named
		// after the file: a book that puts its numbers in the text also splits its pages wherever the layout
		// wanted to.
		if len(marks) > 0 && marks[0].index > 0 && len(out.Chapters) > 0 {
			lead := joinSegments(segments[:marks[0].index])
			if lead != "" {
				last := &out.Chapters[len(out.Chapters)-1]
				last.Text += "\n\n" + lead
				out.Stats.Continued++
			}
			segments = segments[marks[0].index:]
			base := marks[0].index
			for i := range marks {
				marks[i].index -= base
			}
		}

		mark := 0
		for i, s := range segments {
			if mark < len(marks) && marks[mark].index == i {
				flush()
				groupTitle = s.text
				titleFromNav = true
				nextRoman = marks[mark].value + 1
				stats.Numerals++
				mark++
			}
			if title, ok := titleByID[s.id]; ok && s.id != "" {
				idx := flush()
				// The text before a file's first anchor is the title page, and it is often headed with
				// the same words as the chapter that follows. Standing alone it becomes a second chapter
				// called "Chapter 1", which reads as a bug in the contents list. Fold it in.
				if !anchored && idx >= 0 && out.Chapters[idx].Title == title {
					lead := out.Chapters[idx].Text
					out.Chapters = out.Chapters[:idx]
					group = append(group, segment{text: lead})
					stats.Continued++
				}
				groupTitle = title
				titleFromNav = true
				anchored = true
				stats.AnchorsHit++
			}
			group = append(group, s)
		}
		flush()
	}
	if len(out.Chapters) == 0 {
		return Doc{}, fmt.Errorf("%w: the book has no chapters with text", ErrNotBook)
	}
	numberUnnamed(out.Chapters)
	stats.NavSource = navSource
	stats.NavEntries = len(navEntries)
	for _, e := range navEntries {
		if e.id != "" {
			stats.NavAnchors++
		}
	}
	stats.SpineFiles = len(opf.Spine.Items)
	return Doc{
		Title: out.Title, Author: out.Author, Source: "epub", Chapters: out.Chapters, Stats: out.Stats,
	}, nil
}

// navEntry is one line of the contents document: the file it points into, the anchor inside it (empty
// when it points at the file itself), and the title it gives.
type navEntry struct {
	file  string
	id    string
	title string
}

// readNav reads the contents document into the order a reader would see. No nav returns nothing, which
// makes the spine the fallback the brief asks for.
func readNav(g *Guard, navPath string) []navEntry {
	var entries []navEntry
	if navPath == "" || !g.Has(navPath) {
		return entries
	}
	body, err := g.Read(navPath)
	if err != nil {
		return entries
	}
	doc, err := html.Parse(strings.NewReader(string(decodeXHTML(body))))
	if err != nil {
		return entries
	}
	nav := firstNav(doc)
	if nav == nil {
		return entries
	}
	base := path.Dir(navPath)
	walk(nav, func(n *html.Node) {
		if n.Type != html.ElementNode || n.Data != "a" {
			return
		}
		href, _ := attr(n, "href")
		title := strings.Join(strings.Fields(textOf(n)), " ")
		if href == "" || title == "" {
			return
		}
		file, anchor := href, ""
		if i := strings.IndexByte(href, '#'); i >= 0 {
			file, anchor = href[:i], href[i+1:]
		}
		if file == "" {
			return // a link to an anchor in the contents page itself, not a chapter
		}
		entries = append(entries, navEntry{file: resolve(base, file), id: anchor, title: title})
	})
	return entries
}

func firstNav(doc *html.Node) *html.Node {
	var found *html.Node
	walk(doc, func(n *html.Node) {
		if found != nil || n.Type != html.ElementNode || n.Data != "nav" {
			return
		}
		if t, _ := attr(n, "epub:type"); strings.Contains(t, "toc") {
			found = n
		}
	})
	if found != nil {
		return found
	}
	walk(doc, func(n *html.Node) {
		if found == nil && n.Type == html.ElementNode && n.Data == "nav" {
			found = n
		}
	})
	return found
}

// blockTags are the elements that end a paragraph. Everything else is inline and its whitespace
// collapses into the run.
var blockTags = map[string]bool{
	"p": true, "div": true, "section": true, "article": true, "blockquote": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"li": true, "tr": true, "br": true, "hr": true, "figcaption": true, "pre": true,
}

// segment is one paragraph, plus the id of the element that starts it when there was one. The ids are
// how a book that packs ten chapters into one XHTML file still has ten chapters: the contents page
// points at `#pgepubid00042`, and that is the boundary a reader means.
type segment struct {
	text string
	id   string
}

// extractSegments walks the body and gives back its paragraphs in document order.
func extractSegments(doc *html.Node, want map[string]bool) []segment {
	body := findBody(doc)
	if body == nil {
		return nil
	}
	var segs []segment
	var cur []string
	pending := ""
	flush := func() {
		if len(cur) == 0 {
			return
		}
		segs = append(segs, segment{text: strings.Join(cur, " "), id: pending})
		cur = cur[:0]
		pending = ""
	}

	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "head", "nav", "svg":
				return // never narrated
			}
			if blockTags[n.Data] {
				flush()
				defer flush()
			}
			if id, ok := attr(n, "id"); ok && id != "" {
				// A boundary can carry two ids and they are not the same one. Project Gutenberg writes
				// <a id="link2HCH0009"></a> and then <h2 id="pgepubid00013"> for one chapter, and the
				// contents page names the second. Whichever id the contents page quotes wins, or the
				// walker takes the first and the anchor match finds nothing.
				switch {
				case want[id] && !want[pending]:
					pending = id
				case pending == "":
					pending = id
				}
			}
		}
		if n.Type == html.TextNode {
			cur = append(cur, strings.Fields(n.Data)...)
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c)
		}
	}
	visit(body)
	flush()
	return segs
}

// joinSegments writes paragraphs back out separated by one blank line, which is the paragraph shape
// text.Normalise keeps.
func joinSegments(segs []segment) string {
	parts := make([]string, 0, len(segs))
	for _, s := range segs {
		if s.text != "" {
			parts = append(parts, s.text)
		}
	}
	return strings.Join(parts, "\n\n")
}

// docTitle is the text of the document's <title>.
func docTitle(doc *html.Node) string {
	var found string
	walk(doc, func(n *html.Node) {
		if found == "" && n.Type == html.ElementNode && n.Data == "title" {
			found = strings.Join(strings.Fields(textOf(n)), " ")
		}
	})
	return found
}

// placeholderTitles are what a converter writes when it has nothing. "unnamed" is what this book's 252
// files are called.
var placeholderTitles = map[string]bool{
	"unnamed": true, "unknown": true, "untitled": true, "no title": true, "document": true,
	"new document": true, "index": true,
}

// sensibleTitle answers whether a <title> is worth showing as a chapter title.
func sensibleTitle(title, bookTitle string) bool {
	t := strings.TrimSpace(title)
	switch {
	case t == "", len(t) > 120:
		return false
	case bookTitle != "" && strings.EqualFold(t, strings.TrimSpace(bookTitle)):
		return false
	case strings.ContainsAny(t, "_\\/"):
		return false
	case placeholderTitles[strings.ToLower(t)]:
		return false
	case strings.Contains(t, ".xhtm"), strings.Contains(t, ".htm"), strings.Contains(t, ".html"):
		return false
	}
	return true
}

func headingOf(doc *html.Node) string {
	var found string
	walk(doc, func(n *html.Node) {
		if found != "" || n.Type != html.ElementNode || n.Data != "h1" {
			return
		}
		found = strings.Join(strings.Fields(textOf(n)), " ")
	})
	return found
}

// sectionHeadings are the book sections a publisher's contents page sometimes leaves out, because they
// are not numbered chapters. A file that opens with one of these is where the book begins, not a tail of
// the page before it: Hyperion's Prologue is a bold <div>, not an <h1>, and the NCX does not name it, so
// without this the Prologue was glued onto the Dedication.
var sectionHeadings = map[string]bool{
	"prologue": true, "epilogue": true, "foreword": true, "preface": true,
	"introduction": true, "afterword": true,
}

// sectionHeadingOf names the section a file opens with, when its first paragraph is one of the standard
// section words above. It reads the first segment only: a paragraph that says "prologue" in the middle of
// the book is prose, not a heading.
func sectionHeadingOf(segs []segment) string {
	if len(segs) == 0 {
		return ""
	}
	t := strings.TrimSpace(segs[0].text)
	if t == "" || len(t) > 24 || !sectionHeadings[strings.ToLower(t)] {
		return ""
	}
	return t
}

// furnitureWords are the titles a publisher gives a page that is not the book: a second contents page, the
// cover, the praise page, a list of the author's other books. Matched case-insensitively against a file's
// heading, its <title> and its first line, as a whole word or a prefix ("Praise for Hyperion").
var furnitureWords = map[string]bool{
	"contents": true, "table of contents": true, "cover": true, "praise": true,
	"praise for": true, "also by": true, "also by the author": true,
	"title page": true, "copyright page": true,
}

// Thresholds for the structural half of the furniture test.
const (
	labelWords         = 12  // a line at or below this is a label, not a sentence
	linkShareFurniture = 0.5 // this much of the page being link text is a contents page, inline or not
)

// furnitureWord reports whether s is a furniture title, exactly or as a prefix.
func furnitureWord(s string) bool {
	t := strings.ToLower(strings.TrimSpace(s))
	if t == "" {
		return false
	}
	if furnitureWords[t] {
		return true
	}
	for w := range furnitureWords {
		if strings.HasPrefix(t, w+" ") {
			return true
		}
	}
	return false
}

// anyHeading returns the text of the first heading of any level, or "".
func anyHeading(doc *html.Node) string {
	var found string
	walk(doc, func(n *html.Node) {
		if found != "" || n.Type != html.ElementNode {
			return
		}
		switch n.Data {
		case "h1", "h2", "h3", "h4", "h5", "h6":
			found = strings.Join(strings.Fields(textOf(n)), " ")
		}
	})
	return found
}

// linkTextShare is the fraction of the page's words that sit inside an <a>. A contents page is mostly link
// text even when its links run inline in one block; a chapter with a handful of links is not.
func linkTextShare(doc *html.Node) float64 {
	total, linked := 0, 0
	var visit func(*html.Node, bool)
	visit = func(n *html.Node, inLink bool) {
		switch n.Type {
		case html.TextNode:
			w := len(strings.Fields(n.Data))
			total += w
			if inLink {
				linked += w
			}
		case html.ElementNode:
			switch n.Data {
			case "script", "style", "head":
				return
			case "a":
				inLink = true
			}
		default:
			// Comments, doctypes and the document node carry no text.
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c, inLink)
		}
	}
	visit(findBody(doc), false)
	if total == 0 {
		return 0
	}
	return float64(linked) / float64(total)
}

func isOpenQuote(r rune) bool {
	switch r {
	case '\u2018', '\'', '\u201c', '"', '\u00ab', '\u300c':
		return true
	}
	return false
}

func isCloseQuote(r rune) bool {
	switch r {
	case '\u2019', '\'', '\u201d', '"', '\u00bb', '\u300d':
		return true
	}
	return false
}

// publicationWords are the words that make an attribution a publication credit rather than a dialogue tag:
// "says the New York Times Book Review" is a publication, "asked Jane" is not. Matched as whole words (with
// a plural stem) so "pressed" is not "press" and "reviews" matches "review".
var publicationWords = map[string]bool{
	"times": true, "post": true, "globe": true, "review": true, "weekly": true,
	"journal": true, "magazine": true, "herald": true, "tribune": true, "press": true,
	"news": true, "books": true, "booklist": true, "locus": true, "quarterly": true,
	"digest": true, "gazette": true, "observer": true, "guardian": true, "telegraph": true,
	"spectator": true, "chronicle": true, "courier": true, "dispatch": true,
	"examiner": true, "register": true, "newspaper": true, "amazon": true, "asimov": true,
	"publishers": true, "time": true, "newsweek": true, "kirkus": true, "yorker": true,
	"salon": true, "slate": true, "wired": true, "vogue": true, "esquire": true,
	"atlantic": true, "harpers": true, "gq": true,
}

func publicationShaped(s string) bool {
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if publicationWords[w] {
			return true
		}
		if len(w) > 4 && strings.HasSuffix(w, "s") && publicationWords[strings.TrimSuffix(w, "s")] {
			return true
		}
	}
	return false
}

// lowerToken is a word stripped of the punctuation a credit or a tag may carry.
func lowerToken(s string) string {
	return strings.ToLower(strings.Trim(s, ".,!?;:\u2026\"'\u2018\u2019\u201c\u201d()\u2014\u2013-"))
}

// firstClause is the text before the first comma. A credit's subject ends there, so a tag's trailing phrase
// ("the man, checking the time") cannot contribute a publication word to it.
func firstClause(s string) string {
	if i := strings.IndexByte(s, ','); i >= 0 {
		return s[:i]
	}
	return s
}

// stripArticles removes the lead-in words a credit may carry: "the", "by", "for", "in", "from", "of".
func stripArticles(s string) string {
	fields := strings.Fields(s)
	for len(fields) > 0 {
		switch lowerToken(fields[0]) {
		case "the", "by", "for", "in", "from", "of":
			fields = fields[1:]
			continue
		}
		break
	}
	return strings.Join(fields, " ")
}

// isAttribution reports whether s is a credit after a quotation, not a dialogue tag. The decision is made
// from the leading token, not from a publication word anywhere in the text:
//
//   - a pronoun lead ("she said, reading the Times") is a dialogue tag;
//   - a speech-verb lead is a credit only when its subject is a publication ("says the New York Times"),
//     so "asked Jane" and "said the man" are tags;
//   - anything else short and unpunctuated is a credit ("Washington Post", "Iain M. Banks").
func isAttribution(s string) bool {
	t := strings.TrimSpace(s)
	fields := strings.Fields(t)
	if t == "" || len(fields) > 12 {
		return false
	}
	r := []rune(t)
	if strings.ContainsRune(".!?", r[len(r)-1]) {
		return false
	}
	lead := lowerToken(fields[0])
	if speechVerbs[lead] {
		// The subject of the credit ends at the first comma: "said the man, checking the time" is a tag,
		// not a credit to Time. A pronoun subject is a tag too: "said she, reading the Times".
		subject := stripArticles(firstClause(strings.TrimSpace(strings.TrimPrefix(t, fields[0]))))
		subjectFields := strings.Fields(subject)
		if len(subjectFields) == 0 {
			return false
		}
		switch lowerToken(subjectFields[0]) {
		case "she", "he", "they", "i", "we", "you", "it":
			return false
		}
		return publicationShaped(subject)
	}
	switch lead {
	case "she", "he", "they", "i", "we", "you", "it":
		return false
	}
	return true
}

// speechVerbs lead a dialogue tag. A verb-led credit is accepted only when its subject is a publication.
var speechVerbs = map[string]bool{
	"said": true, "say": true, "says": true, "asked": true, "ask": true, "replied": true,
	"answered": true, "whispered": true, "shouted": true, "cried": true, "murmured": true,
	"muttered": true, "called": true, "added": true, "continued": true, "began": true,
}

// quotation reports whether a segment is one quotation, optionally followed by a credit. The second result
// says whether that credit is publication-shaped: "‘Superb.’ says the New York Times" is a published
// blurb, while bare dialogue ("‘Where are you going?’") and a tagged line have no publication credit.
func quotation(t string) (quoted, publication bool) {
	r := []rune(strings.TrimSpace(t))
	if len(r) == 0 || !isOpenQuote(r[0]) {
		return false, false
	}
	last := -1
	for i := len(r) - 1; i > 0; i-- {
		if isCloseQuote(r[i]) {
			last = i
			break
		}
	}
	if last < 0 {
		return false, false
	}
	after := strings.TrimSpace(string(r[last+1:]))
	if after == "" {
		return true, false
	}
	if isAttribution(after) {
		return true, publicationShaped(stripArticles(firstClause(after)))
	}
	return false, false
}

// labelsOnly reports whether every block is a short label with no sentence punctuation: a series list or
// a contents list. A line of verse is short too, so a label list also needs its own heading (listHeading).
func labelsOnly(segs []segment) bool {
	n := 0
	for _, s := range segs {
		t := strings.TrimSpace(s.text)
		if t == "" {
			continue
		}
		n++
		if len(strings.Fields(t)) > labelWords || strings.ContainsAny(t, ".!?") {
			return false
		}
	}
	return n >= 2
}

// listHeading bounds the short-label rule to a page that names itself a list ("Also by ...", "THE FUTURE
// CLASSICS SERIES"). Short verse lines are kept because they have no such heading.
func listHeading(s string) bool {
	t := strings.ToLower(strings.TrimSpace(s))
	if t == "" || len(strings.Fields(t)) > 8 || strings.ContainsAny(t, ".!?") {
		return false
	}
	for _, w := range []string{"series", "also by", "by the same author", "other books", "books by"} {
		if strings.Contains(t, w) {
			return true
		}
	}
	return false
}

// blurbsOnly reports whether the page is a praise page: quotations credited to a publication, plus any bare
// credit lines. A page with no publication credit is dialogue or verse, not praise, so it is kept. A
// segment that opens with a quote is only ever a quotation: its quoted body is never scanned for a
// publication word, so "‘Any news?’ she asked" stays dialogue.
func blurbsOnly(segs []segment) bool {
	quotes, publication := 0, 0
	for _, s := range segs {
		t := strings.TrimSpace(s.text)
		if t == "" {
			continue
		}
		if r := []rune(t); isOpenQuote(r[0]) {
			ok, pub := quotation(t)
			if !ok {
				return false
			}
			quotes++
			if pub {
				publication++
			}
			continue
		}
		if isAttribution(t) {
			if publicationShaped(stripArticles(firstClause(t))) {
				publication++
			}
			continue
		}
		return false
	}
	return quotes > 0 && publication > 0
}

// furnitureFile reports whether a spine file before the contents list's first chapter is publisher
// furniture rather than a chapter the list forgot. This is the one place the reader drops text, so the test
// asks for structural evidence and keeps anything that reads as sentences:
//
//   - a furniture word in the heading, <title> or first line;
//   - a page mostly made of link text (a contents page, per-line or inline); this one runs before the
//     heading check, so a <h1>Contents</h1> page is furniture too;
//   - an unheaded page that names itself a list and is only short punctuation-free labels (a series list),
//     or a page of quotations credited to a publication (praise).
//
// A headed page is never furniture on the unheaded tests, so a chapter titled with <h2> keeps its chapter.
// Tagless dialogue and short verse are kept because they have no attribution and no list heading, and
// anything the test cannot place falls through to the normal title path rather than being discarded.
func furnitureFile(doc *html.Node, segs []segment) bool {
	h := strings.TrimSpace(anyHeading(doc))
	first := ""
	if len(segs) > 0 {
		first = segs[0].text
	}
	if furnitureWord(h) || furnitureWord(docTitle(doc)) || furnitureWord(first) {
		return true
	}
	if linkTextShare(doc) >= linkShareFurniture {
		return true
	}
	if h != "" {
		return false
	}
	if len(segs) == 0 {
		return true
	}
	if listHeading(first) && labelsOnly(segs) {
		return true
	}
	return blurbsOnly(segs)
}

func findBody(n *html.Node) *html.Node {
	var body *html.Node
	walk(n, func(x *html.Node) {
		if body == nil && x.Type == html.ElementNode && x.Data == "body" {
			body = x
		}
	})
	if body == nil {
		return n
	}
	return body
}

func textOf(n *html.Node) string {
	var b strings.Builder
	walk(n, func(x *html.Node) {
		if x.Type == html.TextNode {
			b.WriteString(x.Data)
			b.WriteByte(' ')
		}
	})
	return b.String()
}

func attr(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val, true
		}
	}
	return "", false
}

// walk visits n and its whole subtree in document order, children after the node itself.
func walk(n *html.Node, f func(*html.Node)) {
	f(n)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walk(c, f)
	}
}

// resolve joins an OPF href onto the directory that OPF lives in, and strips the percent-encoding a
// real epub uses for spaces in filenames. No filesystem is involved, so it is path, not filepath.
func resolve(base, href string) string {
	if i := strings.IndexByte(href, '#'); i >= 0 {
		href = href[:i]
	}
	if i := strings.IndexByte(href, '?'); i >= 0 {
		href = href[:i]
	}
	href = percentDecode(href)
	if base == "." || base == "" {
		return path.Clean(href)
	}
	return path.Join(base, href)
}

func percentDecode(s string) string {
	if !strings.ContainsRune(s, '%') {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			var v byte
			ok := true
			for j := 1; j <= 2; j++ {
				c := s[i+j]
				switch {
				case c >= '0' && c <= '9':
					v = v<<4 | (c - '0')
				case c >= 'a' && c <= 'f':
					v = v<<4 | (c - 'a' + 10)
				case c >= 'A' && c <= 'F':
					v = v<<4 | (c - 'A' + 10)
				default:
					ok = false
				}
			}
			if ok {
				b.WriteByte(v)
				i += 2
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func unmarshalEntry(g *Guard, name string, v any) error {
	body, err := g.Read(name)
	if err != nil {
		return err
	}
	//nolint:gosec // encoding/xml expands no external entities and honours no DTD, so a hostile package
	// document can only be malformed, which is a refusal rather than a read.
	dec := xml.NewDecoder(strings.NewReader(string(body)))
	// The OPF and container files may declare an encoding other than UTF-8; the decoder reads that
	// itself, and charset handling stays standard library.
	dec.Strict = true
	dec.CharsetReader = charsetReader
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("parse %q: %w", name, err)
	}
	return nil
}

// The NCX is epub 2's contents document: a nested navMap of navPoints, each with a label and a src that
// looks like "../html/01_Chapter.xhtml#ch1". It is the same file#anchor shape as the nav, so it feeds the
// same splitting rule.
type ncxXML struct {
	NavMap struct {
		Points []ncxPoint `xml:"navPoint"`
	} `xml:"navMap"`
}

type ncxPoint struct {
	Label struct {
		Text string `xml:"text"`
	} `xml:"navLabel"`
	Content struct {
		Src string `xml:"src,attr"`
	} `xml:"content"`
	Children []ncxPoint `xml:"navPoint"`
}

// readNCX flattens the navMap in reading order. Nesting is common (a part containing chapters) and the
// depth is the book's opinion, so it is walked rather than trusted.
func readNCX(g *Guard, ncxPath string) []navEntry {
	var doc ncxXML
	if err := unmarshalEntry(g, ncxPath, &doc); err != nil {
		return nil
	}
	base := path.Dir(ncxPath)
	var entries []navEntry
	var visit func([]ncxPoint)
	visit = func(points []ncxPoint) {
		for _, p := range points {
			src := strings.TrimSpace(p.Content.Src)
			title := strings.Join(strings.Fields(p.Label.Text), " ")
			if src != "" && title != "" {
				file, anchor := src, ""
				if i := strings.IndexByte(src, '#'); i >= 0 {
					file, anchor = src[:i], src[i+1:]
				}
				if file != "" {
					entries = append(entries, navEntry{file: resolve(base, file), id: anchor, title: title})
				}
			}
			visit(p.Children)
		}
	}
	visit(doc.NavMap.Points)
	return entries
}

// labelFromPath is the file name with its directory, extension, leading ordering digits and separators
// removed: "OEBPS/01_Cover.xhtml" is "Cover", "text/copyright.html" is "copyright". It returns "" when
// what is left is not a word, which is most Calibre output ("part0000_split_013").
func labelFromPath(href string) string {
	base := path.Base(href)
	if i := strings.LastIndexByte(base, '.'); i > 0 {
		base = base[:i]
	}
	lower := strings.ToLower(base)
	// Calibre's own names for pieces of a book, which are not names: part0000_split_013, index_split_007,
	// zk_book1_11ft_REFLOW3_2FINAL1_5. sensibleTitle refuses the same shapes when they appear in <title>,
	// and the two must agree or the fallback undoes the refusal.
	for _, artefact := range []string{"split", "part00", "part0", "index", "chapter_", "ch0", "tmp", "reflow"} {
		if strings.Contains(lower, artefact) {
			return ""
		}
	}
	base = strings.TrimLeft(base, "0123456789-_ .")
	fields := strings.FieldsFunc(base, func(r rune) bool {
		return r == '_' || r == '-' || r == '.' || r == ' '
	})
	words := make([]string, 0, len(fields))
	for _, f := range fields {
		if strings.Trim(f, "0123456789") != "" {
			words = append(words, f)
		}
	}
	if len(words) == 0 || len(base) > 60 {
		return ""
	}
	out := strings.Join(words, " ")
	if placeholderTitles[strings.ToLower(out)] {
		return ""
	}
	// Runes, not bytes: resolve() percent-decodes hrefs, so "OEBPS/éloge.xhtml" arrives here as éloge and
	// slicing the first byte would cut the character in half and put invalid UTF-8 in a chapter title.
	r := []rune(out)
	return string(unicode.ToUpper(r[0])) + string(r[1:])
}

// numberUnnamed gives a chapter nothing named a number no other chapter in the book has. It runs over the
// whole book at the end because the collision that matters is with a title further down the spine: two
// books in the corpus had a front-matter chapter numbered "Chapter 1" and a real Chapter 1 after it.
func numberUnnamed(chapters []Chapter) {
	used := make(map[string]bool, len(chapters))
	for _, ch := range chapters {
		if ch.Title != "" {
			used[ch.Title] = true
		}
	}
	next := 1
	for i := range chapters {
		if chapters[i].Title != "" {
			continue
		}
		for {
			candidate := fmt.Sprintf("Chapter %d", next)
			next++
			if !used[candidate] {
				chapters[i].Title = candidate
				used[candidate] = true
				break
			}
		}
	}
}

// romanValue reads a paragraph that is nothing but a roman numeral. It refuses anything that is not valid
// roman syntax, which is what keeps House of Leaves' own "XXXXX" (between XVI and XVII, in the book and
// in the epub) from becoming a chapter.
func romanValue(s string) (int, bool) {
	t := strings.TrimSpace(s)
	// Chapter numbers are printed in upper case. A lone lower-case "i" is a page number, which is the
	// false positive that would otherwise start a chapter in every roman-numbered index.
	if t == "" || len(t) > 8 || t != strings.ToUpper(t) {
		return 0, false
	}
	values := map[byte]int{'I': 1, 'V': 5, 'X': 10, 'L': 50, 'C': 100, 'D': 500, 'M': 1000}
	total, prev := 0, 0
	run := 1
	for i := len(t) - 1; i >= 0; i-- {
		v, ok := values[t[i]]
		if !ok {
			return 0, false
		}
		if v < prev {
			total -= v
		} else {
			total += v
			if v == prev {
				run++
				if run > 3 {
					return 0, false // IIII, VV, XXXXX are not roman numerals
				}
			} else {
				run = 1
			}
		}
		prev = v
	}
	// Round trip, so "IIII" style near-misses and subtractive mistakes are refused rather than guessed.
	if total < 1 || toRoman(total) != t {
		return 0, false
	}
	return total, true
}

// numeralMark is a paragraph that is a chapter number, found before the segments are walked so a file with
// none of them can be folded whole into the chapter before it.
type numeralMark struct {
	index int
	value int
}

func numeralMarkers(segs []segment, next int) []numeralMark {
	var marks []numeralMark
	want := next
	for i, s := range segs {
		if n, ok := romanValue(s.text); ok && n == want {
			marks = append(marks, numeralMark{index: i, value: n})
			want = n + 1
		}
	}
	return marks
}

func toRoman(n int) string {
	if n < 1 || n > 3999 {
		return ""
	}
	table := []struct {
		v int
		s string
	}{
		{1000, "M"},
		{900, "CM"},
		{500, "D"},
		{400, "CD"},
		{100, "C"},
		{90, "XC"},
		{50, "L"},
		{40, "XL"},
		{10, "X"},
		{9, "IX"},
		{5, "V"},
		{4, "IV"},
		{1, "I"},
	}
	var b strings.Builder
	for _, e := range table {
		for n >= e.v {
			b.WriteString(e.s)
			n -= e.v
		}
	}
	return b.String()
}

// notBook wraps a parse failure as the client's file rather than a fault on the box, and leaves a refusal that
// already carries a sentinel alone: a missing entry is missing whether the spine named it or the XML did.
func notBook(err error) error {
	switch {
	case errors.Is(err, ErrNotBook), errors.Is(err, ErrMissingEntry), errors.Is(err, ErrUnsafePath),
		errors.Is(err, ErrTooManyEntries), errors.Is(err, ErrEntryTooLarge), errors.Is(err, ErrTotalTooLarge):
		return err
	}
	return fmt.Errorf("%w: %w", ErrNotBook, err)
}
