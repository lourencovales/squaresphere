# 06: State primitive

**Status:** open
**Type:** task
**Blocked by:** 01, 02

The sheet describes states but mostly does not style them. `.htmx-indicator` is
`display: none` and its request state is `display: block`, so the "Loading
messages…" line and compose's "Sending…" line each add a row's height when they
appear and take it away when they leave — feedback that moves the content it
reports on. Disabled controls are unstyled while filters renders three of them
(the `Activate` and `Delete` disabled branches and the unavailable editor).
Hover exists on exactly one idiom (`.folder-link:hover`), so anchors, boxed
controls and rows each behave differently or not at all. Empty states are four
selectors with no padding of their own: on `search-1440x900-light.png` the
message sits ~10px from the panel's left border against ~25px above and below
([`../../ui-audit/visual-desktop.md`](../../ui-audit/visual-desktop.md) item 6 as
refuted and corrected). None of this is in the phase-0 baseline — no hover,
focus, keyboard cursor, open menu, dialog, loading or empty-mailbox state was
captured ([`../../ui-audit/phase0-shots/MANIFEST.md`](../../ui-audit/phase0-shots/MANIFEST.md)
"No interaction states anywhere") — so this ticket is accepted on structural
assertions plus captures with the state forced, not by comparison.

## Design

- **One empty state.** `.empty-state` replaces the paint-and-padding gap around
  `.search-empty`, `.message-empty`, `.folder-empty` and `.contacts-empty`:
  `padding: var(--space-3); margin: 0; color: var(--text-muted)`, and the panel
  around it comes from 01's `.panel`. Templates carry both classes
  (`class="panel empty-state"`) so the 10px-vs-25px asymmetry cannot recur.
- **One disabled idiom.** A single rule over the four control selectors —
  `button:disabled, input:disabled, select:disabled, textarea:disabled` —
  declares `color: var(--text-muted)`, `border-color: var(--border)` and
  `cursor: not-allowed`, using existing tokens only. No new colour token: if one
  were introduced, `TestAppCSSTokenContrast`
  (`internal/server/assets_test.go:95`) measures a fixed role table with one
  documented exemption (`--border`), and a token absent from that table is
  unguarded.
- **Two hover idioms, not five.** Anchors get one rule
  (`a:hover { text-decoration-thickness: 2px }`, ink unchanged), boxed controls
  get one (`button:hover, .btn-primary:hover, .btn-secondary:hover
  { border-color: var(--accent) }`), and the list row joins the idiom the folder
  link already has (`.message-row:hover { background: var(--surface-muted) }`).
  The per-surface hover rules are deleted rather than re-tuned.
- **The indicator reserves its line instead of toggling layout.**
  `.htmx-indicator` becomes `visibility: hidden` with
  `min-height: var(--space-4)` and `margin: 0`, and the request state becomes
  `visibility: visible`; the box is present in both states, so the list and the
  compose actions do not move when a request starts. `aria-live`/`role="status"`
  on both nodes is untouched.
- **No layer, no new token.** Nothing here adds a `z-index`:
  `TestAppCSSDocumentsStackingOrder` (`internal/server/login_css_test.go:85`)
  asserts the sheet holds *exactly* four values, so a fifth needs that test and
  its documented stack updated in the same commit.

## Acceptance

- New `internal/server/state_css_test.go` (helpers `servedStylesheet`,
  `cssRule`, `phoneRule`): `TestAppCSSEmptyStateIsOneRule` asserts
  `cssRule(t, css, ".empty-state")` carries the three declarations and that the
  sheet no longer contains `.search-empty`, `.message-empty`, `.folder-empty` or
  `.contacts-empty` selectors.
- Same file: `TestAppCSSDisabledControlsHaveOneIdiom` asserts the exact grouped
  selector block declares the three declarations, and that no `opacity` appears
  in it (a token-free dim would bypass the contrast gate).
- Same file: `TestAppCSSHoverIsTwoIdioms` asserts `cssRule(t, css, "a:hover")`
  and `cssRule(t, css, ".message-row:hover")` exist with their single
  declaration each, and that no other `:hover` selector in a surface section
  duplicates them.
- Same file: `TestAppCSSIndicatorReservesItsLine` asserts
  `cssRule(t, css, ".htmx-indicator")` contains `visibility: hidden` and no
  `display: none`, and that the request-state rule sets `visibility: visible`.
- Render tests unchanged and green: `compose_internal_test.go:138` and
  `messages_internal_test.go:245` still find
  `class="compose-uploading htmx-indicator"` and
  `class="message-loading htmx-indicator"`.
- **The empty-state rename's co-edit list is six render assertions, not two:
  every occurrence of the class strings `search-empty`, `message-empty` and
  `folder-empty` in `*_internal_test.go` is co-edited in the same change.** The
  sites, verified on the current tree:
  `search_internal_test.go:140` (presence), `:161` (exact
  `class="search-empty" role="status"`), `:206` (absence);
  `messages_internal_test.go:228` (presence), `:384` (absence); and
  `messages_filter_internal_test.go:165`, which carries the old name as prose in
  a failure message ("the folder-empty notice") rather than as a class
  assertion — it does not fail the rename, but its wording is corrected so the
  test names the state it means. Each of the other five is a class-string
  assertion on the new `class="panel empty-state"` markup.
- Forced-state captures at 1440×900 and 390×844, both themes, recorded in
  `## Comments` with the file names: idle vs loading on the mail list with the
  first row's y measured in both — the difference must be 0px; one disabled
  filter control (`filters-1440x900-*-state.png`); one hovered row and one
  hovered anchor. No comparison image exists for any of these; that absence is
  stated, not papered over.
- `go build ./...`, `go vet ./...`, `go test ./...` green.

## Files likely touched

`static/app.css`, `templates/partials/message-list.html`,
`templates/partials/compose.html`, `templates/partials/folder-list.html`,
`templates/partials/search.html`, `templates/partials/contacts.html`,
`internal/server/state_css_test.go` (new).

## Comments

- No passes yet.
