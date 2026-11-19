# 02: The `.field` primitive

**Status:** resolved
**Type:** task
**Blocked by:** 01

There are four field implementations (`.login-field`, `.settings-field`,
`.contact-field`, `.filters-field`), two more that are a label column rather than
a stacked row (`.compose-field`/`.calendar-field`, both
`grid-template-columns: 7rem minmax(0, 1fr)`) and a seventh under another name
(`.search-field`); each carries its own margin, gap, label size and width rule.
The pixels show the consequence inside one form: on
`compose-1440x900-light.png` the `From/To/Cc/Bcc` labels sit inline left of
351px fields while `Subject/Body format/Message/Attachments` sit above 479px
fields, and the label column ends 128px in from the field edge so the two label
styles never line up ([`../../ui-audit/visual-desktop.md`](../../ui-audit/visual-desktop.md),
"Not in the list" item 2). The type itself is *not* the drift — cap height is
11px on every surface ([`../../ui-audit/visual-desktop.md`](../../ui-audit/visual-desktop.md)
item 9); the placement is, and on `filters-390x844-light.png` the rules builder's
`Then` select starts 48px right of the field it pairs with
([`../../ui-audit/visual-phone.md`](../../ui-audit/visual-phone.md),
"Not in the list" item 4).

One primitive replaces all seven: label above control, ladder gap, token-based
margin, control width from the surface's measure. The 7rem label column goes
away entirely, which is why 02 has to co-edit the tests that pin it.

## Design

- `.field` is one rule: `display: flex; flex-direction: column;
  gap: var(--space-1); margin: 0 0 var(--space-3)` with the label at
  `--text-muted` and `0.9rem` (the size every current implementation already
  shares), and `max-width: var(--measure-form)` where the field sets its own
  width. `.field--wide` is the only variant: `max-width: none` so a message body
  or a Sieve textarea takes the panel width.
- The 7rem column is deleted, not narrowed: `.compose-field`,
  `.compose-field-wide`, `.calendar-field`, `.calendar-field-wide` and their
  phone overrides (`grid-template-columns: minmax(0, 1fr)`) are replaced by
  `.field`/`.field--wide`, so compose's 128px drift cannot recur. The label
  above the control is the desktop layout, not the phone one.
- The seven old classes are deleted from `static/app.css` and from the
  templates, not aliased: an alias leaves two spellings of one concept and the
  template scan in 10 would have to special-case it. Markup becomes
  `<p class="field">` (or `class="field field--wide"`), keeping the existing
  `<label for>`/`id` pairs so no accessible name changes.
- `.search-field`'s two jobs are split: the stacked field row is `.field`, and
  the wrapped-criteria width floor (`flex: 1 1 10rem` under
  `.search-more-body`) stays a layout rule on the search form, since it is a
  property of that grid and not of the primitive.
- `.settings .settings-field { scroll-margin-bottom: 4rem }` becomes
  `.settings .field { scroll-margin-bottom: 4rem }` — same declaration, the
  selector follows the class. The sticky Save's clearance arithmetic is
  unchanged.
- The rules that survive under a surface's own name keep their pinned
  declarations; this ticket changes which selector carries them, and every such
  co-edit is listed below.

## Acceptance

- `internal/server/page_shell_css_test.go`: `TestAppCSSFieldIsOnePrimitive`
  asserts `cssRule(t, css, ".field")` carries the four declarations and that the
  sheet contains no `.login-field`, `.settings-field`, `.contact-field`,
  `.filters-field`, `.compose-field`, `.calendar-field` or `.search-field`
  selector. **The absence check is selector-boundary-aware, not a bare
  substring**: it matches a class token followed by a delimiter (whitespace,
  `,`, `{`, `:`, `.`), so `.settings-field-error` — a distinct error-message node
  — does not match. That class is kept, not renamed, and is the one documented
  exception in both halves of the gate: here and in 10's
  `fieldClassAllowlist`.
- `TestAppCSSComposeHasNoLabelColumn` (same file) asserts the compose section
  (`composeCSSSection`) states no `7rem` and no `.compose-field` selector, and
  that `phoneRule(t, css, ".field")` states the stacked form (`flex-direction:
  column`) — written before the rule is deleted, so the test is red on the
  current tree for the right reason.
