package narrate

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/AutumnsGrove/vesper/internal/chunk"
	"github.com/AutumnsGrove/vesper/internal/ingest"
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

// Paste builds a document from text a person pasted. It is the text half of ingest, kept as its own entry
// point because a paste is the one source with no file and no fetch.
func Paste(ctx context.Context, title, raw string) (store.NewDocument, error) {
	doc, err := ingest.Ingest(ctx, ingest.Source{Text: raw, Name: title})
	if err != nil {
		return store.NewDocument{}, err
	}
	return FromDoc(doc)
}

// FromDoc builds the store's document from what ingest extracted, and it is where the one coordinate space is
// made: text.Assemble normalises each chapter, joins them with a blank line and reports where each landed, and
// every offset the system will ever hold points into that string (AGENTS.md). Nothing about the result depends
// on the clock or on chance except the id, which is the hash of the text, so saving the same text twice
// produces the same document and the store creates nothing the second time (D11).
//
// Chunks are cut per chapter and offset by the chapter's start. Splitting the whole document in one pass would
// let a sentence run across a chapter boundary, and a chunk carries the index of the chapter it belongs to, so
// that chunk would send the wrong chapter to a voice box and start a job that cannot finish.
func FromDoc(doc ingest.Doc) (store.NewDocument, error) {
	chapters := make([]text.Chapter, 0, len(doc.Chapters))
	levels := make([]int, 0, len(doc.Chapters))
	for _, ch := range doc.Chapters {
		chapters = append(chapters, text.Chapter{Title: ch.Title, Text: ch.Text})
		levels = append(levels, ch.Level)
	}

	body, spans := text.Assemble(chapters)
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
	title := strings.TrimSpace(doc.Title)
	if title == "" {
		title = firstLine(body)
	}

	source := doc.Source
	if source == "" {
		source = "paste"
	}
	nd := store.NewDocument{
		Document: store.Document{
			ID: id, Title: title, SourceKind: source, Text: body, TextHash: hash,
			WordCount: len(strings.Fields(body)),
		},
		Chapters: make([]store.Chapter, 0, len(spans)),
	}

	next := 0
	for i, sp := range spans {
		chapterTitle := sp.Title
		if chapterTitle == "" {
			chapterTitle = title
		}
		level := 1
		if i < len(levels) && levels[i] > 0 {
			level = levels[i]
		}
		nd.Chapters = append(nd.Chapters, store.Chapter{
			ID: fmt.Sprintf("%s:c%d", id, i), Idx: i, Title: chapterTitle, Level: level, Start: sp.Start, End: sp.End,
		})
		for _, cs := range chunk.Split(body[sp.Start:sp.End]) {
			start, end := sp.Start+cs.Start, sp.Start+cs.End
			nd.Chunks = append(nd.Chunks, store.Chunk{
				ID: fmt.Sprintf("%s:%d", id, next), Idx: next, ChapterIdx: i, Start: start, End: end, Text: body[start:end],
			})
			next++
		}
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
