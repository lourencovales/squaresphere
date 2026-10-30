# Release notes — v1.7

**Visual density release.** No schema, protocol, routing, interaction-model or
colour change. v1.7 is the layout pass the v1.6 screenshots asked for: the
interface stops stacking full-width blocks and starts composing from one
grammar — a capped, centred shell, a measure per surface, one control scale, one
spacing ladder, and real desktop pane proportions. Every route, handler and
script behaviour is unchanged; the palette, both themes, the server-rendered htmx
model and the no-JavaScript paths are exactly as v1.6 left them.

## The short version

Through v1.6 the app worked and read as raw. A settings fieldset stretched to
1340px around a 200px field. The message body ran the width of a 4K window. The
mail header, the calendar form and every account page stacked as full-width
blocks with no measure of their own. At 1440 and 3072 pixels the workspace was
pinned to the left edge, so a wide monitor showed one enormous column and a
band of empty space. Phone layouts, which v1.6 had just settled, inherited the
same uncapped boxes.

v1.7 answers that with geometry and nothing else. `static/app.css` now declares
the layout grammar once, on `:root`, and every surface composes from it: the
shell centres beyond `84rem`, reading surfaces hold the `72ch` prose measure,
forms run to the `30rem` form measure, panels that open over a page cap at
`34rem`, controls take one height and one padding from a shared rule, spacing
comes from a quarter-rem ladder, and the desktop mailbox is a real
sidebar-plus-content grid with the list minimum floored so neither pane squeezes
into a strip. Comfortable density is preserved throughout: the grammar caps and
composes, it never compacts.

## What is different

**The grammar is declared once, on `:root`.** `--shell-measure` (`84rem`),
`--measure-prose` (`72ch`), `--measure-form` (`30rem`), `--measure-dialog`
(`34rem`), `--control-height` (`2.25rem`) with `--control-height-touch`
(`2.75rem`) as the phone step, `--control-pad-block` × `--control-pad-inline`,
the quarter-rem ladder `--space-1` through `--space-4`, and the pane
proportions `--pane-sidebar-min` (`12rem`), `--pane-sidebar-width` (`16rem`),
`--pane-list-min` (`24rem`) and `--pane-gap` (`0.75rem`, itself a rung). Geometry
is theme-independent, so the dark block deliberately does not restate it.
`DESIGN.md` codifies the five rules (shell, measures, controls, rhythm, panes) in
`## Layout` and adds a closing Do: compose from the grammar, never restate a
width, a control height or a gap as a literal. The `baseline-ui` skill checks
the same rules.

**Wide screens balance.** `#main` takes `max-width: var(--shell-measure)` and
`margin-inline: auto`, so a 1440- or 3072-pixel window shows a centred page with
even gutters instead of a workspace hugging the left edge. The offline banner
and the status footer sit outside the shell and stay full-bleed, so neither
gains a gutter it should not have.

**The mailbox is two panes, and geometry only.** `.mail-body` is a grid of
`minmax(var(--pane-sidebar-min), var(--pane-sidebar-width))` beside
`minmax(var(--pane-list-min), 1fr)`, a `--pane-gap` apart. An opened message
occupies that flexible column in place of the list rather than claiming a third
track, so opening a message never reflows the shell: the proportions are
geometry, and v1.6's focus, history and search-return behaviour is byte-for-byte
unchanged. The app bar is one row of chrome with its actions on the leading edge
and the session controls pushed to the trailing edge, and both the bar and the
sidebar space on the ladder. The pager closes the list as a row of its own —
way back, page count in muted tabular figures, way forward at the far end — and
the search page shares that rule so the two pagers cannot drift apart.

**The search page is two columns.** The criteria form is a column of the form
measure and the results take the flexible column, floored at the list minimum,
inside the same `.mail-pane` panel the message list uses. The form track is
shrinkable — `minmax(0, …)` — because the results keep their `24rem` floor:
between `48rem` and the sum of the two measures the form gives way inside the
page rather than pushing the grid past the viewport, which is the case that
overflowed in the 769–899px band before the review fix. The retired `42rem`
literal is gone, and below `48rem` the two columns stack into the one-column
shape the phone shipped with. The result table is a fixed three-column grid so a
long subject cannot squeeze the sender, and cross-mailbox rows keep their folder
lane.

**The message view holds a readable line.** The header block stays chrome and
spans the pane; the plain-text body, the HTML frame, the notices, the invite, the
attachments and the pager sit in one prose-measure column instead of running the
width of a wide window. A long unbreakable token still scrolls inside its own
block rather than widening the pane, and the sandboxed frame is capped from
outside so no rule reaches into the message document.

**Compose and login are measured surfaces.** `.compose` is capped at the form
measure; the address rows keep the `7rem` label column DESIGN records, and the
wide rows — subject, message, attachments — take the measure itself. The draft
notice, the form, the status line and the sent completion are all children of
that section, so they land on one column instead of each finding its own width,
and a whole-page compose centres in the shell the way the help page and the
login panel do. The login panel keeps its `min(26rem, 100% - 2rem)` centred cap
and now spaces from the ladder.