- Co-edits that must land in the same change, because each pins the rule this
  ticket deletes: `TestAppCSSComposeSitsOnTheFormMeasure` and
  `TestAppCSSComposeRhythmFromTheLadder` and `TestAppCSSLoginPanelComposesFromTheGrammar`
  (`compose_login_grammar_css_test.go`), `TestAppCSSCalendarFieldsTakeTheFormMeasure`
  (`calendar_grammar_css_test.go`), `TestAppCSSContactsComposesFormBesideTheBook`
  (`account_pages_css_test.go`), `TestAppCSSSearchFormTakesTheFormMeasure`
  (`mail_layout_css_test.go:138`, `.search-field` and
  `.search-more-body .search-field`), `TestAppCSSSettingsSectionPanels`
  (`settings_css_test.go`), and the template assertion at
  `calendar_grammar_internal_test.go:54` (`class="calendar-field
  calendar-field-wide"`).
- Template seam: a render test per surface asserts every field row carries
  `class="field"` (or `field field--wide`) and that the seven old class names
  appear in no rendered page — the same assertion 10's scan generalises. The
  class comparison is by whole class token, so `settings-field-error`
  (`templates/partials/settings.html:84,107`) is not reported as a
  `.settings-field` hit; that node stays as it is and is named as the known
  exception in `## Comments`.
- Rendered: re-capture `compose-1440x900-light.png` and
  `filters-390x844-light.png`; on the compose image all eight labelled rows must
  share one label left edge (today: two edges 128px apart), and on the filters
  image the `Then` select's left edge must equal the `folder / address /`
  input's (today 48px apart).
- `go build ./...`, `go vet ./...`, `go test ./...` green.

## Files likely touched

`static/app.css`,
`templates/partials/compose.html`, `templates/partials/calendar.html`,
`templates/partials/settings.html`, `templates/partials/contacts.html`,
`templates/partials/filters.html`, `templates/partials/search.html`,
`templates/partials/search-page.html`, `templates/partials/login.html`,
`internal/server/page_shell_css_test.go`, and the seven co-edited
`*_css_test.go` / `*_internal_test.go` files named above.

## Comments

- **Pass 1 (worker, on `ae86976` + this diff).** Red first, then green. New assertions, all
  written and observed failing on the old tree for the reason named:
  - `TestAppCSSFieldIsOnePrimitive` (`page_shell_css_test.go`): `.field` states
    `display: flex`, `flex-direction: column`, `gap: var(--space-1)`,
    `margin: 0 0 var(--space-3)` and `max-width: var(--measure-form)`; `.field label` states
    `color: var(--text-muted)` and `font-size: 0.9rem`; `.field--wide` states
    `max-width: none`; and **no** selector in the sheet carries one of the seven retired
    class names. The absence check is selector-boundary aware (`fieldClassSelector`): the
    class token must be followed by whitespace, `,`, `{`, `:` or `.` (plus the other
    selector delimiters `(`, `>`, `+`, `~`, `*`, `[`), so `.settings-field-error` — kept —
    is not a `.settings-field` hit. Red: `app.css has no ".field" rule`.
  - `TestAppCSSComposeHasNoLabelColumn`: the compose section states no `7rem` *token* and no
    `.compose-field*` selector, and `phoneRule(t, css, ".field")` states
    `flex-direction: column`. The `7rem` check is whole-token (`sectionStatesLength`), so the
    calendar's `0.7rem` legend dot would not be read as a label column. Red: the compose
    section carries both `.compose-field` and `.compose-field-wide`, and the width query has
    no `.field` rule.
  - New render seam `internal/server/page_shell_field_internal_test.go`: one rendered page per
    surface — login (anonymous), compose (`composeFragment`), settings, contacts, filters
    (`filtersTestServer` + `testFilterStore`, so the editor branch renders), calendar
    (`/calendar/new`), search (`renderSearch`). For each named field row it reads the row's
    **own opening tag** and asserts it carries `class="field"`, carries `field--wide` exactly
    where intended (compose subject/body/attachments, calendar Notes), and carries no second
    field-layout class. A second test scans every rendered page's class attributes and fails
    on any of the seven retired names **as a whole class token**, and asserts
    `templates/partials/settings.html` still carries its two
    `class="settings-field-error"` nodes — the documented exception only stays sound while the
    node exists. Red on all seven surfaces (e.g. `login: the row holding for="username" is not
    a .field row: <p class="login-field">`).
