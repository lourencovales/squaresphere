# Ticket 07 — compose surface completion: what was actually left

Pass run against commit `a235705` (tree left uncommitted). Evidence images in
`ticket-07-shots/`.

## Phase 0 — triage of the four claims

| Claim | Verdict | Evidence |
| --- | --- | --- |
| 01 gave form surfaces the shared `.panel`; compose carries it | **DONE** (skipped) | `templates/partials/compose.html:2` — `<section id="compose" class="compose panel" …>`; `static/app.css:221` `.panel` (surface fill, border, radius, `--space-3`). `compose-1440x900-light.png` shows the boxed form on the page background. |
| 02 replaced four field implementations with one `.field`; compose's `From`/`To`/`Cc`/`Bcc` and `Subject`/`Body format`/`Message`/`Attachments` share one placement | **DONE** (skipped) | Every compose row in `compose.html` is `<div class="field">` / `.field--wide`; `static/app.css:263` `.field` is one column with `gap: var(--space-1)` and one `label` rule at `:274`. `compose-1440x900-light.png`: all eight labels sit above their control on the same left edge — no 128px label column. Pinned by `TestComposeFormGridHooks`. |
| 06 added `:disabled` and one boxed hover idiom; compose's Send/controls inherit them | **DONE** (skipped) | `static/app.css:2983` `button:disabled, input:disabled, …` and `:3258` `.btn-primary:disabled, .btn-secondary:disabled, .btn-danger:disabled`; compose's buttons are plain `.btn-primary` / `.btn-secondary`, so they take both groups. `state-hover`/`:disabled` not re-stated in the compose section. |
| Audit items 1–2 (no panel chrome; two label placements) | **DONE** — items 1 and 2 of `visual-desktop.md` "Not in the list" are fixed by 01+02 | as above |
| Audit item 3 (native file input, double box) | **NOT DONE** | `compose-1440x900-light-before.png`: control 37px tall, input border at x=493 and the inner `::file-selector-button` box at x=498…619 — two 1px frames, the chip's own box. At 390 the control was 37px. |
| Audit item 4 (`#compose-status`/`#compose-draft` empty divs with no reserved space) | **NOT DONE for `#compose-status` and the uploading line**; `#compose-draft` needed nothing | No `#compose-status` rule existed; `.compose-uploading` only had `color` (its `.htmx-indicator` slot was `var(--space-4)` = 16px, a third of a control). |
| Exit affordance (`section-back`) | **NOT DONE** | `grep class="section-back" templates/` listed contacts, filters, calendar, settings, search-page — not compose. |

So the real remainder was: **the back link, the attachment control's inner
frame, and the two reserved tracks** — and nothing else.

## What was built

1. **The one exit, the shared one.** `<a class="section-back" href="/mail"
   hx-get="/mail" hx-target="#main" hx-swap="innerHTML" hx-push-url="true">Back to
   mail</a>` is the first child of `#compose`, above the `h2`. The markup is byte
   identical to the pinned `sectionBackLink` const in
   `internal/server/section_back_nav_internal_test.go` — no second idiom. Both
   entry points render this one `compose` define (whole-page `/compose` and the
   reply that opens it in `#mail-pane`), so both now exit. Placement rule:
   `.compose > .section-back { display: inline-block; margin-bottom:
   var(--space-2) }` — `.compose` lays its children out in normal flow, so the
   base rule's `grid-column`/`align-self` is inert there; this is the same
   treatment `.calendar > .section-back` already takes.
2. **The attachment control is one control.** See the next section.
3. **Two reserved tracks.** See below.

## File input: mechanism and a11y properties

Measured first: the double frame was **not** the native widget any more (the
token paint and `::file-selector-button` styling already existed from v1.10), it
was the file-selector button's **own** 1px border sitting 4px inside the input's
border, with a third and fourth vertical border at the chip's right edge.

Mechanism (approved as option C): keep the native control — so the browser still
renders "No file chosen" and then the chosen filename, with no JavaScript — and
take the frame away where it is drawn:

```css
.compose-file-control { min-height: var(--control-height); /* + the three tokens it had */ }
.compose-file-control::file-selector-button {
  margin-right: var(--space-2); padding: 0; background: none; border: 0;
  color: var(--text); font: inherit; cursor: pointer;
}
@media (max-width: 48rem) {
  .compose-file-control { min-height: var(--control-height-touch); }
  .compose-file-control::file-selector-button {
    min-height: calc(var(--control-height-touch) - 2 * var(--space-1));
  }
}
```

Colour: `var(--text)`, not `var(--accent)`. The accent on this field's
`--surface-muted` fill measures **4.15:1** in the light palette (4.62:1 on
`--surface`), under AA for body-sized text, and the chip is now text inside the
control rather than a link on the page. No new token either way.

A11y properties: the input is untouched structurally — still `type="file"`,
still labelled by the row's `<label for="compose-attachments">Attachments</label>`,
still keyboard-operable (Tab reaches it, Enter/Space opens the picker), still
clickable across the whole box, and the sheet-wide `:focus-visible { outline: 2px
solid var(--focus); outline-offset: 2px }` still rings it. Nothing was hidden, so
there is no `opacity: 0`/clip trick to justify and no accessible-name rebuild.
`static/compose.js` and the `.htmx-indicator` upload line are untouched, so the
chosen-file list and the upload indicator behave exactly as before.

