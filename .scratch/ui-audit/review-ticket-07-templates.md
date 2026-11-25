## Review — Ticket 07, Angle A (templates, tests, a11y, capture provenance)

Evidence base: working-tree delta vs HEAD `a2357054ab9e` (watchdog_diff — matches the pass's "tree left uncommitted"; I have no shell, so `git diff a235705` itself was not run; the delta footprint is compose.html +6, app.css +49/−6, three test files, nothing else). All paths verified by reading.

| Check | Verdict |
| --- | --- |
| 1. Input kept native | **PASS** |
| 2. Provenance of the two captures | **PASS (documented)** |
| 3. Back link = pinned markup | **PASS** |
| 4. Reserved tracks | **PASS (one unverified claim, Finding 1)** |
| 5. File-control accessibility | **PASS** |
| 6. Test quality | **PASS** |
| 7. Skipped items genuinely DONE | **PASS** |

- **1** `templates/partials/compose.html:62` renders a real `<input class="compose-file-control" … type="file" multiple data-compose-files>`; no `opacity: 0` exists anywhere in app.css (only 0.6/0.85), no hidden-input/label proxy; the browser renders the filename natively.
- **2** Mechanism is documented, not a claim: pass "NOT MEASURED" and the ticket Comments both state the state pair is the served `/compose` HTML with `class="htmx-request"` added to the form and one `<p class="saved">Draft saved.</p>` in `#compose-status` — real CSS, fabricated trigger, stated. Tree is clean: no `htmx-request`/forced class in templates; the internal/server delta touches only test files; `static/compose.js` unchanged; both PNGs exist in `ticket-07-shots/`.
- **3** `compose.html:7` is byte-identical to `sectionBackLink` (`section_back_nav_internal_test.go:17`); first child, before `<h2 id="compose-title">`; `TestComposeCarriesTheSharedBackLink` pins count==1 and order; reply renders the same define (`reply.go:85`), so both entry points exit.
- **4** `app.css:3163` `#compose-status{min-height:var(--control-height);margin:0}`, `:3156` `#compose-uploading` same height; 06's idiom `visibility:hidden` → `visible` (`:1394/:1400`), no `display:none`; `visibility:hidden` removes text from the a11y tree; slot present in idle render.
- **5** `<label for="compose-attachments">` intact; sheet-wide `:focus-visible` ring (`:163`) draws on the input's own box, unaffected by the pseudo's border removal; control rule (`:3110-3118`) sets no `outline:none`.
- **6** `TestAppCSSComposeFileControlIsAControl` is **new** (added, not tightened — it did not exist at a235705) and asserts the chip declares `border: 0`, `background: none`, plus `padding: 0`, `color: var(--text)`, and both 48rem rules — the double-frame stopper is present. Only other edit: `TestAppCSSComposeRhythmFromTheLadder` swapped the stale chip pin `padding: var(--space-1) var(--space-3)` → `margin-right: var(--space-2)` (ticket-permitted co-edit, named in the diff). No assertion weakened or removed.
- **7** `class="compose panel"` (`compose.html:2`), all rows `.field`/`.field--wide` (`page_shell_field_internal_test.go:50-53`), buttons plain `.btn-primary`/`.btn-secondary` taking `button:disabled` (`app.css:2983`) and `.btn-primary:disabled` (`:3301`) — skip was correct, not convenient.

### Findings
1. **P2 — "the footer does not move" is unverified and likely false as built.** `#compose-status`'s painted `<p class="saved">/​<p class="error">` has no margin-pin and there is no `.saved`/compose `.error` rule anywhere in app.css, so the paragraph's default 1em margins sit outside the reserved 36px track; the measured Δ 0px covered only the actions row (above the slot), never the footer the ticket Design also names. Smallest fix: add `#compose-status p { margin: 0 }` and extend `TestAppCSSComposeReservesTheStatusTrack`, then re-measure footer y in the state pair. (Paragraph colouring itself is Reviewer B's file.)
2. **P2 — the compose placement override is unpinned.** `.compose > .section-back { display:inline-block; margin-bottom: var(--space-2) }` (`app.css:3054-3057`) has no CSS test, unlike `.section-back`/`.calendar > .section-back` in `section_back_nav_css_test.go`. One assertion there would pin it.
3. Note — acceptance criterion read literally (actions-row Δ 0px, state PNG recorded in Comments) is met; Finding 1 is the residual gap to the Design sentence, not to the Acceptance list.

### Verdict
**APPROVED** (with the two P2s recommended before ticket close; the acceptance criteria as written are satisfied and the input stayed native with the filename rendering natively).

Artifact path: `/home/claude/webmail/.scratch/ui-audit/review-ticket-07-templates.md`