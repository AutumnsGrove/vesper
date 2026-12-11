package narrate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AutumnsGrove/vesper/internal/ingest"
	"github.com/AutumnsGrove/vesper/internal/store"
	"github.com/AutumnsGrove/vesper/internal/voice"
)

// fakeVoice stands in for the chain. Its "audio" is the spoken text in brackets, so a concatenated chapter can
// be compared with the sentences that went into it, and its words are the spoken text split on spaces at a
// hundred milliseconds each.
type fakeVoice struct {
	mu    sync.Mutex
	calls []string
	// hook runs before each answer, with the number of calls so far, and may fail or block the call.
	hook func(ctx context.Context, n int, req voice.Request) error
	rate int
}

func (f *fakeVoice) Serves(model string) bool { return model == DefaultModel }

func (f *fakeVoice) Speak(ctx context.Context, req voice.Request) (voice.Result, error) {
	f.mu.Lock()
	n := len(f.calls)
	f.calls = append(f.calls, req.Text)
	hook := f.hook
	f.mu.Unlock()
	if hook != nil {
		if err := hook(ctx, n, req); err != nil {
			return voice.Result{}, err
		}
	}

	var words []voice.Word
	at := 0
	for i := 0; i < len(req.Text); {
		for i < len(req.Text) && (req.Text[i] == ' ' || req.Text[i] == '\n') {
			i++
		}
		j := i
		for j < len(req.Text) && req.Text[j] != ' ' && req.Text[j] != '\n' {
			j++
		}
		if j > i {
			words = append(words, voice.Word{Start: i, End: j, StartMS: at, EndMS: at + 100})
			at += 100
		}
		i = j
	}
	rate := f.rate
	if rate == 0 {
		rate = 24000
	}
	return voice.Result{
		Audio: []byte("[" + req.Text + "]"), Words: words, Engine: "fake", Model: req.Model, Voice: req.Voice,
		SampleRate: rate, Channels: 1, BitrateKbps: 128, DurationMS: at, Source: "fake",
	}, nil
}

func (f *fakeVoice) spoken() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

type rig struct {
	svc   *Service
	store *store.Store
	voice *fakeVoice
	dir   string
}

// newRig builds a service over a real database in a temporary directory and starts its workers.
func newRig(t *testing.T) *rig {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "data")
	db, err := store.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	r := &rig{store: db, voice: &fakeVoice{}, dir: dir}
	var ids atomic.Int64
	r.svc = New(Config{
		Store: db, Speaker: r.voice, DataDir: dir,
		NewID: func() string { return fmt.Sprintf("job-%d", ids.Add(1)) },
	})
	return r
}

// start runs the workers until the returned stop is called, which also waits for them.
func (r *rig) start(t *testing.T) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); _ = r.svc.Run(ctx) }()
	stop = func() { cancel(); <-done }
	t.Cleanup(stop)
	return stop
}

func (r *rig) add(t *testing.T, raw string) store.Document {
	t.Helper()
	nd, err := pasteText(t, "", raw)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.store.AddDocument(t.Context(), nd, time.Now()); err != nil {
		t.Fatal(err)
	}
	return nd.Document
}

