package narrate

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/AutumnsGrove/vesper/internal/chunk"
	"github.com/AutumnsGrove/vesper/internal/store"
	"github.com/AutumnsGrove/vesper/internal/text"
)

// MaxText is the intake table's bound: 4 MiB of normalised text, about 700k words, beyond any single book.
const MaxText = 4 << 20

// Refusals the API reports as 400s. They are about the request, not the box.
var (
	ErrEmpty   = errors.New("there is no text to read once it is cleaned up")
	ErrTooLong = fmt.Errorf("the text is longer than %d MiB once cleaned up", MaxText>>20)
)

// titleRunes bounds a title taken from the first line of the text.
const titleRunes = 80

// Paste builds a document from text a person pasted. The text is normalised once, here, and that string is
// the document: every offset the system will ever hold points into it (AGENTS.md). Nothing about the result
// depends on the clock or on chance except the id, which is the hash of the text, so saving the same text
// twice produces the same document and the store creates nothing the second time (D11).
func Paste(title, raw string) (store.NewDocument, error) {
	body := text.Normalise(raw)
	// Nothing to read means no letter or digit at all, not merely no non-space byte: a zero-width space is not
	// whitespace to TrimSpace and is not a word to anyone.
	if !strings.ContainsFunc(body, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
		return store.NewDocument{}, ErrEmpty
	}
	if len(body) > MaxText {
		return store.NewDocument{}, ErrTooLong
	}

	hash := Hash(body)
	id := hash[:16]
	title = strings.TrimSpace(title)
	if title == "" {
		title = firstLine(body)
	}

	nd := store.NewDocument{
		Document: store.Document{
			ID: id, Title: title, SourceKind: "paste", Text: body, TextHash: hash,
			WordCount: len(strings.Fields(body)),
		},
		// One chapter for the whole text. Structure arrives with ingest in S2; until then a paste has none to
		// find, and inventing some would put offsets in the database that nothing can vouch for.
		Chapters: []store.Chapter{{ID: id + ":c0", Idx: 0, Title: title, Level: 1, Start: 0, End: len(body)}},
	}
	for i, span := range chunk.Split(body) {
		nd.Chunks = append(nd.Chunks, store.Chunk{
			ID: fmt.Sprintf("%s:%d", id, i), Idx: i, ChapterIdx: 0,
			Start: span.Start, End: span.End, Text: body[span.Start:span.End],
		})
	}
	if len(nd.Chunks) == 0 {
		return store.NewDocument{}, ErrEmpty
	}
	return nd, nil
}

// firstLine is a title for a text that came without one.
func firstLine(body string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(body), "\n")
	line = strings.TrimSpace(line)
	runes := []rune(line)
	if len(runes) > titleRunes {
		return strings.TrimSpace(string(runes[:titleRunes])) + "..."
	}
	return line
}

// Speakable reports whether a chunk has anything to say. A run of asterisks or a lone dash is text the page
// keeps and the voice cannot read, and the box answers it with a 400. Such a chunk has no segment and no
// words, and everything downstream treats it as already done.
func Speakable(chunkText string) bool {
	return strings.ContainsFunc(text.Speak(chunkText).Text, func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsDigit(r)
	})
}
