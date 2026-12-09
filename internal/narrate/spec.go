// Package narrate is the pipeline between a pasted text and a playable chapter: it cuts a document into
// chunks, turns each into a segment through the voice chain, and assembles segments into the chapter audio
// and the timeline the player reads along with.
//
// It owns no sockets and no HTTP types. The API in internal/serve asks it questions and gets values back, and
// the voice chain behind it is an interface, so every path here runs in a test with a fake that never opens a
// connection and never costs anything.
package narrate

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
)

// DefaultModel and DefaultVoice are what a request that names neither gets. The voice is D16's, and the
// model is the one every entry in the chain serves (D17).
const (
	DefaultModel = "kokoro-82m"
	DefaultVoice = "af_heart"
)

// ErrInvalid marks a request that can never succeed as asked: a model nobody serves, a chapter that is not
// there. The API reports it as the caller's mistake, and a job that hits it fails for good instead of
// retrying.
var ErrInvalid = errors.New("invalid request")

// AllChapters asks for the whole document.
const AllChapters = -1

// Spec is a narrate request: which model and voice, and which chapter. It is what a job stores.
type Spec struct {
	Model   string `json:"model"`
	Voice   string `json:"voice"`
	Chapter int    `json:"chapter"`
}

// JSON is the spec's stored form. The field order is fixed by the struct, so two equal specs are the same
// string, which is what lets the queue notice a repeated request.
func (s Spec) JSON() string {
	b, _ := json.Marshal(s) // three scalars: cannot fail
	return string(b)
}

// ParseSpec reads a stored spec.
func ParseSpec(raw string) (Spec, error) {
	var s Spec
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		return Spec{}, fmt.Errorf("job spec %q: %w", raw, err)
	}
	return s, nil
}

// segmentSpec is what a recording was made to, and so what its address covers. The chapter is not in it:
// the same sentence in the same voice is one segment whichever chapter asked (D10). The format is, because a
// document pins one (D13), and a change of format is a different recording.
type segmentSpec struct {
	Model  string `json:"model"`
	Voice  string `json:"voice"`
	Format string `json:"format"`
}

// SegmentSpecJSON is the spec stored on a segment and hashed into its id.
func SegmentSpecJSON(model, voice string) string {
	b, _ := json.Marshal(segmentSpec{Model: model, Voice: voice, Format: "mp3"})
	return string(b)
}

// SegmentID is sha256(text + spec) (D10). The text is the canonical chunk text, not the spoken form: the
// spoken form is derived from it, and an improvement to that derivation must not orphan a recording that is
// already in the vault.
func SegmentID(text, specJSON string) string {
	sum := sha256.New()
	sum.Write([]byte(text))
	sum.Write([]byte{0})
	sum.Write([]byte(specJSON))
	return hex.EncodeToString(sum.Sum(nil))
}

// Hash is the hex sha256 of s, for text hashes and document ids.
func Hash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
