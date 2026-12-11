package text

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// The property everything else depends on: slicing the canonical text with a chapter's span gives that
// chapter back, exactly.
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

	doc, spans := Assemble(chapters)
	if len(spans) != 2 {
		t.Fatalf("got %d spans, want 2", len(spans))
	}
	for i, sp := range spans {
		if got, want := doc[sp.Start:sp.End], Normalise(chapters[i].Text); got != want {
			t.Errorf("span %d slices %q, want %q", i, got, want)
		}
		if sp.Title != chapters[i].Title {
			t.Errorf("span %d title = %q, want %q", i, sp.Title, chapters[i].Title)
		}
	}

	// The hyphen join shrank the chapter by two bytes, and the offsets were counted after it, so the
	// chapter still slices exactly. That is the whole reason for the ordering.
	if !strings.Contains(doc, "The example was") {
		t.Errorf("hyphenated word was not rejoined: %q", doc)
	}
	if got := doc[spans[0].End:spans[1].Start]; got != "\n\n" {
		t.Errorf("chapters are not separated by one blank line: %q", got)
	}
	if spans[1].Start <= spans[0].End {
		t.Errorf("spans overlap: %+v", spans)
	}
}

// The trap: chapter one ends in a hyphen and chapter two begins with a letter. Joined with a single
// newline and normalised again, the two chapters would be one word and every offset after it would move.
func TestAssembleDoesNotJoinAWordAcrossChapters(t *testing.T) {
	chapters := []Chapter{
		{Title: "One", Text: "The inter-"},
		{Title: "Two", Text: "national stakes were high."},
	}
	doc, spans := Assemble(chapters)

	if !strings.HasPrefix(doc, "The inter-\n\nnational") {
		t.Fatalf("chapters were glued together: %q", doc)
	}
	if got := doc[spans[1].Start:spans[1].End]; got != "national stakes were high." {
		t.Errorf("second chapter slices %q", got)
	}
}

// The corollary, which is the reason nobody may normalise the join instead: the two are different strings.
func TestAssembleIsNotNormaliseOfTheJoin(t *testing.T) {
	chapters := []Chapter{
		{Title: "One", Text: "The inter-"},
		{Title: "Two", Text: "national stakes were high."},
	}
	doc, _ := Assemble(chapters)

	joined := Normalise(chapters[0].Text + "\n" + chapters[1].Text)
	if joined == doc {
		t.Fatal("normalising the join agreed with the assembled document; the trap is not the trap")
	}
	if !strings.Contains(joined, "international") {
		t.Errorf("expected the naive join to merge the two chapters, got %q", joined)
	}
}

// A chapter that is only whitespace is not a chapter, and it leaves no hole behind.
func TestAssembleSkipsEmptyChapters(t *testing.T) {
	chapters := []Chapter{
		{Title: "One", Text: "First."},
		{Title: "Blank", Text: " \n\n \t "},
		{Title: "Three", Text: "Third."},
	}
	doc, spans := Assemble(chapters)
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

// Offsets are UTF-8 bytes, so a chapter of multi-byte text slices on rune boundaries.
func TestAssembleOffsetsAreBytes(t *testing.T) {
	chapters := []Chapter{
		{Title: "Émile", Text: "Ça va, très bien, merci.\n\n日本語の文章もここにあります。"},
		{Title: "Two", Text: "And then the tide came in."},
	}
	doc, spans := Assemble(chapters)

	for _, sp := range spans {
		part := doc[sp.Start:sp.End]
		if !utf8.ValidString(part) {
			t.Fatalf("span %d is not valid UTF-8: %q", sp.Start, part)
		}
		if n := len(Normalise(part)); n != sp.End-sp.Start {
			t.Errorf("span %d is %d bytes but slices %d", sp.Start, sp.End-sp.Start, n)
		}
	}
	for _, sp := range spans[1:] {
		if !utf8.RuneStart(doc[sp.Start]) {
			t.Errorf("span starting at %d is mid-rune", sp.Start)
		}
	}
}

func TestAssembleNothing(t *testing.T) {
	doc, spans := Assemble(nil)
	if doc != "" || len(spans) != 0 {
		t.Fatalf("Assemble(nil) = %q, %+v", doc, spans)
	}
	doc, spans = Assemble([]Chapter{{Title: "Only", Text: "  "}})
	if doc != "" || len(spans) != 0 {
		t.Fatalf("Assemble(blank) = %q, %+v", doc, spans)
	}
}

// A chapter's End is the start of the next chapter's separator, so a slice never carries the blank line.
// Slicing across chapters is End plus two bytes, which the reader uses to read ahead.
func TestAssembleSpansAreContiguous(t *testing.T) {
	chapters := []Chapter{{Title: "A", Text: "One."}, {Title: "B", Text: "Two."}, {Title: "C", Text: "Three."}}
	doc, spans := Assemble(chapters)
	if spans[0].Start != 0 {
		t.Errorf("first span starts at %d", spans[0].Start)
	}
	if spans[len(spans)-1].End != len(doc) {
		t.Errorf("last span ends at %d, document is %d bytes", spans[len(spans)-1].End, len(doc))
	}
	for i := 1; i < len(spans); i++ {
		if spans[i].Start != spans[i-1].End+2 {
			t.Errorf("span %d starts at %d, want %d", i, spans[i].Start, spans[i-1].End+2)
		}
	}
}
