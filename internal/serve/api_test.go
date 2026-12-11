package serve

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AutumnsGrove/vesper/internal/chunk"
	"github.com/AutumnsGrove/vesper/internal/fetch"
	"github.com/AutumnsGrove/vesper/internal/narrate"
	"github.com/AutumnsGrove/vesper/internal/store"
	"github.com/AutumnsGrove/vesper/internal/voice"
)

// fakeBox is a voice.Driver that answers without a network: the "audio" is the text in brackets and each
// space-separated word takes a hundred milliseconds.
type fakeBox struct {
	mu      sync.Mutex
	spoken  []string
	asleep  bool
	voices  []string
	voiceEr error
}

func (f *fakeBox) Name() string                             { return "fake-box" }
func (f *fakeBox) Model() string                            { return voice.ModelKokoro }
func (f *fakeBox) Capability() voice.Capability             { return voice.Capability{Timings: "word"} }
func (f *fakeBox) Voices(context.Context) ([]string, error) { return f.voices, f.voiceEr }

func (f *fakeBox) Probe(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.asleep {
		return errors.New("connection refused")
	}
	return nil
}

func (f *fakeBox) Speak(_ context.Context, req voice.Request) (voice.Result, error) {
	f.mu.Lock()
	f.spoken = append(f.spoken, req.Text)
	f.mu.Unlock()
	var words []voice.Word
	at := 0
	for i := 0; i < len(req.Text); {
		for i < len(req.Text) && req.Text[i] == ' ' {
			i++
		}
		j := i
		for j < len(req.Text) && req.Text[j] != ' ' {
			j++
		}
		if j > i {
			words = append(words, voice.Word{Start: i, End: j, StartMS: at, EndMS: at + 100})
			at += 100
		}
		i = j
	}
	return voice.Result{
		Audio: []byte("[" + req.Text + "]"), Words: words, Engine: "fake", Model: req.Model, Voice: req.Voice,
		SampleRate: 24000, Channels: 1, BitrateKbps: 128, DurationMS: at, Source: "fake-box",
	}, nil
}

type world struct {
	handler http.Handler
	store   *store.Store
	box     *fakeBox
	api     *API
	dir     string
}

// newWorld builds the whole stack behind the handler, with the workers running.
func newWorld(t *testing.T) *world {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "data")
	db, err := store.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	box := &fakeBox{voices: []string{"af_heart", "am_adam"}}
	chain := voice.NewChain([]voice.Driver{box}, voice.Options{})
	svc := narrate.New(narrate.Config{Store: db, Speaker: chain, DataDir: dir})

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); _ = svc.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })

	api := &API{Store: db, Narrate: svc, Voices: chain}
	return &world{handler: New(Options{Version: testStamp, Static: testBuild(), API: api}), store: db, box: box, api: api, dir: dir}
}

func (w *world) do(t *testing.T, method, path, body string, header ...string) *httptest.ResponseRecorder {
	t.Helper()
	var rd *strings.Reader
	if body != "" {
		rd = strings.NewReader(body)
	} else {
		rd = strings.NewReader("")
	}
	req := httptest.NewRequestWithContext(t.Context(), method, path, rd)
	if body == "" {
		req.ContentLength = 0
	}
	req.Header.Set(identityHeader, testLogin)
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	rec := httptest.NewRecorder()
	w.handler.ServeHTTP(rec, req)
	return rec
}

// post is do for a body that is bytes rather than a string, which is how an upload arrives.
func (w *world) post(t *testing.T, path string, body []byte, contentType string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set(identityHeader, testLogin)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	w.handler.ServeHTTP(rec, req)
	return rec
}

func decodeBody[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("body is not the JSON expected: %v\n%s", err, rec.Body.String())
	}
	return v
}

func wantStatus(t *testing.T, rec *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("status = %d, want %d\n%s", rec.Code, want, rec.Body.String())
	}
}

const sampleText = "The curb was wet. The bus was already pulling away.\n\nShe ran anyway."

func (w *world) paste(t *testing.T, text string) map[string]any {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"text": text})
	rec := w.do(t, http.MethodPost, "/api/v1/documents", string(body))
	if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
		t.Fatalf("paste status = %d\n%s", rec.Code, rec.Body.String())
	}
	return decodeBody[map[string]any](t, rec)
}

