package ingest

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/AutumnsGrove/vesper/internal/text"
)

// Q3's test: the offsets Q1 hands on are offsets into the string the rest of Vesper will use, and
// slicing the document with them gives back the chapter, exactly.
func TestAssembleSlicesExactly(t *testing.T) {
	chapters := []Chapter{
		{
			Title: "A Café in the Rain",
			Text:  "The exam-\nple was the only one that mattered.\n\n“Wait,” she said, “the tide”—and then it\n\n was gone.",
		},
		{
			Title: "The Second Tide",
			Text:  "It went   out again\nat four.",
		},
	}

	doc, spans := Assemble(text.Normalise, chapters)
	if len(spans) != 2 {
		t.Fatalf("got %d spans, want 2", len(spans))
	}
	for i, sp := range spans {
		want := text.Normalise(chapters[i].Text)
		if got := doc[sp.Start:sp.End]; got != want {
			t.Errorf("span %d slices %q, want %q", i, got, want)
		}
		if sp.Title != chapters[i].Title {
			t.Errorf("span %d title = %q", i, sp.Title)
		}
	}

	// The hyphen join shrank the chapter by two bytes, and the offsets were counted after it, so the
	// chapter still slices exactly. That is the whole reason for the ordering.
	if !strings.Contains(doc, "The example was") {
		t.Errorf("hyphenated word was not rejoined: %q", doc)
	}
	if doc[spans[0].End:spans[1].Start] != "\n\n" {
		t.Errorf("chapters are not separated by one blank line: %q", doc[spans[0].End:spans[1].Start])
	}
	if spans[1].Start <= spans[0].End {
		t.Errorf("spans overlap: %+v", spans)
	}
}

// The trap: chapter one ends in a hyphen, chapter two begins with a letter. Joined with a single
// newline and normalised again, the two chapters would be one word and every offset after it would
// move. The blank-line join cannot do that, and the difference is pinned here so it stays true.
func TestHyphenAtChapterBoundaryIsNotMerged(t *testing.T) {
	chapters := []Chapter{
		{Title: "One", Text: "The inter-"},
		{Title: "Two", Text: "national stakes were high."},
	}
	doc, spans := Assemble(text.Normalise, chapters)

	if !strings.HasPrefix(doc, "The inter-\n\nnational") {
		t.Fatalf("chapters were glued together: %q", doc)
	}
	rawJoin := text.Normalise(chapters[0].Text + "\n" + chapters[1].Text)
	if rawJoin == doc {
		t.Fatal("joined raw text and assembled document agreed; the trap is not the trap")
	}
	if got := doc[spans[1].Start:spans[1].End]; got != "national stakes were high." {
		t.Errorf("second chapter slices %q", got)
	}
}

// A chapter that is only whitespace is not a chapter, and it must leave no empty span behind.
func TestAssembleSkipsEmptyChapters(t *testing.T) {
	chapters := []Chapter{
		{Title: "One", Text: "First."},
		{Title: "Blank", Text: " \n\n \t "},
		{Title: "Three", Text: "Third."},
	}
	doc, spans := Assemble(text.Normalise, chapters)
	if len(spans) != 2 {
		t.Fatalf("got %d spans, want 2: %+v", len(spans), spans)
	}
	if spans[1].Title != "Three" {
		t.Errorf("span 1 = %q, want Three", spans[1].Title)
	}
	if strings.Contains(doc, "\n\n\n") {
		t.Errorf("a skipped chapter left a hole: %q", doc)
	}
}

// Offsets are UTF-8 bytes, so a chapter of multi-byte text slices on a rune boundary.
func TestAssembleOffsetsAreBytes(t *testing.T) {
	chapters := []Chapter{
		{Title: "Émile", Text: "Ça va, très bien, merci.\n\n日本語の文章もここにあります。"},
		{Title: "Two", Text: "And then the tide came in."},
	}
	doc, spans := Assemble(text.Normalise, chapters)

	for _, sp := range spans {
		part := doc[sp.Start:sp.End]
		if !utf8.ValidString(part) {
			t.Fatalf("span %d is not valid UTF-8: %q", sp.Start, part)
		}
		if n := len(text.Normalise(part)); n != sp.End-sp.Start {
			t.Errorf("span %d is %d bytes but slices %d", sp.Start, sp.End-sp.Start, n)
		}
	}
	if spans[0].End <= spans[0].Start+len("Ça va") {
		t.Errorf("first span is suspiciously short: %+v", spans[0])
	}
	// A byte offset that landed mid-rune would be a bug nothing else would catch.
	for _, sp := range spans[1:] {
		if !utf8.RuneStart(doc[sp.Start]) {
			t.Errorf("span starting at %d is mid-rune", sp.Start)
		}
	}
}
