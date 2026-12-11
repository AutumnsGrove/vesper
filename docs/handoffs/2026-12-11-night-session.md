# 2026-12-11 · night session, on the Mac mini

Tonight's session runs **on the Mac mini** (M4, 32 GB) and works unattended. It does three things, in this
order of priority: bring the mini up as the second voice box, finish out the UI, and start the S2
feasibility work. This file is the whole brief. Read it top to bottom once, then work the numbered list in
§5. `PLAN.md` still wins if the two disagree.

Written against `main` at `91388b7` (`docs(plan): record that deleting waits for S3`), 2026-12-11.

---

## 00. Tonight's scope: two hours, hard stop

Autumn has about two hours. The sections below describe the full plan; **tonight runs only this slice of
it**, and everything else is left for the next session. Do not start anything that is not on this list.

**The clock.** Write the start time to `~/Vesper/night-log.md` first. At **1 h 30 m** stop starting new work.
At **1 h 45 m** stop whatever is open (push it as a draft PR with a note) and write the wrap-up. Check the
time at the start of every item.

| Slot | What | Branch | Notes |
|---|---|---|---|
| 0:00 to 0:20 | §3 steps 1 to 3: preflight, **SSH to the potato with Autumn present**, toolchain, `make check` green | | the only part that needs her hands; do it first, together |
| 0:20 to 1:10 | §3 steps 4 to 8: voice box install, tailnet serve, measure, wire into the potato's chain | | start the install, and work on U1 while the model downloads; measure with the 1,000 and 4,100 character cases only |
| 0:20 to 1:05 | **U1 Focus mode** (§5), in the gaps | `ui/focus` | the one UI item tonight: small, self-contained, matches a mockup that exists |
| 1:10 to 1:30 | §3 step 10: the mini-voicebox docs pull request (spike note, INSTALL, voicebox README) | `docs/mini-voicebox` | |
| 1:10 to 1:45 | **F1-lite**, ingest feasibility (below) | `spike/ingest` | only if the clock allows; otherwise skip and say so |
| 1:45 | wrap-up (below) | `docs/morning-report` | short |

**F1-lite** is F1 (§6.1) cut to its three load-bearing questions, with one hour's budget in total, so only a
go or no-go on what blocks S2's design: **Q1** can an epub be read with the standard library and
`golang.org/x/net/html` into clean text with a chapter list, on a hand-built three-chapter epub; **Q3** do
chapter offsets survive normalisation (normalise each chapter, join with a blank line, offsets computed at
the join, with the `exam-\nple` and non-ASCII case as a test); **Q4** the zip bounds (entry count, total
decompressed size, path traversal) and the SSRF dial-time check with a local `httptest` server. Everything
else in §6.1 (Q2 the URL extractor comparison, Q5 speed on a real book, Q6 to Q9) becomes a list of
unanswered questions at the end of the note, in the order they should be asked next. The note still ends in a
go or no-go for each of the parts it covers.

**Wrap-up** is a one-screen `docs/handoffs/2026-12-12-morning.md`, not the full §7: the PRs in merge order, the
status of the mini's wiring (what ran, what Autumn still has to do), what was not done, and the next three
things to do. **Do not touch `PLAN.md`'s status rows tonight**; that status update, including the S1 and S4
rows, waits for the next session's full §7 wrap-up, so there is no stacked doc to conflict with. A new decision
(D33 and on) is still appended in the pull request that makes it, as §2 says.

**Deferred to the next session, in this order:** U2 wide reader (iPad and laptop), U3 library on a laptop
and deleting, F2 OpenRouter parts, U4 bookmarks, U5 mini player, U6 settings and the update handshake, U7
audit, then the rest of F1. They stay in this file as written; the stack bases in §8 change only in that
`ui/wide-reader` is based on `ui/focus` once that exists, as the table says.

If the mini cannot be wired in the time (the potato is unreachable, the install fails twice), do U1 and F1-lite
in the time that frees up, and say so. Part A has priority over both when it is working, because it needs
Autumn's hands and she will not be there later.

---

## 0. The contract (read this before touching anything)

**You may, without asking:**

- Create branches, commit, push and open pull requests against `AutumnsGrove/vesper`.
- Install what `docs/BUILD.md` §1 lists, with `brew` or `go install`, if it is missing. Nothing else.
- Run the voice box on this Mac, and install it as a LaunchAgent with `voicebox/deploy/install.sh`.
- Set up SSH from the mini to the potato (§3, step 2) and then make exactly the edits in §3, step 8 there,
  and nothing else. Setting it up is part of the job, not an optional extra. The one part no session can do
  alone is authorising the key, which needs the potato's password once; Autumn does that at the start,
  while she is still at the keyboard.
- Spend up to **US$0.50 in total** on OpenRouter, only in the §6.2 spike, only through
  `VESPER_OPENROUTER_KEY` read from the environment.
- Write throwaway code under `docs/spikes/<name>/`, as X1 did, and say it is throwaway.

**You may not, ever:**

- Merge a pull request, approve one, force-push, rewrite published history or use `--no-verify`.
- Print, log, commit or paste a secret. That includes `~/Vesper/.env` on the potato: read it only through
  `grep -c`, `sed` that replaces values, or `doctor`. A fixture that looks like a key counts as a key.
- Change this Mac's sleep or power settings (`pmset`), or anything outside the install paths in §3. Report
  what `pmset -g` says; do not change it. Sleep policy is a decision for Autumn (PLAN.md, known unknowns).
- Add a runtime dependency to the frontend, load anything from another origin, or add a font or icon from
  outside the repo. The invariants in `AGENTS.md` are not up for negotiation tonight.
- Run a paid model in a test. The §6.2 spike is an *operator run*, written down as one.
- Edit `PLAN.md` decisions D1 to D32. Decisions are appended, never edited.

**Stop and write a note instead of pushing on when:**

- `make check` is red and you cannot find the cause in 20 minutes. Park the branch, push it, mark the PR
  draft, write down what you saw, and move to the next item that does not depend on it.
- A step in §3 needs a password, a GUI prompt or a permission dialog. Ask Autumn to run the exact command
  herself (the two in step 2 are expected). If she is not there, park that step and carry on with the rest;
  it stays on the list and is retried at each row boundary in §8, and goes in the morning report if it never
  ran. Never try to get around the prompt.
- A mockup and `PLAN.md` disagree about something that changes behaviour. Pick the reading that costs the
  least to reverse, say so in the PR, and carry on.
- You are about to do something that this file did not list and cannot be undone.

**Always:**

- Keep a running log at `~/Vesper/night-log.md` (outside the repo, a line per thing finished or parked,
  with the time). It is how you recover after a context reset, and how Autumn reads the night.
- Finish every item with a pushed branch whose tip passes `make check`. A half-done item is a draft PR with
  a note at the top that says what is missing.
- End the night with the wrap-up PR in §7, even if most of the list is unfinished.

---

## 1. Where it stands

Everything below is on `main`, verified by reading the tree on 2026-12-11.

