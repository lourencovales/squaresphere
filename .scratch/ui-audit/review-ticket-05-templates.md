All evidence gathered. Here is the review artifact.

---

# Ticket 05 review — Angle A: template markup, tests, accessibility

Artefact reviewed: working tree at `f1c5ac0` + uncommitted changes (`watchdog_diff` on `templates/`, `internal/server/`; `static/app.css` read only as cross-reference for Angle B).
Contract: `.scratch/webmail-v1.10/issues/05-row-legibility-phone.md`; implementer's account: `.scratch/ui-audit/ticket-05-pass.md`; ADR: `docs/adr/0018-design-language-evolution.md` §1 (glyph slots).

## Verdict table

| # | Check | Verdict |
|---|---|---|
| 1 | `display: contents` on `span.message-glyphs` — a11y cost | PASS |
| 2 | Sender `title` recoverable on touch | **FAIL** |
| 3 | Row separator + unread state survives greyscale | PASS |
| 4 | `display: contents` preserves the pinned desktop grid | PASS |
| 5 | Ragged subject column at 390px | PASS (real, but per-contract and recorded) |
| 6 | New assertions fail on revert; 88px case; `≥120`/`≥150` pins | PASS (with noted hole) |
| 7 | Co-edits: weakened vs extended | PASS |
| 8 | Stale references to the two-slot markup | PASS |

## Check detail

**1. `display: contents` — what the template gives the glyphs (PASS).**
`templates/partials/message-list.html:43` wraps the glyphs in `<span class="message-glyphs">`, and each glyph child carries `role="img" aria-label="Flagged" title="Flagged"` / `aria-label="Has attachment"`. The wrapper itself has no role, no name, no `tabindex`. `static/app.css:736-738` gives the wrapper `display: contents` on the wide grid (below 48rem it becomes `display: flex`, line 2040). Per the current CSS Display L3 a11y contract — and as implemented in all evergreen engines since ~2018–2020 — `display: contents` removes the *box*, not the semantics; the glyph children stay in the accessibility tree with their `role="img"` names. The historically buggy pattern was `display: contents` on an element that itself carried semantics; here the names live on the leaves, which is exactly the safe pattern, and ADR-0018 §1's requirement ("each glyph carries the word it replaced as its accessible name") is met on the glyph spans. The glyphs are **meaningful, not decorative, and correctly not `aria-hidden`**. Residual risk is only on very old engines, and even there the loss is the wrapper — which holds nothing.

**2. `title` on the sender vs touch (FAIL — P1).**
The pass report claims recovery "via `title` (hover / long press)". That is factually wrong: native `title` tooltips render on **hover** only. iOS Safari and Android Chrome never surface `title` attributes — long-press on a link opens the share/context sheet, and long-press on a non-interactive `<span class="message-from">` starts text selection; neither shows the title. So the in-row affordance does not exist on the device this ticket is about. What a 390px touch user actually has: the row's link opens the reader, where the full sender is shown, and the link's accessible name already includes it (`<span class="visually-hidden">From {{.From}}: </span>` — SR users get the full sender without any of this). The *pixels* are fine for the audited rows — "Dev Fixture" measures 82px of ink in the 88px (5.5rem) lane, no ellipsis — so no shipped capture contradicts acceptance. But the recorded recovery mechanism is false, and any real-world sender longer than ~11 characters truncates in a 5.5rem lane with zero touch recovery. Smallest fix: correct the claim in the ticket `## Comments` and the pass artifact to "hover only; on touch the recovery is opening the reader", and either record that as the accepted limitation or name a touch-reachable affordance for a future ticket. (Ticket/pass docs — a worker-pass edit, not a code change; the `title` attribute itself is harmless and desktop-useful.)

**3. Row discriminability and unread state (PASS).**
Separator: `static/app.css` inside the `@media (max-width: 48rem)` block — `.message-row + .message-row { border-top: 1px solid var(--border) }` (sibling selector, so no leading rule; base `.message-row` has no border, pinned by `TestAppCSSPhoneRowsAreSeparated`). Measured in the pass: 50 rule lines at modal pitch 44px in both themes, background delta between consecutive rows 0px — the boundary is the hairline, not a tone. Unread is not hue-only: `font-weight` 400→700 on `.message-from` (app.css:690–702) plus a filled 0.5rem disc that read rows do not render at all (template `{{if .Unread}}`; base dot rule has no background, only `.message-row.unread .message-unread-dot` paints `var(--accent)`). Presence/absence and weight survive greyscale; the hue is a bonus, not the signal. Mechanism named and pinned by `TestAppCSSPhoneRowDistinctionsSurviveGreyscale`.

**4. Desktop grid preserved (PASS, and for the right reason).**
Base `.message-row` (app.css:646–648) still declares `var(--glyph-slot) var(--glyph-slot)` and areas `"dot from flag attach subject time"`; the glyph children keep `grid-area: flag/attach` (app.css:720–727) and, with the wrapper dissolved by `display: contents`, they remain grid items of `.message-row` in the same tracks. `TestAppCSSMessageRowIsAFixedOriginGrid` and `TestAppCSSGlyphsAreAttentionInkInReservedSlots` are untouched (`messages_row_css_test.go` is not in the diff) and check the real declarations. Caveat worth stating: those CSS tests are **stylesheet-text** tests and would pass even if the template had regressed — the behavioural proof is the pass's desktop capture: 0 differing pixels in the row region (y205–820, y900–2395) at 1440×900, with identical row anchors (checkbox x78–110, dot x341–353, sender x402, subject x690, time x1335–1365). Together the evidence is sound.