// twoChapters saves a document with two chapters, which a paste cannot make until ingest lands (S2), by
// building it the way ingest will: chapter spans over one text, and sentences chunked inside each.
func (w *world) twoChapters(t *testing.T) string {
	t.Helper()
	body := "Alpha one. Alpha two.\n\nBeta one. Beta two. Beta three."
	cut := strings.Index(body, "Beta")
	nd := store.NewDocument{
		Document: store.Document{ID: "0123456789abcdef", Title: "Two parts", SourceKind: "paste", Text: body, TextHash: "twochapters", WordCount: len(strings.Fields(body))},
		Chapters: []store.Chapter{
			{ID: "c0", Idx: 0, Title: "Alpha", Level: 1, Start: 0, End: cut},
			{ID: "c1", Idx: 1, Title: "Beta", Level: 1, Start: cut, End: len(body)},
		},
	}
	n := 0
	for ci, ch := range nd.Chapters {
		for _, sp := range chunk.Split(body[ch.Start:ch.End]) {
			start, end := ch.Start+sp.Start, ch.Start+sp.End
			nd.Chunks = append(nd.Chunks, store.Chunk{ID: "k" + strings.Repeat("x", n), Idx: n, ChapterIdx: ci, Start: start, End: end, Text: body[start:end]})
			n++
		}
	}
	if _, _, err := w.store.AddDocument(t.Context(), nd, time.Now()); err != nil {
		t.Fatalf("save: %v", err)
	}
	return nd.ID
}

// narrateAndWait queues a narration with the given body and waits for its job to finish.
func (w *world) narrateAndWait(t *testing.T, id, body string) map[string]any {
	t.Helper()
	rec := w.do(t, http.MethodPost, "/api/v1/documents/"+id+"/narrate", body)
	if rec.Code != http.StatusAccepted && rec.Code != http.StatusOK {
		t.Fatalf("narrate status = %d\n%s", rec.Code, rec.Body.String())
	}
	job := decodeBody[struct {
		Job map[string]any `json:"job"`
	}](t, rec).Job
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		got := decodeBody[map[string]any](t, w.do(t, http.MethodGet, "/api/v1/jobs/"+job["id"].(string), ""))
		if got["state"] == "done" || got["state"] == "failed" {
			return got
		}
	}
	t.Fatalf("job %v never finished", job["id"])
	return nil
}

func TestTheAPIIsBehindTheLogin(t *testing.T) {
	w := newWorld(t)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/documents", nil)
	rec := httptest.NewRecorder()
	w.handler.ServeHTTP(rec, req)
	wantStatus(t, rec, http.StatusUnauthorized)

	req = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/audio/assembly/"+strings.Repeat("a", 64), nil)
	rec = httptest.NewRecorder()
	w.handler.ServeHTTP(rec, req)
	wantStatus(t, rec, http.StatusUnauthorized)
}

// fakePage is a fetcher that answers with a page it was given. It is how the API's link path is tested without
// a network: the shipped fetcher refuses loopback, and it should.
type fakePage struct {
	body        string
	contentType string
}

func (f fakePage) Fetch(context.Context, string) (fetch.Link, error) {
	return fetch.Link{Body: []byte(f.body), ContentType: f.contentType}, nil
}

// A link arrives through the API as a document whose text is the page's prose and whose title is the page's own.
func TestALinkBecomesADocument(t *testing.T) {
	w := newWorld(t)
	w.api.Fetch = fakePage{
		contentType: "text/html; charset=utf-8",
		body: `<html><head><meta property="og:title" content="Linked Piece"></head><body>
			<nav><a href="/">Home</a></nav>
			<article><p>The linked piece says something worth listening to, at enough length to be prose.</p></article>
			<footer><p>All rights reserved.</p></footer></body></html>`,
	}

	rec := w.do(t, http.MethodPost, "/api/v1/documents", `{"url": "https://example.com/piece"}`)
	wantStatus(t, rec, http.StatusCreated)
	doc := decodeBody[documentJSON](t, rec)
	if doc.Title != "Linked Piece" || doc.Source != "url" {
		t.Errorf("document = %q / %q, want the page's title and source url", doc.Title, doc.Source)
	}
	if !strings.Contains(doc.Text, "worth listening to") {
		t.Errorf("document text = %q, want the page's prose", doc.Text)
	}
	if strings.Contains(doc.Text, "All rights reserved") || strings.Contains(doc.Text, "Home") {
		t.Errorf("document text kept the page's furniture: %q", doc.Text)
	}
}