**The calendar sits in the measure it needs.** The event form is capped at the
form measure with a `7rem` label column that collapses below `48rem`; the day
view's hour grid and the agenda take the prose measure, while the week grid keeps
the pane's width, because seven columns are what that width is for. `/calendar`
takes the page inset when the section stands alone and the in-pane calendar keeps
its v1.6 placement, and the delete confirmation stays a panel at the dialog
measure. `templates/partials/calendar.html` changed structure only — explicit
label/input pairs and a `data-single-day` marker emitted only when the grid really
is one day — with every field name a handler reads unchanged.

**Settings, contacts and filters are pages, not stretched blocks.** A shared
`.page` shape — one column of panels at `calc(var(--measure-form) * 2 +
var(--pane-gap))`, centred in the shell — carries all three. Settings is a
two-column grid: Preferences beside the send-as identities, with the heading,
status lines and the reminders band spanning the page. Contacts sets the address
book beside the form that edits it (the form takes the form measure, the list the
column that is left),
and the contacts search is a control strip inside the form measure. Filters
stacks its panels in the order its own instructions describe, with the rule rows
as sub-panels that wrap rather than overflow. Only the three root class lists
changed in the templates; no handler, CSRF or confirmation behaviour moved.

**The delete confirmations are the dialog measure.** `.confirm-delete` already
capped at `--measure-dialog`; v1.7 gives the identity, contact and filter
confirmations the page's inset and centres them, so a confirmation reads as a
panel that replaces the page rather than as a fragment near its left edge.

## What an operator must do

Nothing. There is no configuration change, no migration and no dependency
change. v1.7 is a stylesheet and template-structure release: the built binary
serves the new geometry as soon as it is deployed, and a browser holding a
cached `app.css` picks it up on the next load.

## Accepted limitations

- **The filter delete-confirmation has no screenshot.** ManageSieve (port 4190)
  is unreachable on the reference dev server, so the filters editor renders its
  unavailable notice there and the confirmation cannot be reached. The panel is
  pinned structurally instead — the identity and contact confirmations were
  captured at 1440×900, 390×844 and 3072×1728 in both themes, and the filter one
  shares the same `.confirm-delete` rules under the same template test
  (`account_pages_templates_internal_test.go`).
- **The settings tracks sit `12px` under the form measure.** `.page`'s padding is
  inside its border box, so two form-measure tracks plus the gap subtract the
  padding from the content. It is a report-only measurement note, not a
  misalignment: the two columns still agree with each other.
- **In-pane compose is left-aligned.** The section is capped but not centred
  inside the mail pane, because the pane's own padding is the inset and a cap is
  a maximum, never a target. A whole-page compose does centre.
- **The calendar's delete confirmation keeps its v1.6 placement.** It is a panel
  at the dialog measure with the page inset as a margin, not a centred column;
  that is the placement v1.6 shipped and v1.7 did not move it.
- **No real assistive-technology (AT) pass.** DOM focus, keyboard operation and
  accessible markup are covered; NVDA, JAWS and VoiceOver remain unverified.
- **Browser smoke remains outside CI.** The nested `tools/browser-smoke` module
  (headless Chrome + chromedp) is not wired into `go test` or CI, so its checks
  and the screenshot captures run at close-out. The main module does not depend
  on browser tooling.

## Testing

- `gofmt -l .`, `CGO_ENABLED=0 go build ./...` and `go vet ./...` are clean on
  the merged branch; `go test ./...` is green, including the fake tier, the
  Postgres and SQLite conformance suites and the v1.5/v1.6 behaviour tests, which
  are unmodified. One pre-existing CSS seam test changed with the stylesheet it
  reads: `TestAppCSSMessageMeasure` asserted the message view's `72ch` literal and
  now asserts the token it consumes.
- The grammar has its own seam tests, one set per lane: `layout_grammar_css_test.go`
  (grammar declared, shell capped and centred, pane grid consumes the
  proportions, controls from the scale, measure tokens match the surfaces),
  `mail_layout_css_test.go` (ladder spacing, trailing-edge session controls, the
  two-column search page, the form measure, pagers as a row, the prose measure on
  message content, the fixed result grid, measure literals matching their
  tokens), `compose_login_grammar_css_test.go`, `calendar_grammar_css_test.go`
  with `calendar_grammar_internal_test.go` (including the single-day marker),
  and `account_pages_css_test.go` with `account_pages_templates_internal_test.go`.
  Thirty-three focused tests in all; they read `static/app.css` itself (four of
  them read the rendered template instead), so a future edit that reverts to a
  literal fails.
- The contrast gate (`TestAppCSSTokenContrast`) and the `DESIGN.md` palette drift
  check (`TestDesignMDMatchesAppCSS`) still pass: v1.7 adds no colour and no
  theme.
- Rendered review evidence: screenshots at 1440×900, 390×844 and 3072×1728 in
  light and dark per lane, captured with `tools/browser-smoke/cmd/shots`, which
  now reports document `scrollWidth` against the viewport so overflow is measured
  rather than eyeballed. Each lane had an independent image-capable reviewer pass;
  ticket 02's first pass failed (a `769–899px` search-page overflow, plus a stale
  DESIGN measure) and passed re-verification after the shrinkable-track fix. The
  nested browser-smoke module builds and vets.

## Not in this release

A compact or density-variant restyle; a preview pane or a third desktop column;
any focus-model, history, routing or handler change; phone-specific redesign
(the phone keeps its v1.6 shape and only inherits shared tokens); new colour
tokens or a theme change; redesigning the calendar's period or the message view's
chrome; and bringing browser smoke into CI.