- Rule-by-rule, `static/app.css`:
  - New `/* == shared: the field == */` block after `.panel`: `.field` (five declarations
    above), `.field label`, `.field--wide { max-width: none }`. The base row states the
    `--measure-form` cap so `.field--wide`'s opt-out means something; on every surface the
    field already sat inside a container at or below that measure, so the cap is a no-op today
    and a guard tomorrow.
  - Deleted, not aliased: `.login-field`, `.login-field label`, `.login-field input`,
    `.search-field`, `.search-field input`, `.settings-field`, `.contact-field`,
    `.contact-field label`, `.filters-field`, `.filters-field label`, `.compose-field`,
    `.compose-field-wide`, `.compose-field-body textarea`, `.calendar-field`,
    `.calendar-field-wide`, the phone `.compose-field` and phone `.calendar-field` collapse
    blocks. The two `grid-template-columns: 7rem minmax(0, 1fr)` rules are gone with them.
  - `.login-field input { width: 100% }` had no successor: a `.field` is a column flex box, so
    the control stretches to the row. Same for `.search-field input`.
  - `.search-form label` in the caption rule became `.search-checks label` + `.search-scope
    label` (with the legend and `.search-hint` unchanged at `0.8rem`): a field's label is now
    the primitive's `0.9rem` everywhere, and the checkbox chips and scope radios keep their
    own small step. Left as `.search-form label` it would have out-ranked `.field label` by
    sheet order.
  - `.search-more-body .search-field` → `.search-more-body .field`, gaining the `min-width: 0`
    the deleted `.search-field` base rule used to give the wrapped fields; the floor stays a
    layout rule of the search form, as Design says.
  - `.compose-field-body textarea` → `.compose textarea` (the class is gone; compose has one
    textarea), keeping `min-height: 40vh` and `resize: vertical`.
  - `.settings .settings-field` → `.settings .field`, same `scroll-margin-bottom: 4rem`.
  - The phone `.field { flex-direction: column }` sits at the end of the `/* == mobile shell ==
    */` section, **not** in the shared block: inserting the sheet's first
    `@media (max-width: 48rem)` above the surface rules broke
    `TestAppCSSQuickFilterChipsScrollAtPhoneWidth`, which indexes the sheet from its first width
    query and then finds the base `.quick-filter-chips` rule first. No assertion was weakened;
    the declaration is the same either way and phone rules already live in that section.
  - `.contacts-search label` keeps `0.9rem` (it is the search strip's label, not a field's);
    `.filters-picker label` likewise. Both strips keep their inline label placement — they were
    never one of the seven field classes and are out of this ticket's scope (see residual
    below).
- Templates: class renames only, no `<label for>`/`id` pair touched. `<p class="field">` where
  the row was already a `<p>` (login, settings, contacts, filters, search-page). Compose and
  calendar keep `<div class="field">`/`<div class="field field--wide">`: the compose attachment
  row holds a `<ul>`, which a `<p>` would close before it, and the calendar rows were `<div>`s
  already.
