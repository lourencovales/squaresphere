---
version: alpha
name: Webmail
description: A server-rendered htmx mail client with a token-driven light/dark theme and a flat, single-stylesheet visual system.
colors:
  bg: "#232a2e"
  surface: "#2d353b"
  surface-muted: "#343f44"
  text: "#d3c6aa"
  text-muted: "#9da9a0"
  border: "#475258"
  border-control: "#859289"
  control-bg: "#232a2e"
  accent: "#7fbbb3"
  accent-contrast: "#232a2e"
  selected: "#3a515d"
  danger: "#f48a8c"
  warning: "#d9a400"
  focus: "#dbbc7f"
  attention: "#d9a400"
  quote-1-bar: "#7fbbb3"
  quote-2-bar: "#a7c080"
  quote-3-bar: "#e67e80"
typography:
  body:
    fontFamily: system-ui, -apple-system, "Segoe UI", Roboto, sans-serif
    fontSize: 15px
    lineHeight: 1.5
  mono:
    fontFamily: ui-monospace, SFMono-Regular, Menlo, monospace
rounded:
  base: 6px
spacing:
  "1": 0.25rem
  "2": 0.5rem
  "3": 0.75rem
  "4": 1rem
---

## Overview

Webmail is a mail client for one person's accounts, served by a Go process and
navigated with htmx swaps. Its visual direction follows from that: a dense,
information-first workspace rather than a marketing surface, one accent, and
depth expressed by borders and surface tone instead of shadow. Every colour,
radius and font resolves from `static/app.css`; the UI has no theme switcher,
following the operating system's light/dark preference instead.

## Colors

`bg` is the workspace behind everything; panels sit on `surface`, and
`surface-muted` marks a hovered row, a recessed strip inside a panel, or a
button's fill. `text` carries content, `text-muted` carries metadata that is
present but secondary (timestamps, sizes, help text) — never primary content.
`border` is the decorative separator: every panel edge and divider is a
one-pixel border, not a shadow. It is deliberately low-contrast, so it is never
the boundary of a control.

`border-control` is that boundary — the outline of an input, select, textarea or
button — and `control-bg` is the fill of a field. Both palettes declare them,
because the browser's own control chrome is a grey from outside the palette in
either theme.

`accent` marks the one primary action or current link on a surface, paired with
`accent-contrast` for text drawn on top of it. `selected` is a filled background
for the current folder or row (everforest `bg_blue`, so a selected row reads
tinted rather than monochrome) and is not used for emphasis elsewhere. `danger`
is reserved for destructive intent and error text. `focus` belongs to the focus
ring alone — yellow in everforest — and must not be borrowed as a decorative
colour.

The three severity inks are separate roles and must not be borrowed for one
another: `danger` is error text and destructive intent, `warning` is advisory
prose — something the user should know that is not a failure — and `attention`
is only the starred/flagged glyph's ink (ADR-0018). `warning` clears 4.5:1 on
`surface` in both themes (4.80 light, 5.50 dark) and sits far enough from both
`danger` and `text-muted` in hue to be told apart from them, so an advisory never
reads as an error or as secondary metadata (ADR-0021).

`attention` (ADR-0018) is the second chroma role: the ink of starred/flagged
state, in a reserved glyph slot, never the colour of an action. It is parcel's
amber, fitted per theme so the glyph clears 3:1 on its surface. The
`quote-N-bar` trio is the quote-depth ramp (ADR-0018): blue, green, red — one
hue per nesting level in the message reader, bars and faint tints, never fills
that carry text on their own.

Use at most one accent-bearing element per view (the `attention` glyph is
state, not an action, and is exempt). A third accent is a design change, not a
detail.

## Themes

The theme follows `prefers-color-scheme`; there is no in-app switch and no
JavaScript involved. Both palettes are everforest, pinned at the `medium` step,
as decided in ADR-0016: **dark is the design language**, and light is its
daylight counterpart, not a second identity.

| Token | Light (everforest) | Dark (everforest) |
| --- | --- | --- |
| `bg` | `#f4f0d9` | `#232a2e` |
| `surface` | `#fdf6e3` | `#2d353b` |
| `surface-muted` | `#efebd4` | `#343f44` |
| `text` | `#5c6a72` | `#d3c6aa` |
| `text-muted` | `#5f6e5f` | `#9da9a0` |
| `border` | `#e0dcc7` | `#475258` |
| `border-control` | `#7d8c7c` | `#859289` |
| `control-bg` | `#efebd4` | `#232a2e` |
| `accent` | `#1177a6` | `#7fbbb3` |
| `accent-contrast` | `#fdf6e3` | `#232a2e` |
| `selected` | `#e9f0e9` | `#3a515d` |
| `danger` | `#d22e33` | `#f48a8c` |
| `warning` | `#a35b00` | `#d9a400` |
| `focus` | `#c07800` | `#dbbc7f` |
| `attention` | `#a35b00` | `#d9a400` |
| `quote-1-bar` | `#1177a6` | `#7fbbb3` |
| `quote-2-bar` | `#668c3a` | `#a7c080` |
| `quote-3-bar` | `#d22e33` | `#e67e80` |

Every **colour** token is declared in both palettes, so any rule may consume any
colour in either theme and no `var()` fallback is needed. Geometry is not
palette-dependent and is therefore declared once, in the same light `:root`
block: the layout grammar, `--glyph-slot`, `--radius` and `--text-title` have no
dark restatement, and a rule that consumes one gets the same value in both
themes. `color-scheme` is declared on the document so form controls and
scrollbars follow the same choice as the tokens.

Light cannot take the raw everforest values literally either — every raw light
accent measures 2.1–3.1:1 on `bg0` — so five light tokens are **fitted inks**
under the same rule dark uses for `danger`: same hue, lightness moved, measured.
`text-muted` and `border-control` are fitted `grey2`, `accent` fitted blue,
`danger` fitted red and `focus` fitted yellow. Two of the fits moved from the
values ADR-0016 recorded: `text-muted` had to reach 4.5:1 on `control-bg` as
well as the surface, and `border-control` had to reach 3.0:1 on the workspace as
well as the panel — both kept their hue, only lightness moved. `selected` is
only 1.08:1 against the surface, so it never carries the state alone: weight
and, on mobile, the `accent` border do.

Form controls are **token-styled in both themes** by one shared block, with no
component classes: an input, select or textarea takes a `control-bg` fill, a
`border-control` edge, `text` ink and `text-muted` placeholders; a button fills
with `surface-muted`; the platform's own checkbox, radio and progress chrome is
tinted with `accent`.

### Browser chrome

Four surfaces sit outside the document, and all four carry the palette rather
than a colour of their own:

| Surface | Value |
| --- | --- |
| `<meta name="theme-color">`, dark (un-scoped default) | `--bg` dark, `#232a2e` |
| `<meta name="theme-color">`, light override | `--bg` light, `#f4f0d9`, scoped to `(prefers-color-scheme: light)` |
| Manifest `background_color` and `theme_color` | `--bg` dark, `#232a2e` |
| Icon tile / icon envelope | `--surface` dark `#2d353b` / `--text` dark `#d3c6aa` |

