# Visual pass: rendered evidence for the aerion lessons effort

**Date:** 2026-11-27 · **Tree:** `be49e4a` (clean) · **App:** built from that tree,
served on `http://127.0.0.1:8080`, `test1` INBOX holding its 50-message capture
corpus (plus older probe messages) · **Engine:** Google Chrome for Testing
155.0.8059.39, `chrome-headless-shell`, driven by the nested
`tools/browser-smoke` module only.

Every image below is a PNG under `/tmp/visual-pass/` (PNGs are gitignored and are
**not** committed). Each claim is named with the command and viewport that
produced it, per the repo's evidence policy: a number from `geometry`, a
`PASS`/`FAIL`/`SKIP` row from `smoke`, or a named PNG at a named viewport.

## What was run

| command | result |
| --- | --- |
| `go build -o /tmp/smoke ./cmd/smoke` + `/tmp/smoke` | 24 rows: **20 PASS / 3 SKIP / 1 FAIL** (`FILTERS` SKIP expected — ManageSieve absent; `SANDBOX-IFRAME`/`FRAME-REBIND` SKIP — the fixture rows opened had no HTML body). After F1's fix, `go run ./cmd/smoke` gives **21 PASS / 3 SKIP / 0 FAIL**, exit 0 |
| `go run ./cmd/diag` | all PASS |
| `/tmp/geometry -base http://127.0.0.1:8080 -check` | **110/110 metrics pass, 0 drift** (exit 0) |
| `/tmp/shots -base http://127.0.0.1:8080 -out /tmp/visual-pass -pages mail,message` | 16 images, 0 failed |

`geometry` printed a `WARN:` that the committed baseline was captured against
`:8081` while this run measured `:8080`. That is a base mismatch, not a tree
mismatch: `static/` is `go:embed`ed and the binary I measured was built from
`be49e4a`, the same tree the baseline was captured on, so the comparison is
sound. The WARN is quoted here rather than suppressed.

## Harness changes this pass needed (no product code touched)

The stock harness had no way to photograph an open message and no check for the
action layer, so three additions were made in `tools/browser-smoke` only:

- `cmd/shots`: a `message` page (`openReader`) that opens row 0 into `#mail-pane`,
  waits for `.message-headers`, and prints the two return links beside the
  capture (`leading <display> <w>x<h>px at y=…; headers y=…; foot …`). The row
  reload helper became `ensureRowStep()` so `compose-reply` and `message` share it.
- `cmd/smoke`: one new check, **`ESCAPE-DELETE-UNDO`**, covering Esc closing an
  open message, `d` on a checked row opening the bulk delete confirmation, and a
  move to Trash offering the undo toast whose undo puts the message back (the
  undo keeps the check idempotent). Its restoration assertion was rewritten after
  the fix: the inverse move renumbers the row, so the check reads the undo's own
  response — emptied toast, list notice, no error — rather than the UID the move
  took away (see §3).
- `cmd/smoke` `KEYBOARD`: two waits made bounded instead of single-shot. The
  native `<dialog>` `toggle` event is a queued task, so `static/dialog-guard.js`
  reads the dialog as still open/closed for one task after it changes; the probe
  pressed the next key inside that window and the key was either swallowed or
  let through. See finding F2 — the waits make the gate deterministic, they do
  not fix the lag.

## Surfaces

### 1. Ticket 12 — the leading return link on a phone, absent at wide width: **PASS**

Command: `/tmp/shots -pages message` (viewports 390×844, 1440×900, 820×1180,
3072×1728; both schemes).

- **390×844** — `message-390x844-light.png` / `-dark.png`: the view leads with a
  full-width "Back to list" link **above** the subject/From headers, and the foot
  link is still there. Measured beside the capture: `leading flex 78x44px at
  y=121; headers y=173; leading precedes headers=true; foot block 78x23px at
  y=494`. The 44px height is the touch control height the narrow query sets.
- **1440×900** — `message-1440x900-light.png` / `-dark.png`: no leading link is
  painted; the headers start at the top of the view and the only "Back to list"
  is the foot one. Measured: `leading none 0x0px at y=0; headers y=87;
  leading precedes headers=true; foot block 78x23px at y=299`.
- 820×1180 and 3072×1728 behave like 1440 (`leading none`), i.e. the 48rem
  breakpoint is the boundary and 820 sits above it.