- Co-edited tests (each pinned a rule this ticket deletes). Every one keeps its subject; what
  changed and why:
  - `TestAppCSSComposeSitsOnTheFormMeasure`: dropped the per-row "states no width" loop for
    `.compose-field*` (rules deleted) — `.compose-grid` keeps it — and dropped the 7rem/wide
    grid assertions, whose absence `TestAppCSSComposeHasNoLabelColumn` now asserts directly.
  - `TestAppCSSComposeRhythmFromTheLadder`: dropped the two `.compose-field*` gap rows and the
    phone `.compose-field` gap check; the phone check now reads `phoneRule(".field")` for the
    stacked form (the row's rungs are the primitive's).
  - `TestAppCSSLoginPanelComposesFromTheGrammar`: dropped the `.login-field`/`.login-field
    input` block (rule deleted, row is the primitive); the panel, heading and error assertions
    are untouched.
  - `TestAppCSSCalendarFieldsTakeTheFormMeasure`: the `.calendar-field` grid block and the phone
    collapse are replaced by "the calendar section states no 7rem token and no `.calendar-field`
    selector"; `.calendar-form`'s measure assertion is unchanged. New helper
    `calendarCSSSection` bounds the section the way `composeCSSSection` does.
  - `TestAppCSSContactsComposesFormBesideTheBook`: the `.contact-field` row block became an
    assertion on `.contacts-search label` (the rule that survived), with the row's stacking now
    covered by the primitive's own test.
  - `TestAppCSSSearchFormTakesTheFormMeasure`: `.search-field` → `.field`, `.search-more-body
    .search-field` → `.search-more-body .field`.
  - `TestAppCSSSettingsSectionPanels`: `.settings .settings-field` → `.settings .field */
    (three selector/message strings, same 4rem clearance arithmetic).
  - `TestAppCSSStylesComposeSurface` (**not named in the ticket**): it pinned
    `grid-template-columns` and `.compose-field-wide` inside the compose section, both deleted;
    those two entries are dropped, the rest stand. Flagging the addition rather than quietly
    letting the test fail.
  - `TestComposeFormGridHooks` and `TestCalendarFormPairsEachLabelWithItsControl` (**not named
    in the ticket**): both pinned the retired class strings in rendered markup. They now read
    the row's class tokens (`composeRowTag` deleted in favour of the seam test's
    `fieldRowTag`/`classTokens`; the calendar's Notes row asserts `class="field field--wide"`).
- Gate, in the prescribed order (each `-count=1`):
  1. `go test ./internal/server/` — exit **0** (`ok … 4.688s`).
  2. `gofmt -l .` — exit **0**, no files listed; `CGO_ENABLED=0 go build ./...` — exit **0**;
     `go vet ./...` — exit **0**; `go test -count=1 ./...` — exit **0** (integration 49.3s).
  3. `scripts/seed-mail.sh test1` immediately after — "test1: appended 50 fixture
     messages"; IMAP `STATUS INBOX (MESSAGES UNSEEN)` = `INBOX (MESSAGES 50 UNSEEN 50)`.
  4. `:8081` was up but serving the pre-change binary, so it was rebuilt
     (`go build -o /tmp/webmail-shots ./cmd/webmail`) and restarted on
     `WEBMAIL_SERVER_LISTEN_ADDR=127.0.0.1:8081` — `/login` returns 200 and it is left serving.
     `:8080` untouched. (The session encryption key is not in `dev.env`; the restarted smoke
     server got a fresh `openssl rand -base64 32` key, so any session rows sealed under the
     previous dev key no longer decrypt — the capture tool logs in fresh, which is what the run
     used.)
- Rendered, `cd tools/browser-smoke && go run ./cmd/shots -base http://127.0.0.1:8081 -out
  /tmp/t02 -pages compose,settings,contacts,filters,search,login` — 48 images, 0 failed. Read
  off the PNGs by pixel (ink runs per scanline, background-differenced), not by eye:
  - `compose-1440x900-light.png` and `compose-1440x900-dark.png`: the eight labelled rows
    (From, To, Cc, Bcc, Subject, Body format, Message, Attachments) all start at x=**494**
    (three at 493/493 by glyph bearing — From 494, To 493, Cc 494, Bcc 494, Subject 494,
    Body format 494, Message 494, Attachments 493), i.e. **one label edge, 0–1px spread**;
    every control box starts at x=**493** and ends at x=**946** → **454px wide on all six
    boxed rows** (the two 7rem-column edges, 128px apart, are gone).
  - `compose-390x844-light.png` / `-dark.png`: labels at x=**9–10**, controls x=**9** to
    **380** → **372px**, all rows, both themes. The phone is the same placement as the
    desktop, not a second one.
  - One control width rule, per surface, same numbers in both themes: `settings-1440x900`
    labels 263–264 / controls 263, width **434**; `settings-390x844` labels 25–26 / controls
    25, width **340**; `contacts-1440x900` labels 260 / controls 259, width **454**;
    `contacts-390x844` labels 22 / controls 21, width **348**; `search-1440x900` label 260 /
    control 259, width **454**; `search-390x844` label 22 / control 21, width **348**;
    `login-390x844` labels 34 / controls 33, width **324**. The width differs per surface
    because each surface's panel is narrower; the rule is the same (control fills the row, row
    capped at `--measure-form`).
  - `filters-390x844-light.png` and `-dark.png`: the rules builder **does** render on the
    server (the page shows its "filter server could not be reached" banner but draws Rule 0),
    so the criterion was measurable and is **NOT met by this ticket**: the `Then` select's
    left edge is x=**81** and the `folder / address /` input's is x=**34** — still **47px**
    apart, in both themes. That alignment is produced by `.filters-row`, which is ticket 08's
    rule (spec review 2, Finding 5 assigns the structural
    `grid-template-columns: auto minmax(0, 1fr)` + `.filters-row-controls` fix to 08); this
    ticket changes which rule the *field row* carries and does not touch `.filters-row`, so
    the gap is unchanged. **Decision needed by the reviewer/parent:** either 08 closes it as
    designed, or the criterion moves to 08's acceptance. Not fixed here rather than silently
    widening scope into 08's design.
- Not measured / not verified:
  - The wrapped-criteria fields under `.search-more-body` (the disclosure is closed in every
    capture, so `.search-more-body .field`'s `flex: 1 1 10rem` has no rendered evidence; it
    is covered structurally by `TestAppCSSSearchFormTakesTheFormMeasure`).
  - The Sieve textarea's full-panel width (no `.field--wide` usage in filters — the textarea
    is a labelled control next to the Script-name row, not a field row; unchanged from before).
  - `.settings-field-error` in a rendered error state (the capture has no identity error); its
    node is asserted at template level, its rule is unchanged and still grouped with
    `.settings-error`.
- Residual, for the doc owner (outside this lane): `DESIGN.md` line ~197 still reads "compose
  uses a `7rem` label column with full-width subject and message rows", which this ticket
  deletes. `DESIGN.md` is not editable from here.
- **Pass 2 (worker, review follow-up on the same uncommitted tree).** Review Angle B's P1 (F1)
  and Angle A's three P2s. **F1: reconciled**, not accepted — the review's own arithmetic
  (margin + container gap = 1.25rem, with a 0.5rem sibling beside it) is a two-rhythm form, which
  is the drift this ticket exists to end, and there is no product reason to want compose rows
  further apart than every other form's. Rule changes, so each form has one spacing authority:
  - `static/app.css`: `.compose-grid` loses `gap: var(--space-2)` (the rows are `.field` rows;
    their `margin: 0 0 var(--space-3)` is the rhythm) and `.compose-format` gains
    `margin: 0 0 var(--space-3)`, so the one margin-less sibling in that grid takes the same rung.
  - `static/app.css`: `.search-form` loses `gap: var(--space-2)`, and the form's three non-field
    blocks state the rung themselves in one grouped rule
    (`.search-form > .search-more, .search-form > .search-scope, .search-form > .search-hint {
    margin: 0 0 var(--space-3) }`; `.search-scope`'s `margin: 0` and the bare `.search-hint {
    margin: 0 }` rule are gone with it). The wrapped criteria rows inside the disclosure get the
    same treatment: `.search-more-body` states `gap: 0 var(--space-3)` (inline gap only) and
    `.search-checks` takes `margin: 0 0 var(--space-3)`.
  - `.calendar-form` was left alone: it is not a gap container, so its rows were already the
    primitive's single 0.75rem rung (0.5rem before the diff) with nothing stacked on them.
- **Measured, `:root`: `--space-2: 0.5rem` (8px), `--space-3: 0.75rem` (12px).** The target is
  `--space-3` = 12px between rows on every form, so compose's row pitch should be
  74px at 1440 (label box 22 + gap 4 + 36 control + 12) and 82px at 390 (… + 44 control + 12).
  Images: `cd tools/browser-smoke && go run ./cmd/shots -base http://127.0.0.1:8081
  -out /tmp/t02f/before|after -pages compose,search` (16 images each, 0 failed). Read with PIL:
  per scanline, ink = colour differing from the panel fill by > 30 summed RGB, then bands of
  consecutive inked rows; pitches are band-top to band-top. Identical in light and dark.
  - Compose, control-box top → next control-box top (`From→To→Cc→Bcc→Subject`, the five boxed
    `.field` rows), `compose-1440x900-light.png`/`-dark.png`: **before 82, 81, 82, 82, 81 px →
    after 74, 73, 74, 74, 73 px** (−8 each). `compose-390x844-light.png`/`-dark.png`:
    **before 90, 89, 90, 90, 89 → after 82, 81, 82, 82, 81** (−8 each). Both landing on the
    predicted 74/82.
  - The margin-less sibling in that grid, `.compose-format` (legend ink top → next row's label ink
    top): **53 → 57 px** at both widths (+4, i.e. 8 → 12px rung) — the two rhythms are now one.
  - Search, block tops (`#search-subject` box top → `More fields` → `Search in` legend → the
    radios → hint → submit), `search-1440x900-light.png`/`-dark.png`: **field→disclosure
    61 → 53 px (−8); disclosure→legend 27 → 31; radios→hint 28 → 32; hint→submit 23 → 27**
    (+4 each). `search-390x844-light.png`/`-dark.png`: **69 → 61 (−8); 27 → 31; 29 → 33;
    41 → 45** (+4 each). Every block is now one 12px rung apart, both widths, both themes.
  - Horizontal evidence unchanged by this pass: compose labels still share one left edge
    (493/494) with control boxes 493→946 (454px) at 1440 and 9→380 (372px) at 390; the search form
    is still 259→712 at 1440 and 21→368 at 390.
  - Not measured: `.search-more-body`'s wrapped-row rhythm — the disclosure is closed in every
    capture, so that rule has structural coverage only (`TestAppCSSSearchFormSpacesItsRowsOnce`).
