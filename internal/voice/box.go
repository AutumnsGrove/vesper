package voice

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"unicode"
)

// ModelKokoro is the one model the boxes serve. It is data on the driver, not a constant the chain branches
// on.
const ModelKokoro = "kokoro-82m"

// maxResponse bounds what a box may send back. A 900-character chunk is about a minute of audio, around a
// megabyte as base64, so this is generous and still stops a misbehaving box filling memory.
const maxResponse = 32 << 20

// Box is a voice box on the tailnet: our own service, speaking the OpenAI shape on /v1/audio/speech and the
// same audio with native word timings on /v1/audio/speech/timed (D14). Both Macs are this driver pointed at
// different base URLs.
type Box struct {
	base   *url.URL
	model  string
	key    string
	client *http.Client
}

// NewBox returns a driver for the box at base. The key is optional: the boxes are tailnet-only, and a key is
// sent only when one is configured. The client carries no timeout of its own, because the chain bounds each
// call with a context and a probe needs a much shorter one than a render.
func NewBox(base, key string, client *http.Client) (*Box, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(base), "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("voice box address %q: want http(s)://host[:port]", base)
	}
	if client == nil {
		client = &http.Client{}
	}
	return &Box{base: u, model: ModelKokoro, key: key, client: client}, nil
}

// Name is the box's host. The base URL can carry a path or credentials in principle, and a log line should
// carry neither.
func (b *Box) Name() string { return b.base.Host }

// Model is the model the box serves.
func (b *Box) Model() string { return b.model }

// Capability is the box's catalogue row: native word times, and free (D14, D17).
func (b *Box) Capability() Capability { return Capability{Timings: "word", CostPerAudioHourUSD: 0} }

