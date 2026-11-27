# Large-display diagnosis: wasted width, toolbar misalignment, tiny composer

Read-only diagnostic, run against the tree at `/home/claude/webmail` with the dev app
(`http://127.0.0.1:8080`) and a `/tmp` copy of the nested `tools/browser-smoke` module
(`cmd/measure`, a throwaway probe at **2560×1440**, light theme, test1, 50-message INBOX
fixture). No tracked file was modified.

## Measured numbers (2560×1440, real Chrome for Testing, `chrome-headless-shell`)

| page | element | x | width | % of 2560 | empty |
|---|---|---|---|---|---|
| `/mail` | `#main` / `section.mail` | 608 | **1344** | 52.5% | 608px gutter each side = **47.5% empty** |
| `/mail` | `.mail-body` | 620 | 1320 | 51.6% | — |
| `/mail` | `.folder-pane` / `.mail-pane` | 620 / 888 | 256 / **1052** | 10% / 41% | — |
| `/calendar` | `#main` | 608 | 1344 | 52.5% | — |
| `/calendar` | `#main > section.calendar` | **794** | **972** | **38.0%** | 794px each side = **62.0% empty** |
| `/calendar` | `.calendar-cell` (month grid, 7 cols) | 807 | 135 | — | — |
| `/compose` (whole page) | `section.compose` | **1040** | **480** | **18.75%** | — |
| `/compose` | fields (`#compose-to`, textarea, actions) | 1053 | **454** | 17.7% | — |
| `/mail` → Compose (in pane) | `section.compose` | 897 | 480 | 18.75% | inside a 1052px pane |

Toolbar ink positions (same run, `/mail`, y in px):

| element | box (top–bottom) | *text* ink (top–bottom) | ink centre |
|---|---|---|---|
| toolbar card | 12–66 (h 54) | — | 39 |
| `.btn-primary` "Compose" | 21–57 (h 36) | 31–48 | **39** |
| `a.mail-search-link` "Search" | 21–57 (h 36) | **22–41** | **32** |
| `a.mail-settings` "Settings" | 21–57 (h 36) | 22–41 | 32 |
| `a.mail-help` "Keyboard shortcuts" | 21–57 (h 36) | 22–41 | 32 |
| `span.identity` (bar child, not row child) | 28–50 (h 23) | 29–48 | 38 |

So the link ink sits **7px above the row's centre and 9px above the Compose label** —
the links ride the top edge of the 36px band the button's label is centred in. That is
verbatim the reported symptom.

Sanity: `document.scrollWidth == 2560` on all three pages — the waste is gutters, not
overflow.

---

## Symptom A — mail, and especially the calendar, waste two-thirds of the screen

### Evidence

`static/app.css:70`

```css
  --shell-measure: 84rem;
```

`static/app.css:185-191`

```css
#main {
  flex: 1 0 auto;
  width: 100%;
  max-width: var(--shell-measure);   /* 84rem = 1344px */
  margin-inline: auto;
  padding-bottom: var(--space-3);
}
```

`#main` is the one element every surface renders inside, so **no surface can ever be
wider than 1344px**. At 2560 that is 52.5% of the viewport; the other 47.5% is gutter.
This alone is the mail-page symptom (measured 1344 / 608px gutters).

The calendar is capped **twice**. On top of the shell, the standalone calendar page is
also declared to be the account-page column:

`static/app.css:2425-2432`

```css
/* As the page's only surface it is the page column, so it takes the same capped,
 * centred measure the account pages use: its heading then starts on the same
 * left edge as theirs instead of at the shell's edge. */
#main > .calendar:not(.confirm-delete) {
  max-width: calc(var(--measure-form) * 2 + var(--pane-gap)); /* 60.75rem = 972px */
  margin-inline: auto;
}
```

with `--measure-form: 30rem` (`app.css:73`) and `--pane-gap: var(--space-3)`
(`app.css:86`). 972 / 2560 = 38%, leaving 62% empty — "two-thirds whitespace", exactly.