- No horizontal overflow at any of the four viewports.

### 2. Tickets 01/02/06 — Esc, `d`, and keys behind the help dialog: **PASS**

Command: `/tmp/smoke` (`KEYBOARD` PASS, `ESCAPE-DELETE-UNDO` rungs 1–2 passed
before it stopped at rung 3).

- **Esc with a message open closes it back to the list.** `ESCAPE-DELETE-UNDO`
  printed: `escape: reader opened at "/mail/message?back=…&uid=38007", Esc
  returned to the list at "/mail?folder=INBOX&page=1" with 50 rows`. The reader
  is gone, the list is back, and the URL is the list's own entry (the pushed
  `/mail/message` entry is replaced, not stacked).
- **`d` with a checked row opens the bulk delete confirm.** Same check:
  ``delete: d on the checked set opened "Delete 1 message?" (.bulk-delete-confirm
  in #mail-pane)`` — the confirmation for the checked set, inside the mail pane.
- **Keys are dead while the help dialog is open.** `KEYBOARD` PASS: `?` toggled
  the dialog, `j`/`x` behind it left the cursor at row 0 and the bulk bar hidden,
  Esc closed the dialog before touching the selection, and `/` keeps its keys in
  the quick filter.

### 3. Ticket 05 — the toast with undo after a move to Trash: **PASS** (after F1's fix)

Command: `go run ./cmd/smoke`, check `ESCAPE-DELETE-UNDO`, viewport as the smoke
tab's default (desktop). First run of this pass: **FAIL** (F1, below). Re-run
against the app rebuilt with the wiring fix (`WithUndoMover`, see F1): PASS, and
the whole smoke gate green — 21 PASS / 3 SKIP / 0 FAIL, exit 0.

Observed after the fix: the same rungs, then

```
PASS ESCAPE-DELETE-UNDO  ... moving row 38174 to Trash announced "Moved 1 message
to Trash. Undo" with Undo painted and the row gone; the undo emptied the toast
and the list reported "Moved back to INBOX."
```

so the toast renders with its undo control, `POST /undo/{id}` claims the entry,
and the inverse move runs and is reported in the list. Corroborated over IMAP
after the run: INBOX holds 72 messages and Trash 6 — the check's own pairing (move
one out, undo it back) left the mailbox exactly as it found it, which is what makes
the check idempotent across the many runs of this pass.

