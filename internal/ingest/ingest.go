// Package ingest turns something she handed us into chapters of text: a paste, a file, a link.
//
// It does not own the canonical string. The text it returns is raw chapter text in reading order, and the
// one string every offset in Vesper points into is built from those chapters by text.Assemble, in the
// package that owns the coordinate space. Nothing here hashes, ids, chunks or touches the database, so the
// formats can grow without the store noticing.
package ingest

import (
	"context"
	"errors"
	"fmt"
)

// Source is what she asked us to read. Exactly one of Text or URL is set: a file is read into Text before it
// gets here, because the upload is the HTTP layer's business and not the reader's.
type Source struct {
	Text string
	URL  string
	// Name is a filename or a link's own title, used for the title fallback and to know what we were given.
	Name string
}

// Chapter is one chapter's raw text, its name, and how deep it sits: level 1 is a chapter, level 2 a section
// under one, which is all a markdown heading or an epub's nested contents entry has to say.
type Chapter struct {
	Title string
	Text  string
	Level int
}

// Doc is the extraction result: what the source said it was, and its chapters in reading order. Offsets are
// not here on purpose; text.Assemble computes them once, from these chapters, and nothing else may.
type Doc struct {
	Title    string
	Author   string
	Source   string // the store's SourceKind: "paste", "epub", "md", "txt", "url"
	Chapters []Chapter
}

// The intake's bounds. MaxUpload is what the HTTP layer accepts; MaxText is the ceiling on the *normalised*
// text, which only the package that normalises can check, so it is enforced where the document is built.
const (
	MaxUpload = 25 << 20
	MaxText   = 4 << 20
)

// ErrUnsupported is a source this box cannot read yet. The API answers it with 501 and a sentence that says
// what to do instead, so a half-built format never looks like a broken one.
var ErrUnsupported = errors.New("this box cannot read that yet")

// Ingest reads a source. It dispatches on which field is set and refuses anything it cannot read rather than
// guessing, so a caller always knows whether it got a document or a refusal.
func Ingest(ctx context.Context, src Source) (Doc, error) {
	if err := ctx.Err(); err != nil {
		return Doc{}, err
	}
	if src.URL != "" {
		// S2's fetch lands here, with the address check and the size caps. Until then the refusal is honest
		// about which half is missing.
		return Doc{}, fmt.Errorf("%w: a link arrives with the fetch slice; paste the text for now", ErrUnsupported)
	}
	// Everything else is text, including no text at all: an empty paste is a request with nothing in it, and
	// the document builder refuses it as empty rather than this saying the format is unsupported.
	return fromText(src), nil
}

// fromText is a paste, or a file whose text the HTTP layer already read. One chapter: a text with no
// structure in it has none to find, and inventing some would put offsets in the database nothing can vouch
// for. Its title is the caller's, or the first line later, when the canonical text exists.
func fromText(src Source) Doc {
	return Doc{
		Title:    src.Name,
		Source:   "paste",
		Chapters: []Chapter{{Title: src.Name, Text: src.Text, Level: 1}},
	}
}