| Area | State |
|---|---|
| Plumbing, S0 to stage 5 | done: image, watcher, data layer, Meridian, backups |
| Go API (`/api/v1`) | documents, narrate, jobs, timeline, narration (per chapter), progress, appearance (library and per document), voices, segments, audio ranges |
| Voice chain | boxes only (D24): Air first, circuit breaker, retries. OpenRouter and piper are **not** in the chain |
| Voice box (`voicebox/`) | built and running on the Air as a LaunchAgent, served at `https://autumns-macbook-air-2.taild95077.ts.net:8880`. **Not yet on the mini** |
| Reader | pane, transport, tap-to-seek, resume, chapters sheet, Appearance sheet, voice chip and picker |
| Library | list, filters, search, Continue card, Add sheet (text works; link and file say "arriving soon") |
| Frontend tests | `node --test` on `web/src/lib/*.test.ts` (layout, timeline, library, voices, appearance, chapters) |

**Not built, and the subject of tonight** (checked against the mockups and the tree):

| Gap | Mockup | What exists today |
|---|---|---|
| Focus mode | `Focus.dc.html`, and the `F` key and header button in `Laptop.dc.html` | nothing |
| iPad layout | `iPad.dc.html` (floating transport, wider measure) | the phone layout stretched |
| Laptop layout | `Laptop.dc.html` (contents rail, pane, right panel with speed, voice and keys) | contents is a sheet only |
| Library laptop | `LibraryLaptop.dc.html` (list plus detail panel, chapters, Re-narrate, Delete) | phone list stretched |
| Delete a document | the detail panel's "Delete…" | endpoint exists (D32), no screen |
| Bookmarks | the bookmark button in `Laptop.dc.html`'s header | table `bookmarks` exists in `0001_init.sql`, nothing else |
| A player that outlives the route, mini player, bottom nav | D28 | the player is created and destroyed by `routes/read/[id]` |
| Settings and the update handshake (app side) | not drawn | the watcher is done (D20); nothing writes `update-signal/` |
| Cold-fetch spinner | not drawn | blocked on S5; see §5 item 11 |
| S2 ingest | none | `POST /documents` with `url` answers `501` |

---

## 2. Ground rules that tonight's work leans on

Short list. `AGENTS.md` and `docs/STANDARDS.md` are the full ones.

- **Copy:** no em dashes, no emojis, second person, present tense, plain words. The UI never names a
  machine (the chain is "Voice box", "Second voice box").
- **Every control at least 44 px**, sliders and seek bar included. State is never carried by color alone.
- **Mockups are the spec** (D26). Where the build must deviate, change the mockup in the same pull request
  (§4.3 says how). Dark only. The pill color is a setting, never a constant.
- **One coordinate space.** Offsets are UTF-8 byte offsets into the document text; the frontend converts
  once per document (`web/src/lib/timeline.ts`). Do not add a second one for bookmarks or focus.
- **The player is the first client of `/api/v1`** (D11). No browser route reads the database. New
  behaviour means a new endpoint, in `docs/API.md`, with a handler test, in the same pull request.
- **Frontend imports** use `#lib/...` with the file extension (SvelteKit 3 has no `$lib`). Tests are plain
  TypeScript beside the code, run by `node --test`. Put logic in `.ts` files that Node can run; keep
  `.svelte` files thin, because only the `.ts` files are tested.
- **Docs ship with the code that made them true.** An endpoint changes `docs/API.md`; a build fact changes
  `docs/BUILD.md`; a decision is appended to `PLAN.md` (next free number, currently **D33**) in the
  pull request that makes it.
- **Git:** Conventional Commits, lowercase type, present tense, imperative, under 50 characters, no full
  stop. Small commits, tests in the same commit as the code. Commit as `Autumn Brown <autumn@grove.place>`
  (check `git config user.email` first). Never commit `web/build/` contents, a `.env` or `node_modules`.

---

## 3. Part A: the mini becomes the second voice box

Do this first. Most of it is waiting, so start the long steps and work on §5 items while they run. Log
every result. Everything measured goes into `docs/spikes/2026-12-11-mini-voicebox.md`, in the style of
`2026-12-08-kokoro-probe.md`.

### Preconditions Autumn arranged

- The mini is awake, on the tailnet, and this session runs in a terminal on it.
- She is at the keyboard for the first 15 minutes, for the two password prompts in step 2. After that the
  session is unattended.
- The potato is awake and on the tailnet.
- The OpenRouter key is exported as `VESPER_OPENROUTER_KEY` in this shell, or §6.2 is skipped.

### Steps

**1. Preflight, read only.** Record all of it in the spike note's first section.

```bash
sw_vers; uname -m; sysctl -n machdep.cpu.brand_string; sysctl -n hw.memsize
hostname; scutil --get LocalHostName
which uv brew go node pnpm docker gh git python3 tailscale || true
ls /Applications/Tailscale.app/Contents/MacOS/Tailscale 2>/dev/null   # the macOS CLI lives here if `tailscale` is not on PATH
tailscale status --json | python3 -c 'import json,sys; d=json.load(sys.stdin)["Self"]; print(d["DNSName"], d["TailscaleIPs"])'
pmset -g                       # REPORT ONLY. Do not change anything.
df -h ~                        # the model and voices are a few hundred MB
git config user.name; git config user.email
```

The DNSName from `tailscale status --json` is the mini's real MagicDNS name. Do not guess it; the Air's
`autumns-macbook-air-2` is not a pattern to copy. If `tailscale` is not on `PATH`, alias it to the
`Tailscale.app` binary for this session.

**2. Make the potato reachable, with Autumn at the keyboard.** The chain is only two-box once the mini's
address is in the potato's `.env` and its name resolves there, and both need a shell on the potato. Do this
in the first minutes, because two things in it need a password that only she has. Everything else here is
automatic.

2a. Find out what already works, in this order, and stop at the first that does:

```bash
ssh -o BatchMode=yes -o ConnectTimeout=8 lepotato true && echo "plain ssh works"
tailscale ssh lepotato true 2>&1 | head -3        # works only if Tailscale SSH is enabled on the potato
tailscale status | grep -i lepotato               # the potato's tailnet name and IP, for step 2c
```

2b. If neither works, create a **dedicated key** for this job (not her main key), and an `ssh` config entry,
so the session never depends on an agent or a typed passphrase:

```bash
ssh-keygen -t ed25519 -N '' -C 'vesper-mini-to-potato' -f ~/.ssh/id_ed25519_vesper_potato
# the potato's user name is NOT guessed: ask Autumn, or read it from `tailscale status` / the install notes.
cat >> ~/.ssh/config <<'EOC'
Host lepotato
    HostName <the potato's tailnet name or IP from tailscale status>
    User <the deploy user Autumn names>
    IdentityFile ~/.ssh/id_ed25519_vesper_potato
    IdentitiesOnly yes
EOC
chmod 600 ~/.ssh/config
```

Then **ask Autumn, in the session, to run this one command herself** (in Claude Code she can type it
after a `!`, so the password prompt is hers and never passes through the session):

```
ssh-copy-id -i ~/.ssh/id_ed25519_vesper_potato.pub lepotato
```

Re-run 2a. It must print "plain ssh works" before you go on. Pin the host key on first use with
`ssh -o StrictHostKeyChecking=accept-new lepotato true` **once, with her watching**, and check the
fingerprint it prints against `tailscale status`'s machine entry or ask her to confirm it; do not disable
host-key checking.

2c. The `/etc/hosts` pin on the potato needs `sudo`, and `sudo -n` will fail unless that account has
passwordless sudo. Do not configure passwordless sudo. Instead, once the mini's tailnet name and IP are known
(they are, from step 1), print the exact line and have Autumn run it, again with the prompt hers:

```
ssh -t lepotato "echo '<mini tailnet IP> <mini DNSName>' | sudo tee -a /etc/hosts"
```

Check afterwards with `ssh lepotato "getent hosts <mini DNSName>"`. If she is not at the keyboard, **do not
skip the step**: leave the session waiting on this one thing, do §5 items in the meantime, and ask again the
moment she is back. Step 8 is blocked until 2c is done, not dropped.

2d. If the potato itself cannot be reached at all (asleep, off the tailnet), say that plainly in the log,
carry on with every other item, and retry at each row boundary in §8. The wiring in step 8 is the only thing
waiting on it.

**3. Toolchain.** Match `docs/BUILD.md` §1: Go from `go.mod`, Node 26, pnpm **10.32.1** (install by version,
not through `corepack`, which Node 25 and later no longer ship), `uv`, `gofumpt`, `staticcheck`,
`golangci-lint`. `brew install` or `go install` for anything missing, nothing beyond. Then prove it:

```bash
git clone https://github.com/AutumnsGrove/vesper ~/Code/vesper     # NOT inside ~/Documents, ~/Desktop or ~/Downloads
cd ~/Code/vesper && git switch main && git pull --ff-only
make check                                                          # must be green before anything else is touched
```

`~/Vesper` is the **deployed voice box's** home on a Mac (`voicebox/deploy/install.sh` builds into
`~/Vesper/voicebox`). Do not clone the repo there.

**4. Install the voice box.** Idempotent, and it does its own warm-up so launchd has nothing to fetch:

```bash
cd ~/Code/vesper && voicebox/deploy/install.sh       # waits for /health to say ok; the model is fetched on first run
voicebox/deploy/install.sh --status
curl -fsS http://127.0.0.1:8880/health
curl -fsS http://127.0.0.1:8880/v1/audio/voices      # the voices that are CACHED
```

`make voicebox-test` needs a **development** venv in the checkout, which the installer does not create: it
builds its venv in the deploy directory (`~/Vesper/voicebox/.venv`), not in `~/Code/vesper/voicebox`. Set the
checkout one up first, or the target fails with `No such file or directory` right after a good install and
reads as an install failure:

```bash
cd ~/Code/vesper/voicebox && uv venv --python 3.13 && uv pip install -e '.[dev]'
cd ~/Code/vesper && make voicebox-test                # the box's own tests
```

Expect the first warm-up to download the model and `af_heart`, so a few minutes on a cold cache. If the
installer dies, read the log (`~/Library/Logs/vesper-voicebox.log`) before retrying, and check
`AGENTS.md` "Traps already paid for": launchd's `PATH`, `~/Documents` refusals and spaCy's `sys.exit(1)` are
all in there. **Only `af_heart` is required** (D16). If the Air has voices the mini lacks (the Air has
`af_heart` and `bf_lily`), note the difference in the spike; fetching more is a README line, not a blocker.

**5. Put it on the tailnet, and nowhere else.**

```bash
tailscale serve --bg --https=8880 http://127.0.0.1:8880
tailscale serve status
lsof -nP -iTCP:8880 -sTCP:LISTEN          # the voice box itself must be on 127.0.0.1 only
```

The voice box binding `0.0.0.0` is a bug to fix, not to document. Tailscale's own listener on the tailnet IP
at the same port is expected and is not a conflict (see the comment in `install.sh`).

**6. Measure it.** The Air's numbers are in `PLAN.md` ("Measured throughput"); the mini needs the same table,
one request at a time, idle:

| Input | Command shape |
|---|---|
| 1,000, 4,100, 8,200 and 16,400 characters of public-domain prose | `POST /v1/audio/speech/timed`, `af_heart`, record `duration_s`, `speak_ms`, wall time |

Compute the RTF for each (wall time over audio seconds) and check that the last timing ends within 0.5 s of
`duration_s` and that every `start` and `end` slices the input exactly (the check X1 used; `docs/spikes/x1`
has the code). Add two lines the Air's table does not have: **a cold start** (restart the job, time to
`/health` `ok`) and **two concurrent requests** (the voice box serialises them behind one lock; confirm that
the second simply waits and neither fails). Compare to the Air in a three-line table. A mini that is not
faster than 0.20 RTF is worth knowing, not worth a fix.

**7. Prove it from the potato's side of the tailnet.** From the mini, over its own tailnet name:

```bash
curl -fsS https://<the mini's DNSName>:8880/health
```

If `ssh lepotato true` works, repeat that `curl` **from the potato** (`ssh lepotato curl ...`). The potato
cannot resolve `.ts.net` names (AdGuard is its resolver; `docs/INSTALL.md` §3), so expect step 8b to be
what fixes it (step 8b), and say so in the note if the first attempt fails with `Could not resolve host`.

**8. Wire it into the chain.** Needs step 2 to have worked.

8a. Back up, never printing values:

```bash
ssh lepotato 'cd ~/Vesper && cp -p .env .env.bak-20261211 && stat -c "%a %n" .env .env.bak-20261211'   # both 600
ssh lepotato 'cd ~/Vesper && grep -c "^VESPER_TTS_URL=" .env'                                          # 1
```

8b. The name pin. The potato's `/etc/hosts` already holds the Air's (`100.94.193.102
autumns-macbook-air-2.taild95077.ts.net`); add the mini's the same way, with the tailnet IP from
`tailscale status`. A pin is correct because tailnet addresses are stable and TLS still verifies against the
name.

This is the same pin as step 2c, so **check whether it is already there first**: if 2c ran, 8b must not
append a duplicate. Verify, and only write when the name does not resolve:

```bash
ssh lepotato "getent hosts <mini DNSName>" || echo 'MISSING'   # anything but MISSING means 2c already did it
ssh lepotato "grep -c '<mini DNSName>' /etc/hosts"             # must be 1, never 2
```

If it is missing, 8b needs `sudo` on the potato, which means Autumn's hands (2c): print the exact line, have
her run it, and re-run the check above. Do not gate this on `sudo -n` and do not configure passwordless sudo.

**8c is blocked until** `getent hosts <mini DNSName>` answers on the potato. Appending an unresolvable entry
to `VESPER_TTS_URL` only makes the chain skip the mini as unhealthy (the same reason step 7 fails), so the
two-box check in 8e cannot pass. If the pin is still missing when the clock runs out, leave `VESPER_TTS_URL`
as it is, and put the last step in the morning report.

8c. The chain order. The Air stays first (it is awake far more often), the mini second. Edit only the one
line, replacing nothing but the value, and show the result with the host names and no keys:

```bash
# new value: the existing one, a comma, and the mini's address on :8880 over https
ssh lepotato "cd ~/Vesper && sed -i 's|^VESPER_TTS_URL=\(.*\)$|VESPER_TTS_URL=\1,https://<mini DNSName>:8880|' .env"
ssh lepotato 'cd ~/Vesper && grep "^VESPER_TTS_URL=" .env | sed "s/=.*/=<set>/"; stat -c "%a" .env'     # still 600
```

8d. Recreate, but not in the middle of a narration. `docker compose up -d` restarts the container, and a
restart mid-job only costs sentences that were not yet recorded (D23), so it is safe, but check first:

```bash
ssh lepotato 'cd ~/Vesper && docker compose logs --tail 20 vesper'      # no recent "narrate" activity
ssh lepotato 'cd ~/Vesper && docker compose up -d && sleep 5 && docker compose ps'
ssh lepotato 'cd ~/Vesper && docker compose exec vesper /app/vesper doctor'
```

8e. Verify the chain sees both boxes, and that a real narration goes end to end. From the potato's loopback,
send any non-empty `Tailscale-User-Login` (`docs/BUILD.md`, "Calling a local build"):

```bash
H='Tailscale-User-Login: night-session@localhost'
ssh lepotato "curl -fsS -H '$H' http://127.0.0.1:8900/api/v1/voices"   # two entries, failures 0, open_until null
```

Then POST a three-sentence document, narrate it, poll `GET /api/v1/jobs/{id}` to `done`, fetch the
timeline, and range-request the audio. Delete the test document afterwards (`DELETE ...?confirm=1`; that
removes the document, never the recordings, and the sentences stay in the vault). This is the first time
the whole chain has been exercised with two entries; write down the job's `attempts`.

8f. **Rollback**, if `doctor` fails or the container is unhealthy after 60 s:

```bash
ssh lepotato 'cd ~/Vesper && cp -p .env.bak-20261211 .env && docker compose up -d && docker compose ps'
```

Then write what went wrong in the spike note and move on. The chain is `VESPER_TTS_URL`, one variable
(D24); there is nothing else to restore.

**9. Do not drill the failover tonight.** "The chain survives the mini going to sleep mid-book" is a
definition-of-done item, and `internal/voice/chain_test.go` covers the breaker. A live drill means putting a
real Mac to sleep, which is Autumn's call. List it under "Not done" in the morning report.

**10. Docs, one pull request** (`docs/mini-voicebox`, off `main`, docs only so it never conflicts):

- `docs/spikes/2026-12-11-mini-voicebox.md`: preflight, install log highlights, the RTF table, the Air
  comparison, what was wired, what is left for Autumn, the real DNS name.
- `docs/INSTALL.md` §3: add the mini's name beside the Air's as a second pinned host, and the two-box
  `VESPER_TTS_URL` example with its real value (a host name is not a secret).
- `voicebox/README.md`: one short "Second Mac" paragraph: same installer, same port, the one difference you
  found, if any.
- **Do not edit `PLAN.md`** in this pull request (it is a conflict magnet). The wrap-up PR in §7 updates the
  S4 row.
- If a checkout of the `homelab` repo exists on this Mac (look for `~/Code/homelab` or `~/Documents/**/homelab`
  without searching the whole disk), add the mini to `docs/vesper.md` as its own small pull request there.
  Otherwise put the exact text in the spike note.

---

## 4. How the work is shaped

### 4.1 Branches and pull requests

- **Part A and the two spikes** are independent and docs-only. Each is its own branch off `main`.
- **The UI items (U1 to U6) are one linear stack.** They all touch the same files (`routes/read/[id]/+page.svelte`,
  `player.svelte.ts`, `Transport.svelte`, `routes/+page.svelte`, `api.go`), and a fan of parallel branches would
  conflict in the morning. So `ui/focus` branches off `main`, `ui/wide-reader` off `ui/focus`, and so on. Each
  pull request's **base is the previous branch**, so each diff is one piece and GitHub retargets as Autumn
  merges them in order. This is how the library, voice picker, appearance and chapters pull requests went.
- Every branch tip passes `make check`. Run it before each push, not just at the end.
- One piece, one pull request, small commits inside it. A pull request over about 600 changed lines (not
  counting tests, `pnpm-lock.yaml` and mockups) should have been two.
- The pull request body: what it is, what it is not, the mockup frames it matches or the deviation and the
  mockup change that goes with it, how it was checked (the commands, and for UI the widths looked at), the
  decision number it added if any, and a "Stacked on #N" line. Mirror the repository's own style from
  recent merged PRs (`gh api repos/AutumnsGrove/vesper/pulls?state=closed&per_page=5`). No GitHub issue
  mentions, no `@` names.
- **Never merge.** Do not subscribe to review events and wait; the work is the list.

### 4.2 What "done" means for a UI item

An item is done when **all** of these are true, and the PR body says how each was checked:

1. `make check` is green on the branch tip.
2. It matches its mockup at the widths that frame covers. Check in a real browser, not by reading the CSS:
   build with `make web`, `make run VESPER_TTS_URL=http://127.0.0.1:8880 VESPER_DATA_DIR=$(mktemp -d)`, and
   drive it with a throwaway Playwright script that **lives outside the repo** (use a scratch directory,
   `pnpm dlx playwright@latest` or `npx playwright`, add the `Tailscale-User-Login` header with
   `page.route` or `context.setExtraHTTPHeaders`, `deviceScaleFactor: 1`). Screenshot at 390, 1024 and 1440
   wide and **look at them next to `mockups/previews/*.png`** with the image reader. Fix what differs.
3. Every interactive element is at least 44 by 44. Run this in the same script, on every state you built
   (it is five lines): list all `button, a, input, [role=slider], summary` with a bounding box under 44 in
   either direction and fail on any.
4. State is not color alone, focus rings are visible, and `prefers-reduced-motion` turns the auto-scroll
   into a jump (set it in Playwright with `reducedMotion: 'reduce'` and check).
5. Logic worth naming lives in a `.ts` file with a test beside it.
6. The behaviour was tried with the **real voice box**, narrating a real few paragraphs (use accents, curly
   quotes and a long paragraph, as `docs/TESTING.md` §5 says), and a fresh `VESPER_DATA_DIR`.
7. Copy rules hold: grep your diff for `—`, `–` used as a dash, and anything emoji-shaped.

### 4.3 Changing a mockup

The boards are Design Component pages that need the canvas runtime, so you cannot open them. You can edit
them as text, and you can render a still without the runtime the way `mockups/README.md` describes:
substitute the default pill color (Amber) and the initial state into the board, then screenshot it in
headless Chromium at the board's own size. The fonts in the boards come from Google Fonts; for a
screenshot only, that is fine, because it is a design still and not the app.

When a deviation needs a new board (U4's bookmark list, U6's Settings), copy the nearest existing board's
structure, put it in `mockups/`, add it to `mockups/canvas.json` and to the README table with its preview,
and render the preview. If you cannot render it cleanly in 20 minutes, commit the board without a preview
and write "preview not rendered" in the PR. Do not skip the board, because AGENTS.md's rule is that the
mockup and the code never drift.

---

## 5. Part B: the UI, in order

Order is the plan. Time boxes are for deciding when to stop polishing, not targets. The **cut line** is at
the end of the section.

### U1. Focus mode  (`ui/focus`, off `main`, about 1 hour)

Mockup: `Focus.dc.html` (phone) and the focus button in the header of `Laptop.dc.html`; the `F` key is in the
laptop board's Keys list.

- Toggle in the reader header (`aria-label="Focus mode"`, the icon in the mockup, 44 px). Leaving focus is a
  visible control too ("Leave focus", per the board), because a mode with no obvious way out is a trap.
- Focus dims everything except the current sentence; the current word keeps its pill. The header chrome
  steps back and the transport stays. Dimming is opacity and color on existing spans, never layout, so the
  60%-down scroll position and the highlight do not move.