## Status slot: mechanism

Reused 06's reserved-slot idiom (`visibility` + `min-height`, never
`display: none`), adding only the reserved heights this surface needs:

```css
#compose-uploading { min-height: var(--control-height); }
#compose-status    { min-height: var(--control-height); margin: 0; }
```

`#compose-uploading` is the line between the message box and the actions row, so
it is the one that can push "Save draft"/"Send"; its `.htmx-indicator` rules
(06) keep it laid out and only toggle visibility. `#compose-status` is below the
form, so it can only push the footer. Ids, not the grouped `.compose-uploading`
colour rule, because that selector is shared with `.message-loading` and the
compose declaration must win the cascade.

## Measured

Served from this tree on `:8082` (`WEBMAIL_CONFIG=/tmp/webmail-8082.toml`,
`base_url=http://127.0.0.1:8082`), captured with `/tmp/shots-bin` at 390 and 1440,
both themes. Seeds: `scripts/seed-mail.sh test1`, IMAP `MESSAGES` non-zero (50)
verified before capture.

| Measure | Before | After | Image |
| --- | --- | --- | --- |
| 1440 light: attachment control height | 37px (borders at y 933/969) | **36px** (y 963/998), same as the Subject input (362/397) | `compose-1440x900-light-before.png` / `compose-1440x900-light.png` |
| 1440 light: vertical borders on the control's mid row | x **493, 498, 619**, 946 — two frames plus the chip's right edge | x **493, 946** only — one 1px frame | same |
| 1440 dark: same scan | — | x 493, 946 only (one frame) | `compose-1440x900-dark.png` |
| 390 light: attachment control height | 37px (y 950/986) | **46px** (y 981/1026) | `compose-390x844-light-before.png` / `compose-390x844-light.png` |
| 390: native inner "Choose Files" ink | 22px box inside the frame | one frame; chip fills the interior (`min-height: 36px`) | `compose-390x844-light.png` |
| "Save draft"/"Send" y, status absent vs present | — | **identical**: button border rows at y 1066/1105/1140 in both states (Δ 0px) | `compose-1440x900-upload-idle.png` / `compose-1440x900-uploading-state.png` |

The 390px box is 46px, not 44: the chip's `calc(44px − 2·4px)` = 36px plus the
input's 8px padding and 2px borders. That is ≥ the 44px touch floor; the ticket's
formula is kept verbatim.

## NOT MEASURED

- **The real request/loading state.** This harness cannot force an in-flight
  htmx request. The before/after pair above is the served `/compose` HTML (fetched
  through a real login) with only two markup deltas: `class="htmx-request"` on the
  form (which reveals the existing `.htmx-indicator` line — "Sending…" is visible
  in the state image) and a `<p class="saved">Draft saved.</p>` inside
  `#compose-status`. Real CSS, real DOM, fabricated trigger — stated as such.
- **Hover and focus states.** No captured hover/focus in this harness.
- The double-box scan is a pixel scan for the `--border-control` value along the
  control's mid row plus its top/bottom border rows; it would miss a frame drawn
  in a different colour, so it is corroborated by looking at the captures.

## Gate (in the required order)

| Step | Exit |
| --- | --- |
| `go test -count=1 ./internal/server/` | **0** |
| `gofmt -l .` (no output) | **0** |
| `CGO_ENABLED=0 go build ./...` | **0** |
| `go vet ./...` | **0** |
| `go test -count=1 ./...` (including `tests/integration`, 50.2s) | **0** |

Immediately after: `scripts/seed-mail.sh test1` → "appended 50 fixture messages";
IMAP `SELECT INBOX` → **MESSAGES 50**.

## Red probes

1. `TestComposeCarriesTheSharedBackLink` (`internal/server/compose_internal_test.go`)
   — red before the template edit: "compose renders 0 back links, want the one
   shared link".
2. `TestAppCSSComposeFileControlIsAControl` (`internal/server/compose_css_test.go`)
   — red before the CSS edit: the chip rule still said `background: var(--control-bg)`,
   `border: 1px solid …`, `padding: var(--space-1) var(--space-3)`, and the 48rem
   query had no `.compose-file-control` rule at all.
3. `TestAppCSSComposeReservesTheStatusTrack` — red before the CSS edit:
   "app.css has no \"#compose-status\" rule".

## Constraints honoured

`z-index` untouched (still 2/5/10/100); no new `@media` family (the two new
declarations sit inside the existing `max-width: 48rem` block in the compose
section); tokens only, no literals; no `box-shadow`/`transition`/`@keyframes`/
`backdrop-filter`/`!important`/`filter`/hand-set `letter-spacing`; no new colour
token; `.compose` still states exactly one `max-width` (`composeMeasureDecls == 1`,
`TestAppCSSComposeSitsOnTheFormMeasure` unchanged and green).