- **P2 fixes (Angle A), with the tests that now pin them:**
  1. Primitive singularity — `TestAppCSSFieldIsOnePrimitive` (`page_shell_css_test.go`) asserts
     `strings.Count(css, "\n.field {\n") == 1`, because `cssRule` answers with the first match
     only: a duplicate `.field` later in the sheet could carry a label column and no assertion
     would read it. Verified red by appending a second `.field` rule to the sheet (test reported
     "declares the .field row 2 times"), then reverted.
  2. Login control coverage restored — new `TestAppCSSLoginFieldsTakeTheSharedControlBox`
     (`compose_login_grammar_css_test.go`, with a `loginCSSSection` helper bounding the login
     section): no selector in the login surface targets an `input`, so the deleted
     `.login-field input { width: 100% }` cannot come back as a login rule restating a width or a
     padding, and the control's stretch comes from the pinned `.field` column.
  3. `TestAppCSSComposeHasNoLabelColumn` now uses `fieldClassSelector(section, …)` for
     `compose-field`/`compose-field-wide` instead of a bare substring. Verified both ways: a
     `.compose-fields` rule no longer trips it (the old substring check failed it), a real
     `.compose-field` still would.
  - Rhythm pins that changed with the fix: `TestAppCSSComposeRhythmFromTheLadder` now asserts
    `.compose-format { margin: 0 0 var(--space-3) }` and that `.compose-grid` states no gap (it
    previously pinned the gap that was removed); new `TestAppCSSSearchFormSpacesItsRowsOnce`
    (`mail_layout_css_test.go`) asserts `.search-form` states no gap, the three sibling blocks
    carry the rung, `.search-checks` does too, and `.search-more-body` states `gap: 0
    var(--space-3)`.
