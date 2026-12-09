# Testing

What is tested, how, and the lines that are never crossed. The short version: fakes for plumbing, the
real thing only in an operator run, and no paid model in a test.

## 1. Principles

- **A test fails for one reason and says which.** Table tests where the cases differ only in data, named
  tests where they differ in behaviour.
- **The test knows the invariant, not the implementation.** `TestHealthzHasExactlyTwoFields` fails if a
  third field appears; it does not list the two it expects and call it done.
- **No network, no money, no clock.** A test that needs a provider, the voice box or the wall clock is a
  live check, and those are run by hand and documented as such.
- **A fixture is text in the repository, not a recording.** Kokoro is not deterministic (PLAN.md, known
  unknowns), so a golden audio byte comparison would be a test of the machine, not of Vesper.

## 2. Layers

| Layer | Runs in | What it proves |
|---|---|---|
| Unit (Go) | `make test`, every pull request | one function's invariants |
| Handler (Go) | same | routes, status codes, headers, the fallback document, the loopback refusal |
| Frontend types and lint | `make web-check` | the app compiles, and the copy does not break the rules |
| Built-output guard | `make web-check` | the app loads nothing from another origin |
| Image | CI only (Docker on Linux) | the Dockerfile builds, the embedded frontend is served, and the container's own `HEALTHCHECK` passes |
| Script tests | `make scripts`, `make watcher-test` | the guards themselves fail when they should, and every path of the update watcher writes the result it promises |
| Live checks | by hand, on the box | the real voice box, a real provider, a real epub, the rollback drill |

Everything in the first five runs on a clean clone with no account, no key and no network beyond the
package registries. That is the line: if it needs a credential, it is a live check. The image is the
exception in the other direction: it needs a Linux container runtime, so it is a CI job rather than part
of `make check`, and `make docker` is the local equivalent.

## 3. Go

```bash
make test        # CGO_ENABLED=1 go test -race -count=1 ./...
make check       # and everything else
```

`-race` needs cgo for the test binary. The shipped build never does, and `make nocgo` plus the CI `go`
job prove that separately, so the invariant and the test tool do not fight.

The handler tests build the world they need: `internal/serve` takes an `fs.FS`, so a test passes
`fstest.MapFS` and asserts routing without a SvelteKit build. A test that requires the frontend to be
built first is a test that fails on a fresh clone for the wrong reason.

Time-dependent behaviour is injected as a clock or a duration, never read from `time.Now` inside a test.
Randomness that affects output is seeded, and randomness that does not is not given a seam it does not
need.

## 4. The frontend

`svelte-check --fail-on-warnings`, ESLint and Prettier run in `make web-check`. There are no unit tests
yet: at stage 0 the app is a page, and a test of a page with no behaviour is a test of the framework.
They arrive with the player (S1), where the binary search from `audio.currentTime` to the word span has
edge cases worth naming: a position before the first word, a position after the last, a gap between
sentences, and a timeline that ends before the audio does.

The built app is scanned for outside addresses. The patterns and their tests live beside each other in
`scripts/`, so a guard that stops guarding is a failing test rather than a quiet gap.

## 5. Live checks

These are run by hand, on a machine with the voice box or a provider key, and their results are written
down in `docs/` rather than asserted in CI:

- the voice box on the Air answers `/v1/audio/speech/timed` with word timings, and the offsets slice the
  input exactly (the X1 spike, `docs/spikes/`);
- OpenRouter's catalogue still advertises `timestamp_granularities` and still returns words for the
  models that claim it (the shootout);
- a real chapter, not a paragraph: timings start at zero, are monotonic, and cover the audio. Short
  inputs hid a chunk-offset bug once, which is why the chapter is the unit;
- the rollback drill: a deliberately broken image, rolled back to the previous digest, with a `result`
  written (`docs/UPDATE.md` §6).

When one of these changes, it is a decision in `PLAN.md`, not a quiet edit to a test.

## 6. Definition of done for a change

- A new behaviour has a test that fails without it.
- A fixed bug has a test that reproduces it before the fix and passes after, and the commit message says
  what it was.
- A changed bound or invariant appears in `PLAN.md` in the same commit.
- `make check` is green, and nothing needed a manual step that is not in `docs/BUILD.md`.