// await waits for a job to reach one of the states.
func (r *rig) await(t *testing.T, id string, states ...string) store.Job {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		job, err := r.store.Job(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range states {
			if job.State == s {
				return job
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	job, _ := r.store.Job(t.Context(), id)
	t.Fatalf("job %s never reached %v; it is %+v", id, states, job)
	return store.Job{}
}

var defaultSpec = Spec{Model: DefaultModel, Voice: DefaultVoice, Chapter: AllChapters}

const story = "The curb was wet. The bus was already pulling away.\n\nShe ran anyway."

func TestNarrationsCountsAPageAndAgreesWithOneDocument(t *testing.T) {
	r := newRig(t)
	r.start(t)
	// A divider has nothing to say and is done before it starts; "Yes." twice is one recording and two places.
	doc := r.add(t, "Yes. No. Yes.\n\n* * *\n\nAfter the break.")
	job, _, _ := r.svc.Narrate(t.Context(), doc.ID, defaultSpec)
	r.await(t, job.ID, store.JobDone)

	page, err := r.svc.Narrations(t.Context(), []string{doc.ID}, defaultSpec)
	if err != nil {
		t.Fatal(err)
	}
	one, err := r.svc.Narration(t.Context(), doc.ID, defaultSpec)
	if err != nil {
		t.Fatal(err)
	}
	if page[doc.ID] != one {
		t.Errorf("the page says %+v for one document, the single-document form says %+v", page[doc.ID], one)
	}
	// Five chunks: four sentences and the divider, which counts as done without audio.
	if one.Chunks != 5 || one.Done != 5 || !one.Complete() {
		t.Fatalf("narration = %+v, want 5 of 5 including the divider", one)
	}
	if one.DurationMS <= 0 {
		t.Errorf("duration = %d, want the recorded length", one.DurationMS)
	}

	// A document nobody has narrated is on the page too, with nothing done.
	other := r.add(t, "A different sentence altogether.")
	page, err = r.svc.Narrations(t.Context(), []string{doc.ID, other.ID}, defaultSpec)
	if err != nil {
		t.Fatal(err)
	}
	if got := page[other.ID]; got.Chunks != 1 || got.Done != 0 || got.Complete() {
		t.Errorf("an unnarrated document = %+v, want 0 of 1", got)
	}
}

func TestPastingTheSameTextTwiceIsTheSameDocument(t *testing.T) {
	a, err := pasteText(t, "", story)
	if err != nil {
		t.Fatal(err)
	}
	b, err := pasteText(t, "Another title", "  "+story+"\n\n\n")
	if err != nil {
		t.Fatal(err)
	}

	if a.ID != b.ID || a.TextHash != b.TextHash {
		t.Errorf("the same text gave ids %s and %s: re-saving would create a second document", a.ID, b.ID)
	}
	if a.Title != "The curb was wet. The bus was already pulling away." {
		t.Errorf("title = %q, want the first line", a.Title)
	}
	if len(a.Chunks) != 3 || a.WordCount != 13 || len(a.Chapters) != 1 {
		t.Errorf("chunks %d, words %d, chapters %d; want 3, 13, 1", len(a.Chunks), a.WordCount, len(a.Chapters))
	}
	for _, k := range a.Chunks {
		if a.Text[k.Start:k.End] != k.Text {
			t.Errorf("chunk %d text %q does not match its offsets in the document", k.Idx, k.Text)
		}
	}
}

func TestPasteRefusesTextThereIsNothingToRead(t *testing.T) {
	for _, raw := range []string{"", "   \n\n\t ", "\u00a0\u200b"} {
		if _, err := pasteText(t, "", raw); !errors.Is(err, ErrEmpty) {
			t.Errorf("Paste(%q) = %v, want ErrEmpty", raw, err)
		}
	}
	if _, err := pasteText(t, "", strings.Repeat("word ", MaxText/5+10)); !errors.Is(err, ErrTooLong) {
		t.Errorf("an over-long text gave %v, want ErrTooLong", err)
	}
}

func TestANarrationEndsInAChapterWhoseAudioAndTimelineAgree(t *testing.T) {
	r := newRig(t)
	r.start(t)
	doc := r.add(t, story)

	job, created, err := r.svc.Narrate(t.Context(), doc.ID, defaultSpec)
	if err != nil || !created {
		t.Fatalf("Narrate = %+v, %v, %v", job, created, err)
	}
	done := r.await(t, job.ID, store.JobDone, store.JobFailed)
	if done.State != store.JobDone || done.Done != 3 || done.Total != 3 {
		t.Fatalf("job = %+v, want done 3 of 3", done)
	}

	tl, err := r.svc.Timeline(t.Context(), doc.ID, 0, defaultSpec)
	if err != nil {
		t.Fatal(err)
	}
	if !tl.Ready() || tl.Narrated != 3 || tl.Audio == "" {
		t.Fatalf("timeline = %+v, want ready with audio", tl)
	}

	// Every word's offsets slice the document's own text, and every time is in order.
	var words []string
	prevEnd, prevMS := 0, 0
	for _, w := range tl.Words {
		if w.Start < prevEnd || w.End <= w.Start || w.StartMS < prevMS || w.EndMS <= w.StartMS {
			t.Fatalf("word %+v is out of order after offset %d, %d ms", w, prevEnd, prevMS)
		}
		words = append(words, doc.Text[w.Start:w.End])
		prevEnd, prevMS = w.End, w.StartMS
	}
	if got := strings.Join(words, " "); got != strings.Join(strings.Fields(doc.Text), " ") {
		t.Errorf("the timeline's words are\n  %q\nwant the document's\n  %q", got, strings.Fields(doc.Text))
	}

	// The chapter file is the segments joined, byte for byte, and its length is the sum of their durations.
	a, err := r.store.AssemblyByHash(t.Context(), tl.Audio)
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(r.dir, a.Path))
	if err != nil {
		t.Fatal(err)
	}
	const want = "[The curb was wet.][The bus was already pulling away.][She ran anyway.]"
	if string(body) != want || tl.AudioBytes != len(want) {
		t.Errorf("chapter audio = %q (%d bytes), want %q", body, tl.AudioBytes, want)
	}
	if tl.DurationMS != 1300 || tl.Words[len(tl.Words)-1].EndMS != 1300 {
		t.Errorf("duration %d ms, last word ends %d ms, want both 1300", tl.DurationMS, tl.Words[len(tl.Words)-1].EndMS)
	}
}

func TestNarratingAgainSpendsNothing(t *testing.T) {
	r := newRig(t)
	r.start(t)
	doc := r.add(t, story)
	first, _, _ := r.svc.Narrate(t.Context(), doc.ID, defaultSpec)
	r.await(t, first.ID, store.JobDone)
	spent := len(r.voice.spoken())

	// While one is waiting or running the same request returns it; once finished a fresh job is created and
	// finds every sentence in the vault.
	again, created, err := r.svc.Narrate(t.Context(), doc.ID, defaultSpec)
	if err != nil || !created {
		t.Fatalf("second narrate = %+v, %v, %v", again, created, err)
	}
	r.await(t, again.ID, store.JobDone)

	if got := len(r.voice.spoken()); got != spent {
		t.Errorf("narrating a finished document again made %d more synthesis calls, want 0", got-spent)
	}
}

func TestTheSameSentenceInTwoDocumentsIsOneRecording(t *testing.T) {
	r := newRig(t)
	r.start(t)
	a := r.add(t, "Only in the first. Shared between them.")
	b := r.add(t, "Shared between them. Only in the second.")

	for _, doc := range []store.Document{a, b} {
		job, _, err := r.svc.Narrate(t.Context(), doc.ID, defaultSpec)
		if err != nil {
			t.Fatal(err)
		}
		r.await(t, job.ID, store.JobDone)
	}

	shared := 0
	for _, said := range r.voice.spoken() {
		if said == "Shared between them." {
			shared++
		}
	}
	if shared != 1 {
		t.Errorf("the shared sentence was synthesised %d times, want 1 (D10)", shared)
	}
	if n := len(r.voice.spoken()); n != 3 {
		t.Errorf("%d synthesis calls for three distinct sentences", n)
	}
}

func TestAnotherVoiceIsAnotherRecording(t *testing.T) {
	r := newRig(t)
	r.start(t)
	doc := r.add(t, "One sentence.")
	for _, voiceName := range []string{"af_heart", "am_adam"} {
		spec := defaultSpec
		spec.Voice = voiceName
		job, _, err := r.svc.Narrate(t.Context(), doc.ID, spec)
		if err != nil {
			t.Fatal(err)
		}
		r.await(t, job.ID, store.JobDone)
	}
	if n := len(r.voice.spoken()); n != 2 {
		t.Errorf("%d synthesis calls for one sentence in two voices, want 2: a voice is part of the address", n)
	}
}

func TestAPartiallyNarratedChapterPlaysItsLeadingSentences(t *testing.T) {
	r := newRig(t)
	failFrom := 2
	r.voice.hook = func(_ context.Context, n int, _ voice.Request) error {
		if n >= failFrom {
			return errors.New("the Mac went to sleep")
		}
		return nil
	}
	r.start(t)
	doc := r.add(t, story)

	job, _, _ := r.svc.Narrate(t.Context(), doc.ID, defaultSpec)
	// Queued is also what a job is before it is claimed, so wait for the failure to be recorded.
	var waiting store.Job
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		waiting, _ = r.store.Job(t.Context(), job.ID)
		if waiting.State == store.JobQueued && waiting.LastError != "" {
			break
		}
	}

	if waiting.Done != 2 || waiting.LastError == "" || waiting.NotBefore.IsZero() {
		t.Fatalf("job = %+v, want 2 done, its reason kept and a retry time set", waiting)
	}
	tl, err := r.svc.Timeline(t.Context(), doc.ID, 0, defaultSpec)
	if err != nil {
		t.Fatal(err)
	}
	if tl.Ready() || tl.Narrated != 2 || tl.Chunks != 3 {
		t.Errorf("timeline narrated %d of %d (ready %v), want 2 of 3", tl.Narrated, tl.Chunks, tl.Ready())
	}
	if last := tl.Words[len(tl.Words)-1]; story[last.Start:last.End] != "away." {
		t.Errorf("the partial timeline ends at %q, want the end of the second sentence", story[last.Start:last.End])
	}
}

func TestARefusedRequestFailsForGoodAndSaysWhy(t *testing.T) {
	r := newRig(t)
	r.voice.hook = func(context.Context, int, voice.Request) error {
		return voice.Rejected("voice %q is not cached", "nope")
	}
	r.start(t)
	doc := r.add(t, story)

	job, _, _ := r.svc.Narrate(t.Context(), doc.ID, defaultSpec)
	failed := r.await(t, job.ID, store.JobFailed)

	if !strings.Contains(failed.LastError, `voice "nope" is not cached`) {
		t.Errorf("last error = %q, want the box's reason", failed.LastError)
	}
	if len(r.voice.spoken()) != 1 {
		t.Errorf("a refused request was tried %d times", len(r.voice.spoken()))
	}
}

func TestAJobInterruptedByARestartResumesWithoutRepeating(t *testing.T) {
	r := newRig(t)
	release := make(chan struct{})
	r.voice.hook = func(ctx context.Context, n int, _ voice.Request) error {
		if n == 2 { // the third sentence: block until the process "dies"
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-release:
			}
		}
		return nil
	}
	stop := r.start(t)
	doc := r.add(t, story)
	job, _, _ := r.svc.Narrate(t.Context(), doc.ID, defaultSpec)

	deadline := time.Now().Add(5 * time.Second)
	for len(r.voice.spoken()) < 3 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	stop() // the shutdown cancels the blocked call

	interrupted, _ := r.store.Job(t.Context(), job.ID)
	if interrupted.State != store.JobRunning {
		t.Fatalf("an interrupted job is %q, want it left running for the next start to requeue", interrupted.State)
	}

	// A new process: a fresh service over the same database, with the voice no longer blocking.
	r.voice.hook = nil
	second := New(Config{Store: r.store, Speaker: r.voice, DataDir: r.dir})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); _ = second.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })

	finished := r.await(t, job.ID, store.JobDone)
	if finished.Done != 3 {
		t.Errorf("resumed job = %+v, want 3 of 3", finished)
	}
	// Three sentences, one of them attempted twice because it was cut off mid-call: four calls, not six.
	if n := len(r.voice.spoken()); n != 4 {
		t.Errorf("%d synthesis calls across the restart, want 4: the finished sentences must be skipped", n)
	}
}