func TestSavingTheSameTextTwiceReturnsTheSameDocument(t *testing.T) {
	w := newWorld(t)
	body, _ := json.Marshal(map[string]string{"title": "Willows", "text": sampleText})

	first := w.do(t, http.MethodPost, "/api/v1/documents", string(body))
	wantStatus(t, first, http.StatusCreated)
	second := w.do(t, http.MethodPost, "/api/v1/documents", string(body))
	wantStatus(t, second, http.StatusOK)

	a, b := decodeBody[map[string]any](t, first), decodeBody[map[string]any](t, second)
	if a["id"] != b["id"] {
		t.Errorf("ids %v and %v: saving twice created a second document", a["id"], b["id"])
	}
	if loc := first.Header().Get("Location"); loc != "/api/v1/documents/"+a["id"].(string) {
		t.Errorf("Location = %q", loc)
	}
	if a["title"] != "Willows" || a["word_count"] != float64(13) || a["chunks"] != float64(3) || a["progress"] != nil {
		t.Errorf("document = %v", a)
	}
	if chapters := a["chapters"].([]any); len(chapters) != 1 {
		t.Errorf("%d chapters, want 1", len(chapters))
	}
	if a["text"] != sampleText {
		t.Errorf("text = %q, want the normalised text back", a["text"])
	}
}

func TestBadDocumentRequestsAreRefusedWithAReasonToActOn(t *testing.T) {
	w := newWorld(t)
	tests := []struct {
		name   string
		body   string
		status int
		inBody string
	}{
		{"no body", "", http.StatusBadRequest, "no body"},
		{"not JSON", "hello", http.StatusBadRequest, "not the JSON"},
		{"a field nobody knows", `{"txt": "hi"}`, http.StatusBadRequest, "unknown field"},
		{"two objects", `{"text":"Hi."}{"text":"Yo."}`, http.StatusBadRequest, "more than one"},
		{"nothing to read", `{"text": "   "}`, http.StatusBadRequest, "no text to read"},
		{"a link to this box", `{"url": "http://127.0.0.1:9/x"}`, http.StatusBadRequest, "not one this box fetches"},
		{"too large", `{"text": "` + strings.Repeat("a ", 5<<20) + `"}`, http.StatusRequestEntityTooLarge, "larger than"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := w.do(t, http.MethodPost, "/api/v1/documents", tt.body)
			wantStatus(t, rec, tt.status)
			if msg := decodeBody[map[string]string](t, rec)["error"]; !strings.Contains(msg, tt.inBody) {
				t.Errorf("error = %q, want it to mention %q", msg, tt.inBody)
			}
		})
	}
}

func TestListingPagesThroughEveryDocumentOnce(t *testing.T) {
	w := newWorld(t)
	for _, text := range []string{"Alpha one.", "Bravo two.", "Charlie three.", "Delta four.", "Echo five."} {
		w.paste(t, text)
		time.Sleep(2 * time.Millisecond) // distinct created-at stamps, which is what the cursor orders by
	}

	var titles []string
	path := "/api/v1/documents?limit=2"
	for range 5 {
		page := decodeBody[struct {
			Documents  []map[string]any `json:"documents"`
			NextCursor *string          `json:"next_cursor"`
		}](t, w.do(t, http.MethodGet, path, ""))
		for _, d := range page.Documents {
			titles = append(titles, d["title"].(string))
		}
		if page.NextCursor == nil {
			break
		}
		path = "/api/v1/documents?limit=2&cursor=" + *page.NextCursor
	}

	if got := strings.Join(titles, ","); got != "Echo five.,Delta four.,Charlie three.,Bravo two.,Alpha one." {
		t.Errorf("paged through %s, want all five newest first, each once", got)
	}
	for _, bad := range []string{"limit=0", "limit=101", "limit=x", "cursor=!!", "cursor=" + "bm90LWEtY3Vyc29y"} {
		wantStatus(t, w.do(t, http.MethodGet, "/api/v1/documents?"+bad, ""), http.StatusBadRequest)
	}
}

