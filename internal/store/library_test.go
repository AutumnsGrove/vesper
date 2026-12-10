package store_test

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/AutumnsGrove/vesper/internal/store"
)

var t0 = time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

// doc builds a two-chapter, three-chunk document whose id and hash derive from name.
func doc(name string) store.NewDocument {
	return store.NewDocument{
		Document: store.Document{
			ID: "d-" + name, Title: name, SourceKind: "paste", Text: "One. Two. Three.",
			TextHash: "hash-" + name, WordCount: 3,
		},
		Chapters: []store.Chapter{
			{ID: "c-" + name + "-0", Idx: 0, Title: "A", Level: 1, Start: 0, End: 10},
			{ID: "c-" + name + "-1", Idx: 1, Title: "B", Level: 1, Start: 10, End: 16},
		},
		Chunks: []store.Chunk{
			{ID: "k-" + name + "-0", Idx: 0, ChapterIdx: 0, Start: 0, End: 4, Text: "One."},
			{ID: "k-" + name + "-1", Idx: 1, ChapterIdx: 0, Start: 5, End: 9, Text: "Two."},
			{ID: "k-" + name + "-2", Idx: 2, ChapterIdx: 1, Start: 10, End: 16, Text: "Three."},
		},
	}
}

func TestAddingTheSameTextTwiceCreatesNothing(t *testing.T) {
	ctx := t.Context()
	s, _ := open(t)

	id, created, err := s.AddDocument(ctx, doc("a"), t0)
	if err != nil || !created || id != "d-a" {
		t.Fatalf("first add = %q, %v, %v; want d-a, true, nil", id, created, err)
	}
	// Same hash, different id and title: the existing document wins and nothing is written.
	again := doc("a")
	again.ID, again.Title = "d-other", "Renamed"
	id, created, err = s.AddDocument(ctx, again, t0.Add(time.Hour))
	if err != nil || created || id != "d-a" {
		t.Fatalf("second add = %q, %v, %v; want d-a, false, nil", id, created, err)
	}

	list, err := s.Documents(ctx, 10, time.Time{}, "")
	if err != nil || len(list) != 1 || list[0].Title != "a" || list[0].Chapters != 2 {
		t.Fatalf("list = %+v, %v; want the one original document with 2 chapters", list, err)
	}
}

func TestADocumentReadsBackWithItsChunksPerChapter(t *testing.T) {
	ctx := t.Context()
	s, _ := open(t)
	if _, _, err := s.AddDocument(ctx, doc("a"), t0); err != nil {
		t.Fatal(err)
	}

	got, err := s.Document(ctx, "d-a")
	if err != nil || got.Text != "One. Two. Three." || got.WordCount != 3 || !got.CreatedAt.Equal(t0) {
		t.Fatalf("Document = %+v, %v", got, err)
	}
	all, _ := s.Chunks(ctx, "d-a", -1)
	first, _ := s.Chunks(ctx, "d-a", 0)
	second, _ := s.Chunks(ctx, "d-a", 1)
	if len(all) != 3 || len(first) != 2 || len(second) != 1 || second[0].Text != "Three." || second[0].ChapterIdx != 1 {
		t.Errorf("chunks: all %d, chapter 0 %d, chapter 1 %+v", len(all), len(first), second)
	}
	if _, err := s.Document(ctx, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a missing document gave %v, want ErrNotFound", err)
	}
}

func TestABadChunkRollsTheWholeDocumentBack(t *testing.T) {
	ctx := t.Context()
	s, _ := open(t)
	bad := doc("a")
	bad.Chunks[2].ChapterIdx = 7

	if _, _, err := s.AddDocument(ctx, bad, t0); err == nil {
		t.Fatal("a chunk in a chapter that does not exist was accepted")
	}
	if _, err := s.Document(ctx, "d-a"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("half a document was left behind: %v", err)
	}
}

