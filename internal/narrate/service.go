package narrate

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/AutumnsGrove/vesper/internal/store"
	"github.com/AutumnsGrove/vesper/internal/text"
	"github.com/AutumnsGrove/vesper/internal/voice"
)

// Speaker is the voice chain as the pipeline sees it. *voice.Chain is one; a test passes a fake.
type Speaker interface {
	Speak(ctx context.Context, req voice.Request) (voice.Result, error)
	Serves(model string) bool
}

// Concurrency is the intake's "two jobs at once": a phone reading while the laptop queues.
const Concurrency = 2

// The retry policy for a failure that is the voice boxes' and not the request's. A job that cannot be
// narrated after this many tries is failed for good with its last reason, because "both Macs have been off
// for an hour" is something a person should look at.
const (
	maxAttempts  = 8
	retryBase    = 30 * time.Second
	retryCeiling = 10 * time.Minute
	idlePoll     = 2 * time.Second
)

// Directories inside the data directory. Audio is a working set and the vault is R2 (PLAN.md, "The vault");
// assemblies are a cache that can be deleted whole.
const (
	AudioDir     = "audio"
	AssemblyDir  = "assemblies"
	audioDirMode = 0o700
	audioMode    = 0o600
)

// Config is what a Service is built from.
type Config struct {
	Store   *store.Store
	Speaker Speaker
	DataDir string
	Logger  *slog.Logger
	// Now and NewID are seams for tests. The zero values are the clock and crypto/rand.
	Now   func() time.Time
	NewID func() string
}

// Service is the pipeline.
type Service struct {
	Config

	wake   chan struct{}
	flight flight
}

// New returns a Service. Run starts its workers.
func New(cfg Config) *Service {
	return &Service{Config: cfg, wake: make(chan struct{}, Concurrency)}
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) newID() string {
	if s.NewID != nil {
		return s.NewID()
	}
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (s *Service) log() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.New(slog.DiscardHandler)
}

// Kick tells an idle worker there is something to do. It never blocks and never loses a wake-up that
// matters: a worker also polls, so a missed kick costs seconds, not a stuck queue.
func (s *Service) Kick() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run requeues whatever a previous process left running, starts the workers and returns when ctx is
// cancelled and they have stopped. Call it once.
func (s *Service) Run(ctx context.Context) error {
	n, err := s.Store.RequeueRunning(ctx)
	if err != nil {
		return err
	}
	if n > 0 {
		s.log().Info("requeued jobs a previous run left running", "jobs", n)
	}
	s.sweepTemps()

	var wg sync.WaitGroup
	for range Concurrency {
		wg.Go(func() { s.work(ctx) })
	}
	wg.Wait()
	return ctx.Err()
}

// sweepTemps removes the assembly temp files a previous process left half-written. Each join builds its own
// temp so two requests cannot collide on one, which also means a process killed mid-join (every update sends
// SIGTERM) leaves its temp behind and nothing else ever looks at it. Only one process writes to the data
// directory, so anything here at startup is a leftover rather than a build in progress.
func (s *Service) sweepTemps() {
	dir := filepath.Join(s.DataDir, AssemblyDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			s.log().Warn("could not look for half-written assemblies", "dir", dir, "error", err)
		}
		return
	}
	removed := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".tmp") {
			continue
		}
		if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.log().Warn("could not remove a half-written assembly", "file", entry.Name(), "error", err)
			continue
		}
		removed++
	}
	if removed > 0 {
		s.log().Info("removed half-written assemblies a previous run left", "files", removed)
	}
}

func (s *Service) work(ctx context.Context) {
	for ctx.Err() == nil {
		job, ok, err := s.Store.ClaimJob(ctx, s.now())
		if err != nil {
			if ctx.Err() == nil {
				s.log().Error("claim failed", "error", err)
			}
		}
		if err == nil && ok {
			s.finish(ctx, job, s.run(ctx, job))
			continue
		}
		select {
		case <-ctx.Done():
		case <-s.wake:
		case <-time.After(idlePoll):
		}
	}
}