func TestTheListSaysWhatIsNarratedAndWhereYouAre(t *testing.T) {
	w := newWorld(t)
	id := w.paste(t, sampleText)["id"].(string)
	row := func() map[string]any {
		page := decodeBody[struct {
			Documents []map[string]any `json:"documents"`
		}](t, w.do(t, http.MethodGet, "/api/v1/documents", ""))
		if len(page.Documents) != 1 {
			t.Fatalf("listed %d documents, want 1", len(page.Documents))
		}
		return page.Documents[0]
	}

	before := row()
	if before["narrated"] != float64(0) || before["duration_ms"] != nil || before["progress"] != nil || before["source"] != "paste" {
		t.Errorf("an unread, unnarrated document listed as %v", before)
	}
	chunks := before["chunks"].(float64)
	if chunks < 1 {
		t.Fatalf("chunks = %v, want at least 1", chunks)
	}

	w.narrateAndWait(t, id, `{}`)
	wantStatus(t, w.do(t, http.MethodPut, "/api/v1/documents/"+id+"/progress", `{"chunk": 1, "word": 0}`), http.StatusOK)

	after := row()
	if after["narrated"] != chunks {
		t.Errorf("narrated = %v, want all %v chunks", after["narrated"], chunks)
	}
	if ms, _ := after["duration_ms"].(float64); ms <= 0 {
		t.Errorf("duration_ms = %v, want a length once narrated", after["duration_ms"])
	}
	if p, _ := after["progress"].(map[string]any); p == nil || p["chunk"] != float64(1) {
		t.Errorf("progress = %v, want chunk 1", after["progress"])
	}
}

func TestAppearanceFollowsTheLibraryUnlessADocumentHasItsOwn(t *testing.T) {
	w := newWorld(t)
	id := w.paste(t, sampleText)["id"].(string)
	type look struct {
		Appearance map[string]any `json:"appearance"`
		Own        bool           `json:"own"`
	}
	get := func(path string) look { return decodeBody[look](t, w.do(t, http.MethodGet, path, "")) }
	const teal = `{"pill":"teal","typeface":"lexend","text_size":24,"line_height":1.9}`
	const rose = `{"pill":"rose","typeface":"serif","text_size":18,"line_height":1.5}`

	if got := get("/api/v1/appearance"); got.Appearance["pill"] != "amber" || got.Appearance["text_size"] != float64(20) {
		t.Errorf("a new library looks like %v, want the default", got.Appearance)
	}
	wantStatus(t, w.do(t, http.MethodPut, "/api/v1/appearance", teal), http.StatusOK)
	if got := get("/api/v1/documents/" + id + "/appearance"); got.Own || got.Appearance["pill"] != "teal" {
		t.Errorf("a document with no look of its own = %+v, want the library's, not own", got)
	}

	wantStatus(t, w.do(t, http.MethodPut, "/api/v1/documents/"+id+"/appearance", rose), http.StatusOK)
	if got := get("/api/v1/documents/" + id + "/appearance"); !got.Own || got.Appearance["pill"] != "rose" {
		t.Errorf("a document with its own look = %+v", got)
	}
	if got := get("/api/v1/appearance"); got.Appearance["pill"] != "teal" {
		t.Errorf("the library's look changed to %v when one document's did", got.Appearance)
	}

	back := decodeBody[look](t, w.do(t, http.MethodDelete, "/api/v1/documents/"+id+"/appearance", ""))
	if back.Own || back.Appearance["pill"] != "teal" {
		t.Errorf("after clearing = %+v, want the library's look again", back)
	}

	for name, body := range map[string]string{
		"an unknown color": `{"pill":"magenta","typeface":"lexend","text_size":24,"line_height":1.9}`,
		"a missing field":  `{"pill":"teal"}`,
		"an extra field":   `{"pill":"teal","typeface":"lexend","text_size":24,"line_height":1.9,"x":1}`,
	} {
		if rec := w.do(t, http.MethodPut, "/api/v1/appearance", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", name, rec.Code)
		}
	}
	missing := "/api/v1/documents/0123456789abcdef/appearance"
	wantStatus(t, w.do(t, http.MethodGet, missing, ""), http.StatusNotFound)
	wantStatus(t, w.do(t, http.MethodPut, missing, rose), http.StatusNotFound)
	wantStatus(t, w.do(t, http.MethodDelete, missing, ""), http.StatusNotFound)

	// Deleting a document takes its own look with it.
	wantStatus(t, w.do(t, http.MethodPut, "/api/v1/documents/"+id+"/appearance", rose), http.StatusOK)
	wantStatus(t, w.do(t, http.MethodDelete, "/api/v1/documents/"+id+"?confirm=1", ""), http.StatusNoContent)
	if _, err := w.store.DocAppearance(t.Context(), id); err == nil {
		t.Error("a deleted document left its appearance behind")
	}
}

