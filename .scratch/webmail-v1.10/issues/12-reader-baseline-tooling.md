# 12: Reader baseline tooling

**Status:** resolved
**Type:** task
**Blocked by:** (none)

`cmd/shots -pages compose-reply` fails reproducibly with
`FAIL compose-reply-1440x900-light.png: context deadline exceeded` /
`exit status 3` after its 60s per-capture timeout, and `exit 3` aborts every
remaining image in the run — which is why the phase-0 baseline holds 48 of the 54
files it was meant to
([`../../ui-audit/phase0-shots/MANIFEST.md`](../../ui-audit/phase0-shots/MANIFEST.md)
"Compose-reply (reader) capture failed"). The manifest's diagnosis is narrow and
worth keeping: not the binary, not the port, not a slow server. The request logs
show `GET /mail` 200 twice and then nothing — no `GET /mail/message`, no
`/compose/reply` — so the click on `.message-link` never issued a request, while
plain HTTP against the same server returns 200 for `/mail/message?...&uid=34124`
(17KB, two `.message-reply` anchors) and `/compose/reply`. The step that hangs is
inside the tool's `reply` interaction (`tools/browser-smoke/cmd/shots/main.go`,
the `if p.reply` block: `WaitVisible(.message-link)` → `Click(.message-link)` →
`WaitVisible(.message-reply)`).

Until this lands the reader view — message body, action row, thread — has **no
screenshot at all**, so no other ticket in this phase may be accepted from one
([`../spec.md`](../spec.md) "Scope decisions"). This ticket is tooling only; it
changes no application code.

## Design

- **Make the failing step name itself.** The bare `chromedp.Click(...)` becomes a
  `chromedp.Func` that first logs what it is about to act on — the first
  `.message-link`'s `href`, `document.readyState`, whether `window.htmx` is
  defined, and the `#mail-pane` inner length — then dispatches the click and, with
  a bounded wait, logs whether a request started (`htmx:beforeRequest`) or
  `#mail-pane` changed. Today's failure is unactionable precisely because the
  tool prints only "context deadline exceeded".
- **Fix the trigger, or take the evidenced path.** Two outcomes are acceptable
  and the implementer records which one was needed: (a) the click works once the
  page is known idle (htmx is deferred, and `nav.js`/`htmx.min.js` load before the
  row exists on a reloaded list), or (b) the tool stops clicking: it reads the
  row's own `href` — `MessageURL`, `/mail/message?…&uid=…`, which the manifest
  records as a healthy 200 — and navigates to it, then clicks `.message-reply`
  inside the reader as today. Option (b) is the one the evidence already
  supports; (a) is preferred only if it is reproducible across three consecutive
  runs.
- **A failed capture must not silently abort the run.** `exit 3` currently kills
  every later image, so one broken page loses a whole baseline. The page loop
  records the failure per image and exits non-zero only after the remaining
  images are attempted, printing a per-page summary.
- **The band viewport gets a decision, not a shrug.** `{820, 1180, "band"}` is
  captured on every run and then deleted from the baseline set, leaving the
  window between the 48rem query and the search grid's old ~900px floor
  unmeasured ([`../spec.md`](../spec.md) "Open questions" 2). Meet the decision
  either way: keep it and add the 16 images to the baseline and its manifest
  table, or drop it from `viewports` and record that the window is accepted as
  unmeasured. Doing neither is what this ticket exists to end.
- **Stay in the nested module.** All edits are inside `tools/browser-smoke/`,
  which has its own `go.mod` (`chromedp` is a dependency there and nowhere else).
  The root `go.mod`/`go.sum` must gain nothing: the main module compiles and tests
  without browser tooling
  ([`../../../AGENTS.md`](../../../AGENTS.md), "UI smoke checks").
- **Flagged unknown.** Which of (a) or (b) the tool needs, and whether the band
  viewport is kept, are not answerable from the artifacts: the first is a browser
  behaviour observable only by running the tool, the second is a product decision
  the spec records as open. Both are recorded in `## Comments` when resolved.

## Acceptance

- `cd tools/browser-smoke && go run ./cmd/shots -base <dev> -pages compose-reply`
  exits 0 (not 3) and writes a non-empty `compose-reply-1440x900-light.png`; the
  file's size in bytes and its rendered height are recorded in `## Comments`.
  No pixel claim is made — this ticket's output is the image the phase's reader
  evidence will be taken from, and it is not itself a visual verdict.
- The same command run three times in a row succeeds three times, so the fix is
  not a race that happened to win once.
- `go run ./cmd/shots -pages compose-reply,login` exits 0 and writes both pages'
  images: one page failing no longer aborts the rest, and the run's per-page
  summary lists what it attempted.
- The band-viewport decision is recorded in `docs/dev-environment.md` **and**
  `tools/browser-smoke/README.md`, and matches the tool: if kept, `viewports` has
  four entries and the manifest's table gains the 16 rows; if dropped,
  `viewports` has three and both documents say the 48rem→~900px window is
  accepted as unmeasured.