func TestDocumentExistsDoesNotReadTheText(t *testing.T) {
	ctx := t.Context()
	s, _ := open(t)
	if err := s.DocumentExists(ctx, "d-a"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a document nobody saved = %v, want ErrNotFound", err)
	}
	if _, _, err := s.AddDocument(ctx, doc("a"), t0); err != nil {
		t.Fatal(err)
	}
	if err := s.DocumentExists(ctx, "d-a"); err != nil {
		t.Errorf("a saved document = %v, want nil", err)
	}
}

func TestListingPagesByKeysetWithoutRepeatsOrGaps(t *testing.T) {
	ctx := t.Context()
	s, _ := open(t)
	for i := range 5 {
		// Two share a timestamp, which is what an offset-based cursor would get wrong.
		at := t0.Add(time.Duration(i/2) * time.Minute)
		if _, _, err := s.AddDocument(ctx, doc(fmt.Sprint(i)), at); err != nil {
			t.Fatal(err)
		}
	}

	var seen []string
	var afterTime time.Time
	afterID := ""
	for range 10 {
		page, err := s.Documents(ctx, 2, afterTime, afterID)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		for _, p := range page {
			seen = append(seen, p.ID)
		}
		last := page[len(page)-1]
		afterTime, afterID = last.CreatedAt, last.ID
	}

	// Newest first; the two that share a timestamp come in id order, and each appears exactly once.
	want := []string{"d-4", "d-2", "d-3", "d-0", "d-1"}
	if !slices.Equal(seen, want) {
		t.Errorf("paged through %v, want %v", seen, want)
	}
}