func TestTextTheVoiceCannotSpeakIsSkippedNotFailed(t *testing.T) {
	r := newRig(t)
	r.start(t)
	doc := r.add(t, "Before the break.\n\n* * *\n\nAfter the break.")

	job, _, err := r.svc.Narrate(t.Context(), doc.ID, defaultSpec)
	if err != nil {
		t.Fatal(err)
	}
	done := r.await(t, job.ID, store.JobDone, store.JobFailed)

	if done.State != store.JobDone || done.Total != 2 {
		t.Fatalf("job = %+v, want done with 2 speakable sentences of 3", done)
	}
	for _, said := range r.voice.spoken() {
		if strings.Contains(said, "*") {
			t.Errorf("the voice was asked to read %q", said)
		}
	}
	tl, err := r.svc.Timeline(t.Context(), doc.ID, 0, defaultSpec)
	if err != nil || !tl.Ready() || tl.Chunks != 2 {
		t.Errorf("timeline = %+v, %v; the break must not hold the chapter up", tl, err)
	}
}

func TestWordsMapBackToTheCanonicalTextThroughAbbreviations(t *testing.T) {
	r := newRig(t)
	r.start(t)
	// "St." and "Nov." are spoken as "Saint"-less "Street" and "November": the engine's offsets are into the
	// spoken string, and what is stored must still slice the text the reader sees.
	doc := r.add(t, "He lived on Main St. until Nov. of that year.")

	job, _, _ := r.svc.Narrate(t.Context(), doc.ID, defaultSpec)
	r.await(t, job.ID, store.JobDone)
	tl, err := r.svc.Timeline(t.Context(), doc.ID, 0, defaultSpec)
	if err != nil {
		t.Fatal(err)
	}

	var got []string
	for _, w := range tl.Words {
		got = append(got, doc.Text[w.Start:w.End])
	}
	want := strings.Fields(doc.Text)
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("words\n  %q\nwant\n  %q", got, want)
	}
	if spoken := r.voice.spoken()[0]; !strings.Contains(spoken, "November") {
		t.Fatalf("the voice was sent %q; the test no longer exercises an expansion", spoken)
	}
}

