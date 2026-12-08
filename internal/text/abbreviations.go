package text

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// expansions are the abbreviations the engine gets wrong.
//
// Every entry was measured, not guessed: the abbreviation was run through the same g2p the voice box
// uses and the phonemes were compared with the spoken words (docs/spikes/2026-12-08-g2p-stress.md).
// Abbreviations that already read correctly are deliberately absent: "Dr." is already "doctor", "Mr."
// and "Mrs." are right, "p.m." is already "P M", "etc." is already "et cetera". A second spelling of a
// word that already works is a second place for the two to disagree.
//
// The values are Title case; a lowercase abbreviation gets a lowercase expansion.
var expansions = map[string]string{
	// Months. Most are marked unknown; "Mar." and "Jun." are "ok" but say "mar" and "jun".
	"jan.":  "January",
	"feb.":  "February",
	"mar.":  "March",
	"apr.":  "April",
	"jun.":  "June",
	"jul.":  "July",
	"aug.":  "August",
	"sep.":  "September",
	"sept.": "September",
	"oct.":  "October",
	"nov.":  "November",
	"dec.":  "December",

	// Places and people. "Ave." says "ava", "Co." says "co", "Mt." is unknown.
	"ave.":  "Avenue",
	"rd.":   "Road",
	"mt.":   "Mount",
	"jr.":   "Junior",
	"sr.":   "Senior",
	"inc.":  "Incorporated",
	"co.":   "Company",
	"capt.": "Captain",
	"gen.":  "General",
	"prof.": "Professor",
	"rev.":  "Reverend",
	"dept.": "Department",

	// Measure and structure.
	"hr.":     "hour",
	"hrs.":    "hours",
	"ch.":     "chapter",
	"chs.":    "chapters",
	"pp.":     "pages",
	"approx.": "approximately",

	// Latin, which the g2p spells out letter by letter.
	"e.g.": "for example",
	"i.e.": "that is",
	"vs.":  "versus",

	// Context decides these two; the table only marks them as candidates.
	"st.": "",
	"ft.": "",
	"no.": "",
}

// expansionKeys are the table's keys, longest first, so "sept." is tried before "sep." and "e.g."
// is not mistaken for a word followed by a period.
var expansionKeys = longestFirst(expansions)

func longestFirst(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if len(keys[i]) != len(keys[j]) {
			return len(keys[i]) > len(keys[j])
		}
		return keys[i] < keys[j]
	})
	return keys
}

// abbreviation reports whether an expandable abbreviation starts at i, and what it should say.
func abbreviation(s string, i int) (string, int, bool) {
	if i > 0 {
		if prev, _ := utf8.DecodeLastRuneInString(s[:i]); isWordRune(prev) {
			return "", 0, false
		}
	}

	var key string
	end := 0
	for _, candidate := range expansionKeys {
		stop := i + len(candidate)
		if stop > len(s) || !strings.EqualFold(s[i:stop], candidate) {
			continue
		}
		// The abbreviation has to end at a word boundary: "Jan." is one, "Jan.x" is not.
		if stop < len(s) {
			if next, _ := utf8.DecodeRuneInString(s[stop:]); isWordRune(next) || next == '.' {
				continue
			}
		}
		key, end = candidate, stop
		break
	}
	if key == "" {
		return "", 0, false
	}
	expansion := expansions[key]

	// The three that depend on their neighbours.
	//
	// "St." and "ft." are not decided by whether the next word is capitalised: most sentences start
	// with a capital, so "on Main St. Then he left" would say "Saint", and "900 ft. Tall" would say
	// "Fort". The preceding token is the stronger evidence: a number ("42nd St.", "900 ft.") means the
	// street or the measure, and a sentence that opens with "St." means the saint.
	switch key {
	case "st.":
		prev, sentenceStart := precedingWord(s, i)
		if looksNumeric(prev) || (!sentenceStart && isCapitalised(prev)) {
			expansion = "Street"
		} else {
			expansion = "Saint"
		}
	case "ft.":
		prev, _ := precedingWord(s, i)
		if looksNumeric(prev) || !isCapitalised(nextWord(s, end)) {
			expansion = "Feet"
		} else {
			expansion = "Fort"
		}
	case "no.":
		word := nextWord(s, end)
		if word == "" || !unicode.IsDigit(firstRune(word)) {
			// "No." as an answer, or "no." at the end of a sentence, is the word itself, and the g2p
			// already says it correctly. Only the numbered sense is an abbreviation.
			return "", 0, false
		}
		expansion = "Number"
	}

	if r, _ := utf8.DecodeRuneInString(s[i:]); unicode.IsLower(r) {
		expansion = lowerFirst(expansion)
	}
	// "She lives on 42nd St." ends a sentence with the abbreviation's own period. Give the spoken form
	// the stop it lost.
	//
	// The signal is the start of another sentence, not a line ending: Normalise keeps single newlines
	// inside a paragraph (a hard-wrapped source is full of them), so `Acme Co.\nfor a year` is one
	// sentence and must not grow a stop. End of the text and a paragraph break are ends; otherwise a
	// capitalised next word is, and quotation marks in between are skipped because the spoken form
	// deletes them.
	//
	// An abbreviation that opens a name is the exception: "St. Swithin's" and "Ft. Worth" are names, not
	// sentences, so the capital after them is the name continuing.
	titleLike := (key == "st." && expansion == "Saint") ||
		(key == "ft." && expansion == "Fort") || key == "mt."
	if word, paragraph, atEnd := following(s, end); !titleLike && (atEnd || paragraph ||
		(word != "" && unicode.IsUpper(firstRune(word)))) {
		expansion += "."
	}
	return expansion, end - i, true
}

