# 07: Phase-2 fixes from the browser-smoke visual pass

**Status:** resolved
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

## Comments (supervisor diagnosis, phase 2)

- The worker (tdd, worktree) landed F1 (phone tracks: the minmax growth
  limit was expanding the sender's 8rem ceiling out of the subject's lane;
  now minmax(0, 4.5rem), measured 390px: sender 80 / subject 140 / time 72),
  F7 (sender actions joined with interpuncts; the date deliberately keeps the
  full timestamp — the list already gives relative ages), and F3 (the smoke
  SEARCH selector now counts the v1.9 grid rows) — patch applied to main,
  ./internal/... green. It timed out mid-gate before writing this record.
- Gate triage on a single fresh instance of the current tree:
  - REAL: **HISTORY fails on v1.9, passes on v1.8** (same probe, v1.8
    worktree at 410a14d): clicking `.message-link` completes but no message
    view renders within 15s. Keyboard `o` opens the same message instantly,
    and diag's own `.message-link` clicks work. Suspect: ticket 02's row
    markup (the link now carries a visually-hidden "From X: " prefix and
    lives inside the overflow-hidden subject cell) changes the element's
    box model so chromedp's node-centered click lands off-target — needs a
    real browser diagnosis.
  - PROBE DRIFT (not product): KEYBOARD fails only because ticket 02's row
    link accessible name gained the "From X: " prefix — the check compares
    the opened message's subject against the row's full name. Fix the probe
    to compare against the subject (or strip the visually-hidden prefix).
  - PROBE DRIFT: SEARCH's "matched nothing" reproduces on v1.8 with the
    updated selector (v1.8 renders the old table markup); server-side the
    v1.9 search returns 50 rows with 100 accent marks for the same query.
  - Environment lesson (recorded for posterity): two app instances syncing
    the same account against the shared dev Postgres corrupt the INBOX
    cache state (the singleflight is per-process; interleaved wipe+fill
    leaves exists=50 with 0 rows). Always ensure exactly one dev app runs.
    Recovery: delete the INBOX mailbox_index row + envelope rows, then hit
    /mail/updates once.

## Resolution

- F1/F7/F3 landed (worker subagent, two bounded runs; the phone-track
  minmax root cause, the meta-line interpuncts, the smoke SEARCH selector).
  The worker's runs timed out twice on gate execution; the supervisor
  completed the diagnosis and the gate on a single fresh instance.
- **HISTORY's root cause (measured, not guessed):** the probe, not the
  product. Ticket 02's row link carries a visually-hidden "From X: " prefix
  whose 1x1 box is the link's *first* content quad — chromedp.Click clicks
  quad[0]'s centre, which hit-tests the subject cell OUTSIDE the link
  (measured at 1280x900, Sent folder: quad[0] centre (640.5, 188.8) →
  SPAN.message-subject; the link rect's centre (749.4, 199.8) → the anchor
  itself, and clicking there opens the message: URL pushed, view rendered).
  The first fix (text-node range centre) was also unreliable — an ellipsized
  row's text quad extends past the clipped cell. Final fix: aim at the link
  rect's centre, verified by an elementFromPoint hit-test inside the link,
  measured and clicked in one CDP action. The 1x1-hidden-prefix-inside-the-
  link pattern is accepted in the product (standard sr-only technique);
  recorded here because any content-quad-based automation hits it.
- **SEARCH/KEYBOARD/SANDBOX/REALTIME/MESSAGE-ACTIONS: PASS.** The earlier
  failures were, in order: a stale app binary (the phase-1 worker's instance
  predating ticket 06), a corrupted dev-cache state (two app instances
  syncing the same account — singleflight is per-process; recovery recipe
  above), and the two probe issues above. No product regression remains.
- **Final gate:** `go run ./cmd/smoke` exits 0 — all implemented checks
  PASS except the documented FRAME-REBIND SKIP; `go build ./...`,
  `go vet ./...`, `go test ./internal/...` green (22 packages). The
  throwaway measurement probes (boxprobe, minprobe) were removed.
- Open for the visual pass: phone search screenshot, quote-depth fixture,
  read/flagged rows, mode-bar back/forward sync (ticket 05's deferred P2).

- Independent review (reviewer subagent, fresh context): **APPROVED** —
  criteria 1–3 PASS on code evidence (click-point fix, phone tracks, meta
  line); the gate and build/vet/test were run by the supervisor (smoke exit
  0, 22 packages ok). The judgment call was endorsed: moving the sr-only
  prefix outside the link would strip the sender from the accessible name —
  a real a11y regression — so the product markup stays and the probe aims
  where a person clicks. Two P2 comment-drift items (CSS said 5rem where the
  rule says 4.5rem; smoke's stale "text point" wording) fixed in the
  "review follow-ups" commit. Ticket resolved.