func TestAMissingRecordingIsReportedNotSynthesisedAgain(t *testing.T) {
	r := newRig(t)
	r.start(t)
	doc := r.add(t, "One sentence only.")
	job, _, _ := r.svc.Narrate(t.Context(), doc.ID, defaultSpec)
	r.await(t, job.ID, store.JobDone)
	spent := len(r.voice.spoken())

	seg, err := r.store.Segment(t.Context(), SegmentID("One sentence only.", SegmentSpecJSON(DefaultModel, DefaultVoice)))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(r.dir, seg.AudioPath)); err != nil {
		t.Fatal(err)
	}
	// Nothing cached either: the chapter has to be rebuilt from a segment that is not there.
	if err = os.RemoveAll(filepath.Join(r.dir, AssemblyDir)); err != nil {
		t.Fatal(err)
	}

	_, err = r.svc.Timeline(t.Context(), doc.ID, 0, defaultSpec)

	if !errors.Is(err, ErrAudioMissing) {
		t.Fatalf("error = %v, want ErrAudioMissing", err)
	}
	if len(r.voice.spoken()) != spent {
		t.Error("a missing file was answered by synthesising again, which spends money to recover something already paid for")
	}
}

func TestSegmentsOfDifferentFormatsAreNotJoined(t *testing.T) {
	r := newRig(t)
	r.start(t)
	doc := r.add(t, "First sentence. Second sentence.")
	r.voice.hook = func(_ context.Context, n int, _ voice.Request) error {
		r.voice.mu.Lock()
		defer r.voice.mu.Unlock()
		if n == 1 {
			r.voice.rate = 44100 // the second answer comes back at another rate
		}
		return nil
	}
	job, _, _ := r.svc.Narrate(t.Context(), doc.ID, defaultSpec)
	r.await(t, job.ID, store.JobDone)

	if _, err := r.svc.Timeline(t.Context(), doc.ID, 0, defaultSpec); !errors.Is(err, ErrMixedFormats) {
		t.Errorf("error = %v, want ErrMixedFormats", err)
	}
}

