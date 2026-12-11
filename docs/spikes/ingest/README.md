# The ingest spike (F1-lite), throwaway

**The epub reader has moved out of here.** `epub.go`, the archive guard and the charset widening are now
`internal/ingest`, with the fixtures the corpus taught, so this directory keeps the URL fetch and the Q2
extractor comparison, both recorded in `../../2026-12-11-ingest-feasibility.md`.

This is a spike in the sense `docs/spikes/x1` is one: its own module, nothing of it imported by
`internal/`, a note that ends in go or no-go (`../2026-12-11-ingest-feasibility.md`).

| | |
|---|---|
| `fetch.go` | one URL at a time, under every bound: scheme, credentials, address at dial time, redirects, 5 MiB, 10 s |
| `cmp/` | three extractors for a fetched page and one converter, so a comparison measures extraction and not text handling |
| `cmd/extractcmp/` | the Q2 measurement: ten live pages, gold snippets, one markdown table, text dumps |

    cd docs/spikes/ingest && go test ./...                  # no network: bounds, extraction shape, hostile pages
    cd docs/spikes/ingest && go run ./cmd/extractcmp        # the ten live pages; needs the network

`cmd/extractcmp` is a measurement, not a fixture: its result is the table in §6 of the note, and the gold
snippets sit beside the URLs in `main.go` so the next run can be compared to the recorded one.

The two readability ports live in this module's `go.mod` only. Nothing of them is imported by `internal/`,
and the note's §6 says which candidate is recommended and why.