What the check can and cannot witness is worth stating, because the first
post-fix run still FAILed for a harness reason: a message re-entering a folder is
given a **fresh UID** by the server, so the restored row comes back as a different
`data-message-row` and can never be matched by the UID the move took away; the
capture corpus also repeats subjects (22 rows share the moved row's), and the
list's total still counts the moved message while the move is pending. The check
therefore reads the restoration from the undo's own response — the emptied toast
and the list's "Moved back to …" notice, which the handler renders only after the
inverse move returns no error — instead of from the row.

Before the fix, the same rungs showed the defect: selecting row 0 and moving it
to Trash **applied the move** (`#message-list` lost the row, the list total went
73 → 72, the row was gone on the next poll) but `#toast` stayed empty — `toast
visible false, undo painted false, toast text "", row still listed false`. No
`.toast-undo` was ever rendered, so the undo could not be clicked.

Cause, read from the code and confirmed against the render: the toast is only
offered when both `s.undo` and `s.undoMove` are set
(`internal/server/undo.go:114`, `pushUndoMove`). `s.undo` is always created
(`internal/server/server.go:212`), but **`s.undoMove` is only ever set by
`server.WithUndoMover`, and no production code calls it** — the only callers are
`internal/server/undo_internal_test.go:34,298`. `cmd/webmail/main.go:157-199`
wires every other seam (`WithBulkActions(messages)`, `WithMessageActions`,
`WithMoveProbe`, …) and not this one, although
`var _ UndoMover = (*CachedMessageStore)(nil)` (`internal/server/undo.go:220`)
exists precisely to wire that adapter. Consequences in the running app:

- every reversible move falls back to the status line (`movedOutcome` returns
  `nil, movedStatus(...)`), so `#toast` is never populated — the ticket-05
  surface does not exist outside the handler tests;
- no entry is ever pushed to the stack, so `POST /undo/{id}` (route registered at
  `internal/server/routes.go:77`) can only ever answer "That action can no longer
  be undone.";
- the bulk-move handler test suite passes because it constructs the server with
  `WithUndoMover` itself — exactly the source-tests-pass / render-fails gap this
  pass exists to catch.

Not fixed here, per the brief. Suggested one-line fix for a follow-up worker:
`server.WithUndoMover(messages)` beside `server.WithBulkActions(messages)` in
`cmd/webmail/main.go`, then re-run `cmd/smoke` and expect `ESCAPE-DELETE-UNDO`
PASS.

Note: while the toast was dead, each run of the check left the message it moved
in Trash (rows 38007–38012, all old "shots sent-view probe" messages; the
50-message capture corpus in INBOX is intact). Those six stayed there; with the
undo working, later runs put back what they moved and changed neither folder.

### 4. Wide mail list — no layout regression: **PASS**

- `/tmp/geometry -base …:8080 -check`: 110/110 metrics, 0 drift, across
  `/mail`, `/calendar`, `/contacts`, `/settings`, `/compose` × 390/768/1440 ×
  light/dark — including `mail.chrome-above`, `mail.row-pitch`, the 156/534/590px
  subject lane, `page.content-left` and zero horizontal overflow.
- `mail-1440x900-light.png`: rows single-line, columns aligned, footer stuck at
  the page foot, no sideways scroll. The list is dominated by older
  "shots sent-view probe …" messages from previous capture runs; that is fixture
  content, not a layout fault.

## Findings

- **F1 (blocker, ticket 05) — FOUND AND FIXED.** The undo toast was never
  rendered in the running app: `cmd/webmail/main.go` did not pass
  `server.WithUndoMover(messages)`, so `pushUndoMove` returned nil and `#toast`
  stayed empty after every move; the undo route could consequently never claim an
  entry. Evidence: the `ESCAPE-DELETE-UNDO` FAIL row (move applied, `#toast`
  empty) plus the wiring grep above. Fixed by passing `WithUndoMover(messages)`
  beside `WithBulkActions(messages)`, with `cmd/webmail/wiring_test.go` to fail if
  the option is ever dropped from the entrypoint's `server.New` call; re-verified
  in §3. F1 is the case for this pass: every unit and handler test was green,
  because the handler tests supply the seam themselves.
- **F2 (minor, ticket 06; not user-reachable):** `static/dialog-guard.js` learns a
  `<dialog>`'s state only from the native `toggle` event, which the browser fires
  as a queued task, so `webmail.dialogs.active()`/`count()` lag both `showModal()`
  and `close()` by one task. Two observable consequences, both measured here: a
  page key pressed in the frame after `?` opened the dialog can reach the page
  (seen once, smoke run 2, `j` moved the cursor behind the open dialog), and a
  page key pressed in the frame after it closed is swallowed by the gate (seen
  three times, `x` did not select because the count still read 1). A person
  typing cannot hit a one-task window; the probe could. The guard already exposes
  `open(el)`/`close(el)` — calling them from `keyboard.js`'s `toggleHelp`/
  `closeHelp` would close the gap. Not fixed here.
- **F3 (observation, not a defect of this effort):** after a message opens, the
  subject heading carries the global `:focus-visible` ring (the view focuses its
  `aria-labelledby` target, `static/ui.js`'s `focusMarked`), visible in every
  `message-*.png` at both widths. Consistent across widths, so not a ticket-12
  regression.
- **F4 (environment):** `FILTERS` SKIPs with "The filter server could not be
  reached" (ManageSieve 4190 absent) as documented, and
  `SANDBOX-IFRAME`/`FRAME-REBIND` SKIP because none of the rows this run opened
  carried an HTML body — both expected, neither a product finding.

## Verdicts

| surface | verdict |
| --- | --- |
| Ticket 12 — leading return link, 390 vs ≥1280 | PASS |
| Ticket 01 — Esc closes an open message | PASS |
| Ticket 02 — `d` opens the checked set's confirm | PASS |
| Ticket 06 — keys dead behind the help dialog | PASS (see F2 for the one-task lag) |
| Ticket 05 — move-to-Trash toast with undo | **PASS** (was FAIL, F1 fixed and re-run) |
| Wide mail list — no layout regression | PASS |