The un-scoped `theme-color` comes first so a browser that ignores the `media`
attribute still gets the dark-normative value. A manifest takes one value and
cannot follow `prefers-color-scheme`: the splash and the installed title bar are
therefore dark in both themes, which is the one deliberate mismatch in the
system. The icon mark keeps its shipped geometry — a tile with an envelope —
recoloured from tokens rather than redrawn; the maskable variant keeps the mark
inside the safe circle a launcher may crop to. `TestChromeThemeColourFollowsThePalette`,
`TestManifestChromeMatchesDarkWorkspace`, `TestIconMarkCarriesThePalette` and
`TestMaskableIconStaysInTheSafeZone` derive these values from `static/app.css`,
so the chrome cannot drift from the tokens.

## Typography

There is one body scale and one mono stack. Body text sets the rhythm for the
whole application; surface headings are the body face one step larger, and no
component restates a font stack. Code, shortcuts and anything the user must
read character-by-character use the mono stack.

Dense surfaces reduce size rather than typeface. The sheet's steps, and what
takes each: `0.7rem` the hour grid's hour marks; `0.75rem` badges, the calendar's
header rows and its event rows; `0.8rem` metadata (dates, the Earlier divider,
the status footer, hints, the calendar's `+N more`); `0.85rem` legends and dense
text (admin hints, the Sieve cap, compose's hint); `0.875rem` the offline
banner's one line, the width of a hint between the dense and label steps;
`0.9rem` every field label (the `.field` primitive's own step); `1rem` the one
panel heading that is not a surface title; `--text-title` (`1.1rem`) every
surface heading; and `1.15rem` the opened message's subject, the one line above
the title step. `kbd` is relative, `0.85em` of whatever sets it. A new step is a
design change, not a detail: the list above is every size the sheet declares.

Subject lines and folder names truncate instead of wrapping, and numeric
columns — counts, sizes, timestamps — use tabular figures so they align down
the column.

Reading measures are `72ch` (`--measure-prose`): the message body (on the
plain-text element and on the HTML frame element), the message's notices,
attachments and pager, help prose, the filters hint, and the calendar's day grid
and agenda. A quoted reply keeps its own layout inside the sandboxed frame; the
measure stops at the frame boundary.

Headings balance their line breaks and body copy balances ragged edges. Letter
spacing is adjusted in exactly one place: the mode bar's badge is tracked
(`letter-spacing: 0.08em`) so its uppercase word reads as a label on a tile
rather than as a shout. Nothing else changes it; a rule that sets it is a design
change, not a detail, and the calendar's micro-labels are tested to carry none
(`TestAppCSSCalendarMicroLabelsDropLetterSpacing`).

## Layout

The layout is a grammar the surfaces compose from, declared once as custom
properties on `:root` rather than restated per component. Five rules cover every
screen: a capped, centred shell; a reading or form measure per surface; one
control scale; one spacing ladder; and a pane grid with fixed proportions.

**The shell.** `body` is a viewport-height column (`min-height: 100vh`, then
`100dvh`) whose content row stretches, and `#main` is that row: it stops growing
at `--shell-measure` (`84rem`), centres what is left over, and takes the slack
above the footer. The cap is a **page** measure, and the account pages are what
it balances: a 1440- or 3072-pixel-wide window shows settings, contacts and
filters as a page with even gutters instead of a column pinned to its left edge,
and a short page ends on the footer rather than in a void. A **workspace** takes
the window instead, because its content *is* the work area — a mailbox's list and
panes, a month grid's seven day columns — so `#main` releases the cap when it
holds one (`#main:has(> .mail), #main:has(> .calendar:not(.confirm-delete)),
#main:has(> .search-page)`): 84rem is reasonable gutters at 1440 and two-thirds
margin at 2560. The mailbox and the month grid take that width whole: no rule
there measures what share of the window their content takes. The search page is
the one workspace that does not: its surface is *two* measured columns rather
than the whole window, so the criteria form sits above the results on the form
measure, centred rather than stretched, because a form is a
form, and the **search results are a bounded results column** — the page measure,
centred — because a result row answers the same reading task as the mailbox's
rows and a line of time, sender and subject spread across a 2560 display is a
line the eye cannot return to. So the shell still yields to the search page, and
the page spends that width on two columns of different measures. The vertical
axis follows the same rule. `body` is a viewport-height column and `#main` takes
the slack above the footer, so a workspace fills the window downwards as well as
across: the calendar page is the one surface whose content is *shorter* than the
window, and there the shell is itself a column flex container, so the surface
takes the height and passes it down to the grid. Which grid gets it depends on
what the height is for. The hour grid spends it: a day's 24 hours may not
compress under `--hour-row-min` (`2.5rem`) each, so the timed row is
`calc(24 * var(--hour-row-min))` — a floor a tall window still grows, and a short
one scrolls the page rather than squeezing a whole day into hairlines. The month
grid does not: a table given a definite height distributes the surplus across its
rows, header row included, which inflated the weekday labels and stretched six
week rows past the point where a cell reads, so the month table is content height
and its week rows are `clamp(5rem, 9vh, 10rem)` — the 5rem cell floor, a gentle
window-relative middle, and a cap at twice that pitch. The slack it declines
falls below the grid, above the footer. The mailbox
needs no such chain: its panes are sized by its content and the page scrolls. The
offline banner and the status footer sit outside the shell and stay full-bleed
(`TestAppCSSShellFillsTheViewportAboveTheFooter`,
`TestAppCSSShellIsCappedAndCentred`, `TestAppCSSCalendarFillsThePageHeight`,
`TestAppCSSCalendarHourRowsKeepTheirPitch`).

**Panes.** The desktop mailbox is a grid of two columns: a navigation sidebar
between `--pane-sidebar-min` (`12rem`) and `--pane-sidebar-width` (`16rem`), and
one flexible column floored at `--pane-list-min` (`24rem`). An opened message
occupies that flexible column in place of the list rather than claiming a third
track, so opening a message never reflows the shell — the proportions are
geometry only, and the panes are `--pane-gap` (`0.75rem`) apart. Panels never
scroll the page horizontally; the pane that overflows scrolls inside itself.

**Measures.** `--measure-prose` (`72ch`) is the reading measure and
`--measure-form` (`30rem`) the width a form's fields run to; `--measure-dialog`
(`34rem`) caps a panel that opens over the page; and `--hour-row-min` (`2.5rem`)
is the least an hour may be worth in the day and week grids. Login is a centred
`26rem`-capped panel and the search form takes `--measure-form`. A reading-measure
column is centred in whatever holds it (the message body, its notices,
attachments and pager), so a workspace's width becomes even space beside the text
instead of a one-sided gutter — and the calendar's agenda columns and its
single-day grid are such columns inside a workspace-wide section, so they are
centred too. A capped thing that holds a flex item needs a width as well as
`margin-inline: auto`, because auto margins on a flex item without one centre its
content rather than the measure. Compose has no label column: every row is the
`.field` primitive — label above control — and the surface is a column rather than
a field. A whole-page compose takes the page column (`calc(var(--measure-form) *
2 + var(--pane-gap))`) and a compose swapped into the mailbox pane takes the pane,
because what is written there is open-ended content. Every row then takes that one
measure: the field primitive's `--measure-form` cap is released inside the
surface, so the address rows, the subject and the message box share both ink
edges and one left edge runs down the page. The form has a single measure, not
three (`TestAppCSSComposeHasNoLabelColumn`, `TestAppCSSComposeTakesTheSurfaceColumn`,
`TestAppCSSComposeFieldsShareTheSurfaceMeasure`).

Compose's actions — Save draft and Send — are the first row of the form, beside
the surface's title at its right end, in the document as well as on the screen:
the row is in the markup above the fields rather than left last and lifted by
CSS, so keyboard focus and screen-reader order follow what is drawn (WCAG 2.4.3)
at the cost of reaching Send before the fields. Save draft stays the first submit
button in document order, so implicit submission saves a draft.
Compose is also the second surface the shell hands its height to: the section, its
form and the row holding the message box are one column that takes the slack above
the footer, and the box grows into what is left instead of carrying a
viewport-height floor of its own
(`TestComposeActionsPrecedeTheFields`, `TestAppCSSComposeMessageBoxFitsThePage`).
The calendar page states its own placement and no cap: the shell already yields to
a workspace, and a second page measure there made the month grid the narrowest
surface in the app (`TestAppCSSCalendarIsInsetWithoutDoublePadding`).

The account pages — settings, contacts and filters — are pages rather than panes:
one column of panels at most two form measures and a `--pane-gap` wide (`.page`),
centred in the shell. That width is `--measure-page`, declared once on `:root` as
`calc(var(--measure-form) * 2 + var(--pane-gap))`; `.page` consumes it, and so do
the search results column and a whole-page compose, which take the same column.
`.page` is centred, its children a
`--pane-gap` apart — and a page then says only how its own panels sit inside it
(`TestAppCSSAccountPagesAreOneMeasuredColumn`). The page's `h1` is its first row
and takes the title step with no margin of its own, so a surface cannot fall back
to the browser's default heading size. Within it settings sets its preferences beside the send-as
identities and closes with the reminders across the foot — one `.panel` band, so
the closing section is a box like the two beside it rather than bare lines on
the page's fill — contacts is the form beside the address book above a derived
breakpoint and one stack below it, and filters stacks its panels in the order
its own instructions describe. Contacts is the one of the three whose shape
follows the column's width: the form takes `--measure-form`, the search strip and
the address book share the remaining track (`minmax(0, 1fr)`), and the query is
the smallest width at which form, gap and the list's
`--measure-contact-list-min` floor fit inside the page column — 50.25rem, so a
laptop splits and a tablet stacks (`TestAppCSSContactsSplitsAtTheDerivedBreakpoint`).
The row is the contact's name and its Edit control, because a name is what the
list is for; while a query is active the emails and the organization are drawn
muted beneath it, because the search reads both and a result matched on text
the row cannot show would look arbitrary
(`TestAppCSSContactsRowsShowTheMatchedFieldsOnlyWhileFiltered`). The search also
reads the job title, the note, the postal addresses and the phones, which
`contactRow` does not carry, so a match on one of those still shows a row whose
reason is not on it; closing that gap needs a field on the row model, not a rule
here. Its list reads in name order
as English collation defines it (`golang.org/x/text/collate`), not byte order, so
`Åse` sits among the A's and `émile` among the E's; the order is stable across
requests — a resource-path tiebreak settles two rows with one name — and the
entries with no name, which the row labels with the email they fall back to, are
one block at the end rather than scattered through the alphabet
(`TestContactsListSortsByNameCaseInsensitively`,
`TestContactRowsSortsByPathOnATiedName`). A delete confirmation is not a page: it
replaces one, so it is a panel at `--measure-dialog`, centred inside the shell —
except the calendar's, which keeps the placement v1.6 gave it: the page inset as a
margin, not a centred column.

**Controls.** Every text field, select, button and textarea takes
`--control-height` (`2.25rem`) and one padding, `--control-pad-block` ×
`--control-pad-inline`, from one shared rule, so a form's rows line up and no
surface invents a box size. The platform's checkbox and radio keep their
indicator size, and a file input keeps its own box. Below `48rem` the same
controls take the scale's second step, `--control-height-touch` (`2.75rem`),
because there a control is a thumb target. The docked action bar is the one
exception: it is a fixed `5rem` budget that already holds two rows, so its own
controls keep the compact step.

**Rhythm.** Spacing comes from one ladder of quarter-rem steps, `--space-1`
through `--space-4`. Gaps inside a control are the small steps, panel padding the
middle step, and the gap between panels is `--pane-gap`, itself a rung, so panels
align on a common grid. The calendar toolbar is a three-column grid — period
navigation, view switcher, new event — that becomes two deliberate rows below
`48rem`.

Every measure, rung and control height is consumed from `:root` and never
restated: a literal length where a token exists fails
`TestAppCSSRawLengthsAreAllowlisted`, and a token invented on `:root` fails
`TestAppCSSRootDeclarationsAreInventoried`. The ladder therefore cannot grow a
step without an argument recorded beside it, and neither can the grammar.

The one width query is `max-width: 48rem`; no other breakpoint exists. Below it
the shell narrows rather than restacking: the app bar keeps Compose and folds
the destinations and the session controls into a menu disclosure, the folder
pane becomes a chip strip, the message row sheds the sender's and time's extra
width rather than restacking, the
calendar's month grid becomes one column of days, and the message view keeps
Reply prominent while folding its lower-frequency actions into a native
disclosure and leads with a second copy of its return link, because below the
breakpoint the only other one closes a page-length column.

The grammar caps and composes; it does not compact. Density stays comfortable at
every width, and a cap is a maximum, never a target.

Layering is a short, closed stack of exactly three `z-index` values: `2` for
in-grid affordances, `10` for the skip link, and `100` for the sticky offline
banner. Nothing else takes a layer, and
`TestAppCSSDocumentsStackingOrder` fails on a fourth. The action bar below
`48rem` is positioned (`sticky`, then `fixed`) and declares no `z-index`, so it
paints above the in-flow rows without joining the stack.

Sticky and fixed elements respect the device safe area. Full-height surfaces
use dynamic viewport units so mobile browser chrome cannot clip them. The
status footer is `position: sticky; bottom: 0` — in flow and in paint order, so
it takes no layer — and because it is always at the window's foot, the shell
carries one rung of bottom padding (`#main`), so the last panel on a page ends a
step above the footer's rule instead of meeting it flush. The docked action
bar's height is declared once, as
`--bulk-bar-height` on `:root`
inside the narrow-width query, and reserved by both consumers — the list's last
row and the in-flow footer, which is a sibling of `#main` and cannot inherit
the token from the list. The declared height covers the two rows the bar wraps
to at phone width; a one-row reserve would let the bar cover the last message.

Two bands of chrome belong to the layout rather than to a surface, because both
describe the app and not the page: the status footer, and the app bar above
`#main`. The bar lists places and not documentation: Mail, Calendar, Contacts,
Settings and Filters, in that order. The keyboard map is not a destination —
it is the footer's `?` button and the `?` key, both of which open the same
dialog on every page — so no surface in the bar exists to document shortcuts.
The mailbox draws its own bar and is the surface the destinations lead
back to, so the layout's bar is owed to the surfaces that render *bare* — the
calendar, the account pages, the search page — which have no toolbar of their
own. Those pages keep the layout they were designed around (a full-bleed
calendar, a bounded results column, the page column) and gain the row above
them, instead of being re-nested inside the mailbox shell; a bare page reached
by URL — a Back/Forward restore, the search form's own post — otherwise showed
no top bar and no footer at all, while the same surface swapped in by htmx kept
the shell's. The chrome is the layout's alone, so an htmx fragment never
carries it, and neither band is drawn on a page with no mailbox and no mode
(sign in, the leave warning, an error page). The app bar is in-flow chrome: no
position, no layer, no fill of its own — one inset, one hairline, and the
accent ink and `aria-current` every other link already uses.

### Swap targets

A swap updates the smallest region that remains correct, and the region is named
one way per surface. A request answered with a **whole page** is carved down to
the region it replaces: its site names that region in `hx-select` and asks for
`outerHTML`, so the page's own element goes back in the element it came out of.
A request answered with a **fragment** is swapped as it comes and never names
`hx-select`; a target that has an id is named by that id (`#mail-pane`,
`#calendar`, `#filters`), and `closest .x` is reserved for the one case where
the fragment that opens the swap is itself the region's replacement and so no
longer carries the page's id — the contacts confirmation. Navigation between
pages is a plain link or a whole-page swap, never a fragment pretending to be a
page. Where a swap replaces the control that opened it, the fragment's root
carries `data-focus-after-swap` and `static/ui.js` moves focus to its heading,
so a swap never drops focus to `body`; a swap that only re-renders the region
under the control leaves focus on the control, which htmx restores by id.

`internal/server/swap_census_internal_test.go` is the guard: it lists every htmx
site with its target, swap and answer shape (`testdata/swap-census.txt`), and
fails on a new or retargeted site until it is declared and obeys the rule.

## Elevation & Depth

There is no elevation: no shadows, no blurs, no gradients. Separation is a
one-pixel `border` plus `rounded.base` on a `surface` panel against `bg`;
a control's separation is its `border-control` edge and `control-bg` fill.
Anything that needs to read as raised uses `surface` on top of `surface-muted`,
not a shadow. An element that needs to read as transient (the offline banner)
positions itself, it does not float. The everforest dark palette added no
shadow, blur or gradient: its panels separate by surface tone alone.

No rule declares a `box-shadow`, a `filter: blur()`, a gradient or a
`backdrop-filter`, and each component's test holds the ban inside the rule it
guards (`TestAppCSSMessageRowIsAFixedOriginGrid`,
`TestAppCSSActionBarIsStickyUnderTheHeader`,
`TestAppCSSDrawsTheModeBarAsAPlainBand`) rather than across the whole sheet,
so a rule outside those guards is caught by reading this paragraph.

## Motion

The sheet declares no `transition` and no `@keyframes`: motion enters as a
decision, not as a default, and one arrives with its `prefers-reduced-motion`
branch in the same change. What may move is `transform` and `opacity`; a layout
property never animates, feedback stays under `200ms`, and nothing moves
before the user does.

## Shapes

Panels, inputs and buttons share a single corner radius, `--radius` (`6px`),
which is the system's radius; the shared control block takes it from the same
token, so a field and a button match the panel they sit in. Three shapes are not
that radius and are the whole of the rest: badges and chips are pills (`999px`,
a full round at their own size), circular dots mark calendar colours (`50%`),
and `kbd` takes a deliberately smaller `4px` so a keycap reads as a sub-element
of the control beside it rather than as a second button. A handful of elements
are square (`border-radius: 0`) because they are bands — the mode bar's badge,
the docked action bar's phone edge — not boxes. Nothing else is rounded, and an
element is never partially rounded.

## Components

- **Panel** — one rule, `.panel`: `surface` fill, `border` edge, `rounded.base`,
  the middle rung of the padding ladder. Every surface that is a box names the
  class instead of restating the paint — the mailbox panes, the toolbar, a
  settings section, compose and its sent completion, the search page's criteria
  form, the filters page's failed-load notice — so the chrome is
  decided once and cannot drift surface by surface. It carries no stacking level
  and no position: a panel is chrome, not a layer. Login is the one painted
  surface that keeps its own rule, because `.login` is the anonymous centred card
  rather than a page column's panel and the two classes would double-paint the
  same box. A new surface joins the class rather than inventing a container
  (`TestAppCSSPanelIsOneRule`, `TestPageShellTemplatesNameThePanel`,
  `TestEveryRouteRendersTheShellPrimitives`).

  Two surfaces compose the panel and override only its inset, because mailbox
  density is theirs: `.folder-pane` and `.mail-pane` take the surface, edge and
  radius from `.panel` and state `--space-2` for padding. The compact step is the
  point — it preserves the shell's chrome budget and the subject lane's measure
  inside the flexible column, both of which the middle rung would spend on the
  box instead of the text. An override is a decision with an argument, so
  `TestAppCSSPanelIsOneRule` scans those two and fails a padding override that
  states no reason.

  Nothing spans the page above the two panes (v2.0 ticket 08d: the band that did
  was rejected — it crossed the sidebar it had nothing to do with, and it
  duplicated the filter row). The folder on screen is named by the sidebar's own
  folder list — the loaded row's `aria-current` and selected ink, and below
  `48rem` the current chip of the strip — with no separate visible title: the
  `h1` above that list keeps the page's one heading and the document's
  accessible name but is rendered `visually-hidden`, so it is that same fact
  spoken once instead of a second "INBOX" drawn above the row that already
  carries it. Accepted as shipped: `/mail` conveys the folder through the strip,
  including on a phone, and the `h1` stays visually hidden. The mailbox's own
  controls are the list column's first block, `.list-controls`, inside
  `#mail-pane` and above `#message-list`: Compose, Search, the filter's field and
  the filter's toggles, in that order, left-aligned with the field taking the
  spare width. Because the row lives
  *inside* the pane, a message or a compose form replaces it with the list — which
  is what the criteria want, and why no stylesheet rule has to hide a filter over
  a pane that is not the list (`TestAppCSSFlattensTheTogglesIntoTheRowAndRestoresThemAtPhoneWidth`).
- **Field** — one rule, `.field`: a label above its control, the ladder's
  smallest rung between them, the middle rung below the row, capped at
  `--measure-form`. `.field--wide` releases the cap for a control that *is* the
  panel's own content — the message body, the Sieve script. Every form names it
  (login, settings, contacts, filters, search, compose, the calendar's event
  form), so no surface can restate a row or drift into a second label placement;
  a label is muted ink at `0.9rem` on every surface (`TestAppCSSFieldIsOnePrimitive`,
  `TestTemplateFieldClassesAreThePrimitive`). A bare checkbox a field holds is
  placed at the row's leading edge and keeps the platform's own ~4px inset —
  accepted, not a defect: the inset is the browser's default checkbox margin,
  and closing it is the field primitive's decision rather than a fix to this
  rule (the calendar event form's "All day" is the box that shows it).
- **Toolbar** — a panel holding a surface heading and a row of actions that
  wraps at narrow widths. The heading is the surface's only larger-than-body
  text, and it takes the one title step, `--text-title` (`1.1rem`), declared once
  on `:root`: a page's `h1` and every surface title — the mailbox sidebar's folder
  heading, the search page's, the calendar's, login's, `/help`'s, compose's —
  consume the same
  property, so no surface falls back to the browser's default heading size and
  reads two-thirds larger or smaller than the page beside it. The step holds at
  the phone width too (`TestAppCSSTitlesShareOneStep`,
  `TestAppCSSPhoneKeepsTheTitleStep`).
- **Folder link** — full-width row; hover uses `surface-muted`, the current
  folder uses `selected` with a heavier weight, and the unread count sits in an
  `accent` pill aligned to the trailing edge. Below `48rem` the folder pane is
  one horizontally scrolling strip of chips instead: every folder, at any
  depth, is a pill-shaped chip in that row, and the current chip carries
  `selected` and `aria-current`. The strip is a snap container and each chip a
  snap target at its leading edge, so a scroll comes to rest on a whole chip
  rather than leaving one half-shown; its trailing edge is a mask that fades the
  strip's own ink out into the surface the pane already carries, so a clipped
  chip reads as "more this way" instead of as a truncated word, and one rule
  serves both palettes because a mask states no colour
  (`TestAppCSSPhoneFolderStripSnapsAndFadesItsEdge`). The current item is one state for the whole app:
  folder links and the calendar's view links emit `aria-current="page"` and a
  single global `a[aria-current="page"]` rule marks it with two non-colour
  signals — a heavier stem and an underline — so the current folder does not
  depend on the `selected` fill alone
  (`TestAppCSSStylesAriaCurrentOnce`). The sidebar's quota is the one meter under
  the folders, and the phone folds it into the strip's row as a trailing muted
  segment — except when there is no quota to report: the unavailable notice then
  gives the row back to the chips, which is the difference between five chips
  visible at 390px and the fourth clipped and the fifth off-screen
  (`TestAppCSSPhoneFoldsTheQuotaIntoTheFolderStrip`).
- **Message row** — one grid row at every width, with fixed-origin tracks. Above
  `48rem`: the unread dot's `1rem` slot, a sender lane (`minmax(8rem, min(14rem,
  25%))`, ellipsised), two `1.25rem` glyph slots for flagged and attachment, the
  subject taking the leftover width, and the time right-aligned on `5rem` (an
  `8rem` track in search results, where the row names the folder ahead of the
  time). The lane's ceiling is a share of the row rather than a flat `14rem`,
  because a growth limit on a non-flexible track is spent *before* the flexible
  subject grows: at 820px a flat `14rem` ceiling took 224px of a 510px row and
  left the subject 66px, so every subject in the list read `Fixture…`. At a
  quarter of the row the lane still reaches `14rem` once the row is four lanes
  wide (a 1440px window's 1034px row), keeps that ceiling above it, and falls
  back to its `8rem` floor below, so a narrow pane pays the sender and not the
  subject.
  Below `48rem` the row is five tracks — `1rem minmax(0, 5.5rem) auto
  minmax(0, 1fr) 4.5rem` — and the arithmetic is deliberate: the sender's ceiling
  was paid for out of the subject's lane when the lane kept a growth limit, so
  the lane is `minmax(0, 5.5rem)` (zero floor, half of the identifying pair), the
  two reserved glyph slots become one `auto` cell holding both glyphs, and the
  subject is the widest thing in the row; search results keep their wider time
  track and take it from the sender (`minmax(0, 4.5rem)`). The glyph cell is the
  trade ADR-0018's fixed origins make at that width: a bare row pays only the two
  gaps it sits between, a row with one glyph starts its subject 16px later and a
  row with both 36px later
  (`TestAppCSSPhoneRowGivesTheSubjectTheWidestLane`,
  `TestAppCSSMessageRowIsAFixedOriginGrid`). Above the breakpoint there are no row
  separators: the pitch (`2.75rem` default) and the fixed origins divide the rows,
  and only the semantic Earlier divider draws a rule. Below it every row is
  `44px` of one line, so adjacent rows are divided by a hairline `border` — the
  first row keeps a clean top edge and the wide grid keeps its separator-free
  anatomy (`TestAppCSSPhoneRowsAreSeparated`). Unread is two signals — an `accent`
  dot *and* a `700` sender in `text` — while a read row drops the dot and renders
  the sender regular in `text-muted`; the subject keeps its `600` weight in both
  states. The subject is followed by the message's preview snippet, muted ink at
  regular weight after a `--space-3` margin rather than a space character, so the
  pair reads as one line and ellipsises as one cell; the margin is the same width
  in every row. The date is a relative label (`3h`, `4d`, `Nov 1`, `Nov 1, 2025`)
  in tabular figures, localized to the user's timezone, on a track wide enough for
  the longest bucket. The subject link keeps the row's ink — weight, not the
  accent, marks unread — so the unread dot stays the list's only accent-bearing
  element. Size and flags have no column of their own.
- **List header** — the mail pane's count line inside the list fragment, and
  the only figures the folder states: one muted line of tabular text with the
  folder total and, while filtering, `N matches` separated by a rule rather than
  a second colour; the quick filter sits above it, in the list's control row. The
  count line and the filter's Clear link live
  in the fragment the filter swaps, so the numbers and the way out of the filter
  appear and disappear together. When a folder is empty or the filter matches
  nothing, the header still stands and only the rows are replaced by the empty
  state.
- **Quick filter and chip** — one labelled search field plus the three state
  chips (Unread, Flagged, Attachments). The chips sit behind one native
  disclosure that renders open, flattened into the list's control row above
  `48rem`; below it the disclosure is a real `<details>` again, labelled
  `Filters` — what it holds, not "Options" — and it closes the field's own row at
  that row's trailing end, under the two glyph buttons Compose and Search
  (`TestAppCSSPhoneFilterFieldSharesItsRowWithTheDisclosure`). A chip is the platform checkbox behind a
  `control-bg` pill with a `border-control` edge, so the box stays visible and a
  checked chip also takes a heavier label: the state is never colour alone, and
  the chip's edge remains the control boundary. Chips are a group inside the
  filter's form, not links, and they wrap rather than overflow the pane.
- **Earlier divider** — one labelled row in the row flow, `text-muted` at the
  small step and ruled with `border`, marking where the unread run on page 1
  ends. It is a separator, not a heading and not a second grouping: the rows stay
  in date order and the row model is unchanged. It is absent when the page holds
  no unread, on later pages, and while filtering.
- **Selection checkbox and action bar** — a leading `1.75rem` track holding the
  platform checkbox, always visible above `48rem` because touch and keyboard both
  need it and never a hover-only affordance; it is one added track, so the
  sender's origin is the same with the box as without it. Below `48rem` the
  column is not rendered — the box is `display: none`, so it leaves the tab order
  and the accessibility tree — so a phone has **no pointer affordance** for
  selecting a row, and the 28px the column cost went to the subject, which is the
  line a phone reads the list by (`TestAppCSSPhoneRowSpendsNoTrackOnSelection`).
  A hardware keyboard can still toggle a row with `x`; the docked bar then
  unhides and reports the count. The bar appears only
  while something is selected:
  `surface` fill, `border` edge, `rounded.base`, the count in muted tabular
  figures, then Flag, Unflag, Delete and Clear, with the Move group — a labelled
  native `<select>` of the folder tree and its button — last so it wraps onto its
  own row on a phone. It is sticky under the list header above `48rem` and fixed
  full-bleed above the safe area below it: one edge, no radius, no shadow, no
  `z-index`. Delete is the bar's only `danger` control; the docked bar also
  carries the hidden attention actions the `l` and `a` keys submit, and those are
  rendered only where the server can move.
- **Help dialog** — the native `<dialog>` opened by `?`: a `surface` panel with a
  `border` edge and `rounded.base` on a backdrop mixed from `text` rather than a
  new colour. The browser owns the focus trap, `Esc`, the backdrop and the return
  of focus to the trigger, so the component adds no layer, no shadow and no
  focus code of its own. It is the only rendering of the keyboard map: the
  layout draws it inside every page that has a mailbox, so the map has no
  surface and no destination of its own.
- **Status footer** — the last in-flow element on every page, outside `#main`
  and every htmx target so no swap can remove the line it reports on: `border-top`
  on `bg`, muted text at the `0.8rem` step, centred, carrying exactly one
  `role="status"` word, Online or Offline. It is `position: sticky; bottom: 0`,
  so a short page ends on it instead of in a void and a tall page scrolls
  beneath it; sticky keeps it in flow and in paint order, so it still takes no
  layer, and the phone query's bulk-action clearance is padding on this element
  (`TestAppCSSPinsTheFooterToTheViewportBottom`). The word carries the state, so
  the ink stays the metadata tone and the footer never becomes a second banner;
  while a selection is on screen it reserves the docked bar's height.
- **Mode bar** — the keyboard, drawn (v1.9). A band inside the footer, above the
  connectivity line, holding a mode badge — a solid `accent` tile with square
  corners and a tracked uppercase word in `accent-contrast` — then that mode's
  key/label pairs, and the command hint at the right end. Each pair is a real
  `<button>` because it presses a key, but it wears no keycap: no border, no
  fill, no radius, and no hover box. The bar is defined by tone alone, taking
  `surface` rather than the footer's `bg` for a measured reason (`accent` on `bg`
  is 4.35:1 light, below AA for a 12.8px glyph), with no top border, no layer and
  no shadow; it is hidden below `48rem`, where there is no keyboard to describe
  (`TestAppCSSDrawsTheModeBarAsAPlainBand`, `TestAppCSSHoldsModeBarInkToTheGate`,
  `TestAppCSSCostsNoSpaceForTheModeBarOnAPhone`).
- **Hover and disabled state** — every pointer answer is stated once, in a
  shared rule, so no surface invents its own. A row a click opens takes the
  `surface-muted` fill (folder, calendar event, contact, message row). A boxed
  control takes the `accent` edge and nothing else moves — no fill swap, no
  brightness filter — with one recorded exception: the primary's rest edge *is*
  the accent, so it takes a `--bg` rim instead (4.35:1 light, 6.70:1 dark, where
  `--border-control` managed 1.40/1.49:1). A plain inline link thickens its
  underline and keeps its ink. An anchor that switches its underline off — the
  calendar's per-day create links and event blocks — and the hour grid's event
  block answer with the inset `accent` ring the calendar already draws around
  today, which is not a fourth language but the one that surface had. A disabled
  control says so three ways and only one is a colour: `text-muted` ink, the
  decorative `border` edge and `cursor: not-allowed` — no opacity and no new token
  (`TestAppCSSHoverIsTwoIdioms`, `TestAppCSSHoverReachesTheUnderlineLessAnchors`,
  `TestAppCSSDisabledControlsHaveOneIdiom`, `TestAppCSSCalendarGridEventAnswersThePointer`).
- **Search page** — one column in two measures above `48rem`: a toolbar with the
  heading, centred on the form's own axis rather than left on the pane inset, the
  criteria form as a `surface` panel capped at `--measure-form` (`30rem`) and
  centred, and the results beneath it as a bounded
  results column — the page measure, `calc(var(--measure-form) * 2 +
  var(--pane-gap))`, centred — rather than a workspace's full width. The form's
  less-used fields sit behind a native `<details>` and the scope fieldset closes
  the form. The results use the same row anatomy as the message list, because a
  result is a message row; a result row only widens the time track, because it
  names the folder ahead of the time. The bound is the page's: the same fragment
  swapped into the mailbox's `.mail-pane` is that pane's list and keeps the pane.
  Below `48rem` the page keeps its one column on the phone inset, the shape it
  always had. Active criteria are removable chips: `control-bg` pills with a
  `border-control` edge, a muted `×` and a visually hidden "(remove)"; a
  cross-mailbox result row names its folder in muted ink ahead of the date.
- **Meta line** — the message's From value and its date are one line joined by a
  muted interpunct, not two labelled cells: `Alice <alice@example.test> ·
  2026-03-04 05:06`. The separator is decorative (`aria-hidden`) and the date's
  label travels with its value, hidden, so assistive tech still hears it.
- **Quoted replies** — depth is encoded in the message reader as indent plus a
  4px `quote-N-bar` bar, a 10% tint of the same hue and square corners, with the
  ink one tone dimmer per level; three levels, then the deepest band repeats. The
  rules live in the message frame's own stylesheet (`internal/sanitize/message.css`),
  the one context `app.css` cannot reach: the frame is an opaque-origin `srcdoc`
  document whose CSP allows inline styles and nothing else, so the sanitizer
  injects that sheet as an inline `<style>`. The chrome declarations win over a
  sender's inline styles; the ink step is best-effort and may lose to them.
  The frame's height is viewport-relative (`70vh`, floored at `24rem`), because
  an opaque-origin, script-free frame cannot be measured to auto-fit: a long
  body nests a second scroll inside the page's, which is measured and accepted —
  there is no permanent trap, since a wheel past the frame's end continues the
  page.
- **Dark mail content** — a light email is inverted inside the message frame, so a
  sender's hard-coded white background does not paint a bright rectangle in the
  dark reader. The transform is one CSS filter on the frame document's root
  (`filter: invert(1) hue-rotate(180deg)`, `background-color: #d0d7db`,
  `color-scheme: light`), with the replaced elements — `img`, `video`, nested
  `iframe` and `[data-no-invert]` — re-inverted so photos, logos and screenshots
  keep their colours, and a `@media print` block that resets both. It lives in
  `internal/sanitize/message.css` beside the quote ramp, because the frame is the
  one context `app.css` cannot reach. That surface is the derived light-side
  partner of the dark palette's `bg`: `invert(1)` then `hue-rotate(180deg)` of
  `#d0d7db` lands on `#232a2e` exactly, so the frame's own canvas is the page's
  tone instead of the black a `#fff` input inverts to, and both literals are
  recomputed together when either palette changes (a test computes the filter and
  compares, since the frame cannot read `app.css`'s tokens). Three things gate it
  and no others: the browser's own `prefers-color-scheme` (the same preference
  the app's palette follows, so the frame needs no class, no script and no value
  plumbing), the reader's **Dark message content** setting, and the message
  itself — a message that ships a `color-scheme` meta tag or a
  `prefers-color-scheme: dark` rule has said it styles its own dark variant, and
  inverting it would render it light.
  The message view's per-message toggle overrides all three for the one view,
  carrying `dark=on`/`dark=off` in the message URL. Parameters are fixed: the
  transform is a full invert, so the image counter-filter's invert cancels
  exactly — the hue-rotate pair loses chroma on saturated colours (measured) —
  and there are no per-theme knobs for a new palette to forget.
  **Known limit, not a defect:** this is a colour transform, so content whose
  meaning *is* a colour comes back shifted — a diff mail's red and green, a red
  "overdue" status, a brand accent, a chart. It is the ceiling of inverting
  arbitrary HTML, the per-message toggle is the way out of it, and the frame
  stylesheet says so where a reader of the CSS will meet it. Three smaller limits
  come with the same mechanism: a `background-image` is not a replaced element and
  inverts with the page; the re-inverted image's own `invert` cancels exactly but
  its `hue-rotate(180deg)` pair does not, so saturated colours in a photo or a
  logo lose chroma rather than coming back unchanged (measured); and the filter
  promotes the document to one composited layer, so a long image-heavy message
  costs more to scroll.
- **Action glyphs** — Reply, Reply all and Forward lead with a stroke SVG from
  `static/icons` masked into a 1rem box, the same technique as the list's state
  glyphs, painted in the label's own ink. The label text is the accessible name;
  the glyph is `aria-hidden` decoration.
  The mailbox's list controls use the same technique for the one width that needs
  it: below `44rem` Compose and Search are 44x44 boxes masked from
  `icon-compose.svg` and `icon-search.svg` in `currentColor`, with the words they
  carry above the breakpoint kept as the controls' accessible names
  (`aria-label`) rather than drawn — one markup, two shapes
  (`TestAppCSSPhoneTurnsTheMailActionsIntoGlyphButtons`).
- **Sender links** — `From this sender` and `Add to contacts` sit on the message's
  From line after the From · date pair as a wrapping pair of plain links one step
  below body size, with no border and no fill: they are secondary context, so
  Reply stays the view's one emphasised control.
- **Button variants** — `primary` fills with `accent` and takes
  `accent-contrast` ink; it marks the one action a surface leads with — Compose,
  Send, Reply, Sign in, the preference Save. `danger` draws `danger` ink and
  border on the surface instead of a fill and is reserved for destructive
  actions. A secondary action uses `surface-muted` with a `border-control`
  edge. Where implicit submission could be destructive, the safe action is
  first in DOM order and the primary follows: compose renders Save draft then
  Send, so Enter never sends.
- **Form control** — `border-control` edge, `control-bg` fill, `text` ink and
  `rounded.base`, with `text-muted` placeholders; a button instead fills with
  `surface-muted` and darkens to `border` on hover. One shared rule block paints
  this in both themes, with no component classes. A file input paints the same
  box and styles its `::file-selector-button` from the control tokens; compose
  lists the chosen names beside it.
- **Login panel** — the login section is itself the panel the error swap
  replaces: `surface` on `bg`, a centred `26rem` measure, labels above fields,
  one primary action and one generic error. Never nest a second panel inside
  it.
- **Settings section** — a `30rem` fieldset panel with a real legend and labels
  above fields. Each section saves itself; only the preference section carries
  a primary Save, which sticks to the bottom of the viewport while its section is
  in view.
- **Reminder consent** — a settings section, not calendar chrome. The consent
  button and its state live there; the calendar keeps only the hidden pending
  list the scheduler reads.
- **Calendar toolbar** — a three-column grid: period navigation, view switcher,
  New event. Month is the default view; Agenda, Day and Week are explicit. The
  period label appears exactly once: as the grid's accessible `<caption>` for
  Month, Week and Day, and as a visible label above the Agenda's day list. The
  colour filter is a fieldset whose dot is decoration; an event dot's colour is
  data, not a palette role: it is the server's 8-colour calendar palette by the
  calendar's index, or the user's saved legend preference for that calendar
  (written as `--dot`), and a saved preference is only painted when it is a
  `#rrggbb` triple.
- **Calendar month grid** — seven columns above `48rem`, one column of days
  below it. The wide grid is a real `<table>`: the day number leads each cell,
  and an event is one row of a muted tabular time, a colour dot and a title that
  wraps inside its column instead of across the column edge. A busy day is
  bounded by exactly one rule: the wide cell shows its first event row and hides
  the rest, and `.cell-more` counts them as one link whose text is the whole
  control (`+17 more`) and whose href is the day view — an ordinary anchor, so it
  works with no script and takes the sheet's one link treatment. A cap on the
  list as well would put two bounds on one quantity, so there is none
  (`TestAppCSSCalendarCellShowsOneRowAndCountsTheRest`). Stacked, the same table
  is the month read as a list — the choice the narrow width needs, because a
  phone's seven columns are about three rems each and clipped both the time
  and the title. Every cell becomes a full-width row headed by its own date (the
  label the wide grid gives assistive tech alone), with its events listed under
  it across the full width; the cell's create link is not painted below the
  breakpoint and the stacked list's `+` no longer exists at any width — the
  phone's one way into the create form is the header's `+ New event`, because a
  per-day control in every equal row read as an inconsistency — and today is
  marked by that date label taking the accent fill as a chip instead of the row
  taking an accent outline, which stacked read as a focus ring stuck on the row
  (`TestAppCSSCalendarStackedCellShowsItsDayAndDropsThePerDayAdd`,
  `TestAppCSSCalendarPhoneMarksTodayWithAFilledChip`); the
  fixed cell height and the overflow clip hold only above the breakpoint, so a
  populated day never cuts an event off, every row comes back and the count goes.
  The weekday header row gives way to those per-cell labels, and because a
  display change on a table element strips its native semantics, the table, its
  rows and its cells declare the roles a table would otherwise have — the stacked
  month is still a table of dated cells for assistive tech. The week and day hour
  grids keep their columns at every width: their block geometry is measured
  against those columns.
- **Filters page** — one state at a time, and one truthful branch. The page
  renders `filters-unavailable` (no filter store wired, one quiet notice), or a
  `.filters-problem` panel holding `filters-error` and its one boxed Retry (the
  store is wired but the load failed),
  or the editor (picker, name field, textarea, Sieve cap, rule builder, actions).
  The branch keys on `Loaded` — did the store return this page's script list? —
  and not on the error text, so a failed *save* keeps the editor and the text the
  user just typed, which is still fixable. A write re-renders through the same
  view, so a rejected save lands in an editor whose picker shows the real scripts,
  and if that reload fails too the page collapses to the error branch rather than
  showing half a page (`TestFiltersRendersOneState`). The editor's panels are the
  page's width: the Scripts row is one flex line whose picker takes the leftover
  width, and `.filters-editor .field` releases the primitive's measure so the name
  input and the textarea share both ink edges
  (`TestAppCSSFiltersFieldsFillTheirPanels`, `TestAppCSSFiltersRowsShareOneControlColumn`).
- **Confirmation view** — a panel-headed surface that replaces what it acts on:
  a heading naming the object, one identifying line (subject, name, address —
  never a body), and two actions, Confirm in `danger` ink and Cancel as a plain
  button. It is a view, not a dialog: no overlay, no focus trap, and the same
  links work with JavaScript disabled.
- **Announcer** — two visually-hidden regions, present from first paint and
  empty until something is announced. Listed here only so nobody styles them
  into view; they carry no visual design.
- **Focus ring** — a two-pixel `focus` outline (yellow in everforest) offset
  `2px` from the control, drawn by one global `:focus-visible` rule for every
  interactive element. Three things state a ring of their own and each says why:
  `.grid-event:focus-visible` takes the accent at `1px` offset (the calendar's
  event block is the one place the ring sits inside a clipped, filled box), and
  the calendar's underline-less anchors — the per-day create links and an hour
  grid event's whole block — answer the pointer with an inset accent
  ring, which is also how today's cell is marked. The `#main` and
  `.confirm-delete h2` programmatic focus targets suppress the ring, because
  neither is a control. Everything else uses the global ring.
- **Empty state** — one rule, `.empty-state`, and one meaning: a muted line of
  text plus exactly one next action. The element names both `.panel` and
  `.empty-state`, so the box is the panel's surface and edge and the rule adds
  only the inset — `margin: 0` and a middle-rung padding — because as a bare
  paragraph the notice inherited the browser's margins and hugged its own left
  border. It occupies the pane it replaces and never collapses the layout
  (`TestAppCSSEmptyStateIsOneRule`). A new surface joins that idiom rather than
  inventing a class of its own, and the retired per-surface classes
  (`.message-empty`, `.search-empty`, `.folder-empty`) are tested to be gone.
- **Unavailable state** — a surface that cannot render says so in its own slot,
  `.calendar-unavailable` and `.filters-unavailable`: one quiet notice naming the
  reason and pointing at no action, because there is none to offer. It is not an
  empty state and does not borrow `.empty-state`.
- **Error state** — `danger` text placed at the point of failure, with the
  control that caused it still visible and correctable.

### v1.5 adds no token

The triage components above change no part of the colour contract. Every value
they use — `bg`, `surface`, `surface-muted`, `text`, `text-muted`, `border`,
`border-control`, `control-bg`, `accent`, `danger`, `focus` — is a token already
declared in both palettes in `## Themes`; v1.5 adds no name to either palette and
changes no value, so the table and its contrast measurements are exactly as
v1.2–v1.4 left them. The new surfaces introduce no shadow, blur or gradient
(separation stays a one-pixel `border` plus surface tone), no second accent (the
quick filter, action bar and search page lead with the same single primary a
surface already had), and no layer. The one state they add — which rows are
selected, which chips are on — is carried by the platform checkbox and by
weight, never by colour alone; `selected` keeps its existing meaning as the
filled background of the current folder or row and is not borrowed as a
selection tint.

## Sheet order

`static/app.css` is one file in a stated order, because a stylesheet has no
scoping: a rule's effect depends on what else could have matched. The order is

1. tokens and reset,
2. base elements and the shared controls (the control paint, the control scale,
   the anchor-button repair and the phone's touch step),
3. primitives and their variants (`.panel`, `.field`, `.empty-state`),
4. shared states (the status line, the mode bar),
5. surfaces, in the order a reader meets them,
6. the responsive overrides.

The half of this that is not tidiness: a rule that appears twice is decided by
which copy comes later, so a surface that restates the shared control's paint
wins only by accident of position. That is why the control scale sits above the
surfaces rather than below them — it is the sheet's floor, not its last word.

The rule that follows from it: a surface consumes the shared rule instead of
restating it. The four surfaces that take the control scale — mail, search,
settings, calendar — state their own layout and no paint the scale already
decides.

Known load-bearing exception: the reader's action row (`.message-reply`,
`.message-reply-all`, `.message-forward`, `.message-flag`, `.message-attention`,
`.message-dark-toggle`, `.message-delete`) is one single-class group that states
its own border and fill, and `.btn-primary`/`.btn-danger` beat it only by coming
later in the sheet. Hoisting the variants above the surfaces — as the order above
otherwise wants — un-paints Reply and Delete; the computed-style capture catches
it. The fix is to stop the group restating paint the variants own, which is a
rule-content change to make deliberately, not a move.

## Do's and Don'ts

- Do add a new colour as a named token in both palettes; don't define a token
  in one theme only, or write a literal colour into a component rule.
- Do express separation with the border and the surface palette; don't add a
  shadow or a blur to make something stand out.
- Do keep one accent per view; don't introduce a second accent or a gradient.
- Do reach for a native element (`dialog`, `details`, `button`) before scripting
  behaviour; don't hand-roll focus or keyboard handling.
- Do load assets from the binary under `/static/`; don't add a CDN link, a
  webfont, or a build step.
- Do keep the message body isolated in its sandboxed frame; don't let message
  content inherit the application's styles. The frame's own sheet
  (`internal/sanitize/message.css`) styles reader chrome there and nothing the
  message owns.
- Do gate anything colour-scheme-dependent on `prefers-color-scheme`, in the
  frame as in the app; don't add a theme class, a second dark palette or a
  per-theme knob to make a surface dark. The one exception is stated where it
  lives: the message reader inverts a sender's light email, because no rule of
  ours can rewrite their inline colours.
- Do respect `prefers-reduced-motion`; don't animate unless it was asked for.
  The sheet ships zero transitions and zero keyframes, so motion arrives as a
  decision rather than as a default.
- Do compose a new surface from `.panel`, `.field` and `.empty-state`; don't
  invent a per-surface container, form row, empty state or control size — each
  primitive has a test that fails on a second rule.
- Do compose from the layout grammar on `:root` — the shell measure, the
  measures, the control scale, the spacing ladder, the pane proportions; don't
  restate a width, a control height or a gap as a literal, and don't let a page
  column or a line of prose run the full width of a wide viewport. A workspace
  takes the window; what reads inside it stays on its measure, centred.
