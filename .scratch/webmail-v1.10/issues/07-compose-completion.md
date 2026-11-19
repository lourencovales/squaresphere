# 07: Compose surface completion

**Status:** resolved
**Type:** task
**Blocked by:** 01, 02

Compose is the one surface with no exit and the one surface whose widget does
not look like one. At 390px it opens with no "Back to mail" link — settings,
filters and calendar all have one — and offers only "Save draft" and "Send", so
the only escape is browser-back
([`../../ui-audit/visual-phone.md`](../../ui-audit/visual-phone.md) "Not in the
list" item 5). Its attachment row is a browser-native file input, 35px tall with
a 22px inner "Choose Files" button inside the input's own border at phone width
(same source, item 6; the desktop rendering is measured as a double box with a
different font weight from every other control,
[`../../ui-audit/visual-desktop.md`](../../ui-audit/visual-desktop.md)
"Not in the list" item 4). And feedback has no reserved track: the uploading
line and the status block are inserted between the form and the footer, so the
page moves when a request starts or finishes.

01 and 02 already give compose its panel chrome and its one field primitive;
this ticket keeps only what is compose-specific. It touches the reader
(`compose-reply`) but may not be accepted from a reader screenshot — that view is
not in the baseline ([`../spec.md`](../spec.md) "Scope decisions").

## Design

- **One exit, the shared one.** `#compose` gains
  `<a class="section-back" href="/mail" hx-get="/mail" hx-target="#main"
  hx-swap="innerHTML" hx-push-url="true">Back to mail</a>` as its first child,
  above the `h2`, using 01's `.section-back` placement rule. The link targets
  `#main` rather than `#mail-pane` so it works on the whole-page render, which
  has no pane; the htmx fallback documented in the `compose-sent` comment
  applies to the sent section only and is not needed here.
- **The attachment control is a control.** `.compose-file-control` keeps its
  token paint and takes `min-height: var(--control-height-touch)` inside the
  48rem query, and `::file-selector-button` takes
  `min-height: calc(var(--control-height-touch) - 2 * var(--space-1))` with
  `border-color: var(--border-control)` on both the input and the inner button,
  so the box is 44px, the inner button is not a second frame, and the text sits
  on the same baseline as the text fields above it. No new colour token: the
  existing `--surface-muted`/`--border-control`/`--control-bg` pairs are already
  in `TestAppCSSTokenContrast`'s role table.
- **Two reserved tracks.** `#compose-status` takes
  `min-height: var(--control-height)` and `margin: 0`, and compose's uploading
  line reserves the same height, so the actions row and the footer do not move
  when a status appears or clears. The generic indicator toggle
  (`visibility` instead of `display`) belongs to 06 and is not restated here;
  this ticket adds only the reserved heights.
- Compose's one-measure budget is fixed by `composeMeasureDecls`: the section may
  state exactly one `max-width` (`--measure-form` on `.compose`), so none of the
  rules above may add a second measure.

## Acceptance

- Template test (in `internal/server/compose_internal_test.go`, alongside
  `TestComposeTemplateKeepsTheMeasuredSection`): the `compose` define block
  contains `class="section-back"` and the link appears before `<h2
  id="compose-title"`; it also contains `class="section-back"` inside the
  `compose-reply` render (the same partial path), so both entry points exit.
- `internal/server/compose_css_test.go`: `TestAppCSSComposeFileControlIsAControl`
  asserts `cssRule(t, css, ".compose-file-control")` still carries the three
  token declarations the existing test pins, and that
  `phoneRule(t, css, ".compose-file-control")` contains
  `min-height: var(--control-height-touch)`; and that
  `.compose-file-control::file-selector-button` contains the computed inner
  height. `TestAppCSSStylesComposeSurface` and
  `TestAppCSSComposeRhythmFromTheLadder` pass unchanged or are co-edited in the
  same change with the new declarations named in the diff.
- `TestAppCSSComposeSitsOnTheFormMeasure` passes unchanged: the section still
  states exactly one measure (`composeMeasureDecls(section) == 1`).
- Same file: `TestAppCSSComposeReservesTheStatusTrack` asserts
  `cssRule(t, css, "#compose-status")` contains `min-height: var(--control-height)`
  and that the uploading rule states a `min-height`.
- Rendered: re-capture `compose-390x844-light.png` and read it — the new
  "Back to mail" link is the first ink on the page, the attachment row is 44px
  tall with a single border, and its inner button's ink height is ≥ 36px.
  Re-capture `compose-1440x900-light.png` — the attachment row is no longer a
  double box (one border, one control fill).
- Rendered: a forced upload in progress at 1440×900 (`compose-1440x900-*-state.png`,
  recorded in `## Comments`) leaves "Save draft"/"Send" at the same y as the
  idle capture (difference 0px). No baseline shows this state; that is stated.
- `go build ./...`, `go vet ./...`, `go test ./...` green.

## Files likely touched

`templates/partials/compose.html`, `static/app.css`,
`internal/server/compose_css_test.go`, `internal/server/compose_internal_test.go`.

## Comments

- No passes yet.

### Pass 1 (worker, `a235705` + uncommitted) — full evidence in `../../ui-audit/ticket-07-pass.md`

**Triage of what 01/02/06 already delivered** (only the remainder was built):
`.panel` on compose — **DONE**, `compose.html:2` carries `class="compose panel"`.
One `.field` placement — **DONE**, every compose row is `.field`/`.field--wide`,
one label-above-control rule at `app.css:263-281`; no 128px label column.
06's `:disabled` and boxed hover — **DONE**, compose's buttons are plain
`.btn-primary`/`.btn-secondary` and take `button:disabled` (`app.css:2983`) and
`.btn-primary:disabled,…` (`:3258`) as-is. Not redone.

**Built (the genuine remainder):**

1. **Exit.** `<a class="section-back" href="/mail" hx-get="/mail"
   hx-target="#main" hx-swap="innerHTML" hx-push-url="true">Back to mail</a>` is
   `#compose`'s first child, above the `h2`, byte-identical to the pinned
   `sectionBackLink` in `section_back_nav_internal_test.go`. Placement:
   `.compose > .section-back { display: inline-block; margin-bottom:
   var(--space-2) }` (compose is normal flow, so the base `grid-column` rule is
   inert — the `.calendar > .section-back` treatment). Red probe:
   `TestComposeCarriesTheSharedBackLink` failed "0 back links" before the edit.
2. **Attachment control — deviation from this ticket's Design, recorded here as
   approved.** The Design assumed the double frame was a sizing problem. It is
   not: measured on `a235705`, the input is already token-painted and the inner
   button already styled, and the frame is the `::file-selector-button`'s *own*
   1px border (input border x=493, chip box x=498…619, i.e. two frames).
   Sizing cannot remove it, so the frame is removed where it is drawn: the inner
   button declares `border: 0; background: none; padding: 0`, keeps
   `margin-right: var(--space-2)` and takes `color: var(--text)` — body ink, not
   the accent, because the accent on this field's `--surface-muted` fill measures
   4.15:1 in the light palette, under AA for body-sized text. The native control
   stays, so the browser keeps rendering "No file chosen" and then the chosen
   filename with no JavaScript; the control takes `min-height:
   var(--control-height)` so it is the same height as the fields above it, and
   inside the 48rem query `min-height: var(--control-height-touch)` with the
   inner button at `calc(var(--control-height-touch) - 2 * var(--space-1))`.
   **A11y:** nothing is hidden — the input keeps its `<label
   for="compose-attachments">Attachments</label>`, stays focusable and clickable
   across the whole box, and keeps the sheet-wide `:focus-visible` ring;
   `compose.js` and the upload indicator are untouched. Red probe:
   `TestAppCSSComposeFileControlIsAControl` failed on the chip's border, fill,
   padding, colour and on the missing 48rem rules.
3. **Status tracks.** `#compose-uploading { min-height: var(--control-height) }`
   and `#compose-status { min-height: var(--control-height); margin: 0 }` — 06's
   reserved-slot idiom (`visibility` + `min-height`, never `display: none`), with
   ids because `.compose-uploading`'s colour rule is shared with
   `.message-loading`. Red probe:
   `TestAppCSSComposeReservesTheStatusTrack` failed "no \"#compose-status\" rule".
   `#compose-draft` needed nothing: it is swapped whole and sits above the form.

**Measured** (built from this tree, served on `:8082`, `/tmp/shots-bin`, 390 and
1440, both themes; seeds `scripts/seed-mail.sh test1`, IMAP MESSAGES 50 before
capture; images in `../../ui-audit/ticket-07-shots/`):
attachment control at 1440 light — 37px before (borders y 933/969, vertical
borders x 493, **498, 619**, 946 = two frames) → **36px** after (y 963/998,
vertical borders only x 493, 946 = **one** frame), the same height as the Subject
input (y 362/397); dark theme the same, x 493/946 only. At 390 the control went
37px (y 950/986) → **46px** (y 981/1026) with one frame and the inner button
filling the interior. The 390 box is 46px rather than 44 because the chip's
`calc(44 − 2·4)` = 36px rides on the input's 8px padding and 2px borders; ≥ the
44px touch floor, formula kept verbatim.
**Reserved track:** with the uploading line revealed and a status paragraph
painted (`compose-1440x900-uploading-state.png`) the actions row's border rows
sit at y 1066/1105/1140 — **identical** to the idle capture (`compose-1440x900-upload-idle.png`), Δ 0px.

**NOT MEASURED:** the real in-flight request (the harness cannot force one; the
state pair is the served `/compose` HTML with `class="htmx-request"` added to the
form and one `<p class="saved">` inside `#compose-status` — real CSS, fabricated
trigger, stated); hover and focus states.

**Gate:** `go test -count=1 ./internal/server/` → 0; `gofmt -l .` → 0 (no
output); `CGO_ENABLED=0 go build ./...` → 0; `go vet ./...` → 0; `go test
-count=1 ./...` → 0 (incl. `tests/integration`, 50.2s). Immediately after:
`scripts/seed-mail.sh test1` → "appended 50 fixture messages", IMAP SELECT INBOX
→ **MESSAGES 50**.

**Status left `open`** for the reviewer. No commit.

### Pass 2 (worker follow-up) — full evidence in `../../ui-audit/ticket-07-followup.md`

Closing the two review artifacts (`review-ticket-07-css.md` Angle B: CHANGES
REQUESTED; `review-ticket-07-templates.md` Angle A: Finding 1). Status stays
`open` for the reviewer.

1. **P1 — the reserved status track was defeated by paragraph margins.** Angle
   B's Finding 1 and Angle A's Finding 1 are the same defect: htmx
   innerHTML-swaps `<p class="error">`/`<p class="saved">` into
   `#compose-status`, and nothing zeroed those paragraphs' UA margins, so the
   slot's own `margin: 0` could not hold. Landed as
   `#compose-status > * { margin: 0 }` (`static/app.css`, directly under the
   `#compose-status` rule, whose comment now says why the slot's own
   `margin: 0` is insufficient). Checked the other slot: nothing is swapped into
   `#compose-uploading` — it *is* the indicator paragraph, whose ticket-06
   `.htmx-indicator` rule already states `margin: 0`, so it needed no reset (no
   dead rule added for it).
2. **Pin.** New `TestAppCSSComposeReservedSlotsPinTheirChildren`
   (`internal/server/compose_css_test.go`) requires the `#compose-status > *`
   reset to state `margin: 0`, fails any compose-section rule that gives a child
   of `#compose-status`/`#compose-uploading` a margin back, and checks the
   `.htmx-indicator` idiom still zeroes the uploading line's own margin. Red
   probes (CSS reverted / a probe rule added, test run, tree restored):
   without the reset — `app.css has no "#compose-status > *" rule`; with
   `#compose-status > .saved { margin-top/bottom: var(--space-1) }` —
   `"#compose-status > .saved" gives a child of a reserved slot a margin`.
   `TestAppCSSComposeFileControlIsAControl` was not weakened: its `border: 0`,
   `background: none`, `padding: 0`, `color: var(--text)` assertions are
   untouched.
3. **P2 — phone height kept at 46px, comment corrected.** The calc stays
   `calc(var(--control-height-touch) - 2 * var(--space-1))`; the comment now
   states the resolved 46px and why (chip 36px on the input's own 8px padding
   and 2px border) and that the literal 2px was deliberately *not* added.
4. **P2 — stale comment corrected to match the declaration.** The outer comment
   said "accent-coloured action text" while the rule sets `color: var(--text)`;
   the comment now says "body-ink action text", keeping the body-ink declaration
   and the existing palette (the accent measured 4.15:1 on `--surface-muted`,
   under AA). No declaration changed.

**Re-measured, "Save draft"/"Send" y (border-box top, 1440×900 light, real
served `/compose` through a real login):**

| State | Save draft / Send y | `#compose-status` box | Child margins | Document height | Image |
| --- | --- | --- | --- | --- | --- |
| idle | 1083.73 / 1083.73 | top 1119.73, h 36 | — | 1262 | `compose-1440-idle.png` |
| `<p class="saved">` + `htmx-request` | 1083.73 / 1083.73 | top 1119.73, h 36 | 0px / 0px | 1262 | `compose-1440-saved.png` |
| `<p class="error">` + `htmx-request` | 1083.73 / 1083.73 | top 1119.73, h 36 | 0px / 0px | 1262 | `compose-1440-error.png` |

(The PNGs sit outside the repo, `/tmp/t07fix/` and `/tmp/t07prefix/`; this
pass's edit boundary does not include `../../ui-audit/ticket-07-shots/`.)

**Δ = 0.00px on both buttons, and the slot's box and the document height are
identical in all three states.** The trigger is **synthesised**: the real
in-flight htmx request cannot be forced from the harness; the state pair is the
served `/compose` page with `class="htmx-request"` added to the form (which
reveals the existing "Sending…" indicator) and one paragraph injected into
`#compose-status`. Real CSS, real DOM, fabricated trigger. No scaffold is left
in the tree — no forced class in templates, no debug hook, no script change.

**Same probe against the pre-fix build** (identical tree with only the new reset
removed, served on `:8083`): `#compose-status` top 1119.73 → **1134.73** and
document height 1262 → **1277 (+15px)** with the `<p class="saved">`, the button
y unchanged; images `prefix-1440-idle.png` / `prefix-1440-saved.png` /
`prefix-1440-error.png`. So the review's "~68px footprint" estimate is direction
right but the measured shift is 15px, not ~32px — margin collapsing moves one
margin into the slot's parent, not both. The fix removes it entirely. (The
footer is a fixed bottom bar, so its `top` never moves; document height is the
honest measure of the shift.)

**Gate (in the required order):** `go test -count=1 ./internal/server/` → **0**;
`gofmt -l .` → **0** (no output); `CGO_ENABLED=0 go build ./...` → **0**;
`go vet ./...` → **0**; `go test -count=1 ./...` → **0** (incl.
`tests/integration`, 48.9s). Immediately after: `scripts/seed-mail.sh test1` →
"appended 50 fixture messages"; IMAP SELECT INBOX → **MESSAGES 50**.

**NOT MEASURED:** the real in-flight request and real error/saved responses end
to end (only the synthesised state pair above); hover/focus; phone-width
re-measure of the status slot. Angle B's Finding 4 (the `.compose > .section-back`
rule restating the calendar rule instead of extending its selector list) was not
in this pass's scope and is untouched.