// following looks at what comes after an abbreviation: the next word, whether a paragraph break comes
// first, and whether the text ends there. Quotation marks and spaces are skipped; one newline is just
// whitespace, two are a boundary.
func following(s string, from int) (word string, paragraph, atEnd bool) {
	newlines := 0
	for from < len(s) {
		r, size := utf8.DecodeRuneInString(s[from:])
		switch {
		case r == '\n':
			newlines++
			if newlines >= 2 {
				return "", true, false
			}
			from += size
		case r == ' ' || r == '\t' || isQuote(r):
			from += size
		default:
			return nextWord(s, from), false, false
		}
	}
	return "", false, true
}

// precedingWord returns the word before i and whether i begins a sentence (or a paragraph, or the text).
func precedingWord(s string, i int) (string, bool) {
	j := i
	newlines := 0
	for j > 0 {
		r, size := utf8.DecodeLastRuneInString(s[:j])
		if r == '\n' {
			newlines++
		}
		if isWordRune(r) {
			break
		}
		j -= size
	}
	end := j
	for j > 0 {
		r, size := utf8.DecodeLastRuneInString(s[:j])
		if !isWordRune(r) && r != '\'' && r != '’' {
			break
		}
		j -= size
	}
	word := s[j:end]
	if word == "" {
		return "", true
	}
	// Between the word and i: a sentence-ending mark means this is a new sentence, and two newlines
	// mean a new paragraph.
	between := s[end:i]
	return word, newlines >= 2 || strings.ContainsAny(between, ".!?")
}

// isCapitalised reports whether a word starts with an upper-case letter.
func isCapitalised(word string) bool {
	return word != "" && unicode.IsUpper(firstRune(word))
}

// looksNumeric reports whether a word reads as a number: digits, or the number words that precede a
// measure spelled out ("ten ft. tall").
func looksNumeric(word string) bool {
	if word == "" {
		return false
	}
	for _, r := range word {
		if unicode.IsDigit(r) {
			return true
		}
	}
	switch strings.ToLower(word) {
	case "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten",
		"eleven", "twelve", "thirteen", "fourteen", "fifteen", "sixteen", "seventeen",
		"eighteen", "nineteen", "twenty", "thirty", "forty", "fifty", "sixty", "seventy",
		"eighty", "ninety", "hundred", "thousand", "million", "dozen":
		return true
	}
	return false
}

// nextWord returns the word after from, skipping spaces, for the context rules.
func nextWord(s string, from int) string {
	for from < len(s) {
		r, size := utf8.DecodeRuneInString(s[from:])
		if r != ' ' && r != '\t' && r != '\n' {
			break
		}
		from += size
	}
	end := from
	for end < len(s) {
		r, size := utf8.DecodeRuneInString(s[end:])
		if !isWordRune(r) && r != '\'' && r != '’' {
			break
		}
		end += size
	}
	return s[from:end]
}

func firstRune(s string) rune {
	r, _ := utf8.DecodeRuneInString(s)
	return r
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	r, size := utf8.DecodeRuneInString(s)
	return string(unicode.ToLower(r)) + s[size:]
}
