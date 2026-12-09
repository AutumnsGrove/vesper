// Package text owns the one string every offset in Vesper points into, and the spoken form that is sent
// to a voice.
//
// There are two strings and one map, on purpose:
//
//   - the canonical text is what is stored, displayed and highlighted. It is the only coordinate space
//     in the system: chapters, chunks, alignments, resume positions and bookmarks are all byte offsets
//     into it.
//   - the spoken text is what a speech engine is given. It differs in the places where the engine would
//     otherwise read punctuation aloud or mistake an abbreviation for a word.
//
// The spoken form is a sidecar, never an edit (PLAN.md, known unknowns; D18 has the same shape). Editing
// the canonical text would move every offset after the edit, which is the one bug this design exists to
// make impossible.
package text

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Normalise turns raw input into the canonical text.
//
// It does only what has one right answer. It does not strip site chrome, page numbers or running heads;
// that is ingest's job, because only ingest knows what it is looking at. Here: line endings become LF,
// every kind of space becomes one space, runs of spaces collapse, a word broken across a line break is
// rejoined, and the result is trimmed. Paragraph breaks survive as one blank line, because they are
// structure the reader feels.
func Normalise(raw string) string {
	s := strings.ReplaceAll(raw, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")

	lines := strings.Split(s, "\n")
	for i := range lines {
		// strings.Fields splits on every kind of space, including the non-breaking ones pasted out of a
		// web page, and joining with one space is the collapse.
		lines[i] = strings.Join(strings.Fields(lines[i]), " ")
	}

	// A hyphen at the end of a line, followed by a letter on the next line, is a word the typesetter
	// broke. Merge the lines and drop the hyphen. A blank line between them means a real paragraph
	// boundary, so the hyphen stands.
	merged := make([]string, 0, len(lines))
	for _, line := range lines {
		if n := len(merged); n > 0 && line != "" && merged[n-1] != "" &&
			strings.HasSuffix(merged[n-1], "-") {
			if r, _ := utf8.DecodeRuneInString(line); unicode.IsLetter(r) {
				merged[n-1] = merged[n-1][:len(merged[n-1])-1] + line
				continue
			}
		}
		merged = append(merged, line)
	}

	// One blank line keeps a paragraph break; two or more are noise at the start of a document.
	kept := make([]string, 0, len(merged))
	for _, line := range merged {
		if line == "" && (len(kept) == 0 || kept[len(kept)-1] == "") {
			continue
		}
		kept = append(kept, line)
	}
	for len(kept) > 0 && kept[len(kept)-1] == "" {
		kept = kept[:len(kept)-1]
	}
	return strings.Join(kept, "\n")
}