### Pass 3 (close-out, 2026-11-19) — resolved

**Triage was the headline, not the code.** Three of the four audit claims in this
ticket's opening paragraph were already **DONE** before this ticket started:
ticket 01's `.panel` on compose's section (`compose.html:2`
`class="compose panel"`), ticket 02's single `.field` placement (one
label-above-control rule, the old 128px label-column split is gone), and ticket
06's `:disabled` and boxed-hover inheritance (compose's buttons are plain
`.btn-primary`/`.btn-secondary`). The real remainder was therefore only three
things: a back link, the attachment control's inner frame, and two reserved
tracks.

**Artifacts and verdicts.**

| Artifact | Scope | Verdict |
| --- | --- | --- |
| `../../ui-audit/review-ticket-07-templates.md` | Angle A: templates, tests, a11y, provenance | **APPROVED**, 7 checks; Finding 1 was the unverified "footer does not move" claim |
| `../../ui-audit/review-ticket-07-css.md` | Angle B: `static/app.css` only | **CHANGES REQUESTED** — 1 P1 (the reserved slot grew on first content) + 2 P2s |
| `../../ui-audit/ticket-07-followup.md` | fix pass against both reviews | all findings addressed, evidence above |
| `../../ui-audit/review-ticket-07-followup.md` | closure check | **APPROVE**, every item **CLOSED**; ticket may be resolved |

