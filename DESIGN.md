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

`attention` (ADR-0018) is the second chroma role: the ink of starred/flagged
state, in a reserved glyph slot, never the colour of an action. It is parcel's
amber, fitted per theme so the glyph clears 3:1 on its surface. The
`quote-N-bar` trio is the quote-depth ramp (ADR-0018): aqua, green, red — one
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
| `focus` | `#c07800` | `#dbbc7f` |
| `attention` | `#a35b00` | `#d9a400` |
| `quote-1-bar` | `#1177a6` | `#7fbbb3` |
| `quote-2-bar` | `#668c3a` | `#a7c080` |
| `quote-3-bar` | `#d22e33` | `#e67e80` |

Every token is declared in both palettes, so any rule may consume any token in
either theme and no `var()` fallback is needed. `color-scheme` is declared on
the document so form controls and scrollbars follow the same choice as the
tokens.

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

Dense surfaces reduce size rather than typeface: metadata, badges and table
cells step down from body size. Subject lines and folder names truncate instead
of wrapping, and numeric columns — counts, sizes, timestamps — use tabular
figures so they align down the column.

Reading measures are `72ch` (`--measure-prose`): the message body (on the
plain-text element and on the HTML frame element), the message's notices,
attachments and pager, help prose, the filters hint, and the calendar's day grid
and agenda. A quoted reply keeps its own layout inside the sandboxed frame; the
measure stops at the frame boundary.

Headings balance their line breaks and body copy balances ragged edges; spacing
between letters is never adjusted by hand.

## Layout

The layout is a grammar the surfaces compose from, declared once as custom
properties on `:root` rather than restated per component. Five rules cover every
screen: a capped, centred shell; a reading or form measure per surface; one
control scale; one spacing ladder; and a pane grid with fixed proportions.

**The shell.** `#main` stops growing at `--shell-measure` (`84rem`) and centres
what is left over, so a 1440- or 3072-pixel-wide window shows a balanced page
with even gutters instead of a workspace pinned to its left edge. The offline
banner and the status footer sit outside the shell and stay full-bleed.

**Panes.** The desktop mailbox is a grid of two columns: a navigation sidebar
between `--pane-sidebar-min` (`12rem`) and `--pane-sidebar-width` (`16rem`), and
one flexible column floored at `--pane-list-min` (`24rem`). An opened message
occupies that flexible column in place of the list rather than claiming a third
track, so opening a message never reflows the shell — the proportions are
geometry only, and the panes are `--pane-gap` (`0.75rem`) apart. Panels never
scroll the page horizontally; the pane that overflows scrolls inside itself.

**Measures.** `--measure-prose` (`72ch`) is the reading measure and
`--measure-form` (`30rem`) the width a form's fields run to; `--measure-dialog`
(`34rem`) caps a panel that opens over the page. Login is a centred
`26rem`-capped panel and compose uses a `7rem` label column with full-width
subject and message rows; the search form takes `--measure-form` (`30rem`).

The account pages — settings, contacts and filters — are pages rather than panes:
one column of panels at most two form measures and a `--pane-gap` wide (`.page`),
centred in the shell. Within it settings sets its preferences beside the send-as
identities and closes with the reminders across the foot, contacts sets the
address book beside the form that edits it, and filters stacks its panels in the
order its own instructions describe. A delete confirmation is not a page: it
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

The one width query is `max-width: 48rem`; no other breakpoint exists. Below it
the shell narrows rather than restacking: the app bar keeps Compose and folds
the destinations and the session controls into a menu disclosure, the folder
pane becomes a chip strip, the message row sheds the sender's and time's extra
width rather than restacking, the
calendar's month grid becomes one column of days, and the message view keeps
Reply prominent while folding its lower-frequency actions into a native
disclosure.

The grammar caps and composes; it does not compact. Density stays comfortable at
every width, and a cap is a maximum, never a target.

