-- Migration 0001: the whole schema as PLAN.md §Data describes it.
--
-- Migrations are append-only and positional: this file is never edited, and its number is its position.
-- `PRAGMA user_version` records how many have been applied. Changing a column later means a 0002 that adds
-- one or rebuilds a table, because a database on the box has already run this text.
--
-- STRICT is on purpose. The types here are offsets, counts and timestamps, and a column that silently
-- accepts "twelve" for a word count is a bug found much later. STRICT makes it a failed write now.

-- One normalised text string per document. Every position in the system is an offset into `text`; there is
-- no second coordinate space (AGENTS.md, docs/STANDARDS.md §2). `text_hash` is what makes a repeated save
-- create nothing (D11, idempotency).
CREATE TABLE docs (
    id          TEXT    PRIMARY KEY,
    title       TEXT    NOT NULL DEFAULT '',
    source_kind TEXT    NOT NULL,
    source_ref  TEXT    NOT NULL DEFAULT '',
    text        TEXT    NOT NULL,
    text_hash   TEXT    NOT NULL UNIQUE,
    word_count  INTEGER NOT NULL CHECK (word_count >= 0),
    created_at  TEXT    NOT NULL
) STRICT;

-- Chapter boundaries are offsets into the document text, not copies of it.
CREATE TABLE chapters (
    id        TEXT    PRIMARY KEY,
    doc_id    TEXT    NOT NULL REFERENCES docs (id) ON DELETE CASCADE,
    idx       INTEGER NOT NULL CHECK (idx >= 0),
    title     TEXT    NOT NULL DEFAULT '',
    level     INTEGER NOT NULL DEFAULT 1,
    start_off INTEGER NOT NULL CHECK (start_off >= 0),
    end_off   INTEGER NOT NULL CHECK (end_off >= start_off),
    UNIQUE (doc_id, idx)
) STRICT;

-- The queue and the alignment unit. A chunk is a sentence or a short run of them; `seg_id` is null until
-- that sentence has been narrated, which is exactly the gap the job queue fills in.
CREATE TABLE segments (
    id            TEXT    PRIMARY KEY,
    text          TEXT    NOT NULL,
    text_hash     TEXT    NOT NULL,
    spec_json     TEXT    NOT NULL,
    audio_path    TEXT    NOT NULL DEFAULT '',
    bytes         INTEGER NOT NULL DEFAULT 0 CHECK (bytes >= 0),
    duration_ms   INTEGER NOT NULL DEFAULT 0 CHECK (duration_ms >= 0),
    sample_rate   INTEGER NOT NULL DEFAULT 0,
    bitrate       INTEGER NOT NULL DEFAULT 0,
    timing_json   TEXT    NOT NULL DEFAULT '',
    timing_kind   TEXT    NOT NULL DEFAULT 'none',
    created_at    TEXT    NOT NULL,
    last_played_at TEXT,
    play_count    INTEGER NOT NULL DEFAULT 0 CHECK (play_count >= 0)
) STRICT;

CREATE TABLE chunks (
    id         TEXT    PRIMARY KEY,
    doc_id     TEXT    NOT NULL REFERENCES docs (id) ON DELETE CASCADE,
    chapter_id TEXT    NOT NULL REFERENCES chapters (id) ON DELETE CASCADE,
    idx        INTEGER NOT NULL CHECK (idx >= 0),
    start_off  INTEGER NOT NULL CHECK (start_off >= 0),
    end_off    INTEGER NOT NULL CHECK (end_off >= start_off),
    text       TEXT    NOT NULL,
    seg_id     TEXT    REFERENCES segments (id) ON DELETE SET NULL,
    UNIQUE (doc_id, idx)
) STRICT;

-- A derived cache of the concatenated chapter MP3, keyed by the ordered set of segment ids. Cheap to lose
-- (D10): if this table is empty the chapter is rebuilt from segments, not re-synthesised.
CREATE TABLE assemblies (
    chapter_id    TEXT    NOT NULL REFERENCES chapters (id) ON DELETE CASCADE,
    spec_set_hash TEXT    NOT NULL,
    path          TEXT    NOT NULL,
    bytes         INTEGER NOT NULL DEFAULT 0 CHECK (bytes >= 0),
    built_at      TEXT    NOT NULL,
    PRIMARY KEY (chapter_id, spec_set_hash)
) STRICT;

-- Reading position, one per document, so resume survives a phone, an iPad and a laptop.
CREATE TABLE positions (
    doc_id     TEXT    PRIMARY KEY REFERENCES docs (id) ON DELETE CASCADE,
    chunk_id   TEXT    NOT NULL REFERENCES chunks (id) ON DELETE CASCADE,
    word_idx   INTEGER NOT NULL DEFAULT 0 CHECK (word_idx >= 0),
    updated_at TEXT    NOT NULL
) STRICT;

CREATE TABLE bookmarks (
    id         TEXT    PRIMARY KEY,
    doc_id     TEXT    NOT NULL REFERENCES docs (id) ON DELETE CASCADE,
    chunk_id   TEXT    NOT NULL REFERENCES chunks (id) ON DELETE CASCADE,
    word_idx   INTEGER NOT NULL DEFAULT 0 CHECK (word_idx >= 0),
    note       TEXT    NOT NULL DEFAULT '',
    created_at TEXT    NOT NULL
) STRICT;

-- What a chapter's narration is waiting for. `state` is deliberately unconstrained text: the vocabulary
-- belongs to the queue slice, and a CHECK here would mean a migration to add a state.
CREATE TABLE jobs (
    id         TEXT    PRIMARY KEY,
    doc_id     TEXT    NOT NULL REFERENCES docs (id) ON DELETE CASCADE,
    chunk_id   TEXT    REFERENCES chunks (id) ON DELETE CASCADE,
    state      TEXT    NOT NULL,
    attempts   INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    last_error TEXT    NOT NULL DEFAULT '',
    claimed_at TEXT
) STRICT;

CREATE INDEX chapters_doc ON chapters (doc_id, idx);
CREATE INDEX chunks_doc ON chunks (doc_id, idx);
CREATE INDEX chunks_chapter ON chunks (chapter_id, idx);
CREATE INDEX chunks_seg ON chunks (seg_id);
CREATE INDEX jobs_state ON jobs (state, claimed_at);
CREATE INDEX jobs_doc ON jobs (doc_id);
CREATE INDEX segments_text_hash ON segments (text_hash);
CREATE INDEX bookmarks_doc ON bookmarks (doc_id, created_at);
