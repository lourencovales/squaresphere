# Closing state after the timed-out worker

Reconstructed 2026-11-27, read-only. No repo file was modified by this assessment.

## 1. Tree and branch state

`git status --porcelain -uall` (nothing staged, nothing untracked):

```
 M docs/dev-environment.md
 M tools/browser-smoke/cmd/shots/main.go
 M tools/browser-smoke/cmd/smoke/main.go
```

`git log --oneline -12`:

```
96477cb scratch: ticket 27 dark-mail surface on the palette
02b1f6f scratch: aerion evidence files
37ada87 tools: revive the frame check and catch up the action row
5f9b5d0 scratch: review wording corrections for tickets 21 and 26
9793cb8 sanitize: correct the dark-mail cancellation wording (ticket 18 review)
53a74a5 addressbook: assert the ADR carry-through (ticket 24 review)
9bf8f64 addressbook: contacts as a PIM with round-trip preservation (ticket 24)
db976e3 deps: safe-bundle refresh (ticket 26)
7a6667c sanitize: dark-mode reader with self-dark detection (ticket 18)
4d92402 docs(scratch): dependency audit and SAFE-list refresh ticket
1378438 deps: bump go-smtp past GO-2026-7029 (ticket 25)
69ce9e5 server: same-origin leave-warning redirector for message links (ticket 23)
```