func TestADocumentIsReadInTheVoiceItWasLastNarratedIn(t *testing.T) {
	w := newWorld(t)
	id := w.paste(t, sampleText)["id"].(string)
	voiceOf := func(path string) string {
		doc := decodeBody[map[string]any](t, w.do(t, http.MethodGet, path, ""))
		v, _ := doc["voice"].(string)
		return v
	}
	if got := voiceOf("/api/v1/documents/" + id); got != "af_heart" {
		t.Fatalf("a document nobody narrated has voice %q, want the default", got)
	}

	w.narrateAndWait(t, id, `{}`)
	w.narrateAndWait(t, id, `{"voice": "am_adam"}`)
	if got := voiceOf("/api/v1/documents/" + id); got != "am_adam" {
		t.Errorf("after narrating in am_adam the document's voice is %q", got)
	}

	// Naming no voice asks for the document's own, and naming one still gets that one.
	own := decodeBody[map[string]any](t, w.do(t, http.MethodGet, "/api/v1/documents/"+id+"/timeline", ""))
	if own["voice"] != "am_adam" {
		t.Errorf("the timeline of a document read by am_adam is in %v", own["voice"])
	}
	named := decodeBody[map[string]any](t, w.do(t, http.MethodGet, "/api/v1/documents/"+id+"/timeline?voice=af_heart", ""))
	if named["voice"] != "af_heart" {
		t.Errorf("an explicit voice was not honoured: %v", named["voice"])
	}

	// The list counts what is recorded in that voice, not in the default.
	page := decodeBody[struct {
		Documents []map[string]any `json:"documents"`
	}](t, w.do(t, http.MethodGet, "/api/v1/documents", ""))
	if row := page.Documents[0]; row["narrated"] != row["chunks"] {
		t.Errorf("the list shows %v of %v chunks narrated after narrating all of them", row["narrated"], row["chunks"])
	}

	// A document narrated only in another voice is finished too: the list measures it in its own voice (D30),
	// which is the case a list fixed to Heart cannot pass.
	only := w.paste(t, "The other book says a different thing. And then it stops.")["id"].(string)
	w.narrateAndWait(t, only, `{"voice": "am_adam"}`)
	var alone map[string]any
	for _, r := range decodeBody[struct {
		Documents []map[string]any `json:"documents"`
	}](t, w.do(t, http.MethodGet, "/api/v1/documents", "")).Documents {
		if r["id"] == only {
			alone = r
		}
	}
	if alone == nil {
		t.Fatal("the book read in am_adam is not in the list")
	}
	if alone["narrated"] != alone["chunks"] || alone["duration_ms"] == nil {
		t.Errorf("a book read only in am_adam lists as %v of %v with duration %v",
			alone["narrated"], alone["chunks"], alone["duration_ms"])
	}
}

