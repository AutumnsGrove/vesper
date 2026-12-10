// Package voice turns text into audio plus the word times that make read-along possible, by asking a voice
// box over HTTP. It holds the driver interface (D2), the one driver the box needs, and the chain that tries
// them in order behind a circuit breaker (PLAN.md, "The chain").
//
// Nothing here knows about documents, segments or the database: it takes a string and returns bytes and
// offsets into that string. That is what lets the queue be tested with a fake that never opens a socket.
package voice

import (
	"context"
	"errors"
	"fmt"
)

// Request is one unit of narration. Text is what the engine hears, which is the spoken form of a chunk
// (internal/text), not the canonical text; the offsets in Result are into this string.
type Request struct {
	Text  string
	Model string
	Voice string
}

// Word is one spoken word. Start and End are byte offsets into Request.Text, whatever unit the engine counted
// in (a driver converts at the edge); the times are milliseconds into
// the audio. They are rounded here, at the edge, because the engines hand back float32 noise such as
// 0.3499999940395355 and nothing downstream should compare those for equality.
type Word struct {
	Start   int
	End     int
	StartMS int
	EndMS   int
}

// Result is one rendition. The audio parameters are what the engine actually produced, not what was asked
// for (D13), because the vault is permanent and the assembly step has to know whether two segments can be
// appended.
type Result struct {
	Audio       []byte
	Words       []Word
	Engine      string
	Model       string
	Voice       string
	SampleRate  int
	Channels    int
	BitrateKbps int
	DurationMS  int
	// Source is the chain entry that answered, which is what the UI says out loud when one book was narrated
	// by two machines.
	Source string
}

// Capability is what a model can do and costs: the catalogue row (D3). The pipeline reads it; it never asks
// which model it is looking at.
type Capability struct {
	// Timings is how the model reports word times: "word", "char" or "none".
	Timings string
	// CostPerAudioHourUSD is zero for a box we own.
	CostPerAudioHourUSD float64
}

// Driver is one place text can be turned into speech.
type Driver interface {
	// Name identifies the entry in logs and in the chain's report. It is a host, never a secret.
	Name() string
	// Model is the model this entry serves. The chain skips an entry whose model is not the one requested, so
	// a different model is a different catalogue row rather than a branch on a name (D3, D17).
	Model() string
	// Capability is the catalogue row for the model this entry serves.
	Capability() Capability
	// Probe is a cheap question that answers "would a request succeed right now". It must not do any
	// synthesis, and the chain bounds it with a short deadline.
	Probe(ctx context.Context) error
	// Speak renders one request.
	Speak(ctx context.Context, req Request) (Result, error)
}

// ErrRejected marks a failure that belongs to the request, not to the driver: an empty input, an unknown
// voice. The chain returns it at once, because the next entry would refuse the same thing, and the next
// entry may cost money.
var ErrRejected = errors.New("rejected by the voice box")

// Rejected wraps a message as ErrRejected.
func Rejected(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrRejected, fmt.Sprintf(format, args...))
}