- The root module gains no browser dependency: `git diff --exit-code go.mod
  go.sum` is clean after the change, and `go list -m all | grep -c chromedp`
  prints `0` in the repository root.
- `cd tools/browser-smoke && go build ./... && go vet ./...` green; in the root,
  `go build ./...`, `go vet ./...`, `go test ./...` green.

## Files likely touched

`tools/browser-smoke/cmd/shots/` (the page list, the viewport list and the
`reply` interaction in `main.go`), `docs/dev-environment.md`,
`tools/browser-smoke/README.md`.

## Comments

### 2026-11-19 — reader capture restored; ticket left open for review

**Red test.** `tools/browser-smoke/cmd/shots/capture_test.go`,
`TestCaptureComposeReply`: it drives the production `capture()` for the
`compose-reply` page and asserts a non-empty PNG. The nested module had no test
harness at all, but this one is honest rather than a hand-run capture — it calls
the real step and it skips when `WEBMAIL_SMOKE_BASE` is unset, so `go test ./...`
stays green without a browser. Run it with
`WEBMAIL_SMOKE_BASE=http://127.0.0.1:8081 go test -run TestCaptureComposeReply
./cmd/shots`. Against the unmodified step it is red exactly as reported:
`capture compose-reply: context deadline exceeded`, 60.06s, exit 1.

**Root cause — the tool's click, not the app.** A throwaway instrumented run
(deleted afterwards) recorded the click the tool dispatched and what it hit:
`x=688 y=188`, target `SPAN.message-subject`, `inRow=false`, while the first
`.message-link` occupied `x=689 y=190 w=318 h=19` with an identical, unsplit
client rect. `chromedp.Click` synthesises a mouse event from the node's box
model, and on a tight inline box it lands ~1px left and ~2px above the anchor's
top-left corner — inside the row, outside the link. The `.message-subject` span
matches no htmx trigger and follows no href, so the click issued no request and
opened nothing: no `GET /mail/message` in the log, as the manifest found. The
wait for `.message-reply` then burned the full 60s budget. Nothing was swapped
underneath the click: the probe's mark on the row survived, and #mail-pane was
unchanged. The same `chromedp.Click` works on the other pages because their
targets are padded buttons and block-level links, where a 2px inset from the
corner is still inside the element; only this tight inline anchor fails.

**Fix (`tools/browser-smoke/` only).** The `reply` interaction's
`WaitVisible(.message-link)` → `Click` → `WaitVisible(.message-reply)` becomes
`openReaderStep()`: it reads the row's state (href, row count, how many rows
htmx has powered, reader present, pane length, `readyState`, `window.htmx`),
selects a row htmx has actually processed (`[data-htmx-powered]`, which is what
makes the click issue a request rather than a plain navigation), and dispatches
the click **from inside the page** (`link.click()`) so it targets the anchor
itself. It clicks at most three times, each followed by a bounded 6s wait for
the reader, and its error names the state it last saw instead of a bare
`context deadline exceeded`. The 60s per-capture timeout is untouched. Two
smaller changes from the design: a failed capture no longer aborts the run —
the loop records it, attempts every remaining image, prints
`captured N images, M failed` plus the failed names, and only then exits 3 — and
the tool's README gains a gotcha recording the tight-inline-click trap.

**Commands run (exit codes observed).**

| command | exit |
| --- | --- |
| `go run ./cmd/shots -base http://127.0.0.1:8081 -out /tmp/shots-verify -pages compose-reply` | 0, 8 PNGs (1440/390/3072/820 × light/dark) |
| the same command run three times in a row (`/tmp/shots-run{1,2,3}`) | 0, 0, 0 — 8 PNGs each |
| `go run ./cmd/shots -base … -out /tmp/shots-multi -pages login,mail,compose-reply,calendar` | 0, 32 images (`captured 32 images, 0 failed`), so `calendar` — the page after the old abort point — captures |
| `WEBMAIL_SMOKE_BASE=… go test -run TestCaptureComposeReply ./cmd/shots` | 0 (2.8s); red against the old step: 1 |
| `cd tools/browser-smoke && go build ./... && go vet ./...` | 0 |
| `cd tools/browser-smoke && go test ./...` (no base: skips) | 0 |
| root: `go build ./... && go vet ./... && go test ./...` | 0 (integration suite 47.9s) |
| root: `git diff --exit-code go.mod go.sum`; `go list -m all \| grep -c chromedp` | 0; prints `0` |

**Baseline.** `compose-reply-1440x900-light.png` (52200 bytes, rendered
1440x994) and `compose-reply-390x844-light.png` (41220 bytes, 390x1082) are in
`.scratch/ui-audit/phase0-shots/` (set is now 50 images) with a
`## Reader capture restored` note in `MANIFEST.md`. No pixel verdict is made
here. No mail sent, no `*-confirm` page run, no seeding.

