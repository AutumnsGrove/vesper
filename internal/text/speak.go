package text

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Spoken is the string a speech engine is given, plus the map back to the canonical text.
//
// The map is a list of pieces that tile Text: every byte of Text belongs to exactly one piece. A piece
// whose spoken and canonical spans are the same length is a copy, so a byte maps to the byte the same
// distance into the canonical span. A piece of a different length is a replacement: every byte of it
// maps to the canonical span it replaced. The canonical spans are never decreasing, but they may have
// gaps, because deleted punctuation belongs to no piece.
type Spoken struct {
	Text   string
	Pieces []Piece
}

// Piece is one run of the spoken text and the canonical run it came from. Offsets are bytes.
type Piece struct {
	SpokenStart    int
	SpokenEnd      int
	CanonicalStart int
	CanonicalEnd   int
}

// Span is a half-open byte range into a string, exactly like a slice.
type Span struct {
	Start int
	End   int
}

// identity reports whether the piece is a copy, and can therefore be mapped byte for byte.
func (p Piece) identity() bool {
	return p.SpokenEnd-p.SpokenStart == p.CanonicalEnd-p.CanonicalStart
}

// Canonical maps a span of the spoken text back to the canonical text. It is false when the span is
// empty, out of bounds, or not covered by any piece, which means the caller has a bug rather than a
// missing rule.
func (s Spoken) Canonical(spoken Span) (Span, bool) {
	if spoken.Start < 0 || spoken.End > len(s.Text) || spoken.Start >= spoken.End {
		return Span{}, false
	}
	first := s.locate(spoken.Start)
	if first < 0 {
		return Span{}, false
	}

	out := Span{Start: s.mapStart(first, spoken.Start)}
	out.End = out.Start
	for i := first; i < len(s.Pieces) && s.Pieces[i].SpokenStart < spoken.End; i++ {
		at := min(spoken.End, s.Pieces[i].SpokenEnd)
		out.End = s.mapEnd(i, at)
	}
	return out, true
}

// locate finds the piece containing a spoken offset.
func (s Spoken) locate(off int) int {
	i := sort.Search(len(s.Pieces), func(i int) bool { return s.Pieces[i].SpokenEnd > off })
	if i == len(s.Pieces) || s.Pieces[i].SpokenStart > off {
		return -1
	}
	return i
}

func (s Spoken) mapStart(i, off int) int {
	p := s.Pieces[i]
	if p.identity() {
		return p.CanonicalStart + (off - p.SpokenStart)
	}
	return p.CanonicalStart
}

func (s Spoken) mapEnd(i, off int) int {
	p := s.Pieces[i]
	if p.identity() {
		return p.CanonicalStart + (off - p.SpokenStart)
	}
	return p.CanonicalEnd
}

// Speak returns the spoken form of the canonical text and the map back to it.
//
// Only the rules with a measured reason are here. Each one was found by running the text through the
// engine's own g2p and looking at what it produced (docs/spikes/2026-12-08-g2p-stress.md):
//
//   - quotation marks are deleted. Misaki passes them into the phoneme stream as glyphs (“dˈOnt”), so
//     the engine is being handed characters that are not speech.
//   - dashes and ellipses become a comma pause. They reach the model as punctuation it ignores, and a
//     comma is what a person reading aloud does at that mark.
//   - a measured set of abbreviations is expanded, because the g2p either marks them unknown (❓) or
//     says the wrong word: "Mar." is "mar", "Gen." is "jen", "No." is "no". A month is not a month
//     just because it is spelled like one.
//
// Numbers, money and years are deliberately not touched: `£12.99` is already "twelve pounds and ninety
// nine pence" and `1972` is already "nineteen seventy-two". Expanding them here would add a second
// spelling of the same words and a second place for the two to disagree.
func Speak(canonical string) Spoken {
	e := emitter{b: make([]byte, 0, len(canonical))}
	for i := 0; i < len(canonical); {
		r, size := utf8.DecodeRuneInString(canonical[i:])

		if expansion, width, ok := abbreviation(canonical, i); ok {
			e.emit(expansion, i, i+width)
			i += width
			continue
		}

		// A ligature is one glyph that stands for two or three letters. The display keeps it; the voice
		// gets the letters, because the engine has never met the glyph.
		if folded, ok := ligatures[r]; ok {
			e.emit(folded, i, i+size)
			i += size
			continue
		}

		switch {
		case isDash(r):
			e.trimSpace()
			start := i
			i += size
			atLineStart := lineStart(canonical, start)
			for i < len(canonical) && canonical[i] == ' ' {
				i++
			}
			switch {
			case atLineStart:
				// A dash that opens a line is an interruption or a change of speaker. It is a pause,
				// not a comma at the start of a sentence.
				e.emit("", start, i)
			case e.alreadyPaused():
				// "He paused, — then left" already has its pause. A second comma is a stutter, but the
				// words either side still need the space the dash was standing on.
				e.emit(" ", start, i)
			default:
				e.emit(", ", start, i)
			}
			continue
		case r == '…' || strings.HasPrefix(canonical[i:], "..."):
			e.trimSpace()
			start := i
			i += size
			if r != '…' {
				for i < len(canonical) && canonical[i] == '.' {
					i++
				}
			}
			for i < len(canonical) && canonical[i] == ' ' {
				i++
			}
			if e.alreadyPaused() {
				e.emit(" ", start, i)
				continue
			}
			e.emit(", ", start, i)
			continue
		case isQuote(r):
			// An apostrophe is inside a word: Don't, the '90s, Oakes' book. A quotation mark is not.
			if (r == '\'' || r == '’') && i > 0 && i+size < len(canonical) {
				prev, _ := utf8.DecodeLastRuneInString(canonical[:i])
				next, _ := utf8.DecodeRuneInString(canonical[i+size:])
				if isWordRune(prev) && isWordRune(next) {
					e.copyRune(canonical, i, i+size)
					i += size
					continue
				}
			}
			i += size // deleted: it is a glyph, not a sound
			continue
		default:
			e.copyRune(canonical, i, i+size)
			i += size
		}
	}
	return e.finish()
}