The mail grid is **not** the culprit: `static/app.css:635-642` uses
`minmax(var(--pane-sidebar-min), var(--pane-sidebar-width))` (256px) beside
`minmax(var(--pane-list-min), 1fr)` — the list track is `1fr` and does grow (measured
1052px). `.message-body`'s `max-width: var(--measure-prose)` (`app.css:1333-1338`) and
the `72ch` measures are correct and are prose-only; no "measure" utility leaks onto a
container. The cap is entirely `#main` (+ the calendar's page-column override).

### Root cause

The shell is a **page** measure applied to a **workspace**. `--shell-measure: 84rem` was
chosen to make a 1440px window "balanced" (`DESIGN.md:200-206`: *"A 1440- or 3072-pixel
window therefore shows a balanced page with even gutters instead of a workspace pinned
to its left edge"*), and 1344px is genuinely reasonable at 1440 (48px gutters). The same
number applied at 2560/3072/3840 turns two-thirds of the display into margin, and the
calendar then stacks a *second* page cap on top of it, which is the worst surface.

### Minimal correct fix

Mail (pick one; A1a recommended):

- **A1a — release the shell for the one workspace surface** (2 lines, no token change):

  ```css
  /* A mailbox is a workspace, not a page: the list and its panes take the window. */
  #main:has(> .mail) { max-width: none; }
  ```

  at 2560 that gives `.mail-body` ≈ 2544px (folder 256 + gap 12 + list ≈ 2276).
- **A1b — raise the token**: `--shell-measure: 84rem` → e.g. `120rem` (1920px = 75% of
  2560). One line, but it also widens the account pages' *shell* (harmless: `.page` is
  its own 60.75rem column) and leaves a 4K window still two-thirds margin.

Calendar (independent of the above, and needed *even if* A1a lands):

- Delete the `max-width` (and, if the section is then the shell's only child, keep
  `margin-inline: auto`; with `max-width: none` it fills):

  ```css
  #main > .calendar:not(.confirm-delete) {
    margin-inline: auto;
  }
  ```

  Keep `.calendar:not(.confirm-delete) { padding: var(--space-3) }` untouched. A month
  grid with 7 day columns is the one surface that *wants* width: cells measured 135×80
  at 972px; at 2544 they would be ~360×80, which is what a calendar should look like.

### Blast radius

- Selectors touched: `#main` (via `:has(> .mail)`, a new selector, lower specificity than
  `#main`'s own declaration but later — actually *equal* specificity `#main` vs `#main`,
  so it must be declared after; `:has()` adds no specificity) and
  `#main > .calendar:not(.confirm-delete)`. Nothing else moves.
- Tests that pin the current geometry and would need updating:
  - `internal/server/layout_grammar_css_test.go:18` — asserts the literal
    `"--shell-measure: 84rem"`. **Breaks on A1b only.** A1a leaves it green.
  - `internal/server/layout_grammar_css_test.go:54`
    (`TestAppCSSShellIsCappedAndCentred`) — requires `max-width: var(--shell-measure)` and
    `margin-inline: auto` on `#main`, and requires `.offline-banner`/`.app-footer` to have
    **no** `max-width`. A1a keeps the `#main` rule intact, so it stays green, but the test
    is the right place to *add* the exception's assertion.
  - `internal/server/calendar_grammar_css_test.go:187-192` — requires
    `#main > .calendar:not(.confirm-delete)` to contain
    `max-width: calc(var(--measure-form) * 2 + var(--pane-gap))` **and**
    `margin-inline: auto`. **Breaks on the calendar fix** and must be rewritten (the
    test's own comment, lines 182-186, restates the rationale being retired).
  - `internal/server/account_pages_css_test.go:20` and
    `internal/server/mail_layout_css_test.go:126` pin the same two-measure expression for
    `.page` and `.search-page` — untouched by these fixes.
- DESIGN.md rules constraining it:
  - `DESIGN.md:197-207` ("**The shell**") states the 84rem cap as intent; A1a/A1b each
    require a DESIGN.md amendment (the "3072-pixel window … balanced page" sentence is the
    sentence the maintainer is disputing).
  - `DESIGN.md:264-266` — *"The one width query is `max-width: 48rem`; no other breakpoint
    exists."* So the natural fix (`@media (min-width: 1920px) { #main { max-width: … } }`)
    is **forbidden**; the fix must be a token change or a selector, as above.
  - `DESIGN.md:258-264` (token-only): *"a literal length where a token exists fails
    `TestAppCSSRawLengthsAreAllowlisted`, and a token invented on `:root` fails
    `TestAppCSSRootDeclarationsAreInventoried`"* — `max-width: none` introduces no length,
    and A1a introduces no token, so both are safe. `120rem` (A1b) is a `:root` change and
    must be added to the inventoried set (`assets_test.go`/`layout_grammar_css_test.go`
    keep that list).
  - One-stylesheet rule: everything stays in `static/app.css` (the CSS tests read the
    *served* stylesheet, so a second file would not even be seen by them).
  - `DESIGN.md:274-277`: *"The grammar caps and composes; it does not compact … a cap is a
    maximum, never a target."* — the fix is consistent with this; it removes a cap, adds
    no density change.
  - Palette/motion: untouched (pure geometry; no token, colour or transition involved).
- Follow-on risk of un-capping the mailbox (must be decided, not discovered): the reader's
  column would be 72ch of text in a ~2280px pane. `.message-view` deliberately has no
  `max-width` (`mail_layout_css_test.go:245` asserts that), and `.message-body` /
  `.message-notice` / `.message-attachments` / `.message-nav` are prose-capped
  (`app.css:1333`, `1389-1396`). Widening the shell without centring that column moves the
  whitespace *inside* the pane. Decide up front whether the reading column also gets
  `margin-inline: auto` (and update that test) or the list is capped while the message view
  fills.

---

## Symptom B — top bar: Compose vs the links are not on a common line

### Evidence

`static/app.css:405-408`

```css
.mail-toolbar-actions {
  display: flex;
  gap: var(--space-2);
}
```

No `align-items`, so the flex default `stretch` applies. The row's cross size is set by
its tallest item, the Compose `<button>`, which takes the shared control scale:

`static/app.css:3330-3337`

```css
input:not([type="file"], [type="checkbox"], [type="radio"]),
select,
button,
textarea {
  min-height: var(--control-height);           /* 2.25rem = 36px */
  padding: var(--control-pad-block) var(--control-pad-inline);  /* 4px 12px */
}
```

The seven sibling `<a>`s in `templates/partials/mail.html:5-13` get no box at all, so they
stretch to 36px and their text line box starts at the **top** of that 36px box, while the
button centres its own label. Measured: Compose ink 31–48 (centre 39); Search/Settings/
Filters/Contacts/Calendar/Help ink 22–41 (centre 32). **9px of ink offset, links high.**

This is *inherent to the row*, not contextual: the outer `.mail-toolbar` sets
`align-items: center` (`app.css:387-390`), so all nine children's **boxes** are centred
(identity measures centre 38, button 39) — which is why the boxes look right and only the
*ink* is wrong. Nothing here depends on viewport width. Note the sibling bars already do
this correctly: `.message-actions` (`app.css:1242-1246`), `.calendar-nav`/`.calendar-views`
(`app.css:2504-2512`) and `.compose-draft-actions` (`app.css:3547-3550`) all state
`align-items: center`; `.search-toolbar` uses `baseline` (`app.css:458`).

### Minimal correct fix

One property:

```css
.mail-toolbar-actions {
  display: flex;
  align-items: center;   /* the Compose box and the link ink share one centre */
  gap: var(--space-2);
}
```

(`align-items: baseline` also works and gives exactly equal baselines — Compose's box
would then ride 4px lower than the links' boxes, which is typographically correct and is
what `.search-toolbar` already does. `center` matches the bar's own `align-items: center`
and the majority of the sheet; either is a one-line change. Measured outcome with
`center`: link ink ≈ 28–47 vs button 31–48, within the button's 4px vertical padding.)

### Blast radius

- One selector, one declaration, desktop only: the phone query hides every anchor in the
  row (`app.css:2065-2069`), so nothing at `≤48rem` can regress; `.mail-menu nav` is a
  `flex-direction: column` (`app.css:622-627`) and is unaffected.
- Tests: `internal/server/mail_layout_css_test.go:36-37` only checks that
  `.mail-toolbar-actions` spaces on the ladder (gap/padding/margin prefixes) — adding
  `align-items` is green. **No test pins the current `align-items` or the stretch**, which
  is why this shipped: add one (assert `align-items: center` on the row, and/or assert the
  row's children's ink centres agree within 2px via the browser probe).
- DESIGN.md: no rule names toolbar alignment; `DESIGN.md:248-255` ("**Controls**") is about
  the height/padding scale and is untouched. Palette/motion/one-stylesheet: untouched.
- Latent same-class bug, verified absent today: `.compose-actions` (`app.css:3513-3519`)
  also omits `align-items`, but both its children are real `<button>`s and the `compose-sent`
  variant's children are `.btn-*` anchors that carry their own `inline-flex; align-items:
  center` box (`app.css:3536-3543`), so no ink offset. Any future *bare* anchor beside a
  button in a flex row without `align-items` reintroduces symptom B — worth a lint-style
  CSS test.

---

## Symptom C — the compose view is a narrow strip

### Evidence

`static/app.css:3361-3375`

```css
/* Compose is a form surface, so it takes the grammar's form measure instead of
 * stretching across whatever holds it: the fields run to `--measure-form` and no
 * further, and the width the pane has left over stays empty rather than turning
 * the subject and the message into full-width slabs. … */
.compose {
  max-width: var(--measure-form);   /* 30rem = 480px */
}
```

`static/app.css:3397-3399` only centres that strip:
```css
#main > .compose { margin: var(--space-4) auto; }
```

Measured: whole-page `/compose` section = **480px at x=1040, i.e. 18.75% of 2560**, every
field/textarea/action row 454px wide; the in-pane compose (Compose button → `#mail-pane`)
is the same 480px inside a 1052px pane. The `textarea` is `min-height: 40vh`
(`app.css:3411-3414`) — a 454×576 writing box on a 2560-wide screen. The maintainer's
"~10%" is this same rule on a wider display: 480/3840 = 12.5%, 480/5120 = 9.4%.

Note the internal contradiction that proves it is a mistake rather than a taste: the same
file releases `--measure-form` for the rows that *are* the content —
`.field--wide { max-width: none }` (`app.css:291`) — and `templates/partials/compose.html`
gives the subject, message and attachments that class. Those two rules cancel out: because
`.compose` is 480px, `.field--wide` still measures 454px. On the whole surface there is
not one control wider than 480px.

### Root cause

The compose surface's cap is the **field** measure (`30rem`), not a **surface** measure.
Every other form surface that holds more than one column is a page column —
`.page` (`app.css:1618-1623`) and `.search-page` (`app.css:437-444`) are both
`calc(var(--measure-form) * 2 + var(--pane-gap))` = 972px. Compose is the only
multi-purpose editor capped at a single field's width, and it is exactly the surface whose
content (an email being written) is open-ended.

### Minimal correct fix

Raise the **surface** to the page column while leaving the **rows** on the form measure —
this needs no new width declaration, so `composeMeasureDecls` (§blast radius) stays at 1:

```css
.compose {
  max-width: calc(var(--measure-form) * 2 + var(--pane-gap));  /* 972px */
}
```

Result at 2560: section 972px (38%), address rows stay 480px (`.field` cap,
`app.css:272-278`), and the subject/message/attachment rows (`.field--wide`) finally take
the column: 972×576 textarea. At 1440 nothing changes (972 < 1344 < 1440). Optionally the
compose section can then be dropped from the `#main > .compose` centring special case —
it still wants `margin: var(--space-4) auto`.

If a wider message box is not wanted, the alternative is to keep 480 for the fields and
give only `.compose textarea`/`.field--wide` the pane width (`max-width: none` on the
section and a cap on the address rows) — but that splits the form's ink edges, which
`DESIGN.md:220-224` explicitly forbids (*"so the field rows and the message box share both
ink edges"*).

### Blast radius

- Selectors: `.compose` only (plus, if taken, the `#main > .compose` margin). The in-pane
  compose (reply, `#mail-pane` target) inherits the same change, which is the point: a
  reply on a 2560 screen is currently a 480px strip inside a 1052px pane.
- Tests pinning the current geometry:
  - `internal/server/compose_login_grammar_css_test.go:16-33`
    (`TestAppCSSComposeSitsOnTheFormMeasure`) — asserts
    `max-width: var(--measure-form)` **and** `composeMeasureDecls(section) == 1`
    (counts lines starting `"  max-width:"` in the compose section,
    `compose_login_grammar_css_test.go:210-220`). Changing to the two-measure expression
    keeps the count at 1, so only the literal in the assertion and its comment
    ("stayed narrow") change. A fix that added a second `max-width` rule (e.g.
    `.compose .field { max-width: none }`) would fail the count.
  - `internal/server/compose_login_grammar_css_test.go:27-29` — `.compose-grid` must state
    no `max-width` and no `width`. Unaffected.
  - `internal/server/compose_css_test.go:29+` and `compose_login_grammar_css_test.go:190`
    (form markup shape) — unaffected.
  - `internal/server/page_shell_css_test.go:278-283` — exactly one `.field {` rule in the
    sheet; unaffected if `.field` itself is not changed.
- DESIGN.md rules constraining it: `DESIGN.md:216-224` ("**Measures**") records
  *"Compose has no label column: its column is `--measure-form`"* — that sentence must be
  amended (its first clause stays true), which is the design decision this ticket has to
  make. Token-only (`DESIGN.md:258-264`): the expression reuses existing tokens, no raw
  length, no new `:root` entry. One width query (`DESIGN.md:264-266`): no breakpoint added.
  One stylesheet: still `static/app.css`. Palette/motion: untouched.
- Open question: 972px at 2560 is 38% — better, but is a two-measure editor enough? A
  mail app's composer commonly takes the pane (or a right-hand sheet). If the maintainer's
  expectation is "the composer fills the work area", the fix is `max-width: none` inside
  `.mail-pane` (and the page column on the whole-page route), not 972. That choice is a
  scope decision, not a CSS one, and should be made before the ticket is written.

---

## Why our gates missed all three

1. **The geometry baseline never goes above 1440.**
   `tools/browser-smoke/cmd/geometry/main.go:104`:
   `var viewports = []viewport{{390, 844}, {768, 900}, {1440, 900}}` — and
   `geometry-baseline.json` contains exactly those three (`1440x900`, `768x900`,
   `390x844`; 38/36/36 metrics each, pages `/mail /calendar /compose /contacts
   /settings`). 1440 is precisely the width at which the 84rem cap is nearly invisible
   (1344 content, 48px gutters), so the guard was tuned at the one viewport where the
   cap is invisible.
2. **No metric measures a proportion.** Every entry is an absolute edge or pitch —
   `mail.content-left` (60 at 1440), `calendar.content-left` (246), `mail.toolbar-height`
   (54), `mail.row-pitch`, `compose.field-pitch`, `compose.content-left`. Nothing asserts
   *content width ÷ viewport* or *gutter sum*, and every one of those absolute numbers is
   unchanged by shrinking the content, so a cap can be wrong by a factor of two and
   `-check` still exits 0. (Adding a 2560 viewport would not have caught it either: the
   baseline is captured *from the current tree*, so the wrong geometry would have been
   enshrined as the expected one.)
3. **`shots` does render 3072×1728 — but asserts only overflow.**
   `tools/browser-smoke/cmd/shots/main.go:121-126` lists `{1440,900}`, `{390,844}`,
   `{3072,1728}`, `{820,1180}`, and `main.go:404-416` reports
   `scrollWidth vs innerWidth` — horizontal overflow only. 1344px of content in a 3072px
   window passes. The 4K images would *show* the two-thirds void and the 480px composer,
   but no assertion reads them; the fill was left to an eyeball, and the eyeball did not
   flag it.
4. **The toolbar has no vertical-alignment metric at all.** `mailMetrics`
   (`cmd/geometry/main.go:428-470`) records the toolbar's *height* and the chrome/list
   pitches — never the ink position of the controls inside the bar. A 9px ink offset
   between the Compose label and seven links cannot drift-check, because nothing in the
   baseline expresses "these share a line".
5. **The CSS unit tests defend the caps as values.** `layout_grammar_css_test.go:18`
   asserts the literal `--shell-measure: 84rem`; `layout_grammar_css_test.go:54-58`
   asserts `#main` *is* capped; `calendar_grammar_css_test.go:187` asserts the calendar
   *is* the two-measure page column; `compose_login_grammar_css_test.go:21` asserts
   `.compose` *is* 30rem; `compose_login_grammar_css_test.go:214` caps the number of
   measures in the compose section at one. Each is a *grammar-compliance* assertion: an
   intentional cap and a cap that is half the size it should be produce the identical
   green test. Nothing compares a rendered width against the window it is rendered in, so
   "correctly consumes the token" and "reads as two-thirds empty" are indistinguishable
   to the suite.
6. **DESIGN.md recorded the defect as intent.** `DESIGN.md:202-205` states the 1440/3072
   outcome as a feature ("a balanced page with even gutters"), so a reviewer checking the
   code against the design found it compliant. The gap is in the design rule, and the
   guard that would catch such a rule — a rendered proportion — does not exist.

Concrete gate to add (one place, no new breakpoint in the sheet):
in `cmd/geometry`, add a `1920x1080` and a `2560x1440` viewport plus two *ratio* metrics
(`mail.content-fill` = `.mail-body` width ÷ `innerWidth`, `calendar.content-fill`,
`compose.content-fill`) asserted with a floor (e.g. ≥ 0.6), and a `mail.toolbar-ink-centre`
metric comparing the Compose button's and the last link's text centres with a 2px
tolerance. The baseline would then fail on today's tree with 0.52 / 0.38 / 0.19 / 9px —
i.e. all three symptoms, on one run.

## Resolution

Fixed by two CSS tickets, both green at `go build ./... && go vet ./... &&
go test ./... -count=1` in one serial run (32 packages `ok`, 0 `FAIL`, DSNs from
`dev.env` against Postgres on `:55432`):

| commit | ticket | change |
| --- | --- | --- |
| `039178a` | 13 — `issues/13-large-display-workspace-measures.md` | the workspace exception in `#main` (mailbox and calendar take the window; pages keep 84rem), the calendar's second cap deleted, the reading column centred in its pane, compose split into surface and rows; `cmd/geometry` gained the 2560×1440 viewport and three `content-fill` proportions (110 → 160 metrics) |
| `0385398` | 14 — `issues/14-toolbar-ink-alignment.md` | the toolbar's ink alignment: the Compose control and the seven links share one line at every width, pinned by `internal/server/alignment_css_test.go` |

Measured at **2560×1440** against the committed `geometry-baseline.json` with
`/tmp/geometry-final -base http://127.0.0.1:8081 -check` (Chrome for Testing
155.0.8059.39, app built from `0385398`): **160/160 metrics pass, exit 0**, two
consecutive runs byte-identical. The numbers the diagnosis complained about, now
pinned in the baseline (light pass; the dark pass agrees):

| metric | before | after |
| --- | --- | --- |
| `mail.content-fill` | 52% | **99.1%** |
| `calendar.content-fill` | 38% | **100%** |
| `compose.content-fill` | 19% | **38%** (page column; 67.5% at 1440) |
| `mail.subject-lane` | 590 (at 1440) | **1806** |
| `mail.chrome-above` | — | 201.1 at 1440 and 2560, 223.6 at 390 and 768 |
| `page.content-left` (`/settings`, `/contacts`) | — | **806** (unchanged page cap) |
| `overflow.horizontal`, every route | — | **0** |

The browser smoke gate is green on the same server: 21 PASS / 3 SKIP / 0 FAIL,
exit 0 — the three SKIPs are the documented environment ones (`SANDBOX-IFRAME`
and `FRAME-REBIND` because the rows opened carry no HTML body, `FILTERS` because
ManageSieve 4190 is absent), matching `visual-pass.md`'s reference run.
`cmd/shots` captured the 2560×1440 evidence: `mail-2560x1440-light.png`,
`mail-2560x1440-dark.png`, `calendar-2560x1440-light.png`,
`calendar-2560x1440-dark.png`, each reporting no horizontal overflow.

One honest blemish: the first `-check` of this closing run reported a single
`FAIL mail.chrome-above /mail 390x844 light got 268.1 want 223.6 (+44.5)` — one
transient extra line above the phone list. It did not reproduce in three later
runs, including one against a freshly started app and one immediately after a
full smoke suite (all 160/160 green), so it is recorded here as an unexplained
one-off rather than a drift to accept with `-update`.

Geometry verdict: **the three symptoms the diagnosis listed are closed and the
guard now fails if they come back** — the proportions are baseline entries at
2560, and the toolbar ink has a CSS test of its own.