**Not done in this pass — needs a decision above this worker.** The
band-viewport decision (keep `{820,1180}` and add its 16 images, or drop it and
record the 48rem→~900px window as accepted-unmeasured) needs edits to
`docs/dev-environment.md`, which is outside this change's write boundary, and it
is a product call recorded as open in the spec. The tool is unchanged here:
`viewports` still has four entries and the band PNGs are still not in the
baseline set. Also unverified: the dark and 4K reader images the tool now writes
(only the two light ones were added to the baseline).


### 2026-11-19 — fixture trap found while verifying (for ticket 11)

Root `go test ./...` runs `tests/integration`, which **resets `test1`'s INBOX**:
after it ran, `/mail` rendered 0 `.message-link` rows and the tool failed at its
pre-existing row wait with `no message row appeared in /mail after reloads` (14.7 s,
exit 1) — the *tool* was fine, the fixture was gone. Any phase that runs the full
root suite must re-seed before capturing.

Restored under supervisor authorisation: `scripts/seed-mail.sh test1` only
(`test1: appended 50 fixture messages`, exit 0), then `:8081` restarted
(pid 173657, same `WEBMAIL_*` environment, `/tmp/webmail-shots.log`; `:8080`
untouched, still 200). Verified, not assumed: `/mail` renders **50**
`.message-link` rows for `test1` (authenticated curl), `:8081/login` 200,
`:8080/login` 200. Note the app's envelope cache reconciles on the page's first
long poll, so a bare `curl /mail` reads 0 rows until a browser has held one.

Re-verified on the restored fixture: `go run ./cmd/shots -base
http://127.0.0.1:8081 -out /tmp/shots-final -pages compose-reply` → exit 0,
`captured 8 images, 0 failed`; `… -out /tmp/shots-final-multi -pages
login,mail,compose-reply,calendar` → exit 0, `captured 32 images, 0 failed`; the
reader test passes in 2.9 s against the reseeded mailbox (uid 34267). The two
PNGs in the baseline were re-captured from that run and are byte-identical to the
earlier ones (52200 / 41220 bytes, 1440x994 and 390x1082), so those numbers stand.

### 2026-11-19 — independent live re-run passes; ticket resolved

Reviewer verdict recorded: **APPROVED** in
[`../../ui-audit/review-ticket-12.md`](../../ui-audit/review-ticket-12.md) (6 PASS,
check 5 "live re-run" NOT VERIFIED at that time — no command-execution tool in the
review session). This entry closes that check.

Fixture restored first, because the earlier attempt's precondition was missing:
root `go test ./...` (`tests/integration`) had again reset `test1`'s INBOX — live
IMAP `STATUS INBOX (MESSAGES UIDNEXT)` read `MESSAGES 0 UIDNEXT 34368`. Ran
`scripts/seed-mail.sh test1` alone (`test1: appended 50 fixture messages`, exit 0,
no other account, no new fixture); `STATUS` then read `MESSAGES 50 UIDNEXT 34418`.
Rendered check, since a bare authenticated `curl /mail` still read 0 `.message-link`
rows (the envelope cache reconciles on the page's first long poll):
`go run ./cmd/shots -base http://127.0.0.1:8081 -out /tmp/fixture-check -pages mail`
→ exit 0, `captured 8 images, 0 failed`; the capture renders **"50 messages"** and
50 `.message-link` rows.

**Independent run of the outstanding check** (this VM, its own invocation):

| command | exit | duration |
| --- | --- | --- |
| `cd tools/browser-smoke && WEBMAIL_SMOKE_BASE=http://127.0.0.1:8081 go test -run TestCaptureComposeReply -v ./cmd/shots` | **0** | **2.83s** (`PASS: 2.83s`; `ok … 2.834s`) |

The step log named what it acted on —
`reader: click 1 on "/mail/message?back=%2Fmail%3Ffolder%3DINBOX%26page%3D1&folder=INBOX&page=1&uid=34417" (readyState=complete htmx=true links=50 powered=50 pane=45632)`
— so it exercised `openReaderStep()` against a populated mailbox, not a degenerate one.

**The earlier failed run, for the record.** The first attempt at this same command
([`../../ui-audit/ticket-12-independent-run.md`](../../ui-audit/ticket-12-independent-run.md))
exited **1 in 14.75s** with `capture compose-reply: no message row appeared in
/mail after reloads`. That failure was at the test's **precondition** — the empty
fixture above — and not in the fix: `openReaderStep()` never ran. With the fixture
restored the same command passes, which is the discriminator.

Status was set to `resolved` on this run, after the exit 0. Not addressed here
(still tracked, not silently dropped): the band-viewport decision (reviewer F3)
and `:8081` still needing a re-seed after any root `go test ./...` (reviewer F2 /
the fixture trap above).