func TestChaptersAreNarratedAndFoundOneAtATime(t *testing.T) {
	w := newWorld(t)
	id := w.twoChapters(t)

	// Narrate only the second chapter.
	if job := w.narrateAndWait(t, id, `{"chapter": 1}`); job["state"] != "done" {
		t.Fatalf("job = %v", job)
	}
	type chapters struct {
		Chapters []struct {
			Idx, Chunks, Narrated int
			DurationMS            int `json:"duration_ms"`
		} `json:"chapters"`
	}
	got := decodeBody[chapters](t, w.do(t, http.MethodGet, "/api/v1/documents/"+id+"/narration", ""))
	if len(got.Chapters) != 2 {
		t.Fatalf("narration lists %d chapters, want 2", len(got.Chapters))
	}
	if c := got.Chapters[0]; c.Narrated != 0 || c.Chunks != 2 || c.DurationMS != 0 {
		t.Errorf("chapter 0 = %+v, want 2 chunks and none narrated", c)
	}
	if c := got.Chapters[1]; c.Narrated != 3 || c.Chunks != 3 || c.DurationMS <= 0 {
		t.Errorf("chapter 1 = %+v, want all 3 chunks narrated with a length", c)
	}

	// The timeline of a chapter holds only that chapter's words, and its chunks keep the document's numbering.
	tl := decodeBody[struct {
		Chunks, Narrated int
		Words            [][6]int
	}](t, w.do(t, http.MethodGet, "/api/v1/documents/"+id+"/timeline?chapter=1", ""))
	if tl.Chunks != 3 || tl.Narrated != 3 || len(tl.Words) != 6 || tl.Words[0][4] != 2 {
		t.Errorf("chapter 1 timeline = %+v, want 3 sentences of 6 words, the first being sentence 2 of the document", tl)
	}

	// A position remembers which chapter it is in.
	wantStatus(t, w.do(t, http.MethodPut, "/api/v1/documents/"+id+"/progress", `{"chunk": 3, "word": 1}`), http.StatusOK)
	doc := decodeBody[struct {
		Progress struct{ Chunk, Chapter, Word int }
	}](t, w.do(t, http.MethodGet, "/api/v1/documents/"+id, ""))
	if p := doc.Progress; p.Chunk != 3 || p.Chapter != 1 || p.Word != 1 {
		t.Errorf("progress = %+v, want sentence 3 of chapter 1", p)
	}
	wantStatus(t, w.do(t, http.MethodGet, "/api/v1/documents/0123456789abcdee/narration", ""), http.StatusNotFound)
}

func TestDeletingNeedsConfirmationAndSaysWhatItWouldRemove(t *testing.T) {
	w := newWorld(t)
	id := w.paste(t, sampleText)["id"].(string)

	rec := w.do(t, http.MethodDelete, "/api/v1/documents/"+id, "")
	wantStatus(t, rec, http.StatusConflict)
	body := decodeBody[map[string]any](t, rec)
	if would := body["would_remove"].(map[string]any); would["chunks"] != float64(3) || would["words"] != float64(13) {
		t.Errorf("would_remove = %v", would)
	}
	wantStatus(t, w.do(t, http.MethodGet, "/api/v1/documents/"+id, ""), http.StatusOK)

	wantStatus(t, w.do(t, http.MethodDelete, "/api/v1/documents/"+id+"?confirm=1", ""), http.StatusNoContent)
	wantStatus(t, w.do(t, http.MethodGet, "/api/v1/documents/"+id, ""), http.StatusNotFound)
	wantStatus(t, w.do(t, http.MethodDelete, "/api/v1/documents/"+id+"?confirm=1", ""), http.StatusNotFound)
}

func TestNarrateTakesDefaultsAndRefusesWhatCouldNeverWork(t *testing.T) {
	w := newWorld(t)
	id := w.paste(t, sampleText)["id"].(string)
	path := "/api/v1/documents/" + id + "/narrate"

	// No body at all, and an empty object, both mean "the default voice".
	first := w.do(t, http.MethodPost, path, "")
	wantStatus(t, first, http.StatusAccepted)
	job := decodeBody[struct {
		Job     map[string]any `json:"job"`
		Created bool           `json:"created"`
	}](t, first)
	if job.Job["voice"] != narrate.DefaultVoice || job.Job["model"] != narrate.DefaultModel || !job.Created {
		t.Errorf("job = %v, want the defaults and created", job)
	}
	if loc := first.Header().Get("Location"); loc != "/api/v1/jobs/"+job.Job["id"].(string) {
		t.Errorf("Location = %q", loc)
	}

	for name, tt := range map[string]struct {
		path, body string
		status     int
	}{
		"a model nobody serves":     {path, `{"model":"nobody"}`, http.StatusBadRequest},
		"a voice name with a slash": {path, `{"voice":"../etc"}`, http.StatusBadRequest},
		"a negative chapter":        {path, `{"chapter":-1}`, http.StatusBadRequest},
		"a chapter that is not":     {path, `{"chapter":4}`, http.StatusBadRequest},
		"an unknown field":          {path, `{"speed":2}`, http.StatusBadRequest},
		"a missing document":        {"/api/v1/documents/0123456789abcdef/narrate", `{}`, http.StatusNotFound},
	} {
		if rec := w.do(t, http.MethodPost, tt.path, tt.body); rec.Code != tt.status {
			t.Errorf("%s: status = %d, want %d (%s)", name, rec.Code, tt.status, rec.Body.String())
		}
	}
}