- Gate, prescribed order, each `-count=1`: `go test ./internal/server/` exit **0**
  (`ok … 4.660s`); `gofmt -l .` exit **0**, no files listed; `CGO_ENABLED=0 go build ./...` exit
  **0**; `go vet ./...` exit **0**; `go test -count=1 ./...` exit **0** (integration 48.016s).
  Then `scripts/seed-mail.sh test1` exit **0** ("appended 50 fixture messages") and, over IMAP,
  `STATUS INBOX (MESSAGES UNSEEN)` → `INBOX (MESSAGES 50 UNSEEN 50)`.
- `:8081` was rebuilt from this tree and restarted on the same environment it already had (same
  session key, so no session churn); `/login` 200 and it is left serving. `:8080` untouched
  (200 before and after).

### Close-out (2026-11-19) — resolved

1. **Review artifacts, in order, with their verdicts.**
   - [`../../ui-audit/review-ticket-02-tests.md`](../../ui-audit/review-ticket-02-tests.md) —
     Angle A (tests). **APPROVED**, 7/7 criteria PASS, three P2 report-only notes.
   - [`../../ui-audit/review-ticket-02-css.md`](../../ui-audit/review-ticket-02-css.md) —
     Angle B (`static/app.css`). **CHANGES REQUESTED** — one P1 (F1, compose/search
     margin-vs-gap rhythm) plus two P2 (F2, F3).
   - [`../../ui-audit/ticket-02-verify.md`](../../ui-audit/ticket-02-verify.md) — independent
     shell verification of the pass-1 claims: **all five measurable claims AGREE** (the gate's
     four commands, compose's one label edge at 1440, the 454px control boxes, compose at 390
     at 372px, and the filters `Then` offset of 47px not fixed here).
   - [`../../ui-audit/review-ticket-02-followup.md`](../../ui-audit/review-ticket-02-followup.md)
     — closure re-verify of the fix pass: **all five items CLOSED, no regressions**, merge
     verdict OK.