func TestDeletingADocumentKeepsItsSegments(t *testing.T) {
	ctx := t.Context()
	s, _ := open(t)
	if _, _, err := s.AddDocument(ctx, doc("a"), t0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PutSegment(ctx, store.Segment{ID: "seg1", Text: "One.", TextHash: "x", SpecJSON: "{}", TimingKind: "word"}, t0); err != nil {
		t.Fatal(err)
	}
	if err := s.SavePosition(ctx, "d-a", 1, 0, t0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.EnqueueJob(ctx, "j1", "d-a", "{}", 3, t0); err != nil {
		t.Fatal(err)
	}

	f, err := s.Footprint(ctx, "d-a")
	if err != nil || f.Chunks != 3 || f.Words != 3 || f.TextBytes != 16 {
		t.Fatalf("Footprint = %+v, %v", f, err)
	}
	if err := s.DeleteDocument(ctx, "d-a"); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Segment(ctx, "seg1"); err != nil {
		t.Errorf("the recording was deleted with the document: %v", err)
	}
	if _, err := s.Position(ctx, "d-a"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("position survived its document: %v", err)
	}
	if _, err := s.Job(ctx, "j1"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("job survived its document: %v", err)
	}
	if err := s.DeleteDocument(ctx, "d-a"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("deleting twice gave %v, want ErrNotFound", err)
	}
}

func TestPositionResumesAndRefusesAChunkThatDoesNotExist(t *testing.T) {
	ctx := t.Context()
	s, _ := open(t)
	if _, _, err := s.AddDocument(ctx, doc("a"), t0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Position(ctx, "d-a"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("an unread document has a position: %v", err)
	}

	for _, p := range []struct{ chunk, word int }{{0, 0}, {2, 5}} {
		if err := s.SavePosition(ctx, "d-a", p.chunk, p.word, t0); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Position(ctx, "d-a")
	if err != nil || got.ChunkIdx != 2 || got.WordIdx != 5 {
		t.Fatalf("Position = %+v, %v; want the last save, chunk 2 word 5", got, err)
	}
	if err := s.SavePosition(ctx, "d-a", 99, 0, t0); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a position in chunk 99 gave %v, want ErrNotFound", err)
	}
	if err := s.SavePosition(ctx, "nope", 0, 0, t0); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a position in a missing document gave %v, want ErrNotFound", err)
	}
}

func TestTheFirstRecordingOfASegmentIsTheOneKept(t *testing.T) {
	ctx := t.Context()
	s, _ := open(t)
	first := store.Segment{ID: "s1", Text: "Hi.", TextHash: "h", SpecJSON: "{}", AudioPath: "audio/aa/first.mp3", Bytes: 10, TimingKind: "word"}
	second := first
	second.AudioPath, second.Bytes = "audio/aa/second.mp3", 99

	created, err := s.PutSegment(ctx, first, t0)
	if err != nil || !created {
		t.Fatalf("first put = %v, %v", created, err)
	}
	created, err = s.PutSegment(ctx, second, t0)
	if err != nil || created {
		t.Fatalf("second put = %v, %v; want it ignored", created, err)
	}
	got, err := s.Segment(ctx, "s1")
	if err != nil || got.AudioPath != "audio/aa/first.mp3" || got.Bytes != 10 {
		t.Errorf("segment = %+v, %v; the first recording must win", got, err)
	}
}

func TestReadingsAnswerForAPageOfDocumentsInOnePass(t *testing.T) {
	ctx := t.Context()
	s, _ := open(t)
	for _, name := range []string{"a", "b"} {
		if _, _, err := s.AddDocument(ctx, doc(name), t0); err != nil {
			t.Fatal(err)
		}
	}
	// One sentence of a is recorded in this voice, one in another, and one never was.
	for _, seg := range []store.Segment{
		{ID: "s1", Text: "One.", TextHash: "h", SpecJSON: `{"voice":"v"}`, DurationMS: 400, TimingKind: "word"},
		{ID: "s2", Text: "Two.", TextHash: "h", SpecJSON: `{"voice":"other"}`, DurationMS: 900, TimingKind: "word"},
	} {
		if _, err := s.PutSegment(ctx, seg, t0); err != nil {
			t.Fatal(err)
		}
	}

	got, err := s.Readings(ctx, []string{"d-a", "d-b"}, `{"voice":"v"}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 6 {
		t.Fatalf("%d readings, want every chunk of both documents", len(got))
	}
	byDoc := map[string][]store.Reading{}
	for _, r := range got {
		byDoc[r.DocID] = append(byDoc[r.DocID], r)
	}
	if n := len(byDoc["d-b"]); n != 3 {
		t.Fatalf("d-b has %d readings, want 3: a document with nothing recorded still has its chunks", n)
	}

	first := byDoc["d-a"][0]
	if !first.Narrated || first.DurationMS != 400 || first.Text != "" {
		t.Errorf("a recorded chunk = %+v, want narrated 400ms and no text read back", first)
	}
	second := byDoc["d-a"][1]
	if second.Narrated || second.Text != "Two." {
		t.Errorf("a chunk recorded in another voice = %+v, want unnoted and its text back", second)
	}
	if third := byDoc["d-a"][2]; third.Narrated || third.Text != "Three." {
		t.Errorf("a chunk nobody recorded = %+v, want unnoted with its text", third)
	}
}

func TestSegmentsAnswersForMoreIDsThanOneQueryCanTake(t *testing.T) {
	ctx := t.Context()
	s, _ := open(t)
	var ids []string
	for i := range 1200 {
		id := fmt.Sprintf("seg-%04d", i)
		ids = append(ids, id)
		if i%2 == 0 {
			if _, err := s.PutSegment(ctx, store.Segment{ID: id, Text: "x", TextHash: "h", SpecJSON: "{}", TimingKind: "word"}, t0); err != nil {
				t.Fatal(err)
			}
		}
	}

	got, err := s.Segments(ctx, ids)

	if err != nil || len(got) != 600 {
		t.Fatalf("got %d segments, %v; want the 600 that exist, the rest simply absent", len(got), err)
	}
	if err := s.MarkPlayed(ctx, ids, t0); err != nil {
		t.Fatal(err)
	}
	if g, _ := s.Segment(ctx, "seg-0000"); g.PlayCount != 1 {
		t.Errorf("play count = %d, want 1", g.PlayCount)
	}
}

func TestAnAssemblyIsFoundByItsHashAlone(t *testing.T) {
	ctx := t.Context()
	s, _ := open(t)
	if _, _, err := s.AddDocument(ctx, doc("a"), t0); err != nil {
		t.Fatal(err)
	}
	a := store.Assembly{ChapterID: "c-a-0", Hash: "abc", Path: "assemblies/abc.mp3", Bytes: 5}
	for range 2 { // rebuilding the same set is a no-op, not a conflict
		if err := s.PutAssembly(ctx, a, t0); err != nil {
			t.Fatal(err)
		}
	}

	got, err := s.AssemblyByHash(ctx, "abc")
	if err != nil || got.Path != "assemblies/abc.mp3" {
		t.Fatalf("AssemblyByHash = %+v, %v", got, err)
	}
	if _, err := s.AssemblyByHash(ctx, "zzz"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("an unknown hash gave %v, want ErrNotFound", err)
	}
}

func TestAskingForTheSameNarrationTwiceIsOneJob(t *testing.T) {
	ctx := t.Context()
	s, _ := open(t)
	if _, _, err := s.AddDocument(ctx, doc("a"), t0); err != nil {
		t.Fatal(err)
	}

	first, created, err := s.EnqueueJob(ctx, "j1", "d-a", `{"voice":"af_heart"}`, 3, t0)
	if err != nil || !created {
		t.Fatalf("first enqueue = %v, %v", created, err)
	}
	again, created, err := s.EnqueueJob(ctx, "j2", "d-a", `{"voice":"af_heart"}`, 3, t0)
	if err != nil || created || again.ID != first.ID {
		t.Fatalf("second enqueue = %+v, %v, %v; want the first job back", again, created, err)
	}
	other, created, err := s.EnqueueJob(ctx, "j3", "d-a", `{"voice":"am_adam"}`, 3, t0)
	if err != nil || !created || other.ID != "j3" {
		t.Fatalf("a different voice = %+v, %v, %v; want a new job", other, created, err)
	}

	// Once it has finished, asking again queues a fresh one: the segments make it cheap, and the caller may
	// have deleted the audio.
	if err := s.FinishJob(ctx, "j1", t0); err != nil {
		t.Fatal(err)
	}
	if _, created, _ := s.EnqueueJob(ctx, "j4", "d-a", `{"voice":"af_heart"}`, 3, t0); !created {
		t.Error("a finished job blocked a new request for the same narration")
	}
}

func TestEveryJobIsClaimedByExactlyOneWorker(t *testing.T) {
	ctx := t.Context()
	s, _ := open(t)
	if _, _, err := s.AddDocument(ctx, doc("a"), t0); err != nil {
		t.Fatal(err)
	}
	const jobs = 30
	for i := range jobs {
		if _, _, err := s.EnqueueJob(ctx, fmt.Sprintf("j%02d", i), "d-a", fmt.Sprintf(`{"n":%d}`, i), 1, t0.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}

	var mu sync.Mutex
	claimed := map[string]int{}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for {
				job, ok, err := s.ClaimJob(ctx, t0.Add(time.Hour))
				if err != nil {
					t.Error(err)
					return
				}
				if !ok {
					return
				}
				mu.Lock()
				claimed[job.ID]++
				mu.Unlock()
			}
		})
	}
	wg.Wait()

	if len(claimed) != jobs {
		t.Fatalf("%d jobs claimed, want %d", len(claimed), jobs)
	}
	for id, n := range claimed {
		if n != 1 {
			t.Errorf("job %s was claimed %d times", id, n)
		}
	}
}

func TestClaimsGoOldestFirstAndCountTheAttempt(t *testing.T) {
	ctx := t.Context()
	s, _ := open(t)
	if _, _, err := s.AddDocument(ctx, doc("a"), t0); err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{"late", "early"} {
		at := t0.Add(time.Duration(1-i) * time.Minute) // "late" is queued first but dated later
		if _, _, err := s.EnqueueJob(ctx, id, "d-a", id, 1, at); err != nil {
			t.Fatal(err)
		}
	}

	job, ok, err := s.ClaimJob(ctx, t0.Add(time.Hour))

	if err != nil || !ok || job.ID != "early" || job.Attempts != 1 || job.State != store.JobRunning {
		t.Fatalf("claim = %+v, %v, %v; want the oldest, running, attempt 1", job, ok, err)
	}
}

func TestAFailureThatIsNotTheRequestsRetriesLaterAndOneThatIsDoesNot(t *testing.T) {
	ctx := t.Context()
	s, _ := open(t)
	if _, _, err := s.AddDocument(ctx, doc("a"), t0); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"retry", "refused"} {
		if _, _, err := s.EnqueueJob(ctx, id, "d-a", id, 1, t0); err != nil {
			t.Fatal(err)
		}
	}
	retry, _, _ := s.ClaimJob(ctx, t0)
	refused, _, _ := s.ClaimJob(ctx, t0)

	if err := s.FailJob(ctx, retry.ID, "both Macs are asleep", t0.Add(time.Minute), t0); err != nil {
		t.Fatal(err)
	}
	if err := s.FailJob(ctx, refused.ID, "voice nope is not cached", time.Time{}, t0); err != nil {
		t.Fatal(err)
	}

	if _, ok, _ := s.ClaimJob(ctx, t0.Add(30*time.Second)); ok {
		t.Error("a job was claimed before its retry time")
	}
	got, ok, err := s.ClaimJob(ctx, t0.Add(time.Minute))
	if err != nil || !ok || got.ID != retry.ID || got.Attempts != 2 || got.LastError != "both Macs are asleep" {
		t.Fatalf("retry claim = %+v, %v, %v; want the same job, attempt 2, its reason kept", got, ok, err)
	}
	failed, err := s.Job(ctx, refused.ID)
	if err != nil || failed.State != store.JobFailed || failed.FinishedAt.IsZero() {
		t.Errorf("refused job = %+v, %v; want failed for good", failed, err)
	}
	if _, ok, _ := s.ClaimJob(ctx, t0.Add(time.Hour)); ok {
		t.Error("a failed job was claimed again")
	}
}

func TestInterruptedJobsGoBackInTheQueueAtStart(t *testing.T) {
	ctx := t.Context()
	s, _ := open(t)
	if _, _, err := s.AddDocument(ctx, doc("a"), t0); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b"} {
		if _, _, err := s.EnqueueJob(ctx, id, "d-a", id, 1, t0); err != nil {
			t.Fatal(err)
		}
	}
	running, _, _ := s.ClaimJob(ctx, t0)
	if _, _, err := s.ClaimJob(ctx, t0); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishJob(ctx, running.ID, t0); err != nil {
		t.Fatal(err)
	}

	n, err := s.RequeueRunning(ctx)

	if err != nil || n != 1 {
		t.Fatalf("requeued %d, %v; want exactly the one still running", n, err)
	}
	if done, _ := s.Job(ctx, running.ID); done.State != store.JobDone {
		t.Errorf("a finished job was requeued: %+v", done)
	}
}

func TestProgressIsRecorded(t *testing.T) {
	ctx := t.Context()
	s, _ := open(t)
	if _, _, err := s.AddDocument(ctx, doc("a"), t0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.EnqueueJob(ctx, "j", "d-a", "{}", 3, t0); err != nil {
		t.Fatal(err)
	}
	if err := s.SetJobProgress(ctx, "j", 2, 3); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Job(ctx, "j")
	jobs, _ := s.JobsForDocument(ctx, "d-a")
	if got.Done != 2 || got.Total != 3 || len(jobs) != 1 {
		t.Errorf("job = %+v, listed %d", got, len(jobs))
	}
}