func TestFromTextToAudioYouCanSeekInto(t *testing.T) {
	w := newWorld(t)
	doc := w.paste(t, sampleText)
	id := doc["id"].(string)

	job := w.narrateAndWait(t, id, `{}`)
	if job["state"] != "done" || job["done"] != float64(3) || job["total"] != float64(3) {
		t.Fatalf("job = %v", job)
	}
	// Asking again after it finished queues a fresh job, which finds every sentence in the vault and spends
	// nothing.
	spent := len(w.box.spoken)
	w.narrateAndWait(t, id, `{}`)
	if len(w.box.spoken) != spent {
		t.Errorf("narrating a finished document again made %d more synthesis calls", len(w.box.spoken)-spent)
	}

	rec := w.do(t, http.MethodGet, "/api/v1/documents/"+id+"/timeline", "")
	wantStatus(t, rec, http.StatusOK)
	tl := decodeBody[struct {
		Ready      bool        `json:"ready"`
		Narrated   int         `json:"narrated"`
		Chunks     int         `json:"chunks"`
		DurationMS int         `json:"duration_ms"`
		Audio      string      `json:"audio"`
		AudioBytes int         `json:"audio_bytes"`
		Words      [][6]int    `json:"words"`
		Chapter    chapterJSON `json:"chapter"`
	}](t, rec)
	if !tl.Ready || tl.Narrated != 3 || tl.Chunks != 3 || len(tl.Words) != 13 || tl.DurationMS != 1300 {
		t.Fatalf("timeline = %+v", tl)
	}
	// The word arrays slice the document's own text.
	var words []string
	for _, word := range tl.Words {
		words = append(words, sampleText[word[0]:word[1]])
	}
	if got := strings.Join(words, " "); got != strings.Join(strings.Fields(sampleText), " ") {
		t.Errorf("words = %q", got)
	}
	if tl.Words[12][3] != 1300 {
		t.Errorf("the last word ends at %d ms, want 1300", tl.Words[12][3])
	}

	// The audio is the chapter, served with ranges: a seek is a byte offset, not a download.
	const whole = "[The curb was wet.][The bus was already pulling away.][She ran anyway.]"
	full := w.do(t, http.MethodGet, tl.Audio, "")
	wantStatus(t, full, http.StatusOK)
	if full.Body.String() != whole || tl.AudioBytes != len(whole) {
		t.Errorf("audio = %q (%d bytes), want %q", full.Body.String(), tl.AudioBytes, whole)
	}
	if got := full.Header().Get("Content-Type"); got != "audio/mpeg" {
		t.Errorf("Content-Type = %q", got)
	}
	if got := full.Header().Get("Accept-Ranges"); got != "bytes" {
		t.Errorf("Accept-Ranges = %q, want bytes", got)
	}
	if got := full.Header().Get("Cache-Control"); !strings.Contains(got, "immutable") || !strings.Contains(got, "private") {
		t.Errorf("Cache-Control = %q, want private and immutable for a content-addressed file", got)
	}
	part := w.do(t, http.MethodGet, tl.Audio, "", "Range", "bytes=19-30")
	wantStatus(t, part, http.StatusPartialContent)
	if part.Body.String() != whole[19:31] {
		t.Errorf("range = %q, want %q", part.Body.String(), whole[19:31])
	}
}

func TestThePositionIsKeptAndShownWithTheDocument(t *testing.T) {
	w := newWorld(t)
	id := w.paste(t, sampleText)["id"].(string)
	path := "/api/v1/documents/" + id + "/progress"

	wantStatus(t, w.do(t, http.MethodPut, path, `{"chunk":1,"word":4}`), http.StatusOK)
	wantStatus(t, w.do(t, http.MethodPut, path, `{"chunk":2,"word":0}`), http.StatusOK)

	doc := decodeBody[map[string]any](t, w.do(t, http.MethodGet, "/api/v1/documents/"+id, ""))
	progress := doc["progress"].(map[string]any)
	if progress["chunk"] != float64(2) || progress["word"] != float64(0) {
		t.Errorf("progress = %v, want the last save", progress)
	}
	for name, body := range map[string]string{"no chunk": `{"word":1}`, "negative": `{"chunk":-1,"word":0}`, "not a number": `{"chunk":"a","word":0}`} {
		if rec := w.do(t, http.MethodPut, path, body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", name, rec.Code)
		}
	}
	wantStatus(t, w.do(t, http.MethodPut, path, `{"chunk":99,"word":0}`), http.StatusNotFound)
}

