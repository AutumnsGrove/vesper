package text

import "strings"

// Chapter is one chapter's raw text, the name it goes by, and how deep it sits. Level is carried and never
// interpreted here: it is the source's opinion (a markdown h1 or h2, an epub's nested contents entry), and it
// rides along because the alternative is a second slice indexed by position, which goes wrong the moment a
// chapter normalises to nothing.
type Chapter struct {
	Title string
	Text  string
	Level int
}

// ChapterSpan is a chapter's place in the assembled document: byte offsets into the one string every
// position in Vesper points into (PLAN.md, "The canonical text model"), and the name it goes by.
type ChapterSpan struct {
	Title string
	Level int
	Start int
	End   int
}

// Assemble turns chapters of raw text into the canonical document and the spans that index it. This is the
// only way to build a multi-chapter document, and the ordering inside is the whole of it:
//
//  1. normalise each chapter on its own, so its length is final before any offset is counted;
//  2. append it, separated from the chapter before by one blank line;
//  3. take Start and End where the chapter actually landed.
//
// The join is a blank line, and that is load-bearing. Normalise merges a line ending in a hyphen with the
// line after it, so a one-newline join, normalised again later, would let the last word of one chapter
// absorb the first word of the next and move every offset after it. A blank line is a paragraph boundary to
// Normalise, so no later pass can glue two chapters together.
//
// The corollary belongs on the record: the canonical text of a book is NOT Normalise(raw chapters joined).
// Normalising the join is a different string with different offsets. This function is the only construction
// that produces the right one, and TestAssembleIsNotNormaliseOfTheJoin pins the difference so nobody
// "simplifies" it later.
//
// A chapter that normalises to nothing is not a chapter and leaves no span behind, so a source can hand
// over an empty front-matter file without leaving a hole in the document.
func Assemble(chapters []Chapter) (string, []ChapterSpan) {
	var b strings.Builder
	spans := make([]ChapterSpan, 0, len(chapters))
	for _, ch := range chapters {
		n := Normalise(ch.Text)
		if n == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		start := b.Len()
		b.WriteString(n)
		spans = append(spans, ChapterSpan{Title: ch.Title, Level: ch.Level, Start: start, End: b.Len()})
	}
	return b.String(), spans
}
