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
	"strings"

	"github.com/AutumnsGrove/vesper/internal/fetch"
)

// Source is what she asked us to read: a pasted text, a link, or the bytes of a file she uploaded.
type Source struct {
	Text string
	URL  string
	Data []byte
	// Name is a filename or a link's own title, used for the title fallback and to know what we were given.
	// A file's name is also how the format is recognised when the browser sends no useful content type.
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

	// Stats is diagnostics for the log line, never part of the document: how the chapter list was found and
	// how many of its entries actually fired. A book read wrongly shows up here before anywhere else.
	Stats Stats
}

// fromFile reads an uploaded file. An epub is a zip, and the name is the fallback when the browser sends
// octet-stream for everything, which is most of them.
func fromFile(src Source) (Doc, error) {
	if len(src.Data) > MaxUpload {
		return Doc{}, fmt.Errorf("%w: %d bytes", ErrTooLarge, len(src.Data))
	}
	switch {
	case isEPUB(src):
		return ReadEPUB(src.Data)
	case isMarkdown(src):
		return ReadMarkdown(src.Data, src.Name)
	case isText(src):
		return ReadText(src.Data, src.Name)
	}
	return Doc{}, fmt.Errorf("%w: %q is not a book this box reads", ErrUnsupported, src.Name)
}

// isEPUB asks the file itself before the extension: a zip whose first entry is the epub mimetype, or an
// archive with the mimetype stored, is a book whatever it is called.
func isEPUB(src Source) bool {
	if strings.HasSuffix(strings.ToLower(src.Name), ".epub") {
		return true
	}
	// "PK" is a zip. Any other zip will be refused by the container check with a clear sentence.
	return len(src.Data) > 4 && string(src.Data[:4]) == "PK\x03\x04"
}

func isMarkdown(src Source) bool {
	name := strings.ToLower(src.Name)
	return strings.HasSuffix(name, ".md") || strings.HasSuffix(name, ".markdown")
}

func isText(src Source) bool {
	name := strings.ToLower(src.Name)
	return strings.HasSuffix(name, ".txt") || strings.HasSuffix(name, ".text")
}

// The intake's bounds. MaxUpload is what the HTTP layer accepts; MaxText is the ceiling on the *normalised*
// text, which only the package that normalises can check, so it is enforced where the document is built.
const (
	MaxUpload = 25 << 20
	MaxText   = 4 << 20
)

// ErrNotBook is a file that is not a readable book: not a zip, no container, no spine, nothing to read. It is
// the client's file, so it is a 400, and every one of those paths has to wrap it or the API logs a bad upload
// as a fault on the box.
var ErrNotBook = errors.New("that file is not a book this box can read")

// ErrTooLarge is a file over the upload bound, which is a 413 with the number in it.
var ErrTooLarge = errors.New("the file is larger than the upload bound")

// ErrUnsupported is a source this box cannot read yet. The API answers it with 501 and a sentence that says
// what to do instead, so a half-built format never looks like a broken one.
var ErrUnsupported = errors.New("this box cannot read that yet")

// Ingest reads a source. It dispatches on which field is set and refuses anything it cannot read rather than
// guessing, so a caller always knows whether it got a document or a refusal.
//
// The fetcher is an argument and not a package global because only a link needs one: a test that reads a link
// points it at its own server, and a paste never opens a socket at all.
func Ingest(ctx context.Context, src Source, f fetch.Fetcher) (Doc, error) {
	if err := ctx.Err(); err != nil {
		return Doc{}, err
	}
	switch {
	case src.URL != "":
		return ReadURL(ctx, src.URL, f)
	case len(src.Data) > 0:
		return fromFile(src)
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
