package voice

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// fake is a driver whose answers the test scripts, and which counts what it was asked.
type fake struct {
	name     string
	model    string
	probeErr error
	speakErr error
	probes   int
	speaks   int
	// blockUntilDone makes Speak wait for its context, to prove the chain bounds a render.
	blockUntilDone bool
}

func (f *fake) Name() string { return f.name }
func (f *fake) Model() string {
	if f.model == "" {
		return ModelKokoro
	}
	return f.model
}

func (f *fake) Capability() Capability { return Capability{Timings: "word"} }

func (f *fake) Probe(context.Context) error {
	f.probes++
	return f.probeErr
}

func (f *fake) Speak(ctx context.Context, req Request) (Result, error) {
	f.speaks++
	if f.blockUntilDone {
		<-ctx.Done()
		return Result{}, ctx.Err()
	}
	if f.speakErr != nil {
		return Result{}, f.speakErr
	}
	return Result{Audio: []byte(f.name), Source: f.name, Voice: req.Voice}, nil
}

// clock is a time the test moves by hand.
type clock struct{ now time.Time }

func (c *clock) Now() time.Time          { return c.now }
func (c *clock) advance(d time.Duration) { c.now = c.now.Add(d) }

func newClock() *clock { return &clock{now: time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)} }

var req = Request{Text: "Hello there.", Model: ModelKokoro, Voice: "af_heart"}

func TestTheFirstHealthyEntryAnswersAndTheRestAreNotAsked(t *testing.T) {
	air, mini := &fake{name: "air"}, &fake{name: "mini"}
	chain := NewChain([]Driver{air, mini}, Options{Now: newClock().Now})

	res, err := chain.Speak(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if res.Source != "air" {
		t.Errorf("answered by %q, want air", res.Source)
	}
	if mini.probes != 0 || mini.speaks != 0 {
		t.Errorf("the second entry was touched (%d probes, %d speaks) though the first answered", mini.probes, mini.speaks)
	}
}

func TestAFailedProbeFallsThroughAndSaysWhy(t *testing.T) {
	air := &fake{name: "air", probeErr: errors.New("connection refused")}
	mini := &fake{name: "mini"}
	chain := NewChain([]Driver{air, mini}, Options{Now: newClock().Now})

	res, err := chain.Speak(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if res.Source != "mini" {
		t.Errorf("answered by %q, want mini", res.Source)
	}
	if air.speaks != 0 {
		t.Error("a box that failed its probe was asked to render anyway")
	}
}

func TestEveryEntryFailingReportsEachReason(t *testing.T) {
	air := &fake{name: "air", speakErr: errors.New("model is still loading")}
	mini := &fake{name: "mini", probeErr: errors.New("timeout")}
	chain := NewChain([]Driver{air, mini}, Options{Now: newClock().Now})

	_, err := chain.Speak(t.Context(), req)

	if !errors.Is(err, ErrNoVoice) {
		t.Fatalf("error = %v, want ErrNoVoice", err)
	}
	for _, want := range []string{"air: model is still loading", "mini: timeout"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err, want)
		}
	}
}

func TestThreeFailuresOpenTheBreakerAndASleepingBoxCostsOneTimeoutNotOnePerChunk(t *testing.T) {
	clk := newClock()
	air := &fake{name: "air", probeErr: errors.New("timeout")}
	mini := &fake{name: "mini"}
	chain := NewChain([]Driver{air, mini}, Options{Now: clk.Now})

	for range 10 {
		if _, err := chain.Speak(t.Context(), req); err != nil {
			t.Fatal(err)
		}
	}

	if air.probes != DefaultThreshold {
		t.Errorf("the dead box was probed %d times in ten chunks, want %d (the breaker should open)", air.probes, DefaultThreshold)
	}
	if got := chain.Statuses()[0]; got.OpenUntil.IsZero() || got.Failures != DefaultThreshold {
		t.Errorf("status = %+v, want an open breaker after %d failures", got, DefaultThreshold)
	}
}

func TestTheBreakerHalfOpensAfterTheCooldownAndOneFailureReopensIt(t *testing.T) {
	clk := newClock()
	air := &fake{name: "air", probeErr: errors.New("timeout")}
	mini := &fake{name: "mini"}
	chain := NewChain([]Driver{air, mini}, Options{Now: clk.Now})
	for range DefaultThreshold {
		_, _ = chain.Speak(t.Context(), req)
	}
	probesWhenOpened := air.probes

	clk.advance(DefaultCooldown - time.Second)
	_, _ = chain.Speak(t.Context(), req)
	if air.probes != probesWhenOpened {
		t.Fatal("the box was probed before the cooldown was over")
	}

	clk.advance(2 * time.Second)
	_, _ = chain.Speak(t.Context(), req)
	if air.probes != probesWhenOpened+1 {
		t.Fatalf("probes = %d, want one trial after the cooldown", air.probes)
	}

	_, _ = chain.Speak(t.Context(), req)
	if air.probes != probesWhenOpened+1 {
		t.Errorf("the box was tried a second time at once: one failed trial should reopen the breaker, not need three more")
	}
}

func TestARecoveredBoxIsUsedAgainAndItsCountResets(t *testing.T) {
	clk := newClock()
	air := &fake{name: "air", probeErr: errors.New("asleep")}
	mini := &fake{name: "mini"}
	chain := NewChain([]Driver{air, mini}, Options{Now: clk.Now})
	for range DefaultThreshold {
		_, _ = chain.Speak(t.Context(), req)
	}

	air.probeErr = nil
	clk.advance(DefaultCooldown + time.Second)
	res, err := chain.Speak(t.Context(), req)

	if err != nil || res.Source != "air" {
		t.Fatalf("got %q, %v; want the recovered box to answer", res.Source, err)
	}
	if got := chain.Statuses()[0]; got.Failures != 0 || !got.OpenUntil.IsZero() || got.LastError != "" {
		t.Errorf("status after recovery = %+v, want it clean", got)
	}
}

