# CI

What runs, why each job exists, and what is deliberately absent. The local equivalent is `make check`;
CI runs the same steps so a red run names the same thing a local run names.

## 1. On every pull request and push to main (`ci.yml`)

| Job | Steps | What it catches |
|---|---|---|
| `go` | gofumpt check, `go vet`, `staticcheck`, `golangci-lint`, `go test -race`, cgo-off build, no-cgo dependency check | formatting drift, real bugs, a dependency that would break the single static binary |
| `web` | placeholder and tracked-output check, `pnpm install --frozen-lockfile`, `svelte-check`, ESLint, Prettier check, build, outside-addresses guard | a type error, a lockfile that disagrees with `package.json`, a font or script from another origin, a committed `web/build` |
| `scripts` | `node --test scripts/*.test.mjs` | a guard that has stopped guarding |
| `secrets` | gitleaks over the history | a key pasted into a commit, in a public repository |

The `go` job builds with `CGO_ENABLED=0` on a fresh checkout, which is the same check as the embed
placeholder: if `web/build/.gitkeep` were removed, that build fails here rather than on the box.

`pnpm install --frozen-lockfile` is the lockfile's contract. Locally `make web` uses the same flag, so a
change that needs a lockfile update fails in both places, and the fix is to commit the lockfile.

## 2. Review, not just tests

`pi-review` (`.github/workflows/pi-review.yml`, configured by `.github/pi-review.json`) reviews every
pull request. It is the only automatic reader. Its findings are claims: verify each one against the code
before changing anything, and reply with a reason when you decline.

`verify.installDependencies` in the settings file is inert, because there is no manifest at the
repository root. It is left as `true` so the reviewer may install the frontend when a review needs it.
Do not run `pi-review uninstall`: it deletes the settings file and offers to delete the `PI_REVIEW_*`
secrets, which are live credentials.

## 3. Not yet in CI

These arrive with the slices that need them, not before:

- **Image publishing** (slice 1, stage 1): a multi-arch image to GHCR on a green main, pulled by digest.
  The box never compiles.
- **The rollback drill** (slice 2): a deliberately broken image published manually, and a test that the
  update watcher rolls back to the previous digest.
- **Nightly backup verification** (slice 5): a restore into an empty directory, compared against counts.
- **Coverage floors.** There is a test-first rule instead. A percentage on a skeleton measures the
  skeleton.
- **End-to-end browser tests.** They arrive with the player, where the browser is the only place the
  alignment can be observed.

## 4. Public-repository rules

- `permissions: contents: read` by default. Nothing in CI may write to the repository.
- Every action is pinned by commit SHA with the version in a trailing comment, so a moved tag cannot
  change what runs.
- No secrets are used by any job. The reviewer's credentials are repository secrets used by the reusable
  workflow, never echoed.
- `concurrency` cancels a superseded run on the same ref, so a fast push does not queue three builds.

## 5. When CI disagrees with your machine

- `make check` first. If it passes and CI fails, read the job by name: the jobs are split so the failing
  one says what kind of problem it is.
- A frontend difference is almost always Node or pnpm. Both are pinned in the workflow and in
  `web/package.json`; check the version you are actually running.
- A Go difference is almost always a tool version. The workflow pins gofumpt, staticcheck and
  golangci-lint too; `make check` uses whatever is on your `PATH`.
- Do not fix CI by loosening it. A check that is noisy gets its signal fixed, not its threshold raised.