func TestManyConcurrentTimelinesOfOneChapterAllSucceed(t *testing.T) {
	r := newRig(t)
	r.start(t)
	var text strings.Builder
	for i := 0; i < 20; i++ {
		fmt.Fprintf(&text, "Line %d, and it goes on a little. ", i)
	}
	doc := r.add(t, text.String())
	job, _, _ := r.svc.Narrate(t.Context(), doc.ID, defaultSpec)
	r.await(t, job.ID, store.JobDone)

	// Nothing has asked for the audio yet, so every caller finds the assembly uncached and builds it. A single
	// fixed temp name beside the destination meant one caller's rename took the file the others were about to
	// move, and they came back with ENOENT, which the player saw as a 500.
	const callers = 32
	var wg sync.WaitGroup
	hashes := make([]string, callers)
	errs := make([]error, callers)
	start := make(chan struct{})
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			tl, err := r.svc.Timeline(t.Context(), doc.ID, 0, defaultSpec)
			hashes[i], errs[i] = tl.Audio, err
		}()
	}
	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("caller %d of %d: %v", i+1, callers, err)
		}
		if hashes[i] != hashes[0] {
			t.Errorf("caller %d assembled %s, want %s: one set of segments is one file", i+1, hashes[i], hashes[0])
		}
	}
}

func TestAJobCountsARepeatedSentenceAtEachPlaceItAppears(t *testing.T) {
	r := newRig(t)
	r.start(t)
	doc := r.add(t, "Yes. No. Yes.")

	first, _, err := r.svc.Narrate(t.Context(), doc.ID, defaultSpec)
	if err != nil {
		t.Fatal(err)
	}
	r.await(t, first.ID, store.JobDone, store.JobFailed)
	// The second "Yes." is the first one's recording, so three sentences cost two calls.
	if n := len(r.voice.spoken()); n != 2 {
		t.Fatalf("%d synthesis calls, want 2", n)
	}

	// Asking again is a new job over a chapter that is entirely cached: three positions, two distinct
	// segments. Counting the segments makes it finish at "2 of 3", a bar the player would never fill.
	second, created, err := r.svc.Narrate(t.Context(), doc.ID, defaultSpec)
	if err != nil || !created {
		t.Fatalf("second Narrate = %+v, %v, %v; want a new job", second, created, err)
	}
	done := r.await(t, second.ID, store.JobDone, store.JobFailed)
	if done.State != store.JobDone || done.Done != 3 || done.Total != 3 {
		t.Fatalf("job = %d of %d (%s), want 3 of 3", done.Done, done.Total, done.State)
	}
	if n := len(r.voice.spoken()); n != 2 {
		t.Errorf("%d synthesis calls after the second job, want 2: a cached sentence costs nothing", n)
	}
}

