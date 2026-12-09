-- Migration 0002: what a narration job needs that the first schema left out.
--
-- A job is one narrate request, a document (or one chapter of it) in one voice, not one sentence. The
-- intake's "two concurrent jobs" and the nullable `chunk_id` both say so, and it is what makes a restart
-- cheap: a job that was running is simply run again, and every sentence already in the vault is skipped,
-- because a segment is addressed by its content (D10) and no counter has to survive the crash.
--
-- `spec_json` is the request ({model, voice, chapter}); the store keeps it opaque, as it does the job's
-- state. `total` and `done` are what the player's progress bar reads. `not_before` is the retry time after a
-- failure that is the voice boxes' and not the request's, so a sleeping Mac is retried rather than hammered.
--
-- ADD COLUMN, never a rebuild: a database on the box has already run 0001 and holds documents.
ALTER TABLE jobs ADD COLUMN spec_json   TEXT    NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN created_at  TEXT    NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN finished_at TEXT;
ALTER TABLE jobs ADD COLUMN not_before  TEXT;
ALTER TABLE jobs ADD COLUMN total       INTEGER NOT NULL DEFAULT 0 CHECK (total >= 0);
ALTER TABLE jobs ADD COLUMN done        INTEGER NOT NULL DEFAULT 0 CHECK (done >= 0);

CREATE INDEX jobs_queue ON jobs (state, created_at);
CREATE INDEX docs_listing ON docs (created_at DESC, id);
-- The assembly is served by its hash alone, so the hash needs its own way in.
CREATE INDEX assemblies_hash ON assemblies (spec_set_hash);