- `F` toggles it on any layout; `Esc` leaves it. Register in the existing `keys` handler in
  `routes/read/[id]/+page.svelte`.
- **Persistence:** a view mode, not a look. Keep it in `sessionStorage` per tab and do not add a server
  setting. Record this as **D33** ("focus is per tab, because it is a mood and not a preference, and
  `localStorage` would make every device wake up dimmed").
- Reduced motion: no fade, an instant change.
- Tests: the pure part (which sentence is "current" given the playhead, and which are dimmed, including
  before the first word and after the last) in `web/src/lib/`, beside `timeline.test.ts`.

### U2. Wide reader: iPad and laptop  (`ui/wide-reader`, off `ui/focus`, about 2.5 hours)

Mockups: `iPad.dc.html` (1024), `Laptop.dc.html` (1440), `Highlight.dc.html` (the three measures).

- **Breakpoints:** phone below 768, iPad 768 to 1279, laptop 1280 and up. One reader component, three
  layouts, no forked copy. A viewport change (rotate an iPad, resize a window) re-lays out without losing
  the playhead or the scroll anchor.
- **Measure:** the reading column is 342 px at the phone, 640 at the iPad and 660 at the laptop (the
  `Highlight` board's numbers). Text size and line spacing still come from the Appearance settings.
- **iPad:** the transport floats (a rounded bar over the text, centered, with the safe area respected),
  rather than being pinned full-width. The text scrolls under it, so the pane needs bottom padding equal to
  the bar's height or the last line hides behind it.
- **Laptop:** a left rail with the contents (reusing the data and the narrated/not-narrated labels
  `ContentsSheet` already has, not a second copy), the reading pane, and a right panel with **Now reading**,
  **Speed** (the five rates), **Voice** (the chip, opening the existing picker) and **Keys**. The contents
  sheet stays for phones and the iPad. The rail's current chapter scrolls into view.
- **Keys:** `Space`, `Left` and `Right`, `[` and `]` exist; add `F` (U1) and `V` (open the voice picker),
  and list all of them in the right panel exactly as the board does. A `?` that opens the same list as a
  dialog is a nice-to-have; skip it if short on time.
- **The current line stays about 60% down** at every width. Check it at all three, with a document long
  enough to scroll.
- Tests: breakpoint selection and any measure arithmetic as a pure function in `layout.ts`-style TypeScript.
- Update `mockups/README.md` only if you deviated.

### U3. Library on a laptop, and deleting  (`ui/library-wide`, off `ui/wide-reader`, about 2 hours)

Mockup: `LibraryLaptop.dc.html`. This also finishes what D32 postponed.

- At 1280 and up the library is list plus detail panel (the board). The detail panel shows the cover, title,
  author or source, the chapter count, "audio when finished" where the API knows it (omit a line the API
  cannot fill; do not invent a duration), "11% read" from `progress`, a "Resume at chapter N" action, the
  chapter list with each chapter's narration state, "Narrate the rest in Heart", **Re-narrate** and
  **Delete…**.
- Chapter states come from `GET /documents/{id}/narration` (the existing endpoint). Do not call it for
  every row of the list; only for the selected document.
- **Re-narrate:** it posts `narrate` with the document's own voice. Because audio is content-addressed it
  finishes at once for anything already recorded (D10); say so in one plain line under the button rather
  than implying a re-render. If the board's wording over-promises, change the board.
- **Delete…** is the one destructive control in the UI. Flow: `DELETE ...` without `confirm` answers `409`
  with `would_remove`; show a confirmation dialog with those numbers in plain words ("This removes the
  text and your place, 1,204 sentences and about 211,000 words. Recordings stay in the vault.");
  only the confirm button sends `?confirm=1`. The cancel button is the default focus. The mockup copy "Audio
  is kept in the vault. Removing it from this device never removes it from the vault." is about the
  recordings and must stay accurate: audio is never removed by delete (D32), and **Remove audio from this
  device** is S5, so do not draw a control for it. If the board shows one, remove it from the board.
- On phones the same delete lives in a per-row action in the library list (a "More" menu is fine); the
  confirmation dialog is shared.
- Record the delete flow as **D34**, noting that it closes D32's gap.
- Tests: the confirmation's text from `would_remove`, singular and plural, thousands separators, zero
  words. Handler tests exist for the 409; add one only if the contract changes (it should not).

### U4. Bookmarks  (`ui/bookmarks`, off `ui/library-wide`, about 2 hours)

Mockup: the bookmark button in `Laptop.dc.html`'s header; the list itself is **not drawn**, so this item
includes a board (§4.3).

- **API** (`docs/API.md` §5b, `internal/serve/api.go`, `internal/store`): the `bookmarks` table already has
  `doc_id, chunk_id, word_idx, note, created_at`. Add
  `GET /api/v1/documents/{id}/bookmarks`, `POST /api/v1/documents/{id}/bookmarks` (`{chunk, word, note?}`,
  `201`, bounded note length, `404` for a sentence the document does not have, the same shape as `progress`),
  and `DELETE /api/v1/bookmarks/{id}` (a bookmark is a note about her reading, so deleting one is confirmed
  in the UI, as "clearing bookmarks" is on the intake's irreversible list). A bookmark that resolves to a
  sentence the document no longer has is not an error; the list shows what it can. Bookmarks list in
  document order with their chapter. Handler tests for each status code.
- **UI:** the header button adds a bookmark at the current word (toggle off if one is already on the
  current sentence); a bookmarks section appears in the contents rail (laptop) and the contents sheet
  (phone, iPad); tapping one seeks there (same path as tapping a word) and may change chapter. A small mark
  in the text margin of a bookmarked sentence is nice, but never carried by color alone, and never a
  layout shift.
- The `note` field exists in the schema. Do not build a notes editor tonight; leave `note` empty and say so
  in the PR. A half-built notes UI is worse than none.
- A bookmark is by sentence and word, which is how `progress` already works, so there is no new coordinate
  space. Record this as **D35**.
- Tests: the pure sort-and-label function in TypeScript; the store round trip, ordering and the
  delete-cascades-with-its-document behaviour in Go.

### U5. A player that outlives the screen, the mini player, and navigation  (`ui/mini-player`, off `ui/bookmarks`, about 3 hours)

Mockups: the mini player and bottom navigation are D28's deferred items; look at `Library.dc.html` and
`Main.dc.html` for what is drawn and `PLAN.md` D28 for the intent. This is the riskiest UI item because it
moves ownership of the `Audio` element.

- **Hoist the `Player`** out of `routes/read/[id]` into a module-level or layout-level instance that the
  reader adopts, so navigating from the reader to the library does not stop the audio. Audio stays one
  `<audio>` element driven by the player (never Web Audio; `PLAN.md`, "Playback"), so the lock-screen and
  media-key behaviour stays correct. Set `navigator.mediaSession` metadata (title, chapter) and the play,
  pause, previous and next sentence handlers if the player does not already; these are what make a locked
  phone usable.
- **Mini player:** a slim bar above the bottom nav on the library (and settings) while a document is loaded:
  title, chapter, a play/pause, a thin progress line, tap the bar to return to the reader. Hidden on the
  reader itself. 44 px targets; the bar must not cover the last list row (bottom padding).
- **Bottom navigation** on phones: Library, and the current reading when one is loaded, and Settings (U6).
  Do not draw a nav item for something that does not exist yet; if U6 slips, the nav has two items. On
  laptop and iPad the existing top-level layout is kept; do not add a bottom bar there.
- **Behaviour to preserve and test in a browser:** leaving the reader mid-sentence keeps playing; returning
  shows the same word highlighted without a seek; opening a *different* document replaces the loaded one and
  saves the position of the first (the progress write must happen before the swap); finishing a chapter
  still advances (D31); the resume prompt still works after a reload.
- Be careful of memory: `Player.destroy()` exists for a reason. Destroy on replace and on the final close,
  not on route change.
- Record it as **D36** (what owns the audio element, and when it is destroyed).
- Tests: the swap logic (save before replace, no double destroy) as far as it can be separated from the
  `Audio` element; the rest is a browser check, written up in the PR the way the resume check was.

### U6. Settings and the app side of the update handshake  (`ui/settings`, off `ui/mini-player`, about 3 hours)

Not drawn, so this item includes a board (§4.3). This is the app half of D20; the watcher half exists and is
tested (`deploy/watcher/`, `docs/UPDATE.md`).

- **What the app may do, exactly:** write `update-signal/check`, or write `update-signal/requested`
  containing the single word `latest`; read `available.json`, `result` and `heartbeat`. It never calls
  GHCR, never touches Docker and never writes any other content to the folder (`AGENTS.md`: the app never
  updates itself; `docs/UPDATE.md` §1).
- **Endpoints** (`docs/API.md` §7): `GET /api/v1/system` (the build stamp from `internal/version`, and
  whether the update directory is configured), `GET /api/v1/system/update` (the parsed `available.json`,
  the last `result`, and a `watcher` field `alive` or `silent` from the heartbeat's age, where silent means
  older than 30 minutes since the tick is every ten), `POST /api/v1/system/update/check`, and
  `POST /api/v1/system/update/apply`. Writes are atomic (temporary file, then rename, as the watcher does);
  an `apply` while a result is pending on a run in progress answers `409`; a missing directory answers
  `503` with what to do. **Strip control characters from anything read from these files before putting it in
  JSON**: a tab in Docker's log output made `result` invalid JSON once (`AGENTS.md`, traps).
- **Configuration:** `VESPER_SIGNAL_DIR`, empty means "not configured" and the UI says updates are managed
  from the box. In `docker-compose.yml` add `./update-signal:/update-signal` (writable, the one new mount)
  and `VESPER_SIGNAL_DIR: /update-signal` in the same commit that first reads it, and update
  `docs/INSTALL.md` and `docs/UPDATE.md` §8 (that section's "not here yet" list gets shorter). The container
  stays `read_only: true`. **Say in the PR description that the potato needs `git pull` in `~/Vesper`
  before the next update, because the watcher changes the image and not the compose file.** Do not do that
  yourself on the potato tonight; it changes how production runs and Autumn should pick the moment.
- **Settings screen:** build stamp; Updates (check, "an update is available", apply, last result in words,
  watcher alive or silent); Voice boxes (the chain from `GET /api/v1/voices`: "Voice box" and "Second
  voice box", their state and cost; **never a machine name**, as the voice picker already does);
  Appearance (the library's default look, reusing the sheet); a link to the library. Nothing destructive
  lives here except `apply`, which asks first and says the page may reload.
- **Meridian and `doctor`** are out of scope.
- Record the endpoints and the 30-minute silent rule as **D37**.
- Tests: Go handler tests with a temp directory for every path (`check`, `apply`, `409`, missing dir, an
  `available.json` with a control character, a stale heartbeat), plus the TypeScript for the "update
  available" wording.

### U7. Audit  (`ui/audit`, off `ui/settings`, about 1.5 hours)

No new features. Run the checks in §4.2 across **every** screen and sheet at all three widths, in a real
browser, with reduced motion on and off, and fix what fails:

- the 44 px sweep on every state, including each sheet open, the delete dialog, the bookmark list and the
  Settings screen;
- keyboard only: reach and operate every control, with a visible focus ring, and trap focus correctly in
  each `<dialog>`;
- `axe-core` through Playwright on each state (throwaway script, never a repo dependency). Zero serious or
  critical violations;
- a 200% text-size zoom and a 320 px viewport: nothing clipped, nothing overlapped;
- a pass over every user-visible string for the copy rules, including the error messages.

Anything you cannot fix inside the item becomes a bullet in the morning report, with the screen, the width
and what you saw.

### Optional, only if everything above is finished

**U8. The cold-fetch state.** Blocked on S5 (the vault does not exist yet), so there is nothing true to show.
The one honest trigger today is the timeline's `503` ("a recording's file is missing from this box's
disk", `docs/API.md` §4). A small, calm "this chapter is getting ready" state with a retry that maps to
that `503` can be built and tested against it, with no mention of R2 and no claim about where the audio is
coming from. If that is more than an hour, skip it and say why in the morning report.

### The cut line

Tiers, if the night runs short. **Do not start an item you cannot finish; park it.**

1. Part A, U1, U2, F1 (§6.1): the first four things Autumn will look at.
2. U3, U4, U5, F2 (§6.2).
3. U6, U7, U8.

The order to *execute* is the order the items are numbered in §8, which interleaves the spikes so that
the feasibility work is never the thing that was "going to get done last".

---

## 6. Part C: feasibility, S2 ingest and the paid fallback

Both are spikes in the X1 sense: timeboxed, throwaway code under `docs/spikes/<name>/` with its own
`go.mod` (as `docs/spikes/x1` has, so nothing leaks into `internal/` or the root module), and a note that
ends in a **go or no-go**. Do not leave a half-spike in `internal/`. Neither spike changes the product code
or `go.mod` at the repository root.

### 6.1 F1. Can S2 ingest be pure Go, within the plan's bounds?  (`spike/ingest`, off `main`, about 3 hours)

Deliverables: `docs/spikes/2026-12-11-ingest-feasibility.md` and `docs/spikes/ingest/`.

The intake's bounds apply: upload 25 MiB, text 4 MiB normalised, ingest deadline 30 s per document, URL
fetch 5 MiB, 10 s and 3 redirects, SSRF-bounded. The invariants apply: `CGO_ENABLED=0`, one text string,
no second coordinate space, no third-party anything at runtime. STANDARDS §1 says an ingest dependency has
to earn its place: pure Go, maintained, and it replaces something you would otherwise get wrong. **Verify
each candidate library's licence, last release and cgo use yourself** (use Context7 and the repository
pages; do not trust this file's memory of a name). The note records the check.

**The questions, each answered with a measurement or a test, not an opinion:**

1. **epub with the standard library only.** An epub is a zip of XHTML. `archive/zip` plus `encoding/xml` can
   read `META-INF/container.xml`, the OPF, the spine and the nav document (or the NCX for epub 2).
   `golang.org/x/net/html` is the HTML tokenizer and is effectively the standard library's. Is that
   enough to produce clean text and a real chapter list, with no third-party epub reader? Try it first;
   a library is only worth adding if the stdlib path demonstrably fails.
2. **URL extraction.** Candidates include the Go ports of Mozilla's Readability. Compare at least two
   (or one against a hand-rolled `x/net/html` extractor) on **ten real articles** of different shapes: a
   news site with a paywall banner, a blog with a sidebar, a Wikipedia article with footnote markers and
   an infobox, a long-form essay, a documentation page, a page with cookie wall text. Score each
   against the PLAN's list: site chrome, nav lists, "subscribe to continue", cookie walls and related-article
   blocks gone; no page-number runs, no running heads, no footnote markers, no TOC link dumps.
3. **Chapter offsets survive normalisation.** `Chapter.Start` and `End` index the **normalised** string
   (`PLAN.md`, "The canonical text model"), and `Normalise` is a string-to-string function that changes
   lengths (hyphen joins, blank-line collapsing). Prove a construction: normalise each chapter on its own,
   join with a blank line, and compute offsets at the join. Show a test where a chapter containing
   `exam-\nple`, curly quotes and a non-ASCII title ends up with offsets that slice exactly the chapter text
   from the final string. This is the answer S2's design hangs off; if it fails, say what would have to
   change in `internal/text`.
4. **Hostile input, bounded.** For the zip: entry count cap, per-entry and total decompressed size caps (a
   25 MiB zip that expands to gigabytes), path traversal in entry names, a spine that points at a missing
   file, a nav that loops, an epub with no nav at all (so chapters fall back to the spine). For the URL:
   refusal of loopback, link-local, private and tailnet addresses **at dial time** (a `net.Dialer.Control`
   check, so a DNS answer that changes between the lookup and the connect cannot slip through), redirect
   cap of 3 with the check re-applied per hop, a 5 MiB body cap, a 10 s deadline. Write each as a test with
   a local `httptest` server and a crafted zip built in the test, **no network, no real files**.
5. **Speed.** Wall time and peak memory (`/usr/bin/time -l` on macOS) for the largest epub and article you
   have against the 30 s deadline. A Standard Ebooks or Gutenberg epub of a long public-domain novel
   (Moby-Dick is the sample book in the mockups) is the right largest case. These are **live checks**: do
   not commit them. Commit only tiny hand-built fixtures (a three-chapter epub as a few hundred bytes of
   test setup), per `docs/TESTING.md`: a fixture is text in the repository, not a recording.
6. **Markdown and plain text.** What `.md` structure becomes chapters (ATX headings level 1 and 2, the plan's
   `Level` field), what is dropped (fenced code, tables, link targets, images, front matter), and whether
   the standard library plus a small handwritten pass is enough. No markdown library unless the note shows
   why not.
7. **OmniParser's fixtures.** The plan says S2 uses them "as goldens". Autumn's earlier project may be on
   this Mac. Look in the obvious places (`~/Code`, `~/Documents/GitHub`, `~/Projects`) with `ls`, not a
   disk-wide search. If found, report its fixture layout and licence and whether it can be vendored; if
   not found, say so and move on.
8. **The outbound-host tension.** `AGENTS.md` says the only outbound hosts are the voice box and
   `openrouter.ai`. A URL fetch goes to whatever host she pastes. The intake already budgets it ("URL fetch,
   SSRF-bounded"), so it is intended, but the invariant's wording is now wrong. Draft the exact replacement
   sentence for `AGENTS.md` ("...and, only when she asks for it, the one URL she pasted, under the
   fetch bounds"), and **do not edit AGENTS.md**; it goes into the note for Autumn to accept.
9. **PDF, one paragraph.** Out of S2's list. One paragraph on whether pure-Go PDF text extraction is a
   realistic later step, and why not tonight. No code.

**Deliverable shape.** For each of epub, URL and md/txt: **go, go with conditions, or no-go**, the library
(or "stdlib") and its licence, the measured numbers, the failure cases found and what the extractor does
with each. Then a **proposed `internal/ingest` design** of at most one page: the one function signature
(`Ingest(ctx, Source) (Doc, error)` with `Doc` as in PLAN.md), how chapters are built, the bounds as
constants, which errors the API turns into `400`, `413`, `415` and `504`, and a proposed list of S2
pull requests in order. **Propose, do not build.** S2 is a separate piece of work that Autumn will green-light.

### 6.2 F2. Can OpenRouter be the fallback that D15 describes?  (`spike/openrouter-parts`, off `main`, about 2.5 hours)

Deliverables: `docs/spikes/2026-12-11-openrouter-chapter-parts.md` and `docs/spikes/openrouter-parts/`.

D15 says the OpenRouter path renders a chapter as one request, cannot be appended frame-wise (VBR), and has
a context of about 4.1k tokens (about three thousand words), so a long chapter must be stored as **shipped
parts the player walks through**. Nothing in the product is built on that yet (D24 left it out of S1). The
question is whether the design is real, and **whether it is worth building at all** compared with the
alternative of letting a job wait for a Mac.

**Operator run, with a hard budget.** The only paid calls in the whole night. Total spend at most **US$0.50**,
and the script must enforce it: sum the cost reported per call (read what OpenRouter returns, and if it
returns no cost, compute it from the documented per-character price and say so), and abort at the cap.
`hexgrad/kokoro-82m` at about US$0.054 per audio-hour means the whole spike should cost cents. The key
comes from `VESPER_OPENROUTER_KEY`, is never printed, and never appears in a log, an error message or a
note. Use `timestamp_granularities: ["word"]` or the response is bare audio (`docs/spikes/2026-12-08-x1-read-along.md`).

**The questions:**

1. **The real ceiling.** Find, by trial at small cost, the largest `input` that succeeds for kokoro, and the
   error shape when it overflows. The plan's "about 4.1k tokens" was a measurement from one day; confirm it.
   Choose a **safe part size** with headroom, in characters, and a rule for cutting: at a sentence
   boundary, never mid-word, never inside a quotation if avoidable.
2. **Timings across parts.** Each part's word times start at zero in its own file. Show the arithmetic the
   timeline endpoint would need to present one chapter: part index, the part's own clock, and the offsets
   into the part's text, all in the **one** coordinate space (byte offsets into the document text). Write it
   as a test over recorded **response shapes with fake audio bytes** (a recorded JSON body with the audio
   replaced, so the test needs no network and no money).
3. **The seam.** MP3 encoders add delay and padding. A VBR file from OpenRouter has a Xing or Info frame,
   and a LAME tag in it carries the encoder delay and padding. Parse it (the header layout is in the
   LAME tag spec; read it, do not guess), report the real delay and padding of what came back, and estimate
   the silence at a seam between two parts. If `ffmpeg` is already installed, use it to measure the actual
   decoded silence at each end; if not, do not install it, parse the headers. State whether a player that
   starts part N+1's `<audio>` at the encoder delay and ends the part at its last word's end time can hide
   the seam, and what the worst gap is in milliseconds. **Autumn will judge it by ear in the morning**:
   write the two or three seam files to `docs/spikes/openrouter-parts/seams/` **only if** they are under
   1 MiB in total, otherwise name where they are on this Mac.
4. **Does the part model fit the player?** Read `web/src/lib/player.svelte.ts` and `timeline.ts`. List what
   changes if a chapter is N parts: the timeline shape (`audio` becomes a list), preloading the next part,
   `ended` advancing to the next part before the next chapter, the seek bar across parts. Do **not** change
   the player. Say whether the change fits in one pull request.
5. **The comparison that decides it.** Cost and effort of the OpenRouter fallback, against doing nothing: a
   queued job already has `retry_at` and eight attempts with growing waits (D24, `docs/API.md` §3). How long
   is that, in hours, from the first attempt to the last? If both Macs are asleep for longer, the job
   `failed`s. Is a longer or non-terminal retry for "both boxes asleep" a better first fix than a second
   engine? Put the numbers side by side: dollars per audio-hour, engineering cost in pull requests, what
   the reader experiences, and whether the fallback's voice (the same Kokoro, but a different recording
   because it is not deterministic) matters to a book already half narrated in the box's voice.
6. **Pricing facts.** Re-check, from OpenRouter's own model page, the per-audio-hour price and the
   supported `timestamp_granularities`. If either differs from `PLAN.md`, say so in the note and in the
   PR body.

**Deliverable shape.** A go or no-go on *building the parts model*, a separate go or no-go on *building the
fallback at all*, the safe part size, the measured seam, and a proposed pull request list. Appended
decision text for D15's follow-up goes **in the note** as a proposal, not in `PLAN.md`.

---

## 7. The wrap-up pull request (always, last)

`docs/morning-report`, off the last branch in the UI stack (so it lands after them), docs only:

- `docs/handoffs/2026-12-12-morning.md`: one page. What merged-ready PRs exist, in merge order, with number,
  title, one line each and `make check` status; what is parked and why; every decision appended (D33 and on);
  every place the build deviated from a mockup; what is **not done** from §3 and §6 and why; what Autumn
  must do by hand (the potato's `git pull` before the next update, anything skipped in §3, the failover
  drill, the sleep policy); and the first three things to do tomorrow.
- `PLAN.md`: update only what is now true: the S1 row (what is done and what is next), the S4 row (the mini
  is a second voice box, if it is), and the status paragraph at the top. Do not touch the decision text
  above D33. **Tonight's session does not do this**, per §00: tonight's wrap-up is the one-pager only, and
  this §7 status update runs with the next session, so tonight's pull requests leave `PLAN.md` alone.
- `docs/handoffs/2026-12-07-planning.md` is history; leave it.

---

## 8. The order to execute

Interleaved on purpose: the mini's model download and every `make check` are waiting time, so the
spikes and the UI fill them. Log the clock time at the start of each.

| # | Item | Branch | Base | Depends on |
|---|---|---|---|---|
| 1 | §3 steps 1 to 3: preflight, **SSH to the potato (step 2, Autumn present)**, toolchain, `make check` green on a fresh clone | | | |
| 2 | §3 steps 4 and 5: voice box install, tailnet serve (start it, work on 3 while it loads) | | | 1 |
| 3 | U1 Focus mode | `ui/focus` | `main` | 1 |
| 4 | §3 steps 6 to 10: measure, wire to the potato, docs PR | `docs/mini-voicebox` | `main` | 2 |
| 5 | U2 Wide reader | `ui/wide-reader` | `ui/focus` | 3 |
| 6 | F1 ingest feasibility | `spike/ingest` | `main` | 1 |
| 7 | U3 Library wide, and delete | `ui/library-wide` | `ui/wide-reader` | 5 |
| 8 | U4 Bookmarks | `ui/bookmarks` | `ui/library-wide` | 7 |
| 9 | F2 OpenRouter parts | `spike/openrouter-parts` | `main` | 1 |
| 10 | U5 Mini player | `ui/mini-player` | `ui/bookmarks` | 8 |
| 11 | U6 Settings and update handshake | `ui/settings` | `ui/mini-player` | 10 |
| 12 | U7 Audit | `ui/audit` | `ui/settings` | 11 |
| 13 | U8, only if time | `ui/cold-fetch` | `ui/audit` | 12 |
| 14 | §7 wrap-up | `docs/morning-report` | last UI branch | all |

If a UI item parks, the next one is based on the last item that is **not** parked, and its PR body says
"based on #N because #M is parked". Do not stack on a red branch.

---

## 9. Things already known to bite

From `AGENTS.md`, plus what the previous sessions learned. Each has cost an evening before.

- **`web/build/.gitkeep`** must stay committed; `adapter-static` empties the directory and the build
  script touches it back. A `make web` that drops it breaks the next fresh clone.
- **`docker compose` ignores `ENTRYPOINT` for `exec`**, and the image is distroless:
  `docker compose exec vesper /app/vesper doctor`, with the path spelled out.
- **The potato cannot resolve `.ts.net`** until `/etc/hosts` has the pin, and the chain's failure is
  *quiet*: an unresolvable entry is skipped as unhealthy, and nothing is wrong except that the free path
  stopped being free. Watch `GET /api/v1/voices` for `failures` and `last_error`.
- **Kokoro is not deterministic.** Same text and voice, same timings, different waveform. A re-render is a
  different recording. Do not write a test that compares audio bytes.
- **One SQLite writer.** New endpoints use the store's existing single connection; do not open a second.
- **MP3 frames concatenate only at one bitrate and sample rate.** The voice box writes 24 kHz mono 128 kbps
  CBR with no Xing frame. Never mix formats inside a chapter.
- **A missing segment file is a cache miss, not corruption.** Never re-synthesise to "fix" it.
- **SvelteKit 3 has no `$lib`.** Use `#lib/...` with the extension.
- **A `.svelte.ts` file is how runes run outside a component**; the existing stores are examples.
- **launchd is not a terminal.** `PATH` is four directories, and `~/Documents`, `~/Desktop` and `~/Downloads`
  are refused. The installer already handles both; do not "simplify" it.
- **Do not run `mlx-audio`.** Its `Kokoro-82M-8bit` port fails to load on 0.4.1 (README, "Known limits").
- **Tailscale's own listener** on the tailnet IP at 8880 is expected once `tailscale serve` is set; the
  voice box itself must be loopback only.
- **`make run` needs the identity header** from a browser. Use `pnpm dev` in `web/` (it sends the header
  itself) when iterating on the frontend, and `make run` for the embedded build.
- **Stacked branches and `pnpm-lock.yaml`.** If two branches touch the lockfile, resolve it by taking the
  base branch's file and re-running `pnpm install`, never by hand-merging. Better: add no dependency.

---

## 10. If the night goes wrong

- **The potato will not let you in** after 2b (wrong user, the key was not authorised, a firewall):
  re-read the `ssh -v lepotato true` output for the real reason, and ask Autumn before touching her
  `authorized_keys` by any route other than `ssh-copy-id`. Never try passwords, never disable host-key
  checking, never generate a second key to "see if that helps".
- **The mini will not come up** (model download blocked, the install fails twice): write what the log
  says into the spike note, leave the Air as the only box, do §5 against the Air's voice box over the
  tailnet (`VESPER_TTS_URL=https://autumns-macbook-air-2.taild95077.ts.net:8880` from this Mac) and carry
  on. Nothing in the UI work needs the mini.
- **Nothing can narrate at all:** build against a fake. The Go tests have one (`internal/voice/`), and every
  UI behaviour that is not about real audio can be checked without a box.
- **`make check` is red on `main` itself** before you touched anything: stop, write that down at the top
  of the log, and tell Autumn in the morning report. Do not fix an unrelated failure inside a feature PR.
- **The context resets:** read `~/Vesper/night-log.md` and `git branch -vv` and `gh api
  repos/AutumnsGrove/vesper/pulls?state=open`, then this file's §8, and resume at the first row not logged
  as finished.