func TestTheCatalogueSaysWhatIsAvailableAndWhyWhenTheBoxIsAsleep(t *testing.T) {
	w := newWorld(t)

	rec := w.do(t, http.MethodGet, "/api/v1/voices", "")
	wantStatus(t, rec, http.StatusOK)
	cat := decodeBody[struct {
		Models []struct {
			ID           string   `json:"id"`
			Timings      string   `json:"timings"`
			DefaultVoice string   `json:"default_voice"`
			Voices       []string `json:"voices"`
			Entries      []struct {
				Name string `json:"name"`
			} `json:"entries"`
		} `json:"models"`
	}](t, rec)
	if len(cat.Models) != 1 || cat.Models[0].ID != "kokoro-82m" || cat.Models[0].Timings != "word" ||
		cat.Models[0].DefaultVoice != "af_heart" || len(cat.Models[0].Voices) != 2 || cat.Models[0].Entries[0].Name != "fake-box" {
		t.Fatalf("catalogue = %+v", cat)
	}

	w.box.voiceEr = errors.New("connection refused")
	rec = w.do(t, http.MethodGet, "/api/v1/voices", "")
	wantStatus(t, rec, http.StatusOK)
	if !bytes.Contains(rec.Body.Bytes(), []byte("voices_error")) {
		t.Errorf("a box that cannot list its voices left no reason in the answer: %s", rec.Body.String())
	}
}

func TestUnknownRoutesAnswerInTheLanguageTheClientIsSpeaking(t *testing.T) {
	w := newWorld(t)

	rec := w.do(t, http.MethodGet, "/api/v1/nonsense", "")
	wantStatus(t, rec, http.StatusNotFound)
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q: an API client got the player's HTML", got)
	}
	rec = w.do(t, http.MethodPatch, "/api/v1/documents", "")
	wantStatus(t, rec, http.StatusMethodNotAllowed)
	if rec.Header().Get("Allow") == "" {
		t.Error("a 405 without an Allow header")
	}
	wantStatus(t, w.do(t, http.MethodGet, "/audio/assembly/not-hex", ""), http.StatusNotFound)
	wantStatus(t, w.do(t, http.MethodGet, "/audio/assembly/"+strings.Repeat("0", 64), ""), http.StatusNotFound)
	wantStatus(t, w.do(t, http.MethodGet, "/audio/segment/"+strings.Repeat("0", 64), ""), http.StatusNotFound)
	wantStatus(t, w.do(t, http.MethodGet, "/api/v1/jobs/nope", ""), http.StatusNotFound)
}

func TestASegmentCanBeInspectedAndHeard(t *testing.T) {
	w := newWorld(t)
	id := w.paste(t, "One sentence only.")["id"].(string)
	w.narrateAndWait(t, id, `{}`)

	segID := narrate.SegmentID("One sentence only.", narrate.SegmentSpecJSON(narrate.DefaultModel, narrate.DefaultVoice))
	rec := w.do(t, http.MethodGet, "/api/v1/segments/"+segID, "")
	wantStatus(t, rec, http.StatusOK)
	got := decodeBody[map[string]any](t, rec)
	spec := got["spec"].(map[string]any)
	if got["duration_ms"] != float64(300) || got["timing"] != "word" || spec["voice"] != "af_heart" || spec["format"] != "mp3" {
		t.Errorf("segment = %v", got)
	}
	audio := w.do(t, http.MethodGet, "/audio/segment/"+segID, "")
	wantStatus(t, audio, http.StatusOK)
	if audio.Body.String() != "[One sentence only.]" {
		t.Errorf("segment audio = %q", audio.Body.String())
	}
}

func TestInternalErrorsDoNotLeakTheirDetail(t *testing.T) {
	w := newWorld(t)
	id := w.paste(t, sampleText)["id"].(string)
	// Close the database under the handler: the next query fails for a reason that is the operator's to read.
	_ = w.store.Close()

	rec := w.do(t, http.MethodGet, "/api/v1/documents/"+id, "")

	wantStatus(t, rec, http.StatusInternalServerError)
	if msg := decodeBody[map[string]string](t, rec)["error"]; strings.Contains(msg, "sql") || strings.Contains(msg, "closed") {
		t.Errorf("the 500 leaked internals: %q", msg)
	}
}