func TestASuccessVouchesForTheBoxSoARunDoesNotProbeEveryChunk(t *testing.T) {
	clk := newClock()
	air := &fake{name: "air"}
	chain := NewChain([]Driver{air}, Options{Now: clk.Now})

	for range 20 {
		if _, err := chain.Speak(t.Context(), req); err != nil {
			t.Fatal(err)
		}
	}
	if air.probes != 1 {
		t.Errorf("twenty chunks probed %d times, want 1", air.probes)
	}

	clk.advance(trustedFor + time.Second)
	_, _ = chain.Speak(t.Context(), req)
	if air.probes != 2 {
		t.Errorf("probes = %d after the trust lapsed, want 2", air.probes)
	}
}

func TestARejectedRequestStopsTheChainAndIsNotTheBoxsFault(t *testing.T) {
	air := &fake{name: "air", speakErr: Rejected("voice %q is not cached", "nope")}
	paid := &fake{name: "paid"}
	chain := NewChain([]Driver{air, paid}, Options{Now: newClock().Now})

	for range 5 {
		_, err := chain.Speak(t.Context(), req)
		if !errors.Is(err, ErrRejected) {
			t.Fatalf("error = %v, want ErrRejected", err)
		}
	}

	if paid.probes != 0 || paid.speaks != 0 {
		t.Error("a request the first box refused was sent on to the next, which may cost money")
	}
	if got := chain.Statuses()[0]; got.Failures != 0 || !got.OpenUntil.IsZero() {
		t.Errorf("five rejected requests tripped the breaker: %+v", got)
	}
}

func TestACancelledCallerIsNobodysFailure(t *testing.T) {
	air := &fake{name: "air", blockUntilDone: true}
	chain := NewChain([]Driver{air}, Options{Now: newClock().Now})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := chain.Speak(ctx, req)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if got := chain.Statuses()[0]; got.Failures != 0 {
		t.Errorf("a cancelled request counted as %d failure(s) against the box", got.Failures)
	}
}

func TestARenderIsBoundedByTheSpeakTimeout(t *testing.T) {
	air := &fake{name: "air", blockUntilDone: true}
	chain := NewChain([]Driver{air}, Options{Now: newClock().Now, SpeakTimeout: 20 * time.Millisecond})

	_, err := chain.Speak(t.Context(), req)

	if !errors.Is(err, ErrNoVoice) {
		t.Fatalf("error = %v, want ErrNoVoice: a hung box is a failure, not a hang", err)
	}
	if got := chain.Statuses()[0]; got.Failures != 1 {
		t.Errorf("failures = %d, want 1", got.Failures)
	}
}

func TestOnlyEntriesThatServeTheModelAreTried(t *testing.T) {
	kokoro := &fake{name: "air"}
	other := &fake{name: "other", model: "some-other-model"}
	chain := NewChain([]Driver{kokoro, other}, Options{Now: newClock().Now})

	res, err := chain.Speak(t.Context(), Request{Text: "Hi.", Model: "some-other-model", Voice: "v"})

	if err != nil || res.Source != "other" {
		t.Fatalf("got %q, %v; want the entry that serves the model", res.Source, err)
	}
	if kokoro.probes != 0 {
		t.Error("an entry for a different model was probed")
	}
	if _, err := chain.Speak(t.Context(), Request{Text: "Hi.", Model: "nobody-has-this", Voice: "v"}); !errors.Is(err, ErrNoVoice) {
		t.Errorf("a model no entry serves gave %v, want ErrNoVoice", err)
	}
	if !chain.Serves(ModelKokoro) || chain.Serves("nobody-has-this") {
		t.Error("Serves disagrees with the configured entries")
	}
}

// voicer is a fake that can also list voices.
type voicer struct {
	fake
	voices []string
	err    error
}

func (v *voicer) Voices(context.Context) ([]string, error) { return v.voices, v.err }

func TestTheCatalogueGroupsEntriesUnderTheirModelInChainOrder(t *testing.T) {
	chain := NewChain([]Driver{
		&fake{name: "air"},
		&fake{name: "paid", model: "other-model"},
		&fake{name: "mini"},
	}, Options{Now: newClock().Now})

	got := chain.Catalogue()

	if len(got) != 2 || got[0].ID != ModelKokoro || got[1].ID != "other-model" {
		t.Fatalf("catalogue = %+v, want kokoro then other-model", got)
	}
	if len(got[0].Entries) != 2 || got[0].Entries[0].Name != "air" || got[0].Entries[1].Name != "mini" {
		t.Errorf("kokoro entries = %+v, want air then mini", got[0].Entries)
	}
	if got[0].Capability.Timings != "word" {
		t.Errorf("capability = %+v", got[0].Capability)
	}
}

func TestVoicesComeFromTheFirstEntryThatCanSay(t *testing.T) {
	asleep := &voicer{fake: fake{name: "air"}, err: errors.New("timeout")}
	awake := &voicer{fake: fake{name: "mini"}, voices: []string{"af_heart"}}
	chain := NewChain([]Driver{asleep, awake}, Options{Now: newClock().Now})

	got, err := chain.Voices(t.Context(), ModelKokoro)

	if err != nil || len(got) != 1 || got[0] != "af_heart" {
		t.Fatalf("Voices = %v, %v; want the second entry's list", got, err)
	}
	if _, err := chain.Voices(t.Context(), "nobody-has-this"); !errors.Is(err, ErrNoVoice) {
		t.Errorf("a model no entry serves gave %v, want ErrNoVoice", err)
	}
}
