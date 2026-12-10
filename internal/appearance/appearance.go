// Package appearance is how the reading pane looks: the highlight color, the typeface, the size and the line
// spacing. It owns what values are allowed, so the API can refuse the rest with a reason, and nothing else.
// The colors themselves are the frontend's (they are oklch values in CSS); here they are only names.
package appearance

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// Pills are the eight highlight colors of the Appearance board (D26). The pill color is a setting, never a
// constant (AGENTS.md).
var Pills = []string{"amber", "coral", "rose", "violet", "sky", "teal", "green", "chalk"}

// Typefaces are the three the board offers. All are bundled or system faces (AGENTS.md).
var Typefaces = []string{"atkinson", "lexend", "serif"}

// The ranges of the two sliders, in px and as a line-height multiplier.
const (
	MinSize    = 16
	MaxSize    = 32
	MinSpacing = 1.3
	MaxSpacing = 2.2
)

// ErrInvalid is a value this package refuses. Its message says which and what is allowed.
var ErrInvalid = errors.New("invalid appearance")

// Settings is one complete look. There are no partial ones: a client sends all four, so a stored row is
// never half a thought.
type Settings struct {
	Pill       string  `json:"pill"`
	Typeface   string  `json:"typeface"`
	TextSize   int     `json:"text_size"`
	LineHeight float64 `json:"line_height"`
}

// Default is what a library that has never been customised shows: the board's own first choices.
func Default() Settings {
	return Settings{Pill: "amber", Typeface: "atkinson", TextSize: 20, LineHeight: 1.7}
}

// Validate reports the first thing wrong with s.
func (s Settings) Validate() error {
	switch {
	case !slices.Contains(Pills, s.Pill):
		return fmt.Errorf("%w: pill must be one of %v", ErrInvalid, Pills)
	case !slices.Contains(Typefaces, s.Typeface):
		return fmt.Errorf("%w: typeface must be one of %v", ErrInvalid, Typefaces)
	case s.TextSize < MinSize || s.TextSize > MaxSize:
		return fmt.Errorf("%w: text_size must be from %d to %d", ErrInvalid, MinSize, MaxSize)
	// Written so a NaN fails too: every comparison with it is false.
	case !(s.LineHeight >= MinSpacing && s.LineHeight <= MaxSpacing):
		return fmt.Errorf("%w: line_height must be from %.1f to %.1f", ErrInvalid, MinSpacing, MaxSpacing)
	}
	return nil
}

// JSON is the stored form.
func (s Settings) JSON() string {
	b, _ := json.Marshal(s) // a string, a string, an int and a checked float: cannot fail
	return string(b)
}

// Parse reads a stored look. A row that no longer validates (a color retired in a later build) is an error
// the caller answers with the default rather than a page that will not draw.
func Parse(raw string) (Settings, error) {
	var s Settings
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		return Settings{}, fmt.Errorf("stored appearance %q: %w", raw, err)
	}
	return s, s.Validate()
}
