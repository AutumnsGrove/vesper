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
| Docker | 28 with the compose plugin and buildx | the image, and `deploy/install.sh` on the box |

`staticcheck` and `golangci-lint` must be on `PATH` for `make check`; install both with
`go install` if they are missing. CI installs them itself, so a local gap only affects you. Docker is
only needed to build or run the image; nothing in `make check` uses it.

## 2. The commands

```bash
make check          # everything CI requires: the only command to remember
make check-fast     # formatting, vet and the Go tests: the pre-commit subset
make build          # the frontend, embedded, into bin/vesper
make run            # run from source on 127.0.0.1:8900 (every route but /healthz wants a login, see below)
make web            # the frontend alone, into web/build
make test           # the Go tests under the race detector
make lint           # staticcheck and golangci-lint
make watcher-test   # the update watcher's paths, against fake docker, curl and timeout commands
make backup-test    # the nightly backup's paths, against fake docker and rclone commands
make docker         # the image for this machine, tagged vesper:local
make clean          # remove build output, keeping the embed placeholder
```

`make check` on a fresh clone is the gate: it installs the frontend dependencies, builds the frontend,
compiles the Go with cgo off, runs everything, and proves the built app loads nothing from another
origin. If it passes there, CI will pass.

### Calling a local build

Every route except `/healthz` is behind the identity lock, and `tailscale serve` is what supplies the
header in production. From a checkout there is no proxy, so send the header yourself:

```bash
H='Tailscale-User-Login: dev@localhost'
curl -s -H "$H" -d '{"text":"The curb was wet."}' http://127.0.0.1:8900/api/v1/documents
```

Narration needs a voice box. Without one the app still starts and reads, and says in its log that nothing can
be narrated; point `VESPER_TTS_URL` at a box (`make run VESPER_TTS_URL=http://127.0.0.1:8880`, or export it)
to hear it. A browser pointed at the port gets a 401 for the same reason. The built app is meant to be opened through
the tailnet address, and the frontend's dev server (`pnpm dev` in `web/`) sends the header itself and forwards `/api`, `/audio` and `/healthz` to `127.0.0.1:8900` (`VESPER_DEV_TARGET` and `VESPER_DEV_LOGIN` override the target and the login).

## 3. The tree