**The double frame, and how the fix was actually reached.** This ticket's Design
assumed sizing could remove the second frame (give the inner button a computed
height and the input a border colour, so they read as one box). Measurement
showed the opposite: the inner chip's *own* 1px border **was** the second frame —
vertical borders at x **493, 498, 619, 946** on the pre-fix build, i.e. the
input's frame at 493/946 plus the chip's at 498/619. Sizing cannot remove a frame
that is drawn by a border, so the fix removes the border instead:
`::file-selector-button { padding: 0; background: none; border: 0;
color: var(--text); font: inherit; cursor: pointer }` (`static/app.css:3120`).
Result: **one** frame, at x **493, 946**; the control went 37 → **36px** at 1440
(the same height as the Subject input) and 37 → **46px** at 390 (above the 44px
touch floor). The input stayed **native** — no hidden-input proxy, no JS — so the
browser still renders the chosen filename.

**The P1, and the number that matters.** `#compose-status` reserved a 36px track
(`min-height: var(--control-height)`) but the `<p class="error">`/`<p
class="saved">` that htmx swaps into it kept their UA paragraph margins, so the
slot still grew when a status appeared. Measured: **15px**, not the ~32px the
reviewer estimated — one 15px margin collapses *through* the borderless,
paddingless slot into its parent instead of stacking inside the box. Fixed with
`#compose-status > * { margin: 0 }` (`static/app.css:3177`), pinned by
`TestAppCSSComposeReservedSlotsPinTheirChildren`
(`internal/server/compose_css_test.go:172`), which fails if the reset disappears
and fails any compose-section rule that gives a child of `#compose-status` or
`#compose-uploading` a margin back. Post-fix: `#compose-status` top 1119.73,
height 36, child margins 0px, document height 1262 — identical in idle, saved and
error states.