2. **F1 (P1) as reconciled, not accepted.** Review B was right that the primitive's
   `margin: 0 0 var(--space-3)` stacked on `.compose-grid`'s and `.search-form`'s
   `gap: var(--space-2)`, so those forms ran a 1.25rem pitch against 0.5rem siblings — two
   rhythms in one form, which is the drift this ticket ends. Reconciled to a single `--space-3`
   authority: both containers lose their gap, `.compose-format` and the three non-field search
   blocks take the rung themselves, `.search-more-body` keeps only an inline
   `gap: 0 var(--space-3)`. Measured proof, `:root` giving `--space-2` = 8px and `--space-3` =
   12px, captured with `cmd/shots` into `/tmp/t02f/before` and `/tmp/t02f/after` (16 images
   each, 0 failed) and read by PIL as ink bands per scanline. In
   `compose-1440x900-light.png` and `compose-1440x900-dark.png` — control-box top to next box
   top over `From→To→Cc→Bcc→Subject` **82, 81, 82, 82, 81 → 74, 73, 74, 74, 73px**; in
   `compose-390x844-light.png` and `compose-390x844-dark.png` — **90, 89, 90, 90, 89 →
   82, 81, 82, 82, 81px**; both widths land on the predicted 74/82 (−8 = the removed gap).
   The margin-less sibling, `.compose-format` (legend ink top to next row's label ink top),
   went **53 → 57px** at both widths (+4 = 8 → 12px rung), so the two rhythms are now one.

3. **The three P2 fixes, and the test that now pins each.**
   - *Primitive singularity* — `TestAppCSSFieldIsOnePrimitive` asserts
     `strings.Count(css, "\n.field {\n") == 1`, because `cssRule` answers with the first match
     only, so a duplicate `.field` could have carried a label column unread. Verified red by
     appending a second `.field` rule: the test reported
     "declares the .field row 2 times, want exactly 1"; reverted.
   - *Login coverage restored* — new `TestAppCSSLoginFieldsTakeTheSharedControlBox`
     (`compose_login_grammar_css_test.go`, with a `loginCSSSection` helper): no selector in the
     login surface may target an `input`, so the deleted `.login-field input { width: 100% }`
     cannot come back as a login rule restating a width or padding; the stretch comes from the
     pinned `.field` column.
   - *Boundary-aware absence check* — `TestAppCSSComposeHasNoLabelColumn` now uses
     `fieldClassSelector(section, …)` for `compose-field`/`compose-field-wide` instead of a bare
     substring; verified both ways (a `.compose-fields` rule no longer trips it, a real
     `.compose-field` still would).

4. **Recorded as not measured.** `.search-more-body`'s wrapped-row rhythm: the disclosure is
   closed in every capture, so `.search-more-body .field`'s floor and the inline
   `gap: 0 var(--space-3)` have **structural coverage only**
   (`TestAppCSSSearchFormSpacesItsRowsOnce`, `TestAppCSSSearchFormTakesTheFormMeasure`) and no
   rendered evidence.

5. **Explicitly left alone.**
   - **F2** — the phone `.field { flex-direction: column }` rule is cascade-inert (the base rule
     already states `flex-direction: column`), but it is a deliberate, test-anchored guard in the
     mobile shell section and is kept pinned as-is; deleting it would lose the phone-intent
     assertion for no pixel change.
   - **F3** — `.pi/skills/design/baseline-ui/SKILL.md:110`'s type-scale list omits the now
     canonical `0.9rem` label step. That file belongs to the skill owner, not this lane, and was
     not edited here; the drift is recorded for them.
