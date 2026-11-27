# 14: One common line for the toolbar's actions

**Status:** resolved
**Type:** task
**Blocked by:** 13

The mail toolbar's action row holds the Compose primary beside seven bare anchors
(`templates/partials/mail.html:5-13`). `.mail-toolbar-actions` states no `align-items`, so the
flex default `stretch` applies: the links take the height of the tallest item — the Compose
`<button>`, which takes the shared control scale's `--control-height: 2.25rem` — and their text
line box starts at the **top** of that 36px box, while the button centres its own label.
Measured on `/mail` at 2560×1440 (same run as [`../large-display-diagnosis.md`](../large-display-diagnosis.md)):

| element | box (top–bottom) | text ink (top–bottom) | ink centre |
| --- | --- | --- | --- |
| `.btn-primary` "Compose" | 21–57 (h 36) | 31–48 | **39** |
| `a.mail-search-link` "Search" | 21–57 (h 36) | 22–41 | **32** |
| `span.identity` (bar child, not row child) | 28–50 (h 23) | 29–48 | 38 |

The link ink sits 7px above the row's centre and 9px above the Compose label — the reported
symptom. It is inherent to the row and not contextual: the outer `.mail-toolbar` already states
`align-items: center` (`static/app.css:387-390`), so every child's *box* is centred (identity 38,
button 39) and only the *ink* is wrong. Nothing here depends on viewport width.

## Acceptance

- `.mail-toolbar-actions` states `align-items: center` (`center`, not `baseline`: it matches the
  bar's own `align-items: center` and the majority of the sheet — `.message-actions`,
  `.calendar-nav`/`.calendar-views`, `.compose-draft-actions` all do the same; `.search-toolbar`
  is the sheet's one `baseline` row). Measured outcome: link ink ≈ 28–47 against the button's
  31–48.
- A CSS test asserts the row's `align-items: center`; `mail_layout_css_test.go:36-37` (the
  spacing-ladder check on the same selector) stays green.
- The lint-style guard the diagnosis proposes: a CSS test that fails a flex row which states no
  `align-items` while holding a bare anchor sibling (`.compose-actions` and the `compose-sent`
  variant are the case that already works — both children are `<button>`s, or `.btn-*` anchors
  that carry their own `inline-flex; align-items: center` box — so the guard must encode that
  distinction rather than excuse the rule).
- `go build ./... && go vet ./... && go test ./...` pass.

## Files likely touched

`static/app.css`, `internal/server/mail_layout_css_test.go` (or a new
`internal/server/alignment_css_test.go` for the lint-style guard).

## Comments

**Guard scope widened to a second live instance (2026-11-27).** Re-deriving this ticket against
HEAD `039178a` moved the row from `app.css:405-408` to `app.css:416-419` (ticket 13 inserted lines
above it); the mechanism and the numbers held. Writing the lint-style guard as asked, however,
surfaced a second row with the identical defect that the diagnosis had not looked at:
`.calendar-form .actions` (`app.css:3056-3063`) is a flex row with no `align-items` that holds
`<button class="primary">Save changes</button>` beside a bare `<a class="danger">Delete</a>`
(`templates/partials/calendar.html:242-246`, the edit-existing-event form; `.danger` has no rule of
its own — only `.btn-danger` has a box). A guard scoped narrowly enough to miss it would have been
shaped around its own finding, so the fix was extended to that row deliberately, with the same
one-property rationale, and the guard covers compound selectors (`<parent> .subject`) as well as
single-class rows.

## Implementation note

**Change.** `.mail-toolbar-actions` and `.calendar-form .actions` each state `align-items: center`
(`center`, not `baseline`: it matches `.mail-toolbar`'s own `align-items` and the sheet's majority —
`.message-actions`, `.calendar-nav`/`.calendar-views`, `.compose-draft-actions`). No DESIGN.md edit:
no rule there names toolbar or action-row alignment, and the alignment is now asserted by tests
rather than stated as design intent.

**Tests.** `internal/server/alignment_css_test.go`:

- `TestAppCSSActionRowsShareOneCentre` — both rows declare `display: flex` and
  `align-items: center`.
- `TestAppCSSFlexRowsWithBareAnchorsStateAlignment` — the guard. It parses the *served* stylesheet
  into top-level rules (at-rule blocks skipped: the one width query only narrows the desktop sheet),
  takes each rule's subject class, keeps the flex rows that state no `align-items` and are not
  `flex-direction: column`, and then parses the templates into an element tree to find a row class
  whose element holds a bare anchor (an `<a>` no `a.<class>` rule in the same sheet gives
  `display: inline-flex; align-items: center`) beside a control (`<button>` or a boxed anchor). It
  also runs itself against a copy of the sheet with the toolbar's declaration removed and requires
  that the toolbar row is reported, so it cannot pass by having quietly stopped matching.

**Measured** (real Chrome for Testing, `chrome-headless-shell`, 1440×900, light scheme, `test1`,
`/mail` and the calendar edit-event form, same harness probe run against a server built before and
after the change; y in px, ink read with `Range.getBoundingClientRect()` on each element's text):

| element | before: box / ink / centre | after: box / ink / centre |
| --- | --- | --- |
| `.btn-primary` "Compose" | 21–57 / 30.5–47.5 / **39** | 21–57 / 30.5–47.5 / **39** |
| `a.mail-search-link` "Search" | 21–57 / 22–41 / **31.5** | 27.8–50.3 / 28.8–47.8 / **38.3** |
| `a.mail-settings` "Settings" | 21–57 / 22–41 / **31.5** | 27.8–50.3 / 28.8–47.8 / **38.3** |
| `a.mail-help` "Keyboard shortcuts" | 21–57 / 22–41 / **31.5** | 27.8–50.3 / 28.8–47.8 / **38.3** |
| `span.identity` (bar child) | 27.8–50.3 / 28.8–47.8 / 38.3 | 27.8–50.3 / 28.8–47.8 / 38.3 |
| `.calendar-form .actions` "Save changes" | 1077.4–1113.4 / 1086.9–1103.9 / **1095.4** | unchanged / **1095.4** |
| `.calendar-form .actions` "Delete" (bare) | 1077.4–1113.4 / 1078.4–1097.4 / **1087.9** | 1084.1–1106.6 / 1085.1–1104.1 / **1094.6** |

So the toolbar's link ink moves from centre 31.5 to 38.3 against the Compose label's 39 (0.7px, and
the links now sit inside the button's 4px block padding band — the diagnosis predicted ≈28–47), and
the calendar row's Delete link from 1087.9 to 1094.6 against Save changes' 1095.4 (0.8px). Before,
every anchor's *box* was the stretched 36px control height (21–57 / 1077.4–1113.4) with its text at
the top; after, the anchor takes its own 22.5px text box, centred in the row. Both axes were checked:
`.mail-toolbar`'s own box is 12–66 before and after and the action row stays 21–57, so the fix moves
ink and not geometry (`cmd/geometry`'s `mail.toolbar-height` is untouched); the phone query hides
every anchor in the toolbar row (`app.css:2095-2098`), so nothing at ≤48rem changes.

**Gate.** `go build ./...` ok, `go vet ./...` ok, `go test ./internal/server/ -count=1` ok
(5.0s) — the parent runs the full suite serially. Red first: before the CSS change the two new
tests failed, naming exactly the toolbar row (7 bare anchors) and the calendar row, and no other
row — the guard's only two findings on the whole tree.