// Voices lists the voices the box has cached, which is what it can speak right now and not merely what the
// model knows. The list is the box's own answer, so a voice downloaded later appears without a release.
func (b *Box) Voices(ctx context.Context) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.base.String()+"/v1/audio/voices", nil)
	if err != nil {
		return nil, err
	}
	b.authorise(req)
	resp, err := b.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("list voices on %s: %w", b.Name(), err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("list voices on %s: HTTP %d", b.Name(), resp.StatusCode)
	}
	var out struct {
		Voices []struct {
			ID string `json:"id"`
		} `json:"voices"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("list voices on %s: %w", b.Name(), err)
	}
	ids := make([]string, 0, len(out.Voices))
	for _, v := range out.Voices {
		ids = append(ids, v.ID)
	}
	return ids, nil
}

// Probe asks /health, which answers while the model is still loading, so the chain can tell "not ready" from
// a closed port. Only status "ok" counts as ready.
func (b *Box) Probe(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.base.String()+"/health", nil)
	if err != nil {
		return err
	}
	b.authorise(req)
	resp, err := b.client.Do(req)
	if err != nil {
		return fmt.Errorf("probe %s: %w", b.Name(), err)
	}
	defer func() { _ = resp.Body.Close() }()

	var health struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&health); err != nil {
		return fmt.Errorf("probe %s: not a voice box (HTTP %d, %w)", b.Name(), resp.StatusCode, err)
	}
	if resp.StatusCode != http.StatusOK || health.Status != "ok" {
		return fmt.Errorf("probe %s: status %q (HTTP %d)", b.Name(), health.Status, resp.StatusCode)
	}
	return nil
}

type timedRequest struct {
	Model          string `json:"model"`
	Input          string `json:"input"`
	Voice          string `json:"voice"`
	ResponseFormat string `json:"response_format"`
}

// timedWord is one token as the box sends it. Start and End are character offsets (code points), not bytes.
type timedWord struct {
	Text   string  `json:"text"`
	Start  int     `json:"start"`
	End    int     `json:"end"`
	TStart float64 `json:"t_start"`
	TEnd   float64 `json:"t_end"`
}

type timedResponse struct {
	Model       string      `json:"model"`
	Engine      string      `json:"engine"`
	Voice       string      `json:"voice"`
	Format      string      `json:"format"`
	SampleRate  int         `json:"sample_rate"`
	Channels    int         `json:"channels"`
	BitrateKbps *int        `json:"bitrate_kbps"`
	DurationS   float64     `json:"duration_s"`
	Text        string      `json:"text"`
	Timings     []timedWord `json:"timings"`
	Audio       string      `json:"audio"`
}

// Speak renders req on the box and returns the audio with its native timings.
func (b *Box) Speak(ctx context.Context, req Request) (Result, error) {
	body, err := json.Marshal(timedRequest{Model: b.model, Input: req.Text, Voice: req.Voice, ResponseFormat: "mp3"})
	if err != nil {
		return Result{}, fmt.Errorf("encode request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, b.base.String()+"/v1/audio/speech/timed", bytes.NewReader(body))
	if err != nil {
		return Result{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	b.authorise(httpReq)

	resp, err := b.client.Do(httpReq)
	if err != nil {
		return Result{}, fmt.Errorf("speak on %s: %w", b.Name(), err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return Result{}, fmt.Errorf("read %s's answer: %w", b.Name(), err)
	}
	if len(raw) > maxResponse {
		return Result{}, fmt.Errorf("%s answered with more than %d MiB", b.Name(), maxResponse>>20)
	}
	if resp.StatusCode != http.StatusOK {
		return Result{}, statusError(b.Name(), resp.StatusCode, raw)
	}

	var out timedResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return Result{}, fmt.Errorf("%s answered with something that is not a timed speech response: %w", b.Name(), err)
	}
	return b.result(req, out)
}

// result checks the response against the request and converts it. A box that answers 200 with timings that
// do not slice the text is broken, and a broken answer stored in a vault that keeps everything is the worst
// outcome on offer, so the shape is checked here rather than trusted.
func (b *Box) result(req Request, out timedResponse) (Result, error) {
	audio, err := base64.StdEncoding.DecodeString(out.Audio)
	if err != nil {
		return Result{}, fmt.Errorf("%s's audio is not base64: %w", b.Name(), err)
	}
	if len(audio) == 0 {
		return Result{}, fmt.Errorf("%s answered with no audio", b.Name())
	}
	if out.Format != "mp3" {
		return Result{}, fmt.Errorf("%s answered with %q audio, want mp3", b.Name(), out.Format)
	}
	if out.Text != req.Text {
		return Result{}, fmt.Errorf("%s echoed different text than it was sent, so its offsets cannot be trusted", b.Name())
	}

	// The box counts characters (it indexes a Python str) and everything after this counts bytes, so the
	// offsets are converted here, once, at the edge. byteAt[i] is where character i starts, and the last entry
	// is the length of the text, so the end of the final word converts like any other.
	byteAt := make([]int, 0, len(req.Text)+1)
	for i := range req.Text {
		byteAt = append(byteAt, i)
	}
	chars := len(byteAt)
	byteAt = append(byteAt, len(req.Text))

	words := make([]Word, 0, len(out.Timings))
	for _, w := range out.Timings {
		// Punctuation comes back as its own token with no voice of its own. It stays in the text and out of the
		// timeline, which is the canonical-text discipline working: the offsets still slice the string.
		if w.Start < 0 || w.End > chars || w.End <= w.Start {
			return Result{}, fmt.Errorf("%s returned a timing outside the text (%d..%d of %d characters)", b.Name(), w.Start, w.End, chars)
		}
		start, end := byteAt[w.Start], byteAt[w.End]
		if !strings.ContainsFunc(req.Text[start:end], func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
			continue
		}
		word := Word{Start: start, End: end, StartMS: millis(w.TStart), EndMS: millis(w.TEnd)}
		if word.EndMS < word.StartMS {
			return Result{}, fmt.Errorf("%s returned a word that ends before it starts", b.Name())
		}
		if n := len(words); n > 0 && (word.Start < words[n-1].End || word.StartMS < words[n-1].StartMS) {
			return Result{}, fmt.Errorf("%s returned words out of order", b.Name())
		}
		words = append(words, word)
	}
	if len(words) == 0 {
		return Result{}, fmt.Errorf("%s returned no word timings", b.Name())
	}

	res := Result{
		Audio:      audio,
		Words:      words,
		Engine:     out.Engine,
		Model:      out.Model,
		Voice:      out.Voice,
		SampleRate: out.SampleRate,
		Channels:   out.Channels,
		DurationMS: millis(out.DurationS),
		Source:     b.Name(),
	}
	if out.BitrateKbps != nil {
		res.BitrateKbps = *out.BitrateKbps
	}
	return res, nil
}

func (b *Box) authorise(req *http.Request) {
	if b.key != "" {
		req.Header.Set("Authorization", "Bearer "+b.key)
	}
}

// statusError sorts an HTTP failure. 400 and 404 are the box saying no to this request (empty input, a voice
// it has not cached); everything else, including the 503 it sends while the model loads, is the box being
// unable to, and is the chain's cue to move on.
func statusError(name string, code int, body []byte) error {
	var detail struct {
		Detail string `json:"detail"`
	}
	msg := http.StatusText(code)
	if err := json.Unmarshal(body, &detail); err == nil && detail.Detail != "" {
		msg = detail.Detail
	}
	if code == http.StatusBadRequest || code == http.StatusNotFound || code == http.StatusUnprocessableEntity {
		return Rejected("%s said %d: %s", name, code, msg)
	}
	return errors.New(name + " answered " + http.StatusText(code) + ": " + msg)
}

func millis(seconds float64) int { return int(math.Round(seconds * 1000)) }
