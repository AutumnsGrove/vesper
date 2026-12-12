package serve

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/AutumnsGrove/vesper/internal/appearance"
	"github.com/AutumnsGrove/vesper/internal/fetch"
	"github.com/AutumnsGrove/vesper/internal/ingest"
	"github.com/AutumnsGrove/vesper/internal/narrate"
	"github.com/AutumnsGrove/vesper/internal/store"
	"github.com/AutumnsGrove/vesper/internal/voice"
)

// The request bounds (PLAN.md, intake). A document is the one request that carries a book's worth of text, so
// it gets room for MaxText once JSON has escaped it; everything else is a few short fields.
const (
	maxSmallBody    = 64 << 10
	maxDocumentBody = 2 * narrate.MaxText
	defaultPage     = 50
	maxPage         = 100
)

var (
	voiceName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
	modelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_./:-]{0,95}$`)
	hexID     = regexp.MustCompile(`^[0-9a-f]{16,64}$`)
)

// Catalogue is the voice chain as the API sees it: what it can serve and what voices it has.
type Catalogue interface {
	Catalogue() []voice.Model
	Voices(ctx context.Context, model string) ([]string, error)
}

// API is what the /api/v1 handlers need. It is plain values and interfaces, so a test builds the world it
// wants with a temporary database and a fake voice and no listener.
type API struct {
	Store   *store.Store
	Narrate *narrate.Service
	Voices  Catalogue
	Logger  *slog.Logger
	// Fetch reads a pasted link. Nil is the shipped fetcher, with the address guard and the intake's bounds; a
	// test sets its own, which is the only way to read a link without a network.
	Fetch fetch.Fetcher
	// Now is a seam for tests. Nil is the clock.
	Now func() time.Time
}

func (a *API) now() time.Time {
	if a.Now != nil {
		return a.Now().UTC()
	}
	return time.Now().UTC()
}

func (a *API) log() *slog.Logger {
	if a.Logger != nil {
		return a.Logger
	}
	return slog.New(slog.DiscardHandler)
}

// register adds the v1 routes. Method-qualified patterns make the mux answer 405 with an Allow header for a
// right path and a wrong method, which is the honest answer and costs nothing to write.
func (a *API) register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/documents", a.createDocument)
	mux.HandleFunc("GET /api/v1/documents", a.listDocuments)
	mux.HandleFunc("GET /api/v1/documents/{id}", a.getDocument)
	mux.HandleFunc("DELETE /api/v1/documents/{id}", a.deleteDocument)
	mux.HandleFunc("POST /api/v1/documents/{id}/narrate", a.narrate)
	mux.HandleFunc("GET /api/v1/documents/{id}/timeline", a.timeline)
	mux.HandleFunc("GET /api/v1/documents/{id}/narration", a.docNarration)
	mux.HandleFunc("PUT /api/v1/documents/{id}/progress", a.putProgress)
	mux.HandleFunc("GET /api/v1/appearance", a.getAppearance)
	mux.HandleFunc("PUT /api/v1/appearance", a.putAppearance)
	mux.HandleFunc("GET /api/v1/documents/{id}/appearance", a.getDocAppearance)
	mux.HandleFunc("PUT /api/v1/documents/{id}/appearance", a.putDocAppearance)
	mux.HandleFunc("DELETE /api/v1/documents/{id}/appearance", a.deleteDocAppearance)
	mux.HandleFunc("GET /api/v1/jobs/{id}", a.getJob)
	mux.HandleFunc("GET /api/v1/voices", a.voices)
	mux.HandleFunc("GET /api/v1/segments/{id}", a.getSegment)
	mux.HandleFunc("GET /audio/assembly/{hash}", a.assemblyAudio)
	mux.HandleFunc("GET /audio/segment/{id}", a.segmentAudio)
	// What is left over under /api/ is either a real path with the wrong method, which is a 405 that says what
	// is allowed, or a path that is not there, which is a JSON 404. Left to the mux, this catch-all would turn
	// every wrong method into a "no such endpoint", and the player's own fallback would answer in HTML.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		var allowed []string
		for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete} {
			probe := r.Clone(r.Context())
			probe.Method = method
			if _, pattern := mux.Handler(probe); pattern != "/api/" && pattern != "/" && pattern != "" {
				allowed = append(allowed, method)
			}
		}
		if len(allowed) > 0 {
			w.Header().Set("Allow", strings.Join(allowed, ", "))
			writeError(w, http.StatusMethodNotAllowed, "this endpoint does not take "+r.Method+"; it takes "+strings.Join(allowed, ", "))
			return
		}
		writeError(w, http.StatusNotFound, "there is no such endpoint: "+r.URL.Path)
	})
}

// ---- JSON plumbing --------------------------------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

// decode reads one JSON object from the body, bounded, strict about unknown fields, and with nothing after
// it. It writes the error response itself and reports whether the caller should go on.
func decode(w http.ResponseWriter, r *http.Request, limit int64, into any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		var tooBig *http.MaxBytesError
		switch {
		case errors.As(err, &tooBig):
			writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("the request is larger than %d KiB; send less at a time", limit>>10))
		case errors.Is(err, io.EOF):
			writeError(w, http.StatusBadRequest, "the request has no body; send a JSON object")
		default:
			writeError(w, http.StatusBadRequest, "the request is not the JSON this endpoint takes: "+err.Error())
		}
		return false
	}
	if dec.More() {
		writeError(w, http.StatusBadRequest, "the request has more than one JSON value; send exactly one object")
		return false
	}
	return true
}

// fail maps an error to the response a client can act on. Anything unexpected is a 500 that says only that,
// with the detail in the log: an internal error's text is for the operator, not for whoever is asking.
func (a *API) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "that does not exist, or has been deleted")
	case errors.Is(err, ingest.ErrUnsupported):
		writeError(w, http.StatusNotImplemented, err.Error())
	case errors.Is(err, fetch.ErrBadScheme), errors.Is(err, fetch.ErrBadLink), errors.Is(err, fetch.ErrBlockedAddress),
		errors.Is(err, fetch.ErrTooManyRedirects), errors.Is(err, fetch.ErrBadStatus):
		// The link is the client's, and this box will not follow it where it points. A 400 with the reason is
		// the honest answer; a 5xx would blame the box for a link.
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, fetch.ErrLinkTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, err.Error())
	case errors.Is(err, fetch.ErrFetchTimeout):
		writeError(w, http.StatusGatewayTimeout, "that link took too long to answer; try again, or paste the text")
	case errors.Is(err, fetch.ErrUnreachable):
		writeError(w, http.StatusBadGateway, "that link did not answer; paste the text instead")
	case errors.Is(err, ingest.ErrTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, err.Error())
	case errors.Is(err, ingest.ErrEntryTooLarge), errors.Is(err, ingest.ErrTotalTooLarge), errors.Is(err, ingest.ErrTooManyEntries):
		// A book that decompresses to more than a book is refused, not read hopefully.
		writeError(w, http.StatusRequestEntityTooLarge, "that archive is larger than a book should be")
	case errors.Is(err, ingest.ErrUnsafePath), errors.Is(err, ingest.ErrMissingEntry):
		writeError(w, http.StatusBadRequest, "that file is not a book this box can read")
	case errors.Is(err, ingest.ErrNotBook):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, narrate.ErrEmpty):
		writeError(w, http.StatusBadRequest, "there is no text to read once it is cleaned up; paste some words")
	case errors.Is(err, narrate.ErrTooLong):
		writeError(w, http.StatusRequestEntityTooLarge, err.Error()+"; split it into parts")
	case errors.Is(err, narrate.ErrInvalid), errors.Is(err, appearance.ErrInvalid):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, narrate.ErrMixedFormats):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, narrate.ErrAudioMissing), errors.Is(err, voice.ErrNoVoice):
		writeError(w, http.StatusServiceUnavailable, err.Error())
	case r.Context().Err() != nil:
		// The client went away. There is nobody to tell.
	default:
		a.log().Error("request failed", "method", r.Method, "path", r.URL.Path, "login", Identity(r.Context()), "error", err)
		writeError(w, http.StatusInternalServerError, "something went wrong on the box; the log has the detail")
	}
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return store.Stamp(t)
}

// ---- documents ------------------------------------------------------------------------------------------

type chapterJSON struct {
	Idx   int    `json:"idx"`
	Title string `json:"title"`
	Level int    `json:"level"`
	Start int    `json:"start"`
	End   int    `json:"end"`
}

type progressJSON struct {
	Chunk     int    `json:"chunk"`
	Chapter   int    `json:"chapter"`
	Word      int    `json:"word"`
	UpdatedAt string `json:"updated_at"`
}

type documentJSON struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Source    string `json:"source"`
	WordCount int    `json:"word_count"`
	Chunks    int    `json:"chunks"`
	// Model and Voice are the document's voice: the one its latest narration asked for, else the default (D30).
	Model     string        `json:"model"`
	Voice     string        `json:"voice"`
	CreatedAt string        `json:"created_at"`
	Chapters  []chapterJSON `json:"chapters"`
	Progress  *progressJSON `json:"progress"`
	// Text is the canonical text every offset in the API points into, as UTF-8 bytes. A browser indexes
	// strings in UTF-16 code units, so a client converts once per document, not once per word.
	Text string `json:"text"`
}

func (a *API) document(ctx context.Context, id string) (documentJSON, error) {
	d, err := a.Store.Document(ctx, id)
	if err != nil {
		return documentJSON{}, err
	}
	chapters, err := a.Store.Chapters(ctx, id)
	if err != nil {
		return documentJSON{}, err
	}
	foot, err := a.Store.Footprint(ctx, id)
	if err != nil {
		return documentJSON{}, err
	}
	spec, err := a.docSpec(ctx, id)
	if err != nil {
		return documentJSON{}, err
	}
	out := documentJSON{
		ID: d.ID, Title: d.Title, Source: d.SourceKind, WordCount: d.WordCount, Chunks: foot.Chunks,
		Model: spec.Model, Voice: spec.Voice,
		CreatedAt: stamp(d.CreatedAt), Text: d.Text, Chapters: make([]chapterJSON, 0, len(chapters)),
	}
	for _, c := range chapters {
		out.Chapters = append(out.Chapters, chapterJSON{Idx: c.Idx, Title: c.Title, Level: c.Level, Start: c.Start, End: c.End})
	}
	switch p, err := a.Store.Position(ctx, id); {
	case err == nil:
		out.Progress = &progressJSON{Chunk: p.ChunkIdx, Chapter: p.ChapterIdx, Word: p.WordIdx, UpdatedAt: stamp(p.UpdatedAt)}
	case !errors.Is(err, store.ErrNotFound):
		return documentJSON{}, err
	}
	return out, nil
}

// docSpec is the model and voice a document is read in: those of its most recent narration, whatever became of
// it, because asking for a voice is choosing it (D30). A document nobody has narrated gets the defaults.
func (a *API) docSpec(ctx context.Context, id string) (narrate.Spec, error) {
	spec := narrate.Spec{Model: narrate.DefaultModel, Voice: narrate.DefaultVoice, Chapter: narrate.AllChapters}
	jobs, err := a.Store.JobsForDocument(ctx, id)
	if err != nil || len(jobs) == 0 {
		return spec, err
	}
	latest, err := narrate.ParseSpec(jobs[0].SpecJSON)
	if err != nil || latest.Model == "" || latest.Voice == "" {
		// A job row this build cannot read is not worth failing the page over.
		return spec, nil //nolint:nilerr // falls back to the default on purpose
	}
	spec.Model, spec.Voice = latest.Model, latest.Voice
	return spec, nil
}

// createDocument takes either a JSON body (a paste or a link) or the raw bytes of a file, which is how an
// epub arrives. A browser sends application/octet-stream for an epub as often as the
// right type, so the file's name in the query is what tells the box what it was given.
func (a *API) createDocument(w http.ResponseWriter, r *http.Request) {
	var src ingest.Source
	// The name in the query is the format signal, not the content type: fetch omits Content-Type entirely for a
	// blob whose type is empty, and a browser that has no MIME mapping for an epub sends exactly that. No name
	// means JSON, whatever the header claims, so a mislabelled JSON body still gets the decoder's sentence.
	if r.URL.Query().Get("name") == "" {
		var in struct {
			Title string `json:"title"`
			Text  string `json:"text"`
			URL   string `json:"url"`
		}
		if !decode(w, r, maxDocumentBody, &in) {
			return
		}
		src = ingest.Source{Text: in.Text, URL: in.URL, Name: in.Title}
	} else {
		body, ok := readUpload(w, r)
		if !ok {
			return
		}
		src = ingest.Source{Data: body, Name: r.URL.Query().Get("name")}
	}

	doc, err := ingest.Ingest(r.Context(), src, a.Fetch)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.logIngest(r, doc)
	nd, err := narrate.FromDoc(doc)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	id, created, err := a.Store.AddDocument(r.Context(), nd, a.now())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out, err := a.document(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	w.Header().Set("Location", "/api/v1/documents/"+id)
	writeJSON(w, status, out)
}

func (a *API) listDocuments(w http.ResponseWriter, r *http.Request) {
	limit := defaultPage
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > maxPage {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("limit must be a number from 1 to %d", maxPage))
			return
		}
		limit = n
	}
	var afterTime time.Time
	afterID := ""
	if raw := r.URL.Query().Get("cursor"); raw != "" {
		decoded, err := base64.RawURLEncoding.DecodeString(raw)
		stampText, id, found := strings.Cut(string(decoded), "|")
		if err != nil || !found || id == "" {
			writeError(w, http.StatusBadRequest, "that cursor is not one this server gave out; start again without it")
			return
		}
		at, err := time.Parse("2006-01-02T15:04:05.000Z", stampText)
		if err != nil {
			writeError(w, http.StatusBadRequest, "that cursor is not one this server gave out; start again without it")
			return
		}
		afterTime, afterID = at, id
	}

	// One more than asked for tells us whether there is a next page without a second query.
	rows, err := a.Store.Documents(r.Context(), limit+1, afterTime, afterID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		next = base64.RawURLEncoding.EncodeToString([]byte(store.Stamp(last.CreatedAt) + "|" + last.ID))
	}
	// Narrated and duration describe the voice the document was last narrated in (D30), the same one
	// GET /documents/{id} and an unnamed /timeline report.
	type item struct {
		ID         string        `json:"id"`
		Title      string        `json:"title"`
		Source     string        `json:"source"`
		WordCount  int           `json:"word_count"`
		Chapters   int           `json:"chapters"`
		Chunks     int           `json:"chunks"`
		Narrated   int           `json:"narrated"`
		DurationMS any           `json:"duration_ms"`
		Progress   *progressJSON `json:"progress"`
		CreatedAt  string        `json:"created_at"`
	}
	// One pass over the page's chunks rather than a load of every chunk of every book once per row: the shelf is
	// opened far more often than any one document is read, and the store has one SQLite connection to share.
	// Documents are grouped by the voice they are read in, so a page read in one voice is one pass and a page
	// read in two is two.
	specs := make(map[string]narrate.Spec, 1)
	bySpec := make(map[string][]string, 1)
	for _, row := range rows {
		spec, specErr := a.docSpec(r.Context(), row.ID)
		if specErr != nil {
			a.fail(w, r, specErr)
			return
		}
		key := spec.Model + "\x00" + spec.Voice
		specs[key] = spec
		bySpec[key] = append(bySpec[key], row.ID)
	}
	narrations := make(map[string]narrate.Narration, len(rows))
	for key, ids := range bySpec {
		got, lenErr := a.Narrate.Narrations(r.Context(), ids, specs[key])
		if lenErr != nil {
			a.fail(w, r, lenErr)
			return
		}
		for id, n := range got {
			narrations[id] = n
		}
	}
	items := make([]item, 0, len(rows))
	for _, row := range rows {
		n := narrations[row.ID]
		it := item{
			ID: row.ID, Title: row.Title, Source: row.Source, WordCount: row.WordCount, Chapters: row.Chapters,
			Chunks: row.Chunks, Narrated: n.Done, CreatedAt: stamp(row.CreatedAt),
		}
		if n.DurationMS > 0 {
			it.DurationMS = n.DurationMS
		}
		switch p, err := a.Store.Position(r.Context(), row.ID); {
		case err == nil:
			it.Progress = &progressJSON{Chunk: p.ChunkIdx, Chapter: p.ChapterIdx, Word: p.WordIdx, UpdatedAt: stamp(p.UpdatedAt)}
		case !errors.Is(err, store.ErrNotFound):
			a.fail(w, r, err)
			return
		}
		items = append(items, it)
	}
	writeJSON(w, http.StatusOK, map[string]any{"documents": items, "next_cursor": nilIfEmpty(next)})
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (a *API) getDocument(w http.ResponseWriter, r *http.Request) {
	doc, err := a.document(r.Context(), r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

// deleteDocument is the irreversible one. Without confirm=1 it changes nothing and says what it would remove,
// which is the byte count first that AGENTS.md asks for. The recordings are never part of it (D9).
func (a *API) deleteDocument(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	foot, err := a.Store.Footprint(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if r.URL.Query().Get("confirm") != "1" {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "nothing was deleted: this removes the document, its position and its jobs, and cannot be undone. " +
				"Repeat the request with ?confirm=1 to go ahead. The recordings stay in the vault.",
			"would_remove": map[string]int{"chunks": foot.Chunks, "words": foot.Words, "text_bytes": foot.TextBytes},
		})
		return
	}
	if err := a.Store.DeleteDocument(r.Context(), id); err != nil {
		a.fail(w, r, err)
		return
	}
	a.log().Info("document deleted", "doc", id, "login", Identity(r.Context()), "words", foot.Words)
	w.WriteHeader(http.StatusNoContent)
}

// ---- narration ------------------------------------------------------------------------------------------

type jobJSON struct {
	ID         string  `json:"id"`
	Document   string  `json:"document"`
	State      string  `json:"state"`
	Model      string  `json:"model"`
	Voice      string  `json:"voice"`
	Chapter    *int    `json:"chapter"`
	Attempts   int     `json:"attempts"`
	Done       int     `json:"done"`
	Total      int     `json:"total"`
	LastError  string  `json:"last_error"`
	CreatedAt  string  `json:"created_at"`
	FinishedAt *string `json:"finished_at"`
	RetryAt    *string `json:"retry_at"`
}

func jobView(j store.Job) jobJSON {
	out := jobJSON{
		ID: j.ID, Document: j.DocID, State: j.State, Attempts: j.Attempts, Done: j.Done, Total: j.Total,
		LastError: j.LastError, CreatedAt: stamp(j.CreatedAt),
	}
	if spec, err := narrate.ParseSpec(j.SpecJSON); err == nil {
		out.Model, out.Voice = spec.Model, spec.Voice
		if spec.Chapter != narrate.AllChapters {
			out.Chapter = &spec.Chapter
		}
	}
	if !j.FinishedAt.IsZero() {
		s := stamp(j.FinishedAt)
		out.FinishedAt = &s
	}
	if j.State == store.JobQueued && !j.NotBefore.IsZero() {
		s := stamp(j.NotBefore)
		out.RetryAt = &s
	}
	return out
}

// specFrom validates the model and voice a client named, filling in the defaults for what it left out.
func specFrom(model, voiceID string, chapter *int) (narrate.Spec, error) {
	spec := narrate.Spec{Model: model, Voice: voiceID, Chapter: narrate.AllChapters}
	if spec.Model == "" {
		spec.Model = narrate.DefaultModel
	}
	if spec.Voice == "" {
		spec.Voice = narrate.DefaultVoice
	}
	if !modelName.MatchString(spec.Model) {
		return spec, fmt.Errorf("%w: %q is not a model name", narrate.ErrInvalid, spec.Model)
	}
	if !voiceName.MatchString(spec.Voice) {
		return spec, fmt.Errorf("%w: %q is not a voice name", narrate.ErrInvalid, spec.Voice)
	}
	if chapter != nil {
		if *chapter < 0 {
			return spec, fmt.Errorf("%w: chapter %d is not a chapter", narrate.ErrInvalid, *chapter)
		}
		spec.Chapter = *chapter
	}
	return spec, nil
}

func (a *API) narrate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Voice   string `json:"voice"`
		Model   string `json:"model"`
		Chapter *int   `json:"chapter"`
	}
	// An empty body is a request for the defaults, so a client that has nothing to choose can send nothing.
	if r.ContentLength != 0 && !decode(w, r, maxSmallBody, &in) {
		return
	}
	spec, err := specFrom(in.Model, in.Voice, in.Chapter)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	job, created, err := a.Narrate.Narrate(r.Context(), r.PathValue("id"), spec)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusAccepted
		a.log().Info("narration queued", "doc", job.DocID, "voice", spec.Voice, "model", spec.Model, "login", Identity(r.Context()))
	}
	w.Header().Set("Location", "/api/v1/jobs/"+job.ID)
	writeJSON(w, status, map[string]any{"job": jobView(job), "created": created})
}

func (a *API) getJob(w http.ResponseWriter, r *http.Request) {
	job, err := a.Store.Job(r.Context(), r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, jobView(job))
}

func (a *API) timeline(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	chapter := 0
	if raw := q.Get("chapter"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "chapter must be a number from 0")
			return
		}
		chapter = n
	}
	spec, err := specFrom(q.Get("model"), q.Get("voice"), &chapter)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if q.Get("model") == "" && q.Get("voice") == "" {
		// Naming neither asks for the document's own voice (D30), which is the default until one is chosen.
		var own narrate.Spec
		if own, err = a.docSpec(r.Context(), r.PathValue("id")); err != nil {
			a.fail(w, r, err)
			return
		}
		spec.Model, spec.Voice = own.Model, own.Voice
	}
	tl, err := a.Narrate.Timeline(r.Context(), r.PathValue("id"), chapter, spec)
	if err != nil {
		a.fail(w, r, err)
		return
	}

	// Words are arrays, not objects: a long chapter has tens of thousands of them, and field names repeated
	// that often are most of the bytes. The order is [start, end, start_ms, end_ms, chunk, index].
	words := make([][6]int, len(tl.Words))
	for i, word := range tl.Words {
		words[i] = [6]int{word.Start, word.End, word.StartMS, word.EndMS, word.Chunk, word.Index}
	}
	var audio any
	if tl.Audio != "" {
		audio = "/audio/assembly/" + tl.Audio
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"chapter":     chapterJSON{Idx: tl.Chapter.Idx, Title: tl.Chapter.Title, Level: tl.Chapter.Level, Start: tl.Chapter.Start, End: tl.Chapter.End},
		"model":       spec.Model,
		"voice":       spec.Voice,
		"chunks":      tl.Chunks,
		"narrated":    tl.Narrated,
		"ready":       tl.Ready(),
		"duration_ms": tl.DurationMS,
		"audio":       audio,
		"audio_bytes": tl.AudioBytes,
		"words":       words,
	})
}

func (a *API) putProgress(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Chunk *int `json:"chunk"`
		Word  *int `json:"word"`
	}
	if !decode(w, r, maxSmallBody, &in) {
		return
	}
	if in.Chunk == nil || in.Word == nil || *in.Chunk < 0 || *in.Word < 0 {
		writeError(w, http.StatusBadRequest, `send {"chunk": N, "word": N}, both from 0`)
		return
	}
	if err := a.Store.SavePosition(r.Context(), r.PathValue("id"), *in.Chunk, *in.Word, a.now()); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "that document, or that sentence of it, does not exist")
			return
		}
		a.fail(w, r, err)
		return
	}
	// Answer with what was stored, which knows the chapter, rather than with what was sent.
	pos, err := a.Store.Position(r.Context(), r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, progressJSON{Chunk: pos.ChunkIdx, Chapter: pos.ChapterIdx, Word: pos.WordIdx, UpdatedAt: stamp(pos.UpdatedAt)})
}

// ---- the catalogue --------------------------------------------------------------------------------------

func (a *API) voices(w http.ResponseWriter, r *http.Request) {
	type entry struct {
		Name      string  `json:"name"`
		Failures  int     `json:"failures"`
		OpenUntil *string `json:"open_until"`
		LastError string  `json:"last_error"`
	}
	type model struct {
		ID           string   `json:"id"`
		Timings      string   `json:"timings"`
		CostPerHour  float64  `json:"cost_per_audio_hour_usd"`
		DefaultVoice string   `json:"default_voice"`
		Voices       []string `json:"voices"`
		VoicesError  string   `json:"voices_error,omitempty"`
		Entries      []entry  `json:"entries"`
	}
	out := []model{}
	for _, m := range a.Voices.Catalogue() {
		row := model{
			ID: m.ID, Timings: m.Capability.Timings, CostPerHour: m.Capability.CostPerAudioHourUSD,
			DefaultVoice: narrate.DefaultVoice, Voices: []string{}, Entries: []entry{},
		}
		for _, e := range m.Entries {
			ent := entry{Name: e.Name, Failures: e.Failures, LastError: e.LastError}
			if !e.OpenUntil.IsZero() {
				s := stamp(e.OpenUntil)
				ent.OpenUntil = &s
			}
			row.Entries = append(row.Entries, ent)
		}
		// The list comes from a box that may be asleep. A failure is part of the answer, not a failed answer:
		// the player can still offer the default voice and say why the rest are missing.
		if voices, err := a.Voices.Voices(r.Context(), m.ID); err != nil {
			row.VoicesError = err.Error()
		} else {
			row.Voices = voices
		}
		out = append(out, row)
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": out})
}

func (a *API) getSegment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !hexID.MatchString(id) {
		writeError(w, http.StatusNotFound, "that does not exist, or has been deleted")
		return
	}
	g, err := a.Store.Segment(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": g.ID, "spec": json.RawMessage(g.SpecJSON), "bytes": g.Bytes, "duration_ms": g.DurationMS,
		"sample_rate": g.SampleRate, "bitrate_kbps": g.Bitrate, "timing": g.TimingKind,
		"created_at": stamp(g.CreatedAt), "play_count": g.PlayCount,
	})
}

// ---- audio ----------------------------------------------------------------------------------------------

func (a *API) assemblyAudio(w http.ResponseWriter, r *http.Request) {
	hash := r.PathValue("hash")
	if !hexID.MatchString(hash) {
		writeError(w, http.StatusNotFound, "that does not exist, or has been deleted")
		return
	}
	asm, err := a.Store.AssemblyByHash(r.Context(), hash)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.serveAudio(w, r, asm.Path)
}

func (a *API) segmentAudio(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !hexID.MatchString(id) {
		writeError(w, http.StatusNotFound, "that does not exist, or has been deleted")
		return
	}
	g, err := a.Store.Segment(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.serveAudio(w, r, g.AudioPath)
}

// serveAudio answers with ranges, so seeking inside a long chapter is a byte offset and not a download
// (PLAN.md, "Playback"). The name in the URL is a content hash, so the file behind it never changes and the
// browser may keep it; "private" because it is behind a login and no shared cache should hold it.
func (a *API) serveAudio(w http.ResponseWriter, r *http.Request, rel string) {
	f, err := a.Narrate.OpenAudio(rel)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "audio/mpeg")
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeContent(w, r, "", info.ModTime(), f)
}

// docNarration says how far each chapter is recorded in the document's voice, for a contents list. It is its
// own endpoint, not part of the document, because it hashes every sentence: opening a book should not pay for it
// until the contents are asked for.
func (a *API) docNarration(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := a.Store.Document(r.Context(), id); err != nil {
		a.fail(w, r, err)
		return
	}
	spec, err := a.docSpec(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	per, err := a.Narrate.ChapterNarration(r.Context(), id, spec)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	type chapter struct {
		Idx        int `json:"idx"`
		Chunks     int `json:"chunks"`
		Narrated   int `json:"narrated"`
		DurationMS int `json:"duration_ms"`
	}
	out := make([]chapter, len(per))
	for i, n := range per {
		out[i] = chapter{Idx: i, Chunks: n.Chunks, Narrated: n.Done, DurationMS: n.DurationMS}
	}
	writeJSON(w, http.StatusOK, map[string]any{"model": spec.Model, "voice": spec.Voice, "chapters": out})
}

// ---- appearance -----------------------------------------------------------------------------------------

// appearanceKey is the settings row the global look lives in.
const appearanceKey = "appearance"

// globalLook is the library's look: what was saved, or the default when nothing was or the row no longer
// validates, so a retired color can never leave the reader unable to draw.
func (a *API) globalLook(ctx context.Context) (appearance.Settings, error) {
	raw, err := a.Store.Setting(ctx, appearanceKey)
	if errors.Is(err, store.ErrNotFound) {
		return appearance.Default(), nil
	}
	if err != nil {
		return appearance.Settings{}, err
	}
	look, err := appearance.Parse(raw)
	if err != nil {
		a.log().Warn("stored appearance is unusable, showing the default", "error", err)
		return appearance.Default(), nil
	}
	return look, nil
}

func (a *API) getAppearance(w http.ResponseWriter, r *http.Request) {
	look, err := a.globalLook(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"appearance": look})
}

func (a *API) putAppearance(w http.ResponseWriter, r *http.Request) {
	var in appearance.Settings
	if !decode(w, r, maxSmallBody, &in) {
		return
	}
	if err := in.Validate(); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.Store.PutSetting(r.Context(), appearanceKey, in.JSON(), a.now()); err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"appearance": in})
}

// docLook is what one document shows: its own look if it has one, else the global. Own says which.
func (a *API) docLook(ctx context.Context, id string) (look appearance.Settings, own bool, err error) {
	if err = a.Store.DocumentExists(ctx, id); err != nil {
		return appearance.Settings{}, false, err
	}
	raw, err := a.Store.DocAppearance(ctx, id)
	switch {
	case err == nil:
		if look, err = appearance.Parse(raw); err == nil {
			return look, true, nil
		}
		a.log().Warn("a document's stored appearance is unusable, using the global one", "doc", id, "error", err)
	case !errors.Is(err, store.ErrNotFound):
		return appearance.Settings{}, false, err
	}
	look, err = a.globalLook(ctx)
	return look, false, err
}

func (a *API) writeDocLook(w http.ResponseWriter, r *http.Request) {
	look, own, err := a.docLook(r.Context(), r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"appearance": look, "own": own})
}

func (a *API) getDocAppearance(w http.ResponseWriter, r *http.Request) { a.writeDocLook(w, r) }

func (a *API) putDocAppearance(w http.ResponseWriter, r *http.Request) {
	var in appearance.Settings
	if !decode(w, r, maxSmallBody, &in) {
		return
	}
	if err := in.Validate(); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.Store.PutDocAppearance(r.Context(), r.PathValue("id"), in.JSON(), a.now()); err != nil {
		a.fail(w, r, err)
		return
	}
	a.writeDocLook(w, r)
}

func (a *API) deleteDocAppearance(w http.ResponseWriter, r *http.Request) {
	if err := a.Store.DocumentExists(r.Context(), r.PathValue("id")); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.Store.DeleteDocAppearance(r.Context(), r.PathValue("id")); err != nil {
		a.fail(w, r, err)
		return
	}
	a.writeDocLook(w, r)
}

// readUpload takes a file body up to the intake's bound. It answers for itself so the caller only deals with
// the success case, and the refusal names the number the file would have to fit under.
func readUpload(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	body, err := io.ReadAll(io.LimitReader(r.Body, ingest.MaxUpload+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "the upload stopped before it finished; try again")
		return nil, false
	}
	if int64(len(body)) > ingest.MaxUpload {
		writeError(w, http.StatusRequestEntityTooLarge,
			fmt.Sprintf("that file is over %d MiB", ingest.MaxUpload>>20))
		return nil, false
	}
	if len(body) == 0 {
		writeError(w, http.StatusBadRequest, "there is nothing in that file to read")
		return nil, false
	}
	return body, true
}

// logIngest writes one line per book, because how a chapter list was found is the only signal that a book is
// being read wrongly and nothing else in the system would notice.
func (a *API) logIngest(r *http.Request, doc ingest.Doc) {
	s := doc.Stats
	words := 0
	for _, ch := range doc.Chapters {
		words += len(strings.Fields(ch.Text))
	}
	a.log().Info("ingested", "source", doc.Source, "chapters", len(doc.Chapters), "words", words,
		"nav", s.NavSource, "nav_entries", s.NavEntries, "anchors_hit", s.AnchorsHit, "spine_files", s.SpineFiles,
		"continued", s.Continued, "skipped", s.Skipped, "numerals", s.Numerals, "login", Identity(r.Context()))
}
