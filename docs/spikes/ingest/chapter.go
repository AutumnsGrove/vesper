package ingest

import "strings"

// Span is a chapter's byte range in the one normalised string. Start and End are offsets into the same
// string every other position in Vesper points into (PLAN.md, "The canonical text model").
type Span struct {
	Title string
	Start int
	End   int
}

// Assemble is Q3's construction, and the whole of it:
//
//  1. normalise each chapter on its own, so the lengths are final before any offset is counted;
//  2. append it to the document, separated from the previous chapter by one blank line;
//  3. take Start and End where the chapter actually landed.
//
// The join is a blank line and not a single newline, and that is load-bearing. Normalise merges a line
// that ends in a hyphen with the line after it, so a one-newline join would let the last word of one
// chapter absorb the first word of the next in any *later* pass over the joined string. A blank line is
// a paragraph boundary to Normalise, so no pass can ever glue two chapters together.
//
// The corollary is on the record: the document is NOT Normalise(join of the raw chapters). Normalising
// the joined raw text is a different string, with different offsets. Assemble is the only way to build
// it, and TestJoinedRawTextWouldNotMatch pins the difference so nobody "simplifies" it later.
func Assemble(normalise func(string) string, chapters []Chapter) (string, []Span) {
	var b strings.Builder
	spans := make([]Span, 0, len(chapters))
	for _, ch := range chapters {
		n := normalise(ch.Text)
		if n == "" {
			continue // a chapter that is only whitespace is not a chapter
		}
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		start := b.Len()
		b.WriteString(n)
		spans = append(spans, Span{Title: ch.Title, Start: start, End: b.Len()})
	}
	return b.String(), spans
}
