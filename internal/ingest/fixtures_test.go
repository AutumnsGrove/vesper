package ingest

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// readFixture opens one of testdata/books, which gen/ writes. The books are real files rather than builders in
// the test: a failure can be opened in any epub tool, and the generator beside them is the readable origin.
func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "books", name))
	if err != nil {
		t.Fatalf("read %s: %v (run `go generate ./internal/ingest`?)", name, err)
	}
	return data
}

// Every fixture is a book the 2026-12-11 corpus taught us to read, and the filename says which rule it exists
// for. The table is the contract: chapters, the first title, and whichever stat the rule is about.
func TestFixturesReadAsPromised(t *testing.T) {
	cases := []struct {
		book     string
		chapters int
		first    string
		check    func(*testing.T, Doc)
	}{
		{
			book: "two-ids-one-boundary.epub", chapters: 2, first: "CHAPTER 8. The Pulpit.",
			check: func(t *testing.T, d Doc) {
				if d.Stats.AnchorsHit != 2 {
					t.Errorf("anchors hit = %d, want 2", d.Stats.AnchorsHit)
				}
			},
		},
		{
			book: "calibre-splits.epub", chapters: 1, first: "The Only Chapter",
			check: func(t *testing.T, d Doc) {
				if d.Stats.Continued != 2 {
					t.Errorf("continued = %d, want 2", d.Stats.Continued)
				}
				if !strings.Contains(d.Chapters[0].Text, "And ends here") {
					t.Errorf("the last split file was dropped: %q", d.Chapters[0].Text)
				}
			},
		},
		{
			book: "title-page-same-name.epub", chapters: 2, first: "CHAPTER ONE",
			check: func(t *testing.T, d Doc) {
				if d.Stats.Continued != 1 {
					t.Errorf("continued = %d, want 1 (the title page folded)", d.Stats.Continued)
				}
			},
		},
		{
			// The contents page names the first file "Whole Book", so its front matter is that chapter; the
			// numerals then start chapters, and the XXXXX that the book prints between II and III stays in
			// the text where it belongs.
			book: "degenerate-numerals.epub", chapters: 4, first: "Whole Book",
			check: func(t *testing.T, d Doc) {
				if d.Stats.Numerals != 3 {
					t.Errorf("numerals = %d, want 3 (XXXXX is not a numeral)", d.Stats.Numerals)
				}
				for _, ch := range d.Chapters {
					if ch.Title == "XXXXX" || ch.Title == "B3" {
						t.Errorf("a file name or the book's typo became a chapter: %q", ch.Title)
					}
					if ch.Title == "II" && !strings.Contains(ch.Text, "The book's own mistake") {
						t.Errorf("chapter II = %q, want the text after XXXXX", ch.Text)
					}
				}
			},
		},
		{
			book: "ncx-only.epub", chapters: 3, first: "One",
			check: func(t *testing.T, d Doc) {
				if d.Stats.NavSource != "ncx" {
					t.Errorf("nav source = %q, want ncx", d.Stats.NavSource)
				}
				if d.Stats.AnchorsHit != 3 {
					t.Errorf("anchors hit = %d, want 3 (the missing one must not block the rest)", d.Stats.AnchorsHit)
				}
			},
		},
		{
			book: "no-contents-headed.epub", chapters: 5, first: "Chapter 1",
			check: func(t *testing.T, d Doc) {
				if d.Stats.Numerals != 0 {
					t.Errorf("numerals = %d, want 0: headings are the structure here", d.Stats.Numerals)
				}
			},
		},
		{
			book: "windows-1252-chapter.epub", chapters: 1, first: "Latin One",
			check: func(t *testing.T, d Doc) {
				want := "He said \u201chello\u201d \u2013 it\u2019s fine, caf\u00e9."
				if got := d.Chapters[0].Text; got != want {
					t.Errorf("text = %q, want %q", got, want)
				}
				for _, r := range d.Chapters[0].Text {
					if r >= 0x80 && r <= 0x9F {
						t.Errorf("a C1 control character survived: %q", d.Chapters[0].Text)
					}
				}
			},
		},
	}

	for _, c := range cases {
		t.Run(c.book, func(t *testing.T) {
			doc, err := ReadEPUB(readFixture(t, c.book))
			if err != nil {
				t.Fatalf("ReadEPUB: %v", err)
			}
			if doc.Source != "epub" {
				t.Errorf("source = %q", doc.Source)
			}
			if len(doc.Chapters) != c.chapters {
				t.Fatalf("got %d chapters, want %d: %+v", len(doc.Chapters), c.chapters, titles(doc))
			}
			if got := doc.Chapters[0].Title; got != c.first {
				t.Errorf("first chapter = %q, want %q", got, c.first)
			}
			for _, ch := range doc.Chapters {
				if strings.TrimSpace(ch.Text) == "" {
					t.Errorf("chapter %q has no text", ch.Title)
				}
			}
			c.check(t, doc)
		})
	}
}

func titles(d Doc) []string {
	out := make([]string, 0, len(d.Chapters))
	for _, ch := range d.Chapters {
		out = append(out, ch.Title)
	}
	return out
}

// A hostile archive is refused before anything in it is read.
func TestHostileFixtureIsRefused(t *testing.T) {
	_, err := ReadEPUB(readFixture(t, "hostile-archive.epub"))
	if !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("err = %v, want ErrUnsafePath", err)
	}
}

// The fixtures are read through the same door the API uses: bytes and a name.
func TestIngestFileSendsAnEpubToTheReader(t *testing.T) {
	doc, err := Ingest(t.Context(), Source{Data: readFixture(t, "ncx-only.epub"), Name: "book.epub"}, nil)
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	if doc.Source != "epub" || len(doc.Chapters) != 3 {
		t.Fatalf("doc = %+v", doc)
	}
}

// A format this box does not read is refused as unsupported, which the API answers with a 501 and a sentence.
func TestIngestRefusesAFormatItCannotRead(t *testing.T) {
	_, err := Ingest(t.Context(), Source{Data: []byte("%PDF-1.7"), Name: "paper.pdf"}, nil)
	if !errors.Is(err, ErrUnsupported) {
		t.Fatalf("err = %v, want ErrUnsupported", err)
	}
}