Layering is a short, closed stack: in-grid affordances, an element being
dragged, the skip link, and the sticky offline banner, in that order. Nothing
else takes a layer. The action bar below `48rem` is positioned (`sticky`, then
`fixed`) and declares no `z-index`, so it paints above the in-flow rows without
joining the stack.

Sticky and fixed elements respect the device safe area. Full-height surfaces
use dynamic viewport units so mobile browser chrome cannot clip them. The
docked action bar's height is declared once, as `--bulk-bar-height` on `:root`
inside the narrow-width query, and reserved by both consumers — the list's last
row and the in-flow footer, which is a sibling of `#main` and cannot inherit
the token from the list. The declared height covers the two rows the bar wraps
to at phone width; a one-row reserve would let the bar cover the last message.

## Elevation & Depth

There is no elevation: no shadows, no blurs, no gradients. Separation is a
one-pixel `border` plus `rounded.base` on a `surface` panel against `bg`;
a control's separation is its `border-control` edge and `control-bg` fill.
Anything that needs to read as raised uses `surface` on top of `surface-muted`,
not a shadow. An element that needs to read as transient (the offline banner)
positions itself, it does not float. The everforest dark palette added no
shadow, blur or gradient: its panels separate by surface tone alone.

## Shapes

Panels, inputs and buttons share a single corner radius, which is the only
radius in the system; the shared control block takes its `rounded.base` from the
same token, so a field and a button match the panel they sit in. Badges are
pills — a full-round radius at their own size. Circular dots mark calendar
colours. Nothing else is rounded, and an element is never partially rounded.

## Components

- **Panel** — `surface` fill, `border` edge, `rounded.base`, middle-step
  padding. Both the folder pane and the message pane are panels; a new surface
  joins them rather than inventing a new container.
- **Toolbar** — a panel holding a surface heading and a row of actions that
  wraps at narrow widths; the heading is the surface's only larger-than-body
  text.
- **Folder link** — full-width row; hover uses `surface-muted`, the current
  folder uses `selected` with a heavier weight, and the unread count sits in an
  `accent` pill aligned to the trailing edge. Below `48rem` the folder pane is
  one horizontally scrolling strip of chips instead: every folder, at any
  depth, is a pill-shaped chip in that row, and the current chip carries
  `selected` and `aria-current`.
- **Message row** — one grid row at every width, with fixed-origin tracks: the
  unread dot's `1rem` slot, a sender lane (`minmax(8rem, 14rem)`, ellipsised, shed
  to `minmax(5rem, 8rem)` below `48rem`), two `1.25rem` glyph slots for flagged
  and attachment, the subject taking the leftover width, and the time right
  aligned on its own track. There are no row separators: the pitch (`2.75rem`
  default) and the fixed origins divide the rows, and only the semantic Earlier
  divider draws a rule. Unread is two signals — an `accent` dot *and* a `700`
  sender in `text` — while a read row drops the dot and renders the sender
  regular in `text-muted`; the subject keeps its `600` weight in both states. The
  date is a relative label (`3h`, `4d`, `Nov 1`, `Nov 1, 2025`) in tabular
  figures, localized to the user's timezone, on a track wide enough for the
  longest bucket. The subject link keeps the row's ink — weight, not the accent,
  marks unread — so the unread dot stays the list's only accent-bearing element.
  Size and flags have no column of
  their own.
- **List header** — the mail pane's control strip, and the only place the folder
  names itself: the folder name as the surface heading, then one muted line of
  tabular figures with the folder total and, while filtering, `N matches`
  separated by a rule rather than a second colour; the quick filter sits under
  it, directly above the rows. The count line and the filter's Clear link live
  in the fragment the filter swaps, so the numbers and the way out of the filter
  appear and disappear together. When a folder is empty or the filter matches
  nothing, the header still stands and only the rows are replaced by the empty
  state.
