# The ingest spike (F1-lite), throwaway

**The epub reader has moved out of here.** `epub.go`, the archive guard and the charset widening are now
`internal/ingest`, with the fixtures the corpus taught, so this directory keeps only the URL fetch (the last
part of S2 to land) and the record in `../../2026-12-11-ingest-feasibility.md`.

This is a spike in the sense `docs/spikes/x1` is one: its own module, nothing of it imported by
`internal/`, a note that ends in go or no-go (`../../2026-12-11-ingest-feasibility.md`).

`go test ./...` here is the whole measurement. No network, no fixtures on disk: every epub is built in
the test from a few hundred bytes of string literals, and every URL test uses `httptest`.

    cd docs/spikes/ingest && go test -v ./...

The only things it imports from the product are `internal/text.Normalise` and `internal/text.Assemble`,
through a `replace`, so the offsets are proven against the real construction rather than a copy of it.
