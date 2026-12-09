# CI

What runs, why each job exists, and what is deliberately absent. The local equivalent is `make check`;
CI runs the same steps so a red run names the same thing a local run names.

## 1. On every pull request and push to main (`ci.yml`)

| Job | Steps | What it catches |
|---|---|---|
| `go` | gofumpt check, `go vet`, `staticcheck`, `golangci-lint`, `go test -race`, cgo-off build, no-cgo dependency check | formatting drift, real bugs, a dependency that would break the single static binary |
| `web` | placeholder and tracked-output check, `pnpm install --frozen-lockfile`, `svelte-check`, ESLint, Prettier check, build, outside-addresses guard | a type error, a lockfile that disagrees with `package.json`, a font or script from another origin, a committed `web/build` |
| `scripts` | `node --test scripts/*.test.mjs`, `shellcheck -x` over the deploy scripts, `bash deploy/watcher/test.sh` | a guard that has stopped guarding, a shell script that breaks on an unquoted word, an update path that no longer writes a result |
| `secrets` | gitleaks over the history | a key pasted into a commit, in a public repository |
| `image` | build the image for the runner, run it on loopback with a data directory mounted, curl `/healthz`, then `/` with no login (401) and with one (the app), check the database was migrated into it, run `doctor` and the image's own `HEALTHCHECK` | a Dockerfile that does not build, an embedded frontend that did not make it in, a route that escapes the identity lock, a health check that cannot pass, a schema that does not apply in the container |

The `go` job builds with `CGO_ENABLED=0` on a fresh checkout, which is the same check as the embed
placeholder: if `web/build/.gitkeep` were removed, that build fails here rather than on the box.

`pnpm install --frozen-lockfile` is the lockfile's contract. Locally `make web` uses the same flag, so a
change that needs a lockfile update fails in both places, and the fix is to commit the lockfile.

The `image` job builds for the runner's own architecture and loads it rather than pushing, so it is a
test of the Dockerfile and nothing else. It asserts `/healthz` is exactly two fields with the version the
build was given, that `/` answers 401 without a login and serves the index document once the
`Tailscale-User-Login` header `tailscale serve` sets is there, that the migrations created `vesper.db` in the
mounted data directory, that `doctor` passes inside the image, and that the image's own `HEALTHCHECK`
succeeds. The data
directory is mounted because the server opens the database before it listens, so a container without one is a
shape nobody deploys. A
Dockerfile that only breaks on `main` would break the box, which is what this job exists to prevent.

The `scripts` job is also the one that tests `deploy/watcher/update.sh`, because the watcher is a shell
program rather than Go. Its tests run against fake `docker`, `curl`, `timeout` and `sleep` commands first
on the `PATH`, so every branch (pull failure, unhealthy start, a refused request, a malformed digest, a
snapshot that will not take, two runs at once) is exercised without a registry, a container or money. On
the Linux runner the `flock` test runs; on a Mac it is skipped, because `flock` is not there.

## 2. Review, not just tests

`pi-review` (`.github/workflows/pi-review.yml`, configured by `.github/pi-review.json`) reviews every
pull request. It is the only automatic reader. Its findings are claims: verify each one against the code
before changing anything, and reply with a reason when you decline.

`verify.installDependencies` in the settings file is inert, because there is no manifest at the
repository root. It is left as `true` so the reviewer may install the frontend when a review needs it.
Do not run `pi-review uninstall`: it deletes the settings file and offers to delete the `PI_REVIEW_*`
secrets, which are live credentials.

## 3. Publishing the image (`publish`, on `main` only)

After `go`, `web`, `scripts`, `secrets` and `image` pass on a push to `main`, the image is built for
`linux/amd64` and `linux/arm64` and pushed to `ghcr.io/autumnsgrove/vesper` under `:latest` and
`:r<commit count>.<short sha>`. That is the only thing that produces an image the box can pull: the box
never compiles (AGENTS.md).

- `packages: write` is the only extra permission, and only this job has it.
- The version is counted from full history, so the job checks out with `fetch-depth: 0`.
- The job has its own `concurrency` group that does not cancel, because an interrupted multi-arch push
  can leave a partial manifest on GHCR. A push to `main` also no longer cancels its own superseded CI
  run, for the same reason (`cancel-in-progress` is true only for pull requests).
- `VESPER_IMAGE` in the box's `.env` is what pins a digest; `deploy/install.sh` writes the digest it
  pulled (docs/INSTALL.md §2).

## 4. Not yet in CI

These arrive with the slices that need them, not before:

- **The rollback drill** (stage 2): a deliberately broken image published by hand, and a check that the
  update watcher rolls back to the previous digest with a result written. It is a runbook in
  `docs/UPDATE.md` §6 rather than a CI job, because it needs the real box and a real registry. CI's part
  is the watcher's own tests, above.
- **Nightly backup verification** (stage 5): a restore into an empty directory, compared against counts.
- **Coverage floors.** There is a test-first rule instead. A percentage on a skeleton measures the
  skeleton.
- **End-to-end browser tests.** They arrive with the player, where the browser is the only place the
  alignment can be observed.

## 5. Public-repository rules

- `permissions: contents: read` by default. Nothing in CI may write to the repository.
- Every action is pinned by commit SHA with the version in a trailing comment, so a moved tag cannot
  change what runs.
- No secrets are used by any job. The reviewer's credentials are repository secrets used by the reusable
  workflow, never echoed.
- `concurrency` cancels a superseded run on the same ref, so a fast push does not queue three builds.

## 6. When CI disagrees with your machine

- `make check` first. If it passes and CI fails, read the job by name: the jobs are split so the failing
  one says what kind of problem it is.
- A frontend difference is almost always Node or pnpm. Both are pinned in the workflow and in
  `web/package.json`; check the version you are actually running.
- A Go difference is almost always a tool version. The workflow pins gofumpt, staticcheck and
  golangci-lint too; `make check` uses whatever is on your `PATH`.
- Do not fix CI by loosening it. A check that is noisy gets its signal fixed, not its threshold raised.
