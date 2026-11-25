# F1 — stop mirroring the smoke check count (2026-11-19)

Finding: `.scratch/webmail-v1.10/review-fixture-docs.md` F1 — `docs/dev-environment.md` quoted
`18 PASS / 1 SKIP` and a "What it checks" list that had rotted, while
`tools/browser-smoke/README.md` said `21 PASS / 1 SKIP` and documented the newer checks.

Fix chosen: delete the duplicate, do not re-sync it. The count was never produced by
the tool anyway — `cmd/smoke` prints a per-check `PASS`/`FAIL`/`SKIP` table
(`tools/browser-smoke/cmd/smoke/main.go:3072–3087`, `printSummary`) and exits non-zero on
any `FAIL` (`main.go:233–237`); the "18/21 PASS" figure is a hand tally of that table, so
copying it into a second document re-creates the same rot.

## Changes

`docs/dev-environment.md`
- `:210` — the run block no longer quotes a total: `go run ./cmd/smoke   # the pass/fail
  gate; the README says what to expect`.
- `### What it checks` (`:214–226`) — replaced the mirrored enumeration of both `cmd/smoke`
  and `cmd/diag` with a pointer: `tools/browser-smoke/README.md#commands` is the single
  source for what each command checks and the results to expect; the count depends on the
  environment (`SKIP`s are expected), so the README's figure is a reference run, not a
  constant; `cmd/smoke` is the gate, `cmd/diag` reports findings (non-zero exit only on an
  unexpected CDP/browser/driver error).
- `:228–230` — dated supersession note appended, so the deletion is on the record rather
  than a silent rewrite.

`tools/browser-smoke/README.md`
- Its check list stays the authority and was **not** re-centralised. Only the information
  that lived *exclusively* in the deleted `dev-environment.md` list was moved in, as three
  short clauses in the existing `cmd/smoke` bullet:
  - "the app CSP engine" → "(an inline script is actually blocked)" (CSP check evidence);
  - "the `/mail/updates` long poll" → "(asserted to be held open)";
  - "login failure, CSRF failure" → "(the 4xx fragment swaps in place)" / "(a rendered error
    fragment, not plain text)".
  Everything else in the deleted list (login, sandboxed opaque-origin iframe, realtime OOB
  with expunge-for-idempotency, search, `j`/`k`/`?`, message action row, filters, CalDAV
  create/delete, contacts, compose upload, SW control, offline reload) was already carried
  by the README (`:19–33`, `:74–105`) or by its gotchas, so nothing was lost.

## Verification

No live smoke run was performed (no `chromedp`, no capture, no `cmd/smoke` execution), so
this change makes **no claim** about the current PASS total; it removes the claim instead.

Statements left in `docs/dev-environment.md` about the smoke run, and where each was checked:

| Statement | Checked against |
| --- | --- |
| `cmd/smoke` is the pass/fail gate, non-zero exit on `FAIL` | `cmd/smoke/main.go:11–13` (doc comment), `:231–237` (`printSummary()` then `os.Exit(1)` on any `FAIL`) |
| `cmd/diag` reports findings; non-zero exit only on an unexpected CDP/browser/driver error | `cmd/diag/main.go:1297–1325` (`printSummary` prints `FAIL` root-cause hypotheses), `:160–167` (`os.Exit(1)` only when the `unexpected` counter is non-zero) |
| a `SKIP` is expected wherever a dependency is absent | `cmd/smoke/main.go:489–506` (`FRAME-REBIND` skips on opaque origin / unreadable frame), `:987–988`, `:1042–1043` (IMAP settings missing), `:690` (SMTP settings missing); README gotchas `:111–122` |
| `FRAME-REBIND` is expected to `SKIP` (kept gotcha) | `cmd/smoke/main.go:489,498,506` |
| the binary path / `NoSandbox`/`DisableGPU`/`--headless=false` facts (untouched) | `cmd/smoke/main.go:45–53`, `:104–111` |

Duplication evidence (run from the repo root):

```
$ grep -rn '18 PASS\|21 PASS' docs/ tools/
docs/release-notes-v0.6.md:53:  run is **18 PASS / 1 SKIP** ...        (historical record, left)
docs/release-notes-v0.6.md:61:- Browser harness: 18 PASS / 1 SKIP ...   (historical record, left)
docs/release-notes-v0.7.md:77:  ... scored **18 PASS / 1 SKIP** ...     (historical record, left)
docs/release-notes-v0.8.md:104:  live run is **18 PASS / 2 SKIP, exit 0**  (historical record, left)
tools/browser-smoke/README.md:73:go run ./cmd/smoke   # expect 21 PASS / 1 SKIP (FRAME-REBIND) ...
```

Only the tool's own README now states a current figure; `docs/release-notes-vX.Y.md` are
versioned, dated records of past runs and are intentionally untouched. Nothing in `docs/`
quotes a current smoke total any more.

```
$ grep -rn 'CALENDAR-VIEWS\|CALENDAR-GRID\|ALARMS\|IMIP\|COMPOSE-SEND' docs/dev-environment.md
(no matches)
$ grep -n 'PASS' docs/dev-environment.md
211:go run ./cmd/diag    # all PASS
219:list rots the moment a check is added. How many rows `PASS` depends on the
228:`PASS`/`SKIP` total. Both rotted — the tool gained the calendar views and grid,
```

The check names survive only inside the dated supersession note (`:228–230`), which says
what the tool *gained*, not what it checks now. The remaining `# all PASS` on the `cmd/diag`
line is `cmd/diag`'s expected result (README `:71` says the same), not a count.

`git diff --stat` at commit time was confined to the two files below plus
`scripts/reset-mail.sh`, which a different lane modified concurrently and which was
**not** staged.

## Note for the reviewer (not fixed here)

`docs/dev-environment.md:238` (and the identical `README.md:119–121`) says the ManageSieve
write path "`SKIP`s"; the row is actually `FILTERS` **PASS** carrying a `CRUD SKIP: ...`
note (`cmd/smoke/main.go:2064–2074`), so no separate `SKIP` row appears. That is a
pre-existing wording imprecision in both documents, outside F1's scope, left for a
separate decision.