// finish records how a run ended. A cancelled context leaves the job running on purpose: the next start
// requeues it, and nothing it finished is lost.
func (s *Service) finish(ctx context.Context, job store.Job, err error) {
	// The shutdown that stopped the run must not stop the note about it.
	record := context.WithoutCancel(ctx)
	switch {
	case err == nil:
		if recErr := s.Store.FinishJob(record, job.ID, s.now()); recErr != nil {
			s.log().Error("could not finish job", "job", job.ID, "error", recErr)
		}
		s.log().Info("narration finished", "job", job.ID, "doc", job.DocID)
	case ctx.Err() != nil:
		s.log().Info("narration interrupted", "job", job.ID)
	case errors.Is(err, voice.ErrRejected) || errors.Is(err, ErrInvalid) || job.Attempts >= maxAttempts:
		if recErr := s.Store.FailJob(record, job.ID, err.Error(), time.Time{}, s.now()); recErr != nil {
			s.log().Error("could not record failure", "job", job.ID, "error", recErr)
		}
		s.log().Error("narration failed", "job", job.ID, "doc", job.DocID, "attempts", job.Attempts, "error", err)
	default:
		retryAt := s.now().Add(backoff(job.Attempts))
		if recErr := s.Store.FailJob(record, job.ID, err.Error(), retryAt, s.now()); recErr != nil {
			s.log().Error("could not record retry", "job", job.ID, "error", recErr)
		}
		s.log().Warn("narration will retry", "job", job.ID, "attempts", job.Attempts, "at", retryAt, "error", err)
	}
}

func backoff(attempts int) time.Duration {
	d := retryBase << max(attempts-1, 0)
	if d <= 0 || d > retryCeiling {
		return retryCeiling
	}
	return d
}

// run narrates one job: every speakable chunk of its document that has no segment yet, in order. Chunks that
// already have one, from this job's last run or from another document, cost nothing.
func (s *Service) run(ctx context.Context, job store.Job) error {
	spec, err := ParseSpec(job.SpecJSON)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	chunks, err := s.Store.Chunks(ctx, job.DocID, spec.Chapter)
	if err != nil {
		return err
	}

	segSpec := SegmentSpecJSON(spec.Model, spec.Voice)
	var todo []store.Chunk
	var ids []string
	for _, k := range chunks {
		if Speakable(k.Text) {
			todo = append(todo, k)
			ids = append(ids, SegmentID(k.Text, segSpec))
		}
	}
	have, err := s.Store.Segments(ctx, ids)
	if err != nil {
		return err
	}

	// Progress counts positions in the chapter, cached or freshly narrated, so a repeated sentence counts once
	// for each place it appears. Starting at the number of distinct segments under-reports a chapter that repeats
	// itself, and a finished job would read "2 of 3", which the player draws as a bar that never fills.
	done := 0
	total := len(todo)
	if err := s.Store.SetJobProgress(ctx, job.ID, done, total); err != nil {
		return err
	}
	for i, k := range todo {
		if _, ok := have[ids[i]]; ok {
			continue
		}
		if err := s.flight.do(ids[i], func() error { return s.render(ctx, k, spec, segSpec, ids[i]) }); err != nil {
			return fmt.Errorf("sentence %d of %q: %w", k.Idx+1, job.DocID, err)
		}
		done = i + 1
		if err := s.Store.SetJobProgress(ctx, job.ID, done, total); err != nil {
			return err
		}
	}
	// The last positions may all have been cached already, so the loop can end below the total.
	return s.Store.SetJobProgress(ctx, job.ID, total, total)
}

// render makes one segment: speak the chunk, map the engine's word offsets back to the canonical text, write
// the audio, and only then record the row, so a row never points at a file that is not there.
func (s *Service) render(ctx context.Context, k store.Chunk, spec Spec, segSpec, id string) error {
	// Another job may have made it while this one waited its turn in the flight.
	if _, err := s.Store.Segment(ctx, id); err == nil {
		return nil
	}

	spoken := text.Speak(k.Text)
	res, err := s.Speaker.Speak(ctx, voice.Request{Text: spoken.Text, Model: spec.Model, Voice: spec.Voice})
	if err != nil {
		return err
	}
	words, err := canonicalWords(spoken, res.Words, len(k.Text))
	if err != nil {
		return fmt.Errorf("map the voice box's words back to the text: %w", err)
	}
	timing, _ := json.Marshal(words)

	rel := filepath.Join(AudioDir, id[:2], id+".mp3")
	if err = writeFile(filepath.Join(s.DataDir, rel), res.Audio); err != nil {
		return err
	}
	_, err = s.Store.PutSegment(ctx, store.Segment{
		ID: id, Text: k.Text, TextHash: Hash(k.Text), SpecJSON: segSpec, AudioPath: rel,
		Bytes: len(res.Audio), DurationMS: res.DurationMS, SampleRate: res.SampleRate,
		Bitrate: res.BitrateKbps, TimingJSON: string(timing), TimingKind: "word",
	}, s.now())
	return err
}

// Timing is one word of a segment: byte offsets into the chunk's canonical text, and milliseconds into the
// segment's audio.
type Timing [4]int

// canonicalWords maps the engine's words, which are offsets into the spoken text, back to offsets into the
// chunk's canonical text. Two spoken words can come from one canonical word ("e.g." is "for example"), and
// two words that land on overlapping canonical text are merged into one, so what is stored never overlaps.
func canonicalWords(spoken text.Spoken, words []voice.Word, chunkLen int) ([]Timing, error) {
	out := make([]Timing, 0, len(words))
	for _, w := range words {
		span, ok := spoken.Canonical(text.Span{Start: w.Start, End: w.End})
		if !ok || span.Start < 0 || span.End > chunkLen || span.End <= span.Start {
			return nil, fmt.Errorf("word %d..%d has no place in the text", w.Start, w.End)
		}
		if n := len(out); n > 0 && span.Start < out[n-1][1] {
			out[n-1][1] = max(out[n-1][1], span.End)
			out[n-1][3] = max(out[n-1][3], w.EndMS)
			continue
		}
		out = append(out, Timing{span.Start, span.End, w.StartMS, w.EndMS})
	}
	if len(out) == 0 {
		return nil, errors.New("no words survived the mapping")
	}
	return out, nil
}

// writeFile writes through a temporary name and renames, so a crash leaves either the whole file or none.
func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), audioDirMode); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, audioMode); err != nil {
		return fmt.Errorf("write %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("move %s into place: %w", path, err)
	}
	return nil
}

// flight runs one function per key at a time, and lets a second caller for the same key wait for the first
// and share its outcome. Two jobs over the same sentence then spend once.
type flight struct {
	mu    sync.Mutex
	calls map[string]*call
}

type call struct {
	done chan struct{}
	err  error
}

func (f *flight) do(key string, fn func() error) error {
	f.mu.Lock()
	if f.calls == nil {
		f.calls = map[string]*call{}
	}
	if c, ok := f.calls[key]; ok {
		f.mu.Unlock()
		<-c.done
		return c.err
	}
	c := &call{done: make(chan struct{})}
	f.calls[key] = c
	f.mu.Unlock()

	c.err = fn()

	f.mu.Lock()
	delete(f.calls, key)
	f.mu.Unlock()
	close(c.done)
	return c.err
}

// Narrate queues a narration of a document, or returns the job already waiting or running for the same
// request. A request for something already narrated still returns a job; it finishes at once, having found
// every sentence in the vault, and spends nothing.
func (s *Service) Narrate(ctx context.Context, docID string, spec Spec) (store.Job, bool, error) {
	if !s.Speaker.Serves(spec.Model) {
		return store.Job{}, false, fmt.Errorf("%w: no voice box is configured for model %q", ErrInvalid, spec.Model)
	}
	chunks, err := s.Store.Chunks(ctx, docID, spec.Chapter)
	if err != nil {
		return store.Job{}, false, err
	}
	if len(chunks) == 0 {
		if _, docErr := s.Store.Document(ctx, docID); docErr != nil {
			return store.Job{}, false, docErr
		}
		return store.Job{}, false, fmt.Errorf("%w: chapter %d has no text", ErrInvalid, spec.Chapter)
	}
	speakable := 0
	for _, k := range chunks {
		if Speakable(k.Text) {
			speakable++
		}
	}
	job, created, err := s.Store.EnqueueJob(ctx, s.newID(), docID, spec.JSON(), speakable, s.now())
	if err != nil {
		return store.Job{}, false, err
	}
	if created {
		s.Kick()
	}
	return job, created, nil
}
