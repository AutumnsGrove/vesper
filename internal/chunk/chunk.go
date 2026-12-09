// Package chunk cuts canonical text into the units that get narrated: one sentence each, and never more than
// MaxWords or MaxBytes (PLAN.md, "Aligning words to audio"; D4).
//
// It is a pure function of the string, and that matters more than it looks. A segment is addressed by
// sha256(text + spec) (D10), so if the same document could be cut two ways, saving it twice would render
// twice and spend twice. Nothing here reads a clock, a config or a model, and the offsets it returns are
// into the string it was given, the one coordinate space the whole system has (AGENTS.md).
package chunk

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// The bounds. MaxBytes is the intake table's 900 characters, which is inside every provider's request limit
// with room to spare; MaxWords is the plan's 40, past which a sentence is split at its clauses so no job is
// long.
const (
	MaxBytes = 900
	MaxWords = 40
)

// Span is a half-open byte range into the string that was split, exactly like a slice.
type Span struct {
	Start int
	End   int
}

// Split returns the chunks of s in order. Every byte that is not whitespace belongs to exactly one chunk, a
// chunk never starts or ends on whitespace, and no chunk crosses a blank line, so a paragraph break is always
// a chunk break.
func Split(s string) []Span {
	var out []Span
	for _, para := range paragraphs(s) {
		for _, sentence := range sentences(s, para) {
			out = append(out, fit(s, sentence)...)
		}
	}
	return out
}

// paragraphs are the runs of non-blank lines. Normalise leaves one blank line between paragraphs, so a
// blank line is the one structural boundary the text still carries.
func paragraphs(s string) []Span {
	var out []Span
	start := -1
	end := 0
	for offset := 0; offset < len(s); {
		next := strings.IndexByte(s[offset:], '\n')
		lineEnd := len(s)
		if next >= 0 {
			lineEnd = offset + next
		}
		if strings.TrimSpace(s[offset:lineEnd]) == "" {
			if start >= 0 {
				out = append(out, trim(s, Span{start, end}))
				start = -1
			}
		} else {
			if start < 0 {
				start = offset
			}
			end = lineEnd
		}
		offset = lineEnd + 1
	}
	if start >= 0 {
		out = append(out, trim(s, Span{start, end}))
	}
	return out
}

// terminals end a sentence, closers may trail them, and openers may precede the next one.
const (
	terminals = ".!?…"
	closers   = "\"'”’)]»*"
	openers   = "\"'“‘([«"
)

// titles never end a sentence, even when a capital letter follows: "Dr. Watson" is one sentence. The list
// is the short set where that is nearly always true. "no", "co" and "inc" are left out on purpose, because
// "I said no. Then he left" is a boundary and the lowercase rule already handles the rest.
var titles = map[string]bool{
	"mr": true, "mrs": true, "ms": true, "mx": true, "dr": true, "prof": true, "rev": true, "gen": true,
	"capt": true, "col": true, "lt": true, "sgt": true, "st": true, "mt": true, "jr": true, "sr": true,
	"vs": true, "fig": true, "hon": true, "sen": true, "gov": true, "e.g": true, "i.e": true,
}

// sentences cuts one paragraph at its sentence ends. A terminal followed by whitespace is a boundary only if
// what follows starts a sentence, which is the rule X1 found by getting it wrong: `"O blow!" and also` is
// one sentence, because a lower-case letter after the closing quote means the speaker is not finished
// (docs/spikes/2026-12-08-x1-read-along.md).
func sentences(s string, p Span) []Span {
	var out []Span
	start := p.Start
	for i := p.Start; i < p.End; {
		r, size := utf8.DecodeRuneInString(s[i:p.End])
		if !strings.ContainsRune(terminals, r) {
			i += size
			continue
		}

		runStart := i
		j := i + size
		for j < p.End {
			next, n := utf8.DecodeRuneInString(s[j:p.End])
			if !strings.ContainsRune(terminals, next) {
				break
			}
			j += n
		}
		for j < p.End {
			next, n := utf8.DecodeRuneInString(s[j:p.End])
			if !strings.ContainsRune(closers, next) {
				break
			}
			j += n
		}

		if j >= p.End {
			i = j
			continue
		}
		if r, _ := utf8.DecodeRuneInString(s[j:p.End]); !unicode.IsSpace(r) {
			// "3.5", "e.g.x", "word.Next": the terminal is inside a token.
			i = j
			continue
		}
		k := j
		for k < p.End {
			next, n := utf8.DecodeRuneInString(s[k:p.End])
			if !unicode.IsSpace(next) {
				break
			}
			k += n
		}
		if !startsSentence(s, k, p.End) || endsAbbreviation(s, p.Start, runStart, j) {
			i = k
			continue
		}
		out = append(out, Span{start, j})
		start = k
		i = k
	}
	if start < p.End {
		out = append(out, trim(s, Span{start, p.End}))
	}
	return out
}

// startsSentence is false when the first letter after any opening quotes or brackets is lower case. A digit
// or a capital starts one; so does anything that is not a letter, since "1." list markers and a stray symbol
// are no reason to glue two thoughts together.
func startsSentence(s string, at, end int) bool {
	for at < end {
		r, size := utf8.DecodeRuneInString(s[at:end])
		if strings.ContainsRune(openers, r) {
			at += size
			continue
		}
		return !unicode.IsLower(r)
	}
	return true
}

