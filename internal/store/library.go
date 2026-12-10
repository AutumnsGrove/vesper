package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrNotFound is a lookup that matched nothing. The API turns it into a 404; nothing here prints it.
var ErrNotFound = errors.New("not found")

// timeLayout is how every timestamp is stored: sortable text, always UTC. The columns are TEXT, and
// lexical order is chronological order only when the layout is fixed-width.
const timeLayout = "2006-01-02T15:04:05.000Z"

// Stamp formats t for storage.
func Stamp(t time.Time) string { return t.UTC().Format(timeLayout) }

func parseStamp(s string) time.Time {
	t, _ := time.Parse(timeLayout, s)
	return t
}

// Document is a row of docs. Text is the one canonical string every offset in the system points into.
type Document struct {
	ID         string
	Title      string
	SourceKind string
	SourceRef  string
	Text       string
	TextHash   string
	WordCount  int
	CreatedAt  time.Time
}

// Chapter is a range of a document's text.
type Chapter struct {
	ID    string
	Idx   int
	Title string
	Level int
	Start int
	End   int
}

// Chunk is one narrated unit: a range of the document's text and the text itself, copied so a segment can be
// addressed without slicing the document.
type Chunk struct {
	ID         string
	Idx        int
	ChapterIdx int
	Start      int
	End        int
	Text       string
}

// NewDocument is everything AddDocument writes in one transaction.
type NewDocument struct {
	Document
	Chapters []Chapter
	// Chunks carry the index of their chapter in ChapterIdx; the chapter's id is looked up from Chapters.
	Chunks []Chunk
}

// AddDocument stores a document with its chapters and chunks. If a document with the same text hash is
// already there it stores nothing and returns that one's id with created false: saving the same thing twice
// creates nothing (D11). The check and the insert share one transaction, so two simultaneous saves of the
// same text cannot both win.
func (s *Store) AddDocument(ctx context.Context, nd NewDocument, now time.Time) (id string, created bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", false, fmt.Errorf("begin document insert: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var existing string
	switch err := tx.QueryRowContext(ctx, "SELECT id FROM docs WHERE text_hash = ?", nd.TextHash).Scan(&existing); {
	case err == nil:
		return existing, false, nil
	case !errors.Is(err, sql.ErrNoRows):
		return "", false, fmt.Errorf("look up document by hash: %w", err)
	}

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO docs (id, title, source_kind, source_ref, text, text_hash, word_count, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		nd.ID, nd.Title, nd.SourceKind, nd.SourceRef, nd.Text, nd.TextHash, nd.WordCount, Stamp(now)); err != nil {
		return "", false, fmt.Errorf("insert document: %w", err)
	}
	chapterIDs := make([]string, len(nd.Chapters))
	for i, c := range nd.Chapters {
		chapterIDs[i] = c.ID
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO chapters (id, doc_id, idx, title, level, start_off, end_off) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			c.ID, nd.ID, c.Idx, c.Title, c.Level, c.Start, c.End); err != nil {
			return "", false, fmt.Errorf("insert chapter %d: %w", c.Idx, err)
		}
	}
	for _, c := range nd.Chunks {
		if c.ChapterIdx < 0 || c.ChapterIdx >= len(chapterIDs) {
			return "", false, fmt.Errorf("chunk %d names chapter %d, which does not exist", c.Idx, c.ChapterIdx)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO chunks (id, doc_id, chapter_id, idx, start_off, end_off, text) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			c.ID, nd.ID, chapterIDs[c.ChapterIdx], c.Idx, c.Start, c.End, c.Text); err != nil {
			return "", false, fmt.Errorf("insert chunk %d: %w", c.Idx, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return "", false, fmt.Errorf("commit document: %w", err)
	}
	return nd.ID, true, nil
}

// Document returns one document with its text.
func (s *Store) Document(ctx context.Context, id string) (Document, error) {
	var d Document
	var created string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, title, source_kind, source_ref, text, text_hash, word_count, created_at FROM docs WHERE id = ?`, id).
		Scan(&d.ID, &d.Title, &d.SourceKind, &d.SourceRef, &d.Text, &d.TextHash, &d.WordCount, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return Document{}, ErrNotFound
	}
	if err != nil {
		return Document{}, fmt.Errorf("read document %s: %w", id, err)
	}
	d.CreatedAt = parseStamp(created)
	return d, nil
}

// DocumentExists reports whether the document is there, without reading it. Document loads the whole text,
// which can be megabytes: a handler that only needs to refuse a stray id should not pay for the book.
func (s *Store) DocumentExists(ctx context.Context, id string) error {
	var one int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM docs WHERE id = ?`, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("look for document %s: %w", id, err)
	}
	return nil
}

// Summary is a document without its text, for a list.
type Summary struct {
	ID        string
	Title     string
	WordCount int
	Chapters  int
	// Source is how the document arrived ("paste" today).
	Source string
	// Chunks counts every chunk, the speakable and the silent alike, so it is the same number the single
	// document reports and a Position's chunk index is a fraction of it.
	Chunks    int
	CreatedAt time.Time
}

// Documents lists summaries newest first, at most limit, starting after the cursor. The cursor is the
// created-at and id of the last row seen, a keyset rather than an offset, so a document saved between two
// pages neither repeats nor skips one. An empty afterID with a zero time starts at the top.
func (s *Store) Documents(ctx context.Context, limit int, afterTime time.Time, afterID string) ([]Summary, error) {
	query := `SELECT d.id, d.title, d.word_count, d.created_at, d.source_kind,
	                 (SELECT COUNT(*) FROM chapters c WHERE c.doc_id = d.id),
	                 (SELECT COUNT(*) FROM chunks k WHERE k.doc_id = d.id)
	          FROM docs d `
	var args []any
	if afterID != "" {
		query += `WHERE (d.created_at < ?) OR (d.created_at = ? AND d.id > ?) `
		args = append(args, Stamp(afterTime), Stamp(afterTime), afterID)
	}
	query += `ORDER BY d.created_at DESC, d.id ASC LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list documents: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Summary
	for rows.Next() {
		var sm Summary
		var created string
		if err := rows.Scan(&sm.ID, &sm.Title, &sm.WordCount, &created, &sm.Source, &sm.Chapters, &sm.Chunks); err != nil {
			return nil, fmt.Errorf("read document row: %w", err)
		}
		sm.CreatedAt = parseStamp(created)
		out = append(out, sm)
	}
	return out, rows.Err()
}

// Chapters returns a document's chapters in order.
func (s *Store) Chapters(ctx context.Context, docID string) ([]Chapter, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, idx, title, level, start_off, end_off FROM chapters WHERE doc_id = ? ORDER BY idx`, docID)
	if err != nil {
		return nil, fmt.Errorf("list chapters of %s: %w", docID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []Chapter
	for rows.Next() {
		var c Chapter
		if err := rows.Scan(&c.ID, &c.Idx, &c.Title, &c.Level, &c.Start, &c.End); err != nil {
			return nil, fmt.Errorf("read chapter row: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Chunks returns a document's chunks in order, all of them when chapter is negative and otherwise those of
// that chapter.
func (s *Store) Chunks(ctx context.Context, docID string, chapter int) ([]Chunk, error) {
	query := `SELECT k.id, k.idx, c.idx, k.start_off, k.end_off, k.text
	          FROM chunks k JOIN chapters c ON c.id = k.chapter_id WHERE k.doc_id = ? `
	args := []any{docID}
	if chapter >= 0 {
		query += `AND c.idx = ? `
		args = append(args, chapter)
	}
	query += `ORDER BY k.idx`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list chunks of %s: %w", docID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []Chunk
	for rows.Next() {
		var k Chunk
		if err := rows.Scan(&k.ID, &k.Idx, &k.ChapterIdx, &k.Start, &k.End, &k.Text); err != nil {
			return nil, fmt.Errorf("read chunk row: %w", err)
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// Reading is one chunk of a page of documents as the list needs it: which document it belongs to, whether it
// has a recording in the voice asked about, how long that recording is, and — only when it has none — the
// chunk's text, which is what decides whether a silent chunk counts as done.
type Reading struct {
	DocID string
	// Chapter is the chunk's chapter index, so a caller that wants the same count per chapter can split it.
	Chapter    int
	Text       string
	Narrated   bool
	DurationMS int
}

// Readings returns every chunk of these documents with its state in one voice, in one query for the whole
// page. A segment is found by the pair SegmentID hashes (the chunk's text and the spec), so the join needs no
// hashing, and the text is only read back for chunks without a recording: a narrated chunk's text is never
// needed to say that it is narrated.
func (s *Store) Readings(ctx context.Context, docIDs []string, specJSON string) ([]Reading, error) {
	var out []Reading
	const batch = 200 // documents per query, well inside SQLite's variable limit once the spec is added
	for start := 0; start < len(docIDs); start += batch {
		part := docIDs[start:min(start+batch, len(docIDs))]
		args := make([]any, 0, len(part)+1)
		args = append(args, specJSON)
		for _, id := range part {
			args = append(args, id)
		}
		marks := "?" + strings.Repeat(",?", len(part)-1)
		const head = `SELECT k.doc_id, c.idx, CASE WHEN g.id IS NULL THEN k.text ELSE '' END, g.id IS NOT NULL,
		                    COALESCE(g.duration_ms, 0)
		             FROM chunks k JOIN chapters c ON c.id = k.chapter_id
		             LEFT JOIN segments g ON g.text = k.text AND g.spec_json = ?
		             WHERE k.doc_id IN (`
		query := head + marks + `) ORDER BY k.doc_id, k.idx` //nolint:gosec // only "?" placeholders are joined in; every value is bound
		rows, err := s.db.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, fmt.Errorf("read the narration of %d documents: %w", len(part), err)
		}
		for rows.Next() {
			var r Reading
			var narrated int
			if err = rows.Scan(&r.DocID, &r.Chapter, &r.Text, &narrated, &r.DurationMS); err != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("read narration row: %w", err)
			}
			r.Narrated = narrated != 0
			out = append(out, r)
		}
		err = rows.Err()
		_ = rows.Close()
		if err != nil {
			return nil, fmt.Errorf("read the narration of %d documents: %w", len(part), err)
		}
	}
	return out, nil
}

// Footprint is what deleting a document would remove, which the API reports before it does anything
// (AGENTS.md, irreversible actions are confirmed and measured first).
type Footprint struct {
	Chunks    int
	Words     int
	TextBytes int
}

// Footprint measures a document without changing it.
func (s *Store) Footprint(ctx context.Context, id string) (Footprint, error) {
	var f Footprint
	err := s.db.QueryRowContext(ctx,
		`SELECT word_count, length(CAST(text AS BLOB)), (SELECT COUNT(*) FROM chunks WHERE doc_id = docs.id)
		 FROM docs WHERE id = ?`, id).Scan(&f.Words, &f.TextBytes, &f.Chunks)
	if errors.Is(err, sql.ErrNoRows) {
		return Footprint{}, ErrNotFound
	}
	if err != nil {
		return Footprint{}, fmt.Errorf("measure document %s: %w", id, err)
	}
	return f, nil
}

// DeleteDocument removes a document, its chapters, chunks, position, bookmarks and jobs. Segments stay: the
// recording is the expensive part and may be referenced by another document (PLAN.md, "Deleting").
func (s *Store) DeleteDocument(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM docs WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete document %s: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Position is where a reader left off: a chunk and a word within it.
type Position struct {
	ChunkIdx int
	// ChapterIdx is the chapter that sentence is in, so a client can open the right one without knowing where
	// the chapters' sentences begin.
	ChapterIdx int
	WordIdx    int
	UpdatedAt  time.Time
}

// SavePosition records the position, replacing the last. The chunk is named by its index in the document,
// which is what a client knows; it must exist.
func (s *Store) SavePosition(ctx context.Context, docID string, chunkIdx, wordIdx int, now time.Time) error {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO positions (doc_id, chunk_id, word_idx, updated_at)
		 SELECT ?, id, ?, ? FROM chunks WHERE doc_id = ? AND idx = ?
		 ON CONFLICT (doc_id) DO UPDATE SET chunk_id = excluded.chunk_id, word_idx = excluded.word_idx,
		                                    updated_at = excluded.updated_at`,
		docID, wordIdx, Stamp(now), docID, chunkIdx)
	if err != nil {
		return fmt.Errorf("save position of %s: %w", docID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Position returns the saved position, or ErrNotFound if the document has never been read.
func (s *Store) Position(ctx context.Context, docID string) (Position, error) {
	var p Position
	var updated string
	err := s.db.QueryRowContext(ctx,
		`SELECT k.idx, c.idx, p.word_idx, p.updated_at FROM positions p
		 JOIN chunks k ON k.id = p.chunk_id JOIN chapters c ON c.id = k.chapter_id WHERE p.doc_id = ?`, docID).
		Scan(&p.ChunkIdx, &p.ChapterIdx, &p.WordIdx, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Position{}, ErrNotFound
	}
	if err != nil {
		return Position{}, fmt.Errorf("read position of %s: %w", docID, err)
	}
	p.UpdatedAt = parseStamp(updated)
	return p, nil
}

// Segment is one rendered sentence: audio on disk, its timing, and the spec it was made to.
type Segment struct {
	ID         string
	Text       string
	TextHash   string
	SpecJSON   string
	AudioPath  string
	Bytes      int
	DurationMS int
	SampleRate int
	Bitrate    int
	TimingJSON string
	TimingKind string
	CreatedAt  time.Time
	PlayCount  int
}

// PutSegment stores a segment, or does nothing if that content address is already there: the same sentence
// in the same voice is one row (D10), and the first recording is the one kept.
func (s *Store) PutSegment(ctx context.Context, g Segment, now time.Time) (created bool, err error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO segments (id, text, text_hash, spec_json, audio_path, bytes, duration_ms, sample_rate,
		                                 bitrate, timing_json, timing_kind, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		g.ID, g.Text, g.TextHash, g.SpecJSON, g.AudioPath, g.Bytes, g.DurationMS, g.SampleRate,
		g.Bitrate, g.TimingJSON, g.TimingKind, Stamp(now))
	if err != nil {
		return false, fmt.Errorf("store segment %s: %w", g.ID, err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// Segments returns the segments among ids that exist, keyed by id. A missing one is simply absent from the
// map: that is a sentence nobody has narrated yet, not an error.
func (s *Store) Segments(ctx context.Context, ids []string) (map[string]Segment, error) {
	out := make(map[string]Segment, len(ids))
	// SQLite's default variable limit is 32766; stay well under it.
	const batch = 500
	for start := 0; start < len(ids); start += batch {
		part := ids[start:min(start+batch, len(ids))]
		query := `SELECT id, text, text_hash, spec_json, audio_path, bytes, duration_ms, sample_rate, bitrate,
		                 timing_json, timing_kind, created_at, play_count
		          FROM segments WHERE id IN (?` + strings.Repeat(",?", len(part)-1) + `)`
		args := make([]any, len(part))
		for i, id := range part {
			args[i] = id
		}
		if err := s.scanSegments(ctx, query, args, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) scanSegments(ctx context.Context, query string, args []any, into map[string]Segment) error {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("read segments: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var g Segment
		var created string
		if err := rows.Scan(&g.ID, &g.Text, &g.TextHash, &g.SpecJSON, &g.AudioPath, &g.Bytes, &g.DurationMS,
			&g.SampleRate, &g.Bitrate, &g.TimingJSON, &g.TimingKind, &created, &g.PlayCount); err != nil {
			return fmt.Errorf("read segment row: %w", err)
		}
		g.CreatedAt = parseStamp(created)
		into[g.ID] = g
	}
	return rows.Err()
}

// Segment returns one segment by id.
func (s *Store) Segment(ctx context.Context, id string) (Segment, error) {
	got, err := s.Segments(ctx, []string{id})
	if err != nil {
		return Segment{}, err
	}
	g, ok := got[id]
	if !ok {
		return Segment{}, ErrNotFound
	}
	return g, nil
}

// Assembly is a cached chapter file, keyed by the ordered set of segments it was built from.
type Assembly struct {
	ChapterID string
	Hash      string
	Path      string
	Bytes     int
}

// PutAssembly records a built chapter file. Rebuilding the same set is a no-op update.
func (s *Store) PutAssembly(ctx context.Context, a Assembly, now time.Time) error {
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO assemblies (chapter_id, spec_set_hash, path, bytes, built_at) VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT (chapter_id, spec_set_hash) DO UPDATE SET path = excluded.path, bytes = excluded.bytes,
		                                                      built_at = excluded.built_at`,
		a.ChapterID, a.Hash, a.Path, a.Bytes, Stamp(now)); err != nil {
		return fmt.Errorf("record assembly %s: %w", a.Hash, err)
	}
	return nil
}

// AssemblyByHash finds a cached chapter file by its hash.
func (s *Store) AssemblyByHash(ctx context.Context, hash string) (Assembly, error) {
	var a Assembly
	err := s.db.QueryRowContext(ctx,
		`SELECT chapter_id, spec_set_hash, path, bytes FROM assemblies WHERE spec_set_hash = ? LIMIT 1`, hash).
		Scan(&a.ChapterID, &a.Hash, &a.Path, &a.Bytes)
	if errors.Is(err, sql.ErrNoRows) {
		return Assembly{}, ErrNotFound
	}
	if err != nil {
		return Assembly{}, fmt.Errorf("read assembly %s: %w", hash, err)
	}
	return a, nil
}

// MarkPlayed counts a play of each segment, so the working set can be trimmed by what was heard last
// (PLAN.md, "The vault").
func (s *Store) MarkPlayed(ctx context.Context, ids []string, now time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	const batch = 500
	for start := 0; start < len(ids); start += batch {
		part := ids[start:min(start+batch, len(ids))]
		args := []any{Stamp(now)}
		for _, id := range part {
			args = append(args, id)
		}
		query := `UPDATE segments SET play_count = play_count + 1, last_played_at = ? WHERE id IN (?` + //nolint:gosec // only "?" placeholders are joined in; every value is bound
			strings.Repeat(",?", len(part)-1) + `)`
		if _, err := s.db.ExecContext(ctx, query, args...); err != nil {
			return fmt.Errorf("mark segments played: %w", err)
		}
	}
	return nil
}

// AssembliesOf lists a chapter's cached files, newest first, so the caller can keep a few and drop the rest.
func (s *Store) AssembliesOf(ctx context.Context, chapterID string) ([]Assembly, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT chapter_id, spec_set_hash, path, bytes FROM assemblies WHERE chapter_id = ? ORDER BY built_at DESC, spec_set_hash`,
		chapterID)
	if err != nil {
		return nil, fmt.Errorf("list assemblies of %s: %w", chapterID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []Assembly
	for rows.Next() {
		var a Assembly
		if err := rows.Scan(&a.ChapterID, &a.Hash, &a.Path, &a.Bytes); err != nil {
			return nil, fmt.Errorf("read assembly row: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// DeleteAssembly forgets one cached file's row. The file is the caller's to remove, after it has checked that
// no other row points at it.
func (s *Store) DeleteAssembly(ctx context.Context, chapterID, hash string) error {
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM assemblies WHERE chapter_id = ? AND spec_set_hash = ?`, chapterID, hash); err != nil {
		return fmt.Errorf("forget assembly %s: %w", hash, err)
	}
	return nil
}

// ---- appearance ------------------------------------------------------------------------------------------

// Setting returns a server setting's JSON, or ErrNotFound if it was never set.
func (s *Store) Setting(ctx context.Context, key string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value_json FROM settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("read setting %s: %w", key, err)
	}
	return v, nil
}

// PutSetting stores a server setting, replacing the last.
func (s *Store) PutSetting(ctx context.Context, key, valueJSON string, now time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO settings (key, value_json, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT (key) DO UPDATE SET value_json = excluded.value_json, updated_at = excluded.updated_at`,
		key, valueJSON, Stamp(now))
	if err != nil {
		return fmt.Errorf("save setting %s: %w", key, err)
	}
	return nil
}

// DocAppearance returns a document's own look, or ErrNotFound if it follows the global one (or does not
// exist: the caller checks the document first when the difference matters).
func (s *Store) DocAppearance(ctx context.Context, docID string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value_json FROM doc_appearance WHERE doc_id = ?`, docID).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("read appearance of %s: %w", docID, err)
	}
	return v, nil
}

// PutDocAppearance gives a document its own look. The document must exist.
func (s *Store) PutDocAppearance(ctx context.Context, docID, valueJSON string, now time.Time) error {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO doc_appearance (doc_id, value_json, updated_at)
		 SELECT id, ?, ? FROM docs WHERE id = ?
		 ON CONFLICT (doc_id) DO UPDATE SET value_json = excluded.value_json, updated_at = excluded.updated_at`,
		valueJSON, Stamp(now), docID)
	if err != nil {
		return fmt.Errorf("save appearance of %s: %w", docID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteDocAppearance makes a document follow the global look again. Having no override is not an error.
func (s *Store) DeleteDocAppearance(ctx context.Context, docID string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM doc_appearance WHERE doc_id = ?`, docID); err != nil {
		return fmt.Errorf("clear appearance of %s: %w", docID, err)
	}
	return nil
}
