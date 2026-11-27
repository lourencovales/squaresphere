# 14: One common line for the toolbar's actions

**Status:** open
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
