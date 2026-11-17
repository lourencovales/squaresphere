# 07: Phase-2 fixes from the browser-smoke visual pass

**Status:** open
**Type:** task
**Blocked by:** 05

Findings from `.scratch/webmail-v1.9/browser-smoke-phase1.md` that are real
defects (F2/F3 were stale-app artifacts resolved by running the current tree;
F8/F9/F11 are phase-2 verification gaps handled by the final pass, not here).

## Fixes

1. **F1 (HIGH) — phone list row starves the subject.** At 390px the subject
   truncates to ~3 characters with dead space before the right-aligned date,
   and the snippet never shows. Diagnose with a real probe (chromedp, computed
   grid track sizes), then fix the ≤48rem track arithmetic (sender lane,
   glyph slots, time width) so the subject is the widest thing in the row;
   add a phone-width CSS/render test pinning the outcome. Evidence:
   `/tmp/v19-shots/list-phone-dark.png`, `crop-phone-rows.png`.
2. **F7 (LOW) — reader meta line tail.** The two sender actions (`From this
   sender`, `Add to contacts`) run on unseparated after the date; join them
   into the interpunct rhythm (or a separated group) and humanize the date to
   the list's relative format. Evidence: `reader-desktop-dark.png`.
3. **F3 — smoke probe drift.** `cmd/smoke`'s SEARCH check counts rows with a
   selector that predates v1.9 markup; update the probe so the gate passes
   against the current tree (probe code, not product code).
4. **F4/F5/F6 — re-verify on the current binary.** HISTORY (intermittent
   click-to-open), KEYBOARD (accessible-name check), HTMX-SEMANTICS (Delete
   POST) all failed on the stale binary or with drifted selectors; re-run and
   only fix what still fails.

## Acceptance

- `go run ./cmd/smoke` exits 0 on the current tree (all implemented checks
  PASS/SKIP), `cmd/diag` reports no FAIL.
- A phone-width screenshot shows the subject lane dominant, no dead-space
  truncation, snippet visible where one exists.
- The reader meta line reads as one separated line.
- Existing tests stay green; new tests pin the phone row and the probe checks.
