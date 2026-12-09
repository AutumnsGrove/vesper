package voice

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
)

// The breaker's numbers are the plan's (PLAN.md, "The chain"): a 500 ms probe, three failures in a row, five
// minutes off. A sleeping laptop then costs one timeout, not one per chunk.
const (
	DefaultProbeTimeout = 500 * time.Millisecond
	DefaultSpeakTimeout = 90 * time.Second
	DefaultThreshold    = 3
	DefaultCooldown     = 5 * time.Minute

	// trustedFor is how long a success vouches for an entry. A run of two hundred sentences should not probe
	// two hundred times; the render itself is the better health check, and it is already being made.
	trustedFor = 30 * time.Second
)

// Options are the chain's knobs. The zero value is the plan's numbers and the real clock, so only a test
// sets any of them.
type Options struct {
	ProbeTimeout time.Duration
	SpeakTimeout time.Duration
	Threshold    int
	Cooldown     time.Duration
	Now          func() time.Time
	Logger       *slog.Logger
}

// Chain tries its drivers in order and short-circuits on the first that answers. Falling through is explicit
// and logged with the reason, never silent, because a later entry may cost money (docs/STANDARDS.md §3).
type Chain struct {
	entries []*entry
	opts    Options
}

// entry is a driver and its breaker. The mutex guards the counters only; it is never held across a call.
type entry struct {
	driver Driver

	mu        sync.Mutex
	failures  int
	openUntil time.Time
	okUntil   time.Time
	lastError string
}

// NewChain returns a chain over drivers, in the order they should be tried.
func NewChain(drivers []Driver, opts Options) *Chain {
	if opts.ProbeTimeout <= 0 {
		opts.ProbeTimeout = DefaultProbeTimeout
	}
	if opts.SpeakTimeout <= 0 {
		opts.SpeakTimeout = DefaultSpeakTimeout
	}
	if opts.Threshold <= 0 {
		opts.Threshold = DefaultThreshold
	}
	if opts.Cooldown <= 0 {
		opts.Cooldown = DefaultCooldown
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.DiscardHandler)
	}
	c := &Chain{opts: opts}
	for _, d := range drivers {
		c.entries = append(c.entries, &entry{driver: d})
	}
	return c
}

// Len is how many entries are configured, whatever state their breakers are in.
func (c *Chain) Len() int { return len(c.entries) }

// Serves reports whether any entry offers the model, so the API can refuse a narration that no entry could
// ever answer instead of queueing it to fail.
func (c *Chain) Serves(model string) bool {
	for _, e := range c.entries {
		if e.driver.Model() == model {
			return true
		}
	}
	return false
}

// Models lists the distinct models the chain can serve, in chain order.
func (c *Chain) Models() []string {
	var out []string
	for _, e := range c.entries {
		m := e.driver.Model()
		if !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	return out
}

// ErrNoVoice is returned when every entry was skipped, refused or failed. The message carries each one's
// reason, which is what an operator needs at 2 a.m.
var ErrNoVoice = errors.New("no voice box answered")

// Speak renders req on the first entry that will. A cancelled context ends it at once and is nobody's
// fault, so it never counts against a breaker. A rejected request ends it too, without trying anything
// further.
func (c *Chain) Speak(ctx context.Context, req Request) (Result, error) {
	var reasons []string
	for _, e := range c.entries {
		name := e.driver.Name()
		if e.driver.Model() != req.Model {
			continue
		}
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		if until, open := e.open(c.opts.Now()); open {
			reasons = append(reasons, fmt.Sprintf("%s: skipped, breaker open until %s", name, until.Format("15:04:05")))
			continue
		}

		if !e.trusted(c.opts.Now()) {
			probeCtx, cancel := context.WithTimeout(ctx, c.opts.ProbeTimeout)
			err := e.driver.Probe(probeCtx)
			cancel()
			if err != nil {
				if ctx.Err() != nil {
					return Result{}, ctx.Err()
				}
				c.fail(e, "probe", err)
				reasons = append(reasons, name+": "+err.Error())
				continue
			}
		}

		speakCtx, cancel := context.WithTimeout(ctx, c.opts.SpeakTimeout)
		res, err := e.driver.Speak(speakCtx, req)
		cancel()
		switch {
		case err == nil:
			e.succeed(c.opts.Now().Add(trustedFor))
			return res, nil
		case ctx.Err() != nil:
			return Result{}, ctx.Err()
		case errors.Is(err, ErrRejected):
			// The request is the problem. The entry answered, so it is healthy.
			e.succeed(c.opts.Now().Add(trustedFor))
			return Result{}, err
		default:
			c.fail(e, "speak", err)
			reasons = append(reasons, name+": "+err.Error())
		}
	}

	if len(reasons) == 0 {
		return Result{}, fmt.Errorf("%w: no entry serves model %q", ErrNoVoice, req.Model)
	}
	return Result{}, fmt.Errorf("%w: %s", ErrNoVoice, strings.Join(reasons, "; "))
}

// fail records one failure, opens the breaker at the threshold, and logs why the chain is moving on.
func (c *Chain) fail(e *entry, stage string, err error) {
	now := c.opts.Now()
	e.mu.Lock()
	e.failures++
	e.okUntil = time.Time{}
	e.lastError = err.Error()
	opened := e.failures >= c.opts.Threshold
	if opened {
		e.openUntil = now.Add(c.opts.Cooldown)
	}
	failures := e.failures
	e.mu.Unlock()

	c.opts.Logger.Warn("voice entry failed, moving on", "entry", e.driver.Name(), "stage", stage,
		"failures", failures, "breaker_open", opened, "error", err)
}

func (e *entry) open(now time.Time) (time.Time, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.openUntil.IsZero() {
		return time.Time{}, false
	}
	if !now.Before(e.openUntil) {
		// The cooldown is over. Half-open: let one attempt through, with the count one short of the threshold,
		// so a failure re-opens the breaker straight away rather than needing three more.
		e.openUntil = time.Time{}
		e.failures = max(e.failures-1, 0)
		return time.Time{}, false
	}
	return e.openUntil, true
}

func (e *entry) trusted(now time.Time) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return now.Before(e.okUntil)
}

func (e *entry) succeed(trustUntil time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.failures = 0
	e.openUntil = time.Time{}
	e.lastError = ""
	e.okUntil = trustUntil
}

// Status is one entry's breaker as the voices endpoint reports it.
type Status struct {
	Name      string
	Model     string
	Failures  int
	OpenUntil time.Time
	LastError string
}

// Statuses reports every entry, in chain order.
func (c *Chain) Statuses() []Status {
	out := make([]Status, 0, len(c.entries))
	for _, e := range c.entries {
		e.mu.Lock()
		out = append(out, Status{
			Name:      e.driver.Name(),
			Model:     e.driver.Model(),
			Failures:  e.failures,
			OpenUntil: e.openUntil,
			LastError: e.lastError,
		})
		e.mu.Unlock()
	}
	return out
}

// Voicer is a driver that can list the voices it has. It is optional: an entry that cannot is skipped when the
// catalogue is built, and the request still works.
type Voicer interface {
	Voices(ctx context.Context) ([]string, error)
}

// Model is one catalogue row: a model, what it can do and costs, and the entries that serve it.
type Model struct {
	ID         string
	Capability Capability
	Entries    []Status
}

// Catalogue lists the models the chain can serve, in chain order, each with its capability and the state of
// every entry behind it. A model's capability is taken from the first entry that serves it.
func (c *Chain) Catalogue() []Model {
	var out []Model
	for _, status := range c.Statuses() {
		i := slices.IndexFunc(out, func(m Model) bool { return m.ID == status.Model })
		if i < 0 {
			out = append(out, Model{ID: status.Model, Capability: c.capability(status.Model)})
			i = len(out) - 1
		}
		out[i].Entries = append(out[i].Entries, status)
	}
	return out
}

func (c *Chain) capability(model string) Capability {
	for _, e := range c.entries {
		if e.driver.Model() == model {
			return e.driver.Capability()
		}
	}
	return Capability{}
}

// Voices lists the voices of a model from the first entry that is not shut out by its breaker and can say.
// The probe deadline bounds each ask, so a sleeping Mac costs half a second here and not a hung page.
func (c *Chain) Voices(ctx context.Context, model string) ([]string, error) {
	var reasons []string
	for _, e := range c.entries {
		v, ok := e.driver.(Voicer)
		if !ok || e.driver.Model() != model {
			continue
		}
		if until, open := e.open(c.opts.Now()); open {
			reasons = append(reasons, fmt.Sprintf("%s: breaker open until %s", e.driver.Name(), until.Format("15:04:05")))
			continue
		}
		askCtx, cancel := context.WithTimeout(ctx, c.opts.ProbeTimeout*4)
		voices, err := v.Voices(askCtx)
		cancel()
		if err == nil {
			return voices, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		reasons = append(reasons, err.Error())
	}
	if len(reasons) == 0 {
		return nil, fmt.Errorf("%w: no entry can list voices for model %q", ErrNoVoice, model)
	}
	return nil, fmt.Errorf("%w: %s", ErrNoVoice, strings.Join(reasons, "; "))
}
