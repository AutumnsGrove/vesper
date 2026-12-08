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

	// The three that depend on what follows them.
	switch key {
	case "st.", "ft.":
		word := nextWord(s, end)
		capitalised := word != "" && unicode.IsUpper(firstRune(word))
		switch {
		case key == "st." && capitalised:
			expansion = "Saint"
		case key == "st.":
			expansion = "Street"
		case capitalised:
			expansion = "Fort"
		default:
			expansion = "Feet"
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
	// the stop it lost, so the engine pauses there instead of running the next sentence on.
	//
	// Only at a real end of sentence: end of the text, end of a line, or immediately before a quotation
	// mark, which is deleted from the spoken form and would otherwise swallow the stop. A capitalised
	// name after "St." mid-sentence ("St. Swithin's") is a name, not a new sentence.
	if end == len(s) {
		expansion += "."
	} else if next, _ := utf8.DecodeRuneInString(s[end:]); next == '\n' || isQuote(next) {
		expansion += "."
	}
	return expansion, end - i, true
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
