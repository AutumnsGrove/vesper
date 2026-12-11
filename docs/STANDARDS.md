# Standards

The rules that are not in `PLAN.md` (what and why) or `AGENTS.md` (what must never be violated). If a
standard here is wrong, change it in the same pull request that proves it wrong.

## 1. Go

- **Plain standard library first.** A dependency has to earn its place: it must be pure Go, it must be
  maintained, and it must replace something you would otherwise get wrong. The expected short list is
  `modernc.org/sqlite` and an ePub and HTML parser at the ingest slice.
- **Errors are wrapped with context, never printed.** `fmt.Errorf("open %s: %w", path, err)`. A caller
  that cannot act on an error returns it; a caller that can act handles it.
- **No package writes to a socket except `internal/serve` and `internal/fetch`.** The first listens, the second
  makes the one outbound call the product makes, and both are arguments a test supplies. Everything else takes data and returns data
  or an error, which is what makes it testable without a listener.
- **Context flows down.** Every function that can block takes a `context.Context` first, and nothing
  stores one in a struct.
- **No `init`, no global mutable state.** A dependency is an argument. That is what lets a test build the
  world it needs without touching the real one.
- **Exported things have a comment that says why they exist**, not what the signature already says.
  `revive` enforces the presence; the useful part is still on you.
- **Timestamps and constraints are catalogue data.** Never branch on a model name, a provider or a voice
  (D3, D17). If a behaviour differs, it is a column in a row.

## 2. The text model

- One normalised string per document. Every position in the system is an offset into it: chapters,
  chunks, alignments, resume positions, bookmarks. There is no second coordinate space and no conversion
  function (PLAN.md, "The canonical text model").
- Normalisation never destroys the display form to make the spoken form easier. Smart quotes and ligatures
  are folded for the voice and kept for the page.
- Direction and pronunciation are sidecars beside the text, never edits to it (D18). An edit would move
  every offset after it.

## 3. Failure paths

- **A failure says what happened, to what, and what to do.** `the frontend has not been built yet (run make
  web)`, not `404 page not found`.
- **No silent fallbacks that spend money.** Falling through the voice chain is explicit, ordered and
  logged with the reason it moved on.
- **Health is not status.** `/healthz` returns exactly `status` and `version`, waits on nothing, and is
  exempt from the identity lock. A probe that needs a database is a probe that lies.
- **Idempotency where a retry is likely.** `POST /documents` with text that normalises to an existing
  document returns the existing one. A repeated save creates nothing and costs nothing.

## 4. The HTTP surface

- `/api/v1` is the only surface, and the player is its first client (D11). A browser route that reads the
  database directly is a bug.
- Loopback only. `Tailscale-User-Login` is required on everything except `/healthz`; service consumers use
  a per-consumer bearer token, stored as a hash and logged by name.
- Request bodies are bounded (64 KiB, 25 MiB for an upload), pages are bounded (100), and every bound in
  the intake table is enforced where the data arrives rather than where it is used.

## 5. The frontend

- Svelte 5 runes, TypeScript strict, `adapter-static`. The player is the product; every other screen
  exists to get someone into it.
- **No third-party font, icon, script or stylesheet at runtime.** Bundled or absent. The CSP in
  `web/vite.config.ts` and `scripts/check-no-external.mjs` both enforce it.
- **Bundled fonts, never fetched.** Atkinson Hyperlegible (reading and titles), Lexend (the interface) and
  Asimovian (an occasional accent) come from `@fontsource` packages and are imported in
  `src/routes/+layout.svelte`, Latin subsets only. Vite fingerprints the woff2 files into the build, so the
  app makes no request to anyone else, and `assetsInlineLimit` is 0 so none becomes a `data:` URI that the
  CSP's `font-src 'self'` would block. The stacks in `app.css` are the fallback while a file loads.
- **UI copy:** no em dashes, no emojis, second person, present tense, plain words. The reading pane talks
  about the book, not about the software.
- The phone comes first. It has to be genuinely good on an iPad and a laptop too, but a control that is
  awkward with a thumb is wrong even if it is beautiful on a 27-inch screen.
- Speed is `playbackRate`, never a re-synthesis (D6). Nothing in the player writes audio.

## 6. Security and secrets

- The repository is public. No key, token, password, fixture or synthetic lookalike is ever committed.
  Secrets live in `~/Vesper/.env` at mode `0600`, or in the box's environment.
- `doctor` reports a secret as `present`, `empty` or `missing` and never prints a value or a prefix.
- The only outbound hosts are `openrouter.ai` and the voice box on the tailnet (PLAN.md, intake). A new
  host is a decision, not a dependency.
- Irreversible actions confirm first, and report the byte count before they destroy anything.

## 7. Review checklist

Before a pull request is ready:

- [ ] `make check` is green on a clean clone, not just on your machine.
- [ ] Every new package has a test that would fail if the behaviour were removed.
- [ ] Every error path has either a test or a comment saying why it cannot be tested.
- [ ] No invariant in `AGENTS.md` is weakened, and if one had to change, the change is in `PLAN.md` with a
      reason.
- [ ] Docs and code landed in the same commit.
- [ ] Nothing is committed that a `.gitignore` was meant to catch.