- **Quick filter and chip** — one labelled search field plus the three state
  chips (Unread, Flagged, Attachments). A chip is the platform checkbox behind a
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
  platform checkbox, always visible because touch and keyboard both need it and
  never a hover-only affordance; it is one added track, so the sender's origin is
  the same with the box as without it. The bar appears only while something is selected:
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
  focus code of its own. Its table is the same grouped table `/help` renders.
- **Status footer** — the last in-flow element on every page, outside `#main` and
  every htmx target so no swap can remove the line it reports on: `border-top` on
  `bg`, muted text at the small step, centred, carrying exactly one
  `role="status"` word, Online or Offline. The word carries the state, so the ink
  stays the metadata tone and the footer never becomes a second banner; it takes
  no layer and, while a selection is on screen, reserves the docked bar's height.
- **Search page** — two columns above `48rem`: a toolbar spanning both with the
  way back and the heading, the criteria form as a `surface` panel capped at
  `--measure-form` (`30rem`) in the leading column, and the results in the
  trailing one. The form's less-used fields sit behind a native `<details>` and
  the scope fieldset closes the form; the form column gives way below its
  measure rather than overflowing the page. The results take the flexible
  column, floored at `--pane-list-min` (`24rem`), inside the same `.mail-pane`
  panel the message list uses, so the two surfaces share one row anatomy; a
  result row only widens the time track, because it names the folder ahead of the
  time. Below
  `48rem` the two columns stack into one, the shape the phone shipped with.
  Active criteria are removable chips: `control-bg` pills with a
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
- **Action glyphs** — Reply, Reply all and Forward lead with a stroke SVG from
  `static/icons` masked into a 1rem box, the same technique as the list's state
  glyphs, painted in the label's own ink. The label text is the accessible name;
  the glyph is `aria-hidden` decoration.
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
  colour filter is a fieldset whose dot is decoration; event colours come from
  CalDAV and are deliberately not mapped onto the palette.
- **Calendar month grid** — seven columns above `48rem`, one column of days
  below it. The wide grid is a real `<table>`: the day number leads each cell,
  and an event is one row of a muted tabular time, a colour dot and a title that
  wraps inside its column instead of across the column edge. Stacked, the same
  table is the month read as a list — the choice the narrow width needs, because
  a phone's seven columns are about three rems each and clipped both the time
  and the title. Every cell becomes a full-width row headed by its own date (the
  label the wide grid gives assistive tech alone) with a `+` that opens that
  day's create form, and its events listed under it across the full width; the
  fixed cell height and the overflow clip hold only above the breakpoint, so a
  populated day never cuts an event off. The weekday header row gives way to
  those per-cell labels, and because a display change on a table element strips
  its native semantics, the table, its rows and its cells declare the roles a
  table would otherwise have — the stacked month is still a table of dated cells
  for assistive tech. The week and day hour grids keep their columns at every
  width: their drag geometry is measured against those columns.
- **Confirmation view** — a panel-headed surface that replaces what it acts on:
  a heading naming the object, one identifying line (subject, name, address —
  never a body), and two actions, Confirm in `danger` ink and Cancel as a plain
  button. It is a view, not a dialog: no overlay, no focus trap, and the same
  links work with JavaScript disabled.
- **Announcer** — two visually-hidden regions, present from first paint and
  empty until something is announced. Listed here only so nobody styles them
  into view; they carry no visual design.
- **Focus ring** — a two-pixel `focus` outline (yellow in everforest) offset
  from the control, drawn by one global rule for every interactive element. No
  component overrides it.
- **Empty state** — a muted line of text plus exactly one next action. It
  occupies the pane it replaces and never collapses the layout.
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
- Do respect `prefers-reduced-motion`; don't animate unless it was asked for.
- Do compose from the layout grammar on `:root` — the shell measure, the
  measures, the control scale, the spacing ladder, the pane proportions; don't
  restate a width, a control height or a gap as a literal, and don't let content
  run the full width of a wide viewport.