// endsAbbreviation reports whether the terminal run [runStart, runEnd) is the full stop of a title or an
// initial rather than the end of a sentence. Only a lone full stop can be one: "Dr!" and "Dr?" are speech.
func endsAbbreviation(s string, floor, runStart, runEnd int) bool {
	if s[runStart:runEnd] != "." {
		return false
	}
	begin := runStart
	for begin > floor {
		r, size := utf8.DecodeLastRuneInString(s[floor:begin])
		if !unicode.IsLetter(r) && r != '.' {
			break
		}
		begin -= size
	}
	word := s[begin:runStart]
	if titles[strings.ToLower(word)] {
		return true
	}
	// An initial: "J. R. R. Tolkien". "I" is excluded, because "so did I. Then" is a sentence end.
	r, size := utf8.DecodeRuneInString(word)
	return word != "" && size == len(word) && unicode.IsUpper(r) && word != "I"
}

// fit returns the span whole if it is within the bounds, and otherwise its clauses grouped greedily into
// pieces that are.
func fit(s string, sentence Span) []Span {
	if within(s, sentence) {
		return []Span{sentence}
	}

	var out []Span
	cur := Span{Start: sentence.Start, End: sentence.Start}
	for _, clause := range clauses(s, sentence) {
		// Clause spans tile the sentence, so the one after a comma begins at the space that follows it. Trimmed
		// here, or a cut at that comma appends a chunk whose text begins with a space.
		clause = trim(s, clause)
		if clause.End <= clause.Start {
			continue
		}
		if cur.End > cur.Start && !within(s, Span{cur.Start, clause.End}) {
			out = append(out, cur)
			cur = Span{Start: clause.Start, End: clause.Start}
		}
		cur.End = clause.End
		// One clause can be over the bound on its own, with nothing to break it but spaces.
		if !within(s, cur) {
			pieces := hardSplit(s, cur)
			out = append(out, pieces[:len(pieces)-1]...)
			cur = pieces[len(pieces)-1]
		}
	}
	if cur.End > cur.Start {
		out = append(out, cur)
	}
	return out
}

// clauses cuts a sentence after each comma, semicolon or colon that is followed by whitespace, so "1,000" and
// "10:30" stay whole. The spans tile the sentence: each clause starts where the last one ended.
func clauses(s string, sentence Span) []Span {
	var out []Span
	start := sentence.Start
	for i := sentence.Start; i < sentence.End; i++ {
		if (s[i] == ',' || s[i] == ';' || s[i] == ':') && i+1 < sentence.End && s[i+1] == ' ' {
			out = append(out, Span{start, i + 1})
			start = i + 1
		}
	}
	return append(out, Span{start, sentence.End})
}

// hardSplit is the last resort: cut between words, and where a single word is longer than the byte bound, at a
// rune boundary. Any whitespace separates words, as it does for strings.Fields in within: the canonical text
// has only spaces and blank lines, but the bound Split promises is the function's own. The last piece is
// returned unfinished, so the caller can go on appending to it.
func hardSplit(s string, span Span) []Span {
	var out []Span
	start := span.Start
	for {
		end := span.End
		piece := Span{start, end}
		if within(s, piece) {
			return append(out, piece)
		}
		cut := start
		words := 0
		for i := start; i < span.End; {
			j := i
			for w := spaceWidth(s, j, span.End); w > 0; w = spaceWidth(s, j, span.End) {
				j += w
			}
			wordEnd := j
			for wordEnd < span.End && spaceWidth(s, wordEnd, span.End) == 0 {
				_, size := utf8.DecodeRuneInString(s[wordEnd:span.End])
				wordEnd += size
			}
			if wordEnd-start > MaxBytes || words+1 > MaxWords {
				break
			}
			words++
			cut = wordEnd
			i = wordEnd
		}
		if cut == start {
			// A word with no space in it that is over the bound.
			cut = start + MaxBytes
			for cut > start && !utf8.RuneStart(s[cut]) {
				cut--
			}
		}
		out = append(out, trim(s, Span{start, cut}))
		start = cut
		for w := spaceWidth(s, start, span.End); w > 0; w = spaceWidth(s, start, span.End) {
			start += w
		}
		if start >= span.End {
			return out
		}
	}
}

// spaceWidth is the width of the whitespace rune at i, or zero when there is no rune there or it is not
// whitespace.
func spaceWidth(s string, i, end int) int {
	if i >= end {
		return 0
	}
	r, size := utf8.DecodeRuneInString(s[i:end])
	if !unicode.IsSpace(r) {
		return 0
	}
	return size
}

func within(s string, span Span) bool {
	return span.End-span.Start <= MaxBytes && len(strings.Fields(s[span.Start:span.End])) <= MaxWords
}

// trim narrows a span past leading and trailing whitespace.
func trim(s string, span Span) Span {
	for span.Start < span.End {
		r, size := utf8.DecodeRuneInString(s[span.Start:span.End])
		if !unicode.IsSpace(r) {
			break
		}
		span.Start += size
	}
	for span.End > span.Start {
		r, size := utf8.DecodeLastRuneInString(s[span.Start:span.End])
		if !unicode.IsSpace(r) {
			break
		}
		span.End -= size
	}
	return span
}