```
cmd/vesper/        the entry point, and nothing else: flags, signals, loopback check
internal/text/     the canonical string, the chapters that make it, its spoken sidecar and the map between them
internal/fetch/    the one outbound call: a pasted link, bounded, and refused at dial time for any address not public
internal/ingest/   what was handed to us, into chapters: paste, link, epub, and the bounds a hostile file meets
internal/store/    the only SQLite: open, migrations, snapshot (docs/BUILD.md §9)
internal/doctor/   the report: data, database, disk, config; read-only and offline
internal/human/    the byte counts a report and a snapshot both print
internal/serve/    the one HTTP surface: /healthz and the embedded frontend today
internal/version/  the build stamp, set by -ldflags
web/               the SvelteKit app; web/embed.go carries the build into the binary
  build/           the built app, gitignored except for .gitkeep
docs/              this file, standards, testing, CI, install, spikes
scripts/           repository scripts, each with a test beside it
deploy/            the installer for the box, deploy/watcher/ where the update handshake lives, and
                   deploy/backup/ where the nightly backup lives
voicebox/          the Kokoro service for the Air, a separate process and a separate program
Dockerfile         the image CI publishes; the box never builds one
docker-compose.yml  what runs on the potato, pinned by digest through .env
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

## 6. The image

CI builds `linux/amd64` and `linux/arm64` on a green `main` and publishes both under one manifest at
`ghcr.io/autumnsgrove/vesper`. The potato pulls a digest; it never compiles (AGENTS.md,
`docs/INSTALL.md`).

- **Two build stages, none of them emulated.** The frontend build and the Go build both run on
  `--platform=$BUILDPLATFORM`, because the frontend build is plain JS and Go cross-compiles for the
target from a variable. Only the small final stage is assembled per architecture, which is what keeps a
multi-arch build from spending its time under QEMU.
- **Distroless, and statically linked.** `gcr.io/distroless/static-debian12:nonroot` plus the binary:
  no shell, no package manager, no libc. `CGO_ENABLED=0` is what makes that possible, so the `nocgo`
  check and this image are the same invariant.
- **The health check is the binary.** Distroless has no `curl`, so `HEALTHCHECK` runs
  `vesper healthcheck`, which asks `127.0.0.1:8900/healthz` and exits non-zero when nothing answers
  (`internal/serve/probe.go`). The check cannot drift from the endpoint, because it is the same code.
- **The container shares the host's network.** The process binds loopback and refuses anything else, so
  a published port would mean binding `0.0.0.0` inside the container. `network_mode: host` keeps the
  listener on the host's loopback and leaves `tailscale serve` as the only way in.
- **`.env` never reaches a layer.** `COPY . .` runs in the image build, so `.dockerignore` excludes
  `.env`, `.env.*`, `data/` and the rest of the local state. A secrets file in a layer is a secrets file
  in a registry.

`make docker` builds for the machine you are on and tags it `vesper:local`. It is the only build that
runs without CI, and it says `dev-docker` or the local `r<count>.<sha>` rather than pretending to be a
release. `docker run --rm vesper:local healthcheck` fails until a server is listening, which is the
honest answer.

## 7. How a slice is worked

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

## 8. Traps this repository has already paid for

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
- Node 25 stopped shipping `corepack`, so a frontend build that runs `corepack enable` fails with
  `corepack: not found` inside a current Node image. The image installs `pnpm` by version instead.
- `docker compose` with `network_mode: host` rejects a `ports:` entry, and Docker Desktop on a Mac does
  not expose host-mode listeners to macOS. The image is verified in the container's own network (the
  health check, the served page); testing it from the Mac needs a published port, which this service
  must not have.
- `docker compose exec` is `docker exec`: it runs the command directly and ignores the image's
  `ENTRYPOINT`, and a distroless `PATH` has no `/app`. `docker compose exec vesper healthcheck` therefore
  fails with exit 127 and reads like a broken container. Spell the path out:
  `docker compose exec vesper /app/vesper healthcheck`.

## 9. The database

The library is one SQLite file, `<data>/vesper.db`, where `<data>` is `VESPER_DATA_DIR` (set to `/data` in
`docker-compose.yml`, `./data` in a checkout). The file is mode `0600` and its directory `0700`: the text is the
irreplaceable part, and the box is shared with other services.

- **`modernc.org/sqlite`, never `mattn/go-sqlite3`.** It is pure Go, so `CGO_ENABLED=0` and the distroless
  image both keep working, and `make nocgo` proves it on every build.
- **One connection.** The pool is capped at one, which serialises every statement through a single writer. A
  second concurrent writer under WAL is how "database is locked" becomes a support ticket (AGENTS.md); a read
  pool is a change to make when an endpoint actually needs one.
- **WAL, foreign keys on, `synchronous=NORMAL`.** The pragmas are set per connection in the DSN, so a database
  that arrived from a snapshot or a restore is fixed on open rather than inherited from whatever wrote it.
- **`STRICT` tables.** The columns are offsets, counts and timestamps; a column that silently accepts `"twelve"`
  for a word count is a bug found much later. A failed write now is the cheaper failure.

Migrations are `internal/store/migrations/NNNN_name.sql`, embedded in the binary. They are **append-only and
positional**: the number is the position, `PRAGMA user_version` is how many have run, and an applied file is
never edited. Changing a column means a new migration that adds one or rebuilds a table, because a database on
the box has already executed the old text. Each migration and its version bump share one transaction, so a
failure leaves the previous version intact rather than half a schema.

Two consequences worth knowing:

- **Migrations run when the server starts**, before the listener opens, so no request is ever answered against
  half a schema. That also means an update that brings migrations has already applied them by the time the
  health check answers.
- **A database from a newer build is refused.** The update watcher can put an older image back beside a
  database a newer one migrated, so opening one whose version is ahead is an error that says so, not a silent
  write-through. The rollback restores the snapshot before the older binary starts, which is why that is safe.

`vesper snapshot` writes `data/backups/pre-update.db` with `VACUUM INTO` to a temporary file and a rename, so
the update watcher's rule ("a snapshot file exists only when this run wrote it") holds even if the process is
killed mid-write. It prints the byte count, because a backup nobody measured is a backup nobody checked. The
watcher calls it before it pulls a new image.

Restoring one is a stopped container, `cp data/backups/pre-update.db data/vesper.db`, and removal of
`vesper.db-wal` and `vesper.db-shm` before it starts: a snapshot is a whole database, and a leftover WAL
beside it is a different database's tail replayed over the top. The watcher's rollback does exactly this
(`deploy/watcher/update.sh`, `rollback_container`), and it is the same four commands an operator runs by
hand.

`vesper doctor` reports on the installation: build, data directory, database (schema, `quick_check`, journal
mode, mode), disk space, and config presence by name only. It opens the database read-only, never migrates and
never repairs, makes no network calls, and exits non-zero if any check failed. The voice box check belongs to
the voice chain (S4), where the code that uses it lives.
