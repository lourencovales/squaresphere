## Review summary
- **Verdict: APPROVED** — the reader-capture fix is approved; implementer may set `**Status:** resolved`.
- Checks: 6 PASS (root cause, timeout intact, test honest, module boundary, PNGs+MANIFEST, fixture trap recorded), 1 NOT VERIFIED (live run — no command-execution tool available in this session; runtime persists artifact).
- Independent test (`WEBMAIL_SMOKE_BASE=… go test -run TestCaptureComposeReply ./cmd/shots`): NOT VERIFIED, exit/duration unknown — supervisor should run it (expect exit 0, ~3s).
- `**Status:**` change to make: replace `**Status:** open` with `**Status:** resolved`.
- Artifact: `/home/claude/webmail/.scratch/ui-audit/review-ticket-12.md`

---

# Review — ticket 12: Reader baseline tooling

Scope: `tools/browser-smoke/**` only (watchdog_diff vs reviewer-launch HEAD 50f68565e1d5). App paths (01) not reviewed and not commented on.

## Criterion-by-criterion verdicts

| # | Check | Verdict | Evidence |
|---|---|---|---|
| 1 | Root cause coherent with the fix | **PASS** | `cmd/shots/main.go` diff replaces `WaitVisible(.message-link)` → `Click` with `openReaderStep()`, which dispatches the click **from inside the page** on the anchor itself (`link.click()` on `clickReaderJS`). That directly targets the described mechanism (box-model coordinates landing 1px left / 2px above a tight inline anchor, hitting `SPAN.message-subject`). It is not a coordinate retry or a generic timeout bump; the trigger is changed. Bounded extras (≤3 clicks, 6s per wait, 20s internal deadline, state-naming errors) aid diagnosis without masking. Retained `WaitVisible(.message-reply)` after the step is belt-and-braces, not the fix. |
| 2 | Per-capture timeout / exit semantics not weakened | **PASS** | `capture()` still has `context.WithTimeout(ctx, 60*time.Second)` (unchanged region, ~main.go:248 — outside all diff hunks). Exit 2 (config, `loadDevEnv`/mkdir/index write), exit 4 (watchdog `overallTime`) untouched. Exit 3 still means capture failure; per the ticket's own design bullet it is now raised **after** all images are attempted (main.go:170-178), which is the required behaviour, not a relaxation. |
| 3 | New test is honest | **PASS** | `cmd/shots/capture_test.go` calls the production `capture()` with the real `page{name:"compose-reply", path:"/mail", reply:true}` — no reimplementation. Skips via `t.Skip` when `appBaseEnv` unset (a skip is visible, not a silent pass). Failure modes caught: `capture` error → `t.Fatalf`; `os.Stat` error → fatal; `st.Size() == 0` → `t.Fatal("capture wrote an empty PNG")`. Credentials come from `dev.env`, never printed. |
| 4 | Module boundary | **PASS** (by inspection) | watchdog_diff: `git diff` on root `go.mod`/`go.sum` is empty (no working-tree change). Root `go.mod` contains no `chromedp` (grep: no match). Nested `tools/browser-smoke/go.mod` already required `chromedp v0.21.0` and is itself unchanged in the diff. Only `README.md`, `cmd/shots/main.go` (+~120/−5) and new `capture_test.go` changed under the nested module. `go list -m all \| grep -c chromedp` could not be executed (no shell tool this session); inspection above substitutes. |
| 5 | Cheapest independent live re-verification | **NOT VERIFIED** | This session has no command-execution tool (only file read/grep/find/ls and watchdog_diff); I could neither probe `:8081` nor run the Go test. Supervisor should run: `cd tools/browser-smoke && WEBMAIL_SMOKE_BASE=http://127.0.0.1:8081 go test -run TestCaptureComposeReply ./cmd/shots` (expect exit 0, ~2.8-3s per the log). Not substituted. |
| 6 | Reader PNGs + honest MANIFEST note | **PASS** | Both files exist in `.scratch/ui-audit/phase0-shots/`; `compose-reply-1440x900-light.png` was read back as a valid, fully rendered PNG showing the reader with the reply form open (From/To/Subject/Message, `Re: Fixture message 049`). `MANIFEST.md:161` gains `## Reader capture restored`, which states exactly what is covered (desktop+phone light, reply form open) and what is still absent: 4K/dark reader, clean reader without reply form, thread view, hover/focus/disabled action-row states, dialogs, loading, empty mailbox. Honest. |
| 7 | Fixture trap recorded for ticket 11 | **PASS** (with note) | Recorded in ticket 12's `## Comments`, heading `### 2026-11-19 — fixture trap found while verifying (for ticket 11)`: root `go test ./...` runs `tests/integration` which resets `test1`'s INBOX; re-seed before capturing. See Finding F2 — ticket 11's own file should also carry a one-liner. |

Ticket-acceptance coverage (for the record): the compose-reply run / 3× repeat / multi-page-run / build-vet-test criteria are supported by the diff + the implementer's command log; the **band-viewport decision** (`docs/dev-environment.md` + README) is **still open** — the implementer honestly deferred it as a product decision above this worker (README and `viewports` untouched by the diff, consistent with that). It is outside this review's checklist and partly outside the change's boundary; it must be tracked to closure (Finding F3).

## Findings

- **F1 — P2:** Untracked build artifact `tools/browser-smoke/shots` (ELF binary) sits in the working tree. Smallest fix: delete it (or add a nested `.gitignore` entry for built binaries).
- **F2 — P2:** Ticket 11's file does not itself note the fixture trap; the record lives only in ticket 12's Comments. When ticket 11 is picked up, add one line to its Design/CI bullet: "Root `go test ./...` (tests/integration) resets `test1`'s INBOX — any capture run after a full suite must re-seed via `scripts/seed-mail.sh test1` (see ticket 12, 2026-11-19)."
- **F3 — P1 (pre-existing, not caused by this diff):** Band-viewport acceptance criterion unmet (`viewports` still four entries, band PNGs absent from baseline, no decision recorded in `docs/dev-environment.md`/README). Requires a supervisor decision + docs edit outside this change. Reviewer's note: this should not silently vanish — split it to its own ticket or decide it before phase close.

## Verdict

**APPROVED** — the change under review (root-cause fix, honest test, run-continuation, README gotcha) meets every criterion in this brief; nothing blocks merge of `tools/browser-smoke/**`.

The implementer may set the status line in `.scratch/webmail-v1.10/issues/12-reader-baseline-tooling.md` to:

`**Status:** resolved`

with the band-viewport item (F3) explicitly carried to a separate ticket or supervisor decision, and F1/F2 addressed in passing. The reviewer resolves the status; the implementer makes the one-line edit.