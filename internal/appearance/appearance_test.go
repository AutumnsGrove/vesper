package appearance

import (
	"errors"
	"math"
	"testing"
)

func TestTheDefaultIsValidAndRoundTrips(t *testing.T) {
	d := Default()
	if err := d.Validate(); err != nil {
		t.Fatalf("default is invalid: %v", err)
	}
	back, err := Parse(d.JSON())
	if err != nil || back != d {
		t.Fatalf("round trip = %+v, %v; want %+v", back, err, d)
	}
}

func TestValidateRefusesWhatTheBoardDoesNotOffer(t *testing.T) {
	cases := map[string]func(*Settings){
		"an unknown color":     func(s *Settings) { s.Pill = "magenta" },
		"an unknown typeface":  func(s *Settings) { s.Typeface = "comic" },
		"text too small":       func(s *Settings) { s.TextSize = MinSize - 1 },
		"text too large":       func(s *Settings) { s.TextSize = MaxSize + 1 },
		"spacing too tight":    func(s *Settings) { s.LineHeight = 1.0 },
		"spacing too loose":    func(s *Settings) { s.LineHeight = 3 },
		"spacing that is NaN":  func(s *Settings) { s.LineHeight = math.NaN() },
		"spacing that is +Inf": func(s *Settings) { s.LineHeight = math.Inf(1) },
	}
	for name, mutate := range cases {
		s := Default()
		mutate(&s)
		if err := s.Validate(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: Validate = %v, want ErrInvalid", name, err)
		}
	}
	for _, p := range Pills {
		s := Default()
		s.Pill = p
		if err := s.Validate(); err != nil {
			t.Errorf("pill %q refused: %v", p, err)
		}
	}
}

func TestParseRefusesAStoredRowThatNoLongerValidates(t *testing.T) {
	if _, err := Parse(`{"pill":"retired","typeface":"atkinson","text_size":20,"line_height":1.7}`); err == nil {
		t.Error("a retired color parsed")
	}
	if _, err := Parse(`not json`); err == nil {
		t.Error("garbage parsed")
	}
}