// emitter builds the spoken text and its pieces in one pass.
type emitter struct {
	b      []byte
	pieces []Piece
}

// copyRune copies one canonical rune unchanged, extending the current copy piece when it is contiguous.
func (e *emitter) copyRune(s string, start, end int) {
	spokenStart := len(e.b)
	e.b = append(e.b, s[start:end]...)
	spokenEnd := len(e.b)

	if n := len(e.pieces); n > 0 {
		last := &e.pieces[n-1]
		if last.SpokenEnd == spokenStart && last.identity() && last.CanonicalEnd == start {
			last.SpokenEnd = spokenEnd
			last.CanonicalEnd = end
			return
		}
	}
	e.pieces = append(e.pieces, Piece{spokenStart, spokenEnd, start, end})
}

// emit appends a replacement: the spoken text and the canonical span it stands for. An empty spoken
// text is a deletion, and leaves no piece behind.
func (e *emitter) emit(spoken string, canonicalStart, canonicalEnd int) {
	if spoken == "" {
		return
	}
	start := len(e.b)
	e.b = append(e.b, spoken...)
	e.pieces = append(e.pieces, Piece{start, len(e.b), canonicalStart, canonicalEnd})
}

// alreadyPaused reports whether the last thing written is punctuation that already pauses, so a dash or
// an ellipsis right after it must not add a second comma.
func (e *emitter) alreadyPaused() bool {
	if len(e.b) == 0 {
		return false
	}
	switch e.b[len(e.b)-1] {
	case ',', ';', ':', '.':
		return true
	}
	return false
}

// trimSpace removes one space just written, so a replacement can stand where the canonical text had a
// space before the punctuation it is replacing ("was — as" becomes "was, as", not "was , as").
func (e *emitter) trimSpace() {
	if len(e.b) == 0 || e.b[len(e.b)-1] != ' ' {
		return
	}
	e.b = e.b[:len(e.b)-1]

	n := len(e.pieces)
	if n == 0 {
		return
	}
	last := &e.pieces[n-1]
	if last.SpokenEnd != len(e.b)+1 {
		return
	}
	// Identity has to be read before the lengths change: shrinking only one side is how a copy piece
	// silently became a replacement, and a word before a dash then mapped to its whole run.
	wasCopy := last.identity()
	last.SpokenEnd--
	if wasCopy && last.CanonicalEnd > last.CanonicalStart {
		last.CanonicalEnd--
	}
	if last.SpokenEnd == last.SpokenStart {
		e.pieces = e.pieces[:n-1]
	}
}

// finish trims a trailing space a replacement may have left and returns the value.
func (e *emitter) finish() Spoken {
	text := string(e.b)
	if strings.HasSuffix(text, " ") {
		text = text[:len(text)-1]
		if n := len(e.pieces); n > 0 {
			last := &e.pieces[n-1]
			if last.SpokenEnd == len(text)+1 {
				wasCopy := last.identity()
				last.SpokenEnd = len(text)
				if wasCopy && last.CanonicalEnd > last.CanonicalStart {
					last.CanonicalEnd--
				}
				if last.SpokenEnd == last.SpokenStart {
					e.pieces = e.pieces[:n-1]
				}
			}
		}
	}
	return Spoken{Text: text, Pieces: e.pieces}
}

// ligatures are the Latin presentation forms that mean letters. Kept apart from the punctuation rules
// because each one is replaced by more than one byte, like an abbreviation.
var ligatures = map[rune]string{
	'\ufb00': "ff",
	'\ufb01': "fi",
	'\ufb02': "fl",
	'\ufb03': "ffi",
	'\ufb04': "ffl",
	'\ufb05': "st",
	'\ufb06': "st",
}

func isDash(r rune) bool {
	return r == '—' || r == '–' || r == '―'
}

func isQuote(r rune) bool {
	switch r {
	case '"', '\u201c', '\u201d', '\u201e', '\u00ab', '\u00bb', '\u2039', '\u203a', '\u2018', '\u2019', '\'':
		return true
	}
	return false
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// lineStart reports whether everything before i on its line is whitespace.
func lineStart(s string, i int) bool {
	for j := i; j > 0; j-- {
		switch s[j-1] {
		case '\n':
			return true
		case ' ', '\t':
			continue
		default:
			return false
		}
	}
	return true
}