func TestAStartSweepsHalfWrittenAssembliesAndNothingElse(t *testing.T) {
	r := newRig(t)
	dir := filepath.Join(r.dir, AssemblyDir)
	if err := os.MkdirAll(dir, audioDirMode); err != nil {
		t.Fatal(err)
	}
	// What a process killed mid-join leaves: the name os.CreateTemp made for that build.
	left := filepath.Join(dir, "deadbeef.mp3.123456.txt.tmp")
	whole := filepath.Join(dir, "deadbeef.mp3")
	for path, body := range map[string]string{left: "half a chapter", whole: "a whole chapter"} {
		if err := os.WriteFile(path, []byte(body), audioMode); err != nil {
			t.Fatal(err)
		}
	}

	r.start(t)

	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(left); errors.Is(err, os.ErrNotExist) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("a half-written assembly survived a start, and nothing will ever remove it")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, err := os.Stat(whole); err != nil {
		t.Errorf("the sweep took a finished assembly with it: %v", err)
	}
}

func TestNarrateRefusesWhatCouldNeverWork(t *testing.T) {
	r := newRig(t)
	doc := r.add(t, story)

	for name, tt := range map[string]struct {
		id   string
		spec Spec
		want error
	}{
		"a model nobody serves":        {doc.ID, Spec{Model: "nobody", Voice: "v", Chapter: AllChapters}, ErrInvalid},
		"a chapter that is not there":  {doc.ID, Spec{Model: DefaultModel, Voice: "v", Chapter: 9}, ErrInvalid},
		"a document that is not there": {"nope", defaultSpec, store.ErrNotFound},
	} {
		if _, _, err := r.svc.Narrate(t.Context(), tt.id, tt.spec); !errors.Is(err, tt.want) {
			t.Errorf("%s: error = %v, want %v", name, err, tt.want)
		}
	}
}

func TestOnlyOneCallRunsPerKeyAndLateCallersShareItsOutcome(t *testing.T) {
	var f flight
	var runs atomic.Int64
	gate := make(chan struct{})
	boom := errors.New("boom")

	var wg sync.WaitGroup
	errs := make([]error, 6)
	for i := range errs {
		wg.Go(func() {
			errs[i] = f.do("same", func() error {
				runs.Add(1)
				<-gate
				return boom
			})
		})
	}
	// The callers need a moment to pile up behind the one that is running. If one arrives after it finished
	// it would run again, and the count below would say so.
	time.Sleep(50 * time.Millisecond)
	close(gate)
	wg.Wait()

	if runs.Load() != 1 {
		t.Errorf("the function ran %d times for one key, want 1", runs.Load())
	}
	for i, err := range errs {
		if !errors.Is(err, boom) {
			t.Errorf("caller %d got %v, want the shared outcome", i, err)
		}
	}
	if err := f.do("same", func() error { return nil }); err != nil {
		t.Errorf("the next call for a finished key = %v, want it to run afresh", err)
	}
}

func TestBackoffGrowsAndIsCapped(t *testing.T) {
	prev := time.Duration(0)
	for attempt := 1; attempt <= 30; attempt++ {
		d := backoff(attempt)
		if d < prev || d > retryCeiling || d < retryBase {
			t.Fatalf("backoff(%d) = %v after %v, want a non-decreasing wait between %v and %v", attempt, d, prev, retryBase, retryCeiling)
		}
		prev = d
	}
	if backoff(30) != retryCeiling {
		t.Errorf("backoff never reaches the ceiling: %v", backoff(30))
	}
}

// pasteText is the path a paste takes through the API: ingest reads it, FromDoc builds the document.
func pasteText(t *testing.T, title, raw string) (store.NewDocument, error) {
	t.Helper()
	doc, err := ingest.Ingest(context.Background(), ingest.Source{Text: raw, Name: title}, nil)
	if err != nil {
		return store.NewDocument{}, err
	}
	return FromDoc(doc)
}
