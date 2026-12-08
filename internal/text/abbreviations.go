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
	//
	// A word before "St." is usually the article or preposition in front of a saint's name ("The St.
	// Louis arch", "On St. Mark's Place") and only sometimes a street name ("Main St.", "Elm St.").
	// Capitalisation cannot tell those apart, because both are capitalised; the word itself can. A
	// number is a street for the same reason it is a measure in "900 ft.".
	titleLike := false
	switch key {
	case "st.":
		prev, sentenceStart := precedingWord(s, i)
		switch {
		case looksNumeric(prev):
			expansion = "Street"
		case isLeadingWord(prev):
			// "The St. Louis arch", "On St. Mark's Place", "See St. Mark's".
			expansion = "Saint"
			titleLike = true
		case isSharedNoun(prev) && !isNameContinuation(nextWord(s, end)):
			// "Lake St. was closed" is a street; so is "We drove to King St. Then we left", where the
			// capital belongs to the next sentence rather than to a name. "Lake St. Clair" is the lake's
			// saint. The sentence end wins, because a name only continues when the next word is a name.
			expansion = "Street"
		case isSharedNoun(prev):
			expansion = "Saint"
			titleLike = true
		case !sentenceStart && isCapitalised(prev):
			// "Main St.", "Elm St.": a name that is not introducing anything.
			expansion = "Street"
		default:
			expansion = "Saint"
			titleLike = true
		}
	case "ft.":
		prev, _ := precedingWord(s, i)
		if looksNumeric(prev) || !isCapitalised(nextWord(s, end)) {
			expansion = "Feet"
		} else {
			expansion = "Fort"
			titleLike = true
		}
	case "no.":
		word := nextWord(s, end)
		if word == "" || !unicode.IsDigit(firstRune(word)) {
			// "No." as an answer, or "no." at the end of a sentence, is the word itself, and the g2p
			// already says it correctly. Only the numbered sense is an abbreviation.
			return "", 0, false
		}
		expansion = "Number"
	case "mt.", "capt.", "gen.", "prof.", "rev.":
		// Titles and ranks are followed by a name by construction: "Capt. Smith" is one noun phrase, not
		// a sentence that ends at "Captain".
		titleLike = true
	}

	if r, _ := utf8.DecodeRuneInString(s[i:]); unicode.IsLower(r) {
		expansion = lowerFirst(expansion)
	}
	// "She lives on 42nd St." ends a sentence with the abbreviation's own period. Give the spoken form
	// the stop it lost.
	//
	// The signal is the start of another sentence, not a line ending: Normalise keeps single newlines
	// inside a paragraph (a hard-wrapped source is full of them), so `Acme Co.\nfor a year` is one
	// sentence and must not grow a stop. End of the text and a paragraph break are always ends; a
	// capitalised next word is an end unless the abbreviation is one that opens a name, where the capital
	// is the name continuing rather than a new sentence. `titleLike` is decided above, before the case of
	// the expansion is matched to the abbreviation, so a lowercase "ft." in front of a place name still
	// counts.
	//
	// A title at the end of a sentence still gets its stop: "They climbed Mt." is not a name continuing.
	if word, paragraph, atEnd := following(s, end); atEnd || paragraph ||
		(!titleLike && isCapitalised(word)) {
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

// precedingWord returns the word before i and whether the abbreviation opens a sentence. The second
// answer is what keeps a sentence that ends in a name from turning the next one into a street:
// "He met Mark. St. Louis was next" has a terminal mark between "Mark" and "St.", so it is a new
// sentence and the saint, while "Main St." has only a space between them.
func precedingWord(s string, i int) (word string, sentenceStart bool) {
	j := i
	for j > 0 {
		r, size := utf8.DecodeLastRuneInString(s[:j])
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
	word = s[j:end]
	if word == "" {
		return "", true
	}
	between := s[end:i]
	// The Unicode ellipsis is a sentence pause here too: Speak turns it into a comma, and a sentence
	// that ends "Mark… St. Louis" opens a new one.
	return word, strings.ContainsAny(between, ".!?…") || strings.Count(between, "\n") >= 2
}

// leadingWords introduce a name rather than being one. "The St. Louis arch" and "See St. Mark's" say the
// saint; "Main St." and "Elm St." name a street. The list is deliberately short: an unbounded rule here
// would guess, and the failures are one word in the audio rather than a lost position.
var leadingWords = map[string]bool{
	"the": true, "a": true, "an": true, "this": true, "that": true, "these": true, "those": true,
	"on": true, "at": true, "in": true, "of": true, "to": true, "from": true, "by": true,
	"near": true, "see": true, "visit": true, "and": true, "or": true, "but": true, "for": true,
	"with": true, "via": true, "past": true, "along": true, "around": true, "across": true,
	"behind": true, "beyond": true, "under": true, "over": true, "off": true, "up": true,
	"down": true, "toward": true, "towards": true, "through": true, "between": true,
	"into": true, "onto": true,
}

// sharedNouns introduce a saint when a name follows and name a street otherwise: "Lake St. Clair" is
// the lake's saint, "Lake St. was closed" is a street. The next word tells them apart, which is why
// these cannot live in leadingWords, where every entry is unconditionally a leading word.
var sharedNouns = map[string]bool{
	"mount": true, "lake": true, "port": true, "cape": true, "isle": true, "point": true,
	"pope": true, "king": true, "fort": true,
}

// isSharedNoun reports whether a word can introduce a saint or name a street depending on what follows.
func isSharedNoun(word string) bool {
	return sharedNouns[strings.ToLower(word)]
}

// sentenceOpeners begin a sentence far more often than they continue a name, so a capital after a
// shared noun is a new sentence when it is one of these. A closed class, deliberately: the words are
// pronouns, determiners and the adverbs that open a turn of phrase.
var sentenceOpeners = map[string]bool{
	"then": true, "near": true, "it": true, "he": true, "she": true, "they": true, "we": true,
	"i": true, "you": true, "the": true, "a": true, "an": true, "this": true, "that": true,
	"these": true, "those": true, "there": true, "here": true, "but": true, "so": true,
	"and": true, "or": true, "if": true, "when": true, "while": true, "after": true,
	"before": true, "once": true, "now": true, "later": true, "soon": true,
	"however": true, "therefore": true, "meanwhile": true, "turn": true, "go": true,
	"take": true, "follow": true, "continue": true, "no": true, "yes": true,
}

// isNameContinuation reports whether the word after "St." continues a name, which is what makes a
// shared noun a saint.
func isNameContinuation(next string) bool {
	return isCapitalised(next) && !sentenceOpeners[strings.ToLower(next)]
}

// isLeadingWord reports whether a word introduces a name, so "St." after it is the saint.
func isLeadingWord(word string) bool {
	return leadingWords[strings.ToLower(word)]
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
