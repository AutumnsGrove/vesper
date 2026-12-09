# Building Vesper

How to build it, how to run it, and the shape of the tree. `PLAN.md` says what it is and why; `AGENTS.md`
lists what must never be violated. This file is the working detail those two leave out.

## 1. What you need

| Tool | Version | Why that one |
|---|---|---|
| Go | 1.27.4, from `go.mod` | `GOTOOLCHAIN=local` in CI, so the version in the module is the version that runs |
| Node | 26 | the version the SvelteKit build is tested on, and the version on Autumn's machine |
| pnpm | 10.32.1 | pinned in `web/package.json` and in CI, so a lockfile written anywhere is the one used |
| `gofumpt` | 0.12.0 | formatting; `make fmt-check` falls back to `go run` if it is not installed |
| `staticcheck` | 0.8.2 | `make lint` |
| `golangci-lint` | 2.15.0 | `make lint`, configured by `.golangci.yml` |

`staticcheck` and `golangci-lint` must be on `PATH` for `make check`; install both with
`go install` if they are missing. CI installs them itself, so a local gap only affects you.

## 2. The commands

```bash
make check          # everything CI requires: the only command to remember
make check-fast     # formatting, vet and the Go tests: the pre-commit subset
make build          # the frontend, embedded, into bin/vesper
make run            # run from source on 127.0.0.1:8900
make web            # the frontend alone, into web/build
make test           # the Go tests under the race detector
make lint           # staticcheck and golangci-lint
make clean          # remove build output, keeping the embed placeholder
```

`make check` on a fresh clone is the gate: it installs the frontend dependencies, builds the frontend,
compiles the Go with cgo off, runs everything, and proves the built app loads nothing from another
origin. If it passes there, CI will pass.

## 3. The tree

```
cmd/vesper/        the entry point, and nothing else: flags, signals, loopback check
internal/text/     the canonical string, its spoken sidecar and the map between them
internal/serve/    the one HTTP surface: /healthz and the embedded frontend today
internal/version/  the build stamp, set by -ldflags
web/               the SvelteKit app; web/embed.go carries the build into the binary
  build/           the built app, gitignored except for .gitkeep
docs/              this file, standards, testing, CI, install, spikes
scripts/           repository scripts, each with a test beside it
voicebox/          the Kokoro service for the Air, a separate process and a separate program
```

The dependency rule is inward only: `cmd` may import `internal`, `internal` may import `web`, and `web`
imports nothing of ours. Nothing in `internal` imports `cmd`, and no package reaches sideways into
another's files.

## 4. Why the frontend is embedded, and what that forces

The box runs one binary. `go:embed` puts the built SvelteKit output inside it, so there is no Node at
runtime, no reverse proxy and no second process to supervise. Three consequences:

- `web/build/.gitkeep` must stay committed. Without it, `go:embed all:build` has no directory to embed
  and the Go build fails on a fresh clone, before anyone has run `make web`. CI checks that the
  placeholder is committed and that nothing else in `web/build` is.
- Built output is never committed. `make web` writes it, `.gitignore` ignores it, and the frontend job
  fails the build if a stray file is tracked.
- The Go server owns routing. SvelteKit emits one fallback document (`index.html`) and the client routes;
  `internal/serve` hands every path that is not a file that document. A request for a file that is not in
  the build is a 404 with an instruction, never a directory listing.

## 5. The Go build

`CGO_ENABLED=0` everywhere. SQLite will be `modernc.org/sqlite`, never `mattn/go-sqlite3`, and
`make nocgo` fails if a dependency ever needs cgo. The one exception is `go test -race`, which needs cgo
on the test binary; that does not touch the shipped build, and CI proves both in separate steps.

The version is stamped from git:

```
r<commit count>.<short hash>
```

so `bin/vesper version` and `/healthz` name a commit rather than a hand-typed string. A plain
`go build` says `dev`, which is the honest answer for a binary nobody can place.

## 6. How a slice is worked

1. Read the slice row in `PLAN.md` and the docs for it. If the plan and the code disagree, the plan wins
   and the code gets fixed in the same change.
2. Branch from `main`, one branch per piece, one pull request. Conventional commits, present tense,
   imperative, under fifty characters.
3. Tests in the same commit as the code, docs in the same commit as the code that made them true.
4. `make check` before pushing. Then subscribe to the pull request so review, CI and comments arrive as
   their own turn; verify each finding against the code before changing anything, and reply with a reason
   when you decline.
5. Nothing is left uncommitted, and nothing is merged by an agent unless Autumn has said so for that pull
   request.

## 7. Traps this repository has already paid for

- `go:embed` needs the directory to exist at compile time, which is why `web/build/.gitkeep` is
  committed. Deleting it breaks the build for everyone who has not run `make web`.
- `adapter-static` empties `web/build` before writing the site, so the placeholder has to be put back by
  the build itself. `web/package.json` touches it after `vite build`, and `make clean` recreates it. A
  build that silently drops it looks fine until the next fresh clone fails to compile.
- `http.FileServerFS` serves a directory listing for a directory with no `index.html`; a fresh clone holds
  only `.gitkeep`, so the static handler refuses to serve anything when the fallback document is absent.
  Serving a listing of the embed would be a slow, confusing 200.
- `http.FileServer` redirects `/index.html` to `./`, so a naive fallback that rewrites every miss to
  `/index.html` redirects in a loop. The fallback asks for the root instead.
- SvelteKit emits one fallback document because `prerender = false` and `ssr = false` in
  `web/src/routes/+layout.ts`. Turning either on changes what `internal/serve` has to serve.
- `adapter-static` can write precompressed twins, and `net/http` will never negotiate them. Serving
  brotli would need a dependency Go's standard library does not have, so they were removed rather than
  embedded and ignored. Turn `precompress` on only together with the handler that reads the twins.
- A string that looks like a URL is not a request. The outside-addresses guard only looks at attributes,
  `url()`, `@import`, imports and `fetch`, so SvelteKit's own error-message URLs do not fail the build
  and teach everyone to ignore the check.
