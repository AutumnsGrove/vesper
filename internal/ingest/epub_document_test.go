package ingest

import (
	"strings"
	"testing"

	"github.com/AutumnsGrove/vesper/internal/text"
)

// Q3's answer, end to end: what ReadEPUB hands over, Assemble turns into the canonical document, and every
// span slices back to exactly its chapter. The unit rules (the hyphen across a boundary, empty chapters,
// byte offsets on multi-byte text) live with the function, in internal/text/assemble_test.go.
func TestEPUBBecomesOneDocument(t *testing.T) {
	book, err := ReadEPUB(buildBook(t, threeChapters, bookOpts{}))
	if err != nil {
		t.Fatalf("ReadEPUB: %v", err)
	}

	chapters := make([]text.Chapter, 0, len(book.Chapters))
	for _, ch := range book.Chapters {
		chapters = append(chapters, text.Chapter{Title: ch.Title, Text: ch.Text})
	}
	doc, spans := text.Assemble(chapters)

	if len(spans) != len(book.Chapters) {
		t.Fatalf("got %d spans for %d chapters", len(spans), len(book.Chapters))
	}
	for i, sp := range spans {
		if got, want := doc[sp.Start:sp.End], text.Normalise(book.Chapters[i].Text); got != want {
			t.Errorf("chapter %d slices %q, want %q", i, got, want)
		}
		if sp.Title != book.Chapters[i].Title {
			t.Errorf("span %d title = %q, want %q", i, sp.Title, book.Chapters[i].Title)
		}
	}
	if spans[0].Start != 0 || spans[len(spans)-1].End != len(doc) {
		t.Errorf("spans do not cover the document: first %d, last end %d, length %d",
			spans[0].Start, spans[len(spans)-1].End, len(doc))
	}
	for i := 1; i < len(spans); i++ {
		if spans[i].Start != spans[i-1].End+2 {
			t.Errorf("span %d starts at %d, want %d (one blank line after the chapter before)",
				i, spans[i].Start, spans[i-1].End+2)
		}
	}
	if !strings.Contains(doc, "Nobody had told the town.") {
		t.Errorf("document lost the last line of chapter one: %q", doc)
	}
}