**5. Ragged subject column (PASS — real, but per-contract and recorded).**
Arithmetic from the test's own numbers: bare row subject starts x170; +1 flag ≈ x190 (1rem + 4px gap); both glyphs ≈ x210. So a mixed 50-row list at 390px shows up to a ~40px ragged left edge on the subject column — visible. But this is exactly the trade the ticket's Design section chose ("the template wraps the flag and attachment glyphs in one `.message-glyphs` span whose track is `auto`"), the ADR conflict was resolved as instructed (reservation holds above 48rem, yields below), and the consequence is recorded in the ticket `## Comments` and the pass report rather than hidden. The fixture rows are glyph-free except attachment rows, so the captured list is mostly aligned. No correction owed inside this ticket; belongs on the future-ticket list alongside the selection-column question.

**6. Test quality (PASS with a noted hole).**
Revert detection: reverting the CSS track lists to two `var(--glyph-slot)` tracks fails the template-equality assertion *and* the explicit `--glyph-slot` ban (messages_row_phone_css_test.go:202–205); reverting the template wrapper fails `TestMessageListRowsWrapTheirGlyphsInOneCell` (both-glyphs cell, flag-only cell, cell count = 2, glyph count = 3 against a 3-row store). The `≥120` pin on `[data-bulk]` is a real hard assertion (`minSubject: 120`, `t.Errorf` when `subject < minSubject`, phone test lines ~215–232); `≥150` remains on the plain rule and `≥140` on `.search-results .message-row`. The 88px both-glyph case is deliberately logged via `t.Logf`, not asserted. That is **honest** — the comment and ticket both say it is a recorded limitation, not a covered floor — but it is a hole: a regression pushing the both-glyph lane from 88px to 60px passes green. Worse, 88px is *below* the 96px lane the audit originally complained about, so the ticket's core complaint partially recurs on flag+attachment rows. Noted as P2 below; the pass already routes the selection-column question to a future ticket, and this case belongs with it.

**7. Co-edits (PASS — extended only).**
`messages_internal_test.go` (2 literals), `matches_render_internal_test.go` (4 literals), `messages_row_internal_test.go` (1 literal): every change is the same expectation with `title="…"` added to the `<span class="message-from">` literal. No assertion was removed, loosened, or had its failure message weakened. `TestMessageListRowsRenderFlagAndAttachmentAsGlyphs` is untouched and still passes because it counts glyph spans, which now live inside the wrapper. The superseded phone track-list literals in `messages_row_phone_css_test.go` were replaced with the new design's tracks — documented as co-edited, desktop geometry assertions untouched.

**8. Stale references (PASS).**
Remaining `var(--glyph-slot)` occurrences (`messages_row_css_test.go:19,65`, `mail_layout_css_test.go:274`, `design_language_css_test.go:38`, app.css:647/779) all describe the **wide** grid or the root token, which must keep the reservation — correct, not stale. `messages_row_internal_test.go:81–82` and `messages_internal_test.go:133` reference the glyph spans themselves, which still exist. No test or template still expects the old unwrapped two-slot markup or a `--glyph-slot` phone track. One trivially stale *comment*: `TestMessageListRowsRenderFlagAndAttachmentAsGlyphs`'s doc comment ("the slot is a grid track, so nothing shifts") is now true only above 48rem.

## Findings

1. **P1 — The `title` recovery claim is false on touch.** Location: pass report "Recovery for remaining truncation" and `.scratch/webmail-v1.10/issues/05-row-legibility-phone.md` `## Comments`; attribute at `templates/partials/message-list.html:43`. `title` is hover-only; phones do not surface it (no hover; long-press = context sheet on links, text selection on this span). A 390px touch user cannot recover a truncated sender in-row. Fix (worker pass): correct both records to "hover only; touch recovery is opening the reader", and either accept that limitation explicitly or open a follow-up for a touch-reachable sender affordance. No template/CSS change is strictly required by the measured fixture rows.
2. **P2 — The both-glyph subject lane (88px) sits below the audited complaint threshold (96px) and is unasserted.** `messages_row_phone_css_test.go` (the `t.Logf`), ticket `## Comments`. Logged honestly, but nothing fails if it regresses further; fold the both-glyph floor (and the selection-column spend) into a future ticket.
3. **P2 — Ragged subject origin across glyph sets at 390px (~170 / ~190 / ~210px).** Per-contract (ticket Design chose the `auto` track; ADR consequence recorded). List it on the future-ticket backlog; no correction in this ticket.
4. **P2 (trivial) — Stale doc comment** on `TestMessageListRowsRenderFlagAndAttachmentAsGlyphs` (`internal/server/messages_row_internal_test.go:69`): "the slot is a grid track, so nothing shifts" now holds only above 48rem.

## Verdict

**CHANGES REQUESTED** — one P1, and it is a record-level correction: the pass and ticket claim a touch affordance (`title` via "hover / long press") that does not exist on phones. Fix the two documents (and note the touch limitation or a follow-up); no code change is required by the evidence. Everything else — `display: contents` a11y, separators, greyscale-safe unread state, desktop grid preservation, test quality, co-edits, no stale references — passes.

---

## Review
- Correct: all 8 checks verified from source; 7 PASS (see artifact).
- Finding: P1 — `title`-on-touch claim false; correct ticket `## Comments` + pass report (hover-only; touch recovery = reader). P2 ×3 in artifact.
- Merge verdict: CHANGES REQUESTED (record-level fix only).