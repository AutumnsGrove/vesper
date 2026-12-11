# The ingest spike (F1-lite), throwaway

This is a spike in the sense `docs/spikes/x1` is one: its own module, nothing of it imported by
`internal/`, a note that ends in go or no-go (`../../2026-12-11-ingest-feasibility.md`).

`go test ./...` here is the whole measurement. No network, no fixtures on disk: every epub is built in
the test from a few hundred bytes of string literals, and every URL test uses `httptest`.

    cd docs/spikes/ingest && go test -v ./...

The only things it imports from the product are `internal/text.Normalise` and `internal/text.Assemble`,
through a `replace`, so the offsets are proven against the real construction rather than a copy of it.