**Self-correction, recorded plainly.** Pass 1 reported "Δ 0px" for the reserved
track. That measurement was taken on the **actions row**, which sits *above* the
slot (the template closes the `<form>` before `#compose-status`), so it could not
have detected the shift and proved nothing. The shift appeared *below* the form,
in the document height. Pass 2 re-measured against the pre-fix build and found
it: 1262 → 1277. The footer is a fixed bottom bar whose `top` never moves, so
document height is the honest measure.

**The two P2 decisions.** (1) Phone height kept at **46px**: token-derived
(`calc(var(--control-height-touch) - 2 * var(--space-1))` chip on the input's own
8px padding and 2px border) and above the 44px floor; forcing exactly 44 would
have required a bare literal `2px`, which the sheet does not admit for sizing.
(2) The stale "accent-coloured" comment corrected to **body-ink**, matching the
`color: var(--text)` declaration — because `contrastPairs` holds no
accent-on-`--surface-muted` pair and the accent on that fill measures 4.15:1,
under AA for body-sized text. No declaration changed for either.

**Measurement method, stated honestly.** The loading state is **synthesised**: the
served `/compose` HTML with `class="htmx-request"` added to the form (which
reveals the existing "Sending…" indicator) plus one real `<p class="saved">`
injected into `#compose-status`. Real CSS and real DOM, fabricated trigger — the
harness cannot force a real in-flight htmx request. Driving probe was a throwaway
chromedp program at `/tmp/t07probe`, outside the repo. No scaffold remains:
`grep htmx-request templates/` → no match, `static/compose.js` untouched, no
forced-state class or debug hook in any test.

**Backlog for ticket 10.** The pin test's `margin: 0` assertion is a *substring*
match (`compose_css_test.go:186`), so a future rule such as `margin: 0 0
var(--space-1)` would pass it while still giving the child a margin. Ticket 10's
positive-gate work should tighten that to a parsed declaration check. Not a
blocker here; the closure review recorded it as hardening only.

**Gate (exit codes, required order, `go test ./...` last and once).**
`go test -count=1 ./internal/server/` → **0**; `gofmt -l .` → **0** (no output);
`CGO_ENABLED=0 go build ./...` → **0**; `go vet ./...` → **0**; `go test
-count=1 ./...` → **0** (incl. `tests/integration`, 48.9s). Immediately after:
`scripts/seed-mail.sh test1` → "appended 50 fixture messages"; IMAP SELECT INBOX
→ **MESSAGES 50**. The checkpoint commit was taken after the gate; the suite was
not re-run for the commit (root `go test ./...` expunges test1's INBOX for no
evidence gain).
