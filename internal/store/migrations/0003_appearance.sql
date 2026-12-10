-- Migration 0003: how the reading pane looks, kept on the server so it follows her across devices (D27, D29).
--
-- `settings` is a small key/value table, the first of the server's own settings; `appearance` is the only key
-- so far. `doc_appearance` is the optional per-document override behind the "Only for this document" switch:
-- a row means the document has its own look, no row means it follows the global one. Both hold the same JSON,
-- which internal/appearance validates, and the store keeps it opaque.
CREATE TABLE settings (
    key        TEXT PRIMARY KEY,
    value_json TEXT NOT NULL,
    updated_at TEXT NOT NULL
) STRICT;

CREATE TABLE doc_appearance (
    doc_id     TEXT PRIMARY KEY REFERENCES docs (id) ON DELETE CASCADE,
    value_json TEXT NOT NULL,
    updated_at TEXT NOT NULL
) STRICT;