- Unpushed: **26 commits**, `origin/main..main` = `6836b78..96477cb` (all of the above plus 14 older ones).
- HEAD is `96477cb` (19:49); reflog shows it is an *amend* of `d8bf65d`, i.e. ticket 27's issue file was reworded and amended straight after being written.
- No stash, no untracked files anywhere in the repo (`find -newermt "19:45"` returns only ticket 27's issue file and the three modified files below).

## 2. How mail.subject-lane went green — **fixture side-effect, not a fix and not a baseline absorption**

`tools/browser-smoke/geometry-baseline.json` is **unmodified** in the working tree (mtime 17:33:20, last touched by `d48d419`) and holds `mail.subject-lane` = **140px @390x844 / 518px @768x900** for both themes. `static/app.css` is likewise unmodified (mtime 19:20) and no commit after `02b1f6f` touches CSS — `96477cb` is a single `.scratch/` issue file. So neither a CSS row fix nor a baseline rewrite happened.

The measured value moved between runs, from the *no-glyph* lane to the *glyph* lane:

| log | time | mail.subject-lane 390 / 768 | verdict |
|---|---|---|---|
| `/tmp/geometry-wave2.log` | 19:50 | 156 / 534 (want 140 / 518, drift +16) | 216 pass, 4 fail |
| `/tmp/geometry-flag.log` | 19:53 | 156 / 534 | 216 pass, 4 fail |
| `/tmp/geometry-wave2b.log` | 19:58 | **140 / 518** | 219 pass, 1 fail (chrome-above) |
| `/tmp/geometry-wave2c.log` | 20:00 | **140 / 518** | 220 pass, 0 fail — ok |

The mechanism is visible in the run's own probes, `/tmp/laneprobe5.out` (19:54): row 0 and row 30, which carry no glyph, read `subject=156 / 534`, while row 15 ("Spike Organizer", an iMIP invite) carries `glyph=16px` and reads `subject=140 / 518`. This is exactly the documented open debt in `.scratch/webmail-v1.10/backlog.md` item 5: the glyph cell is content-sized, so the phone subject lane is **156 with no glyph, 140 with one, 120 with both** — `0/16/36px` of drift, lever (b) still open. `cmd/geometry/main.go:494-500` pins `r.Subject.Width` (first `.message-subject` in the DOM) and its comment asserts "every message row in the fixture carries no flag and no attachment" — which is false whenever the newest row is an invite.

What changed the fixture between 19:53 and 19:58: the smoke run at 19:57 (`/tmp/smoke-wave2.log:11`) appended an **iMIP REQUEST** into INBOX ("appended iMIP REQUEST `spike-invite-…`"), which becomes row 0 and brings its 16px calendar glyph — the geometry run at 19:58 then measured the glyph lane and matched the baseline. The baseline itself was captured (17:33, against :8082) under the same condition, i.e. with an invite at row 0.

So: **green is incidental fixture state, not a fix.** A geometry run on a clean INBOX (no invite at row 0) will fail the same four lines again. This should be recorded as a real limitation, not a closed defect. The single `mail.chrome-above` failure in wave2b (268.1 vs 223.6, only 390x844 **light**) also cleared with no code change and looks like a one-off measurement flake; nothing in the tree explains it.

## 3. `tools/browser-smoke/cmd/shots/main.go` — uncommitted, complete, builds

165 lines changed (+145/−20). Substance, all coherent and finished (no TODO, no dangling helper):

- `page` gains `row int` (which list row `openReader` clicks) and `darkToggle bool`; `openReaderStep`, `readerStateJS`, `clickReaderJS` become `func(row int)` builders that index `querySelectorAll('.message-link')` by row.
- New pages `message-toggle`, `message-row1`, `message-row2`, `search-results` (a real subject query, not the empty criteria form), `calendar-week`.
- New `darkMailState`/`darkMailStateJS` probe: reads the marker from the iframe's **srcdoc** (`/<html[^>]*\bdata-dark-mail\b/`) because the frame has an opaque origin and the inlined sheet contains `html[data-dark-mail]` regardless; reports the control's label/href and the URL.
- New `darkToggleStep()`: fails when the reader has no `.message-dark-toggle`, clicks from inside the page, then polls 10s for the label to change and prints the before/after.
- New viewport `{2560, 1440, "wide"}`; header comment updated to match.

The companion edit in `docs/dev-environment.md` (viewports listed as `1440×900, 390×844, 3072×1728, 820×1180 and 2560×1440`) documents exactly this, so the two belong in one commit.

Verification (build only, no tests run):

- `cd tools/browser-smoke && go build ./...` → exit 0
- `go vet ./cmd/shots` → exit 0
- `gofmt -l tools/browser-smoke/cmd/` → clean
- The edit was also exercised: `/tmp/shots-dark2.log` ends `captured 30 images, 0 failed`, including `dark-mail toggle at /mail/message?…uid=38284: "Lighten this message" -> "Darken this message"; frame marked true -> false` — the new toggle path works end to end.

`tools/browser-smoke/cmd/smoke/main.go` (+17/−2, mtime 20:03) is a second, related uncommitted edit: `setBodyPreference` now submits the settings form by dispatching `button.click()` from inside the page instead of `chromedp.Click`, because the box-centre click landed on the sticky `.app-footer` after scroll and the save silently vanished. Same box-model trap as `clickReaderJS`. The 20:02/20:06 smoke logs bracket this edit, and `MESSAGE-ACTIONS` was **FAIL** in `smoke-wave2.log` (19:57, 7 of 8 actions) and **PASS** in `wave2c` (20:06), so the edit is plausibly what fixed the action row, but it has not been run from a clean state since with a recorded CI.

## 4. ci.sh

The run's CI wrapper is `/tmp/ci-wave2.log` (19:02 run is `/tmp/ci-ticket26.log`). `ci-wave2.log` **completed**: gofmt clean, `go build ./...` (CGO_ENABLED=0), `go vet ./...`, `govulncheck` ("No vulnerabilities found."), `go test ./... -race` all `ok`, `tests/integration` `ok … 61.8s`, final line **`CI OK`** at 19:48.

Caveat: **that verdict predates every uncommitted change.** All three modified files have mtimes after 19:48 (`docs` 19:57, `shots` 20:13, `smoke` 20:03), and `scripts/ci.sh` never touches `tools/browser-smoke` (no reference to it; the nested module is deliberately outside root `go test`/CI). So: root module green at `02b1f6f`/`96477cb`, nested tool tree **never CI-covered**. No later CI log exists — nothing was relaunched after 19:48, which is consistent with the worker timing out while chasing geometry/visuals, not tests.

## 5. Other in-repo leftovers

None. The only in-repo state is the three modified tracked files above; there are no untracked or ignored artefacts in the tree (`git status -uall` is complete), nothing staged, no stash. Everything else the run produced lives outside the repo and can be ignored: `/tmp/geometry-wave2*.log`, `/tmp/geometry-flag.log`, `/tmp/laneprobe*`, `/tmp/mail.html`/`mail2.html`, `/tmp/shots-dark*.log`, `/tmp/visual-pass-wave2/dark/` (30 PNGs + index.md), `/tmp/darkmail-seed.py`, `/tmp/set*.html`, `/tmp/cj*.txt`, `/tmp/webmail-app-wave2` (binary), `/tmp/app-wave2.log`, `/tmp/smoke-wave2*.log`, `/tmp/ci-wave2.log`.

## Residual risks / open questions

1. **The subject-lane green is not durable.** `mail.subject-lane` pins a value that depends on whether row 0 carries a flag/attachment/invite glyph (156 / 140 / 120 at 390px). The next geometry run on a fixture without an invite at row 0 will report the same +16 drift. Either the metric must ignore glyph rows (e.g. measure a row with no `.message-row .message-glyph`) or backlog item 5 lever (b) must be fixed before this can be called closed.
2. The `cmd/geometry/main.go` comment claiming "every message row in the fixture carries no flag and no attachment" is false in practice and should be corrected with the metric.
3. `mail.chrome-above` failed once (+44.5px, 390x844 light only) with no code change in between — unexplained; treat a lone chrome-above failure as suspect before chasing it.
4. Three uncommitted tool edits (shots, smoke, docs) are unreviewed, outside root CI, and unrun in the current exact tree combination (shots ran at 20:13-20:15 after the smoke edit at 20:03, so the pairing is only partially exercised).
5. 26 commits stand unpushed from `origin/main`.
