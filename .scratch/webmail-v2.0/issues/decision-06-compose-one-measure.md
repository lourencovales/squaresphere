# Design decision 6: compose takes one measure, and the actions move to the top

**Status:** resolved
**Lane:** 2.0 design pass
**Ruling:** triage §Decisions 6 (findings §7.1-§7.2), committed `cb7f5b3`
**Commit:** `7ed434d`

## The problem

Three field widths in one form — To/Cc/Bcc about 480px, Subject and Message
about 1100px — so the form had two left edges and read as unfinished; and the
action row sat below the fold at 1440×900, so sending a long draft required
scrolling past the whole body.

## The ruling

Every field takes the form's measure; Send, Save draft and Discard move up beside
the "New message" title, top right. **Rejected:** one measure with the actions
left at the bottom (Send still falls below the fold — the defect being fixed);
keeping the three widths.

## What landed

`7ed434d` (`compose: one measure, and the actions at the top of the form`).

- The surface releases the field primitive's cap (`.compose .field { max-width:
  none }`); every row — From, To, Cc, Bcc, Subject, Message, Attachments — runs to
  the surface's one column, and `.field--wide` is rendered on no compose row.
- Send and Save draft move in the **markup**, not with a CSS order: a row left
  last in the document and lifted by the cascade would leave keyboard focus and
  screen-reader order below the fields while the eye reads them above them
  (WCAG 2.4.3). They stay inside the same form, so they still submit it and
  `hx-disable="find button"` still finds them.
- The message box loses its `min-height: 40vh` floor, which put its bottom edge
  under the sticky footer at 1440×900. The shell hands a whole-page compose the
  height above the footer (`#main:has(> .compose)`), the section passes it to its
  form, and the row holding the textarea grows. Inside the pane, where there is no
  height to inherit, the box is its `rows="12"` content height on a control-scale
  floor.

Red first: `TestComposeActionsPrecedeTheFields` failed on "the action row (offset
4523) comes after the first field (offset 1541)";
`TestAppCSSComposeFieldsShareTheSurfaceMeasure` on "app.css has no '.compose
.field' rule"; `TestAppCSSComposeMessageBoxFitsThePage` on the 40vh floor and the
missing height chain.

## Checkable acceptance

- Every compose row shares the surface's one column, and no row carries
  `.field--wide`.
- The action row precedes the fields **in document order**.
- The message box fits above the footer at 1440×900 without a viewport-height
  floor.

## The trade-off, stated plainly

The reader now reaches Send before the fields. That is the price of putting the
actions where they are visible, paid knowingly rather than by lifting the row with
CSS. Save draft remains the first submit button in the document, so implicit
submission (Enter in a field) still saves a draft instead of sending.

## Deferred

- §7.3 ("Back to mail") went at `acc6726`. The compose *surface* was not otherwise
  redesigned; the review later gave Send its own indicator and a one-way-safe
  disable (`7aa9b97` item 2).

## Files touched

`templates/partials/compose.html`, `static/app.css`, `DESIGN.md`,
`internal/server/compose_css_test.go`,
`internal/server/compose_actions_css_test.go`,
`internal/server/compose_internal_test.go`, three compose render goldens.
