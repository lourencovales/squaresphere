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
typography:
  body:
    fontFamily: system-ui, -apple-system, "Segoe UI", Roboto, sans-serif
    fontSize: 15px
    lineHeight: 1.5
  mono:
    fontFamily: ui-monospace, SFMono-Regular, Menlo, monospace
rounded:
  base: 6px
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

Use at most one accent-bearing element per view. A second accent is a design
change, not a detail.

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

Reading measures are `72ch`: the message body (on the plain-text element and on
the HTML frame element) and help prose. A quoted reply keeps its own layout
inside the sandboxed frame; the measure stops at the frame boundary.

Headings balance their line breaks and body copy balances ragged edges; spacing
between letters is never adjusted by hand.

## Layout

The application is a single column at narrow widths and a fixed-sidebar,
two-pane grid above one width breakpoint: folder navigation stays at a stable
narrow width while the message list takes the remaining space, with an opened
message occupying that pane as a separate view. Panels never scroll the page
horizontally; the pane that overflows scrolls inside itself.

The one width query is `max-width: 48rem`; no other breakpoint exists. Below it
the shell narrows rather than restacking: the app bar keeps Compose and folds
the destinations and the session controls into a menu disclosure, the folder
pane becomes a chip strip, and the message list renders as two-line blocks.

Spacing comes from one ladder of quarter-rem steps. Gaps inside a control are
the small steps, panel padding the middle step, and the gap between panels the
same step as their outer margin, so panels align on a common grid.

Each surface has one measure. Login is a centred `26rem`-capped panel; settings
sections are `30rem` panels; compose uses a `7rem` label column with full-width
subject and message rows; the message and help surfaces use the `72ch` reading
measure. The calendar toolbar is a three-column grid — period navigation, view
switcher, new event — that becomes two deliberate rows below `48rem`.

Layering is a short, closed stack: in-grid affordances, an element being
dragged, the skip link, and the sticky offline banner, in that order. Nothing
else takes a layer.

Sticky and fixed elements respect the device safe area. Full-height surfaces
use dynamic viewport units so mobile browser chrome cannot clip them.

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
- **Message row** — one table row above `48rem`: sender, subject, date. Below
  `48rem` it is a two-line block, sender and date on the first line and the
  subject on the second, with no Size or Flags column in either. Unread is a
  `600`-weight subject plus one `accent` dot; every date uses tabular figures.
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
  a primary Save, which sticks to the bottom of its section.
- **Reminder consent** — a settings section, not calendar chrome. The consent
  button and its state live there; the calendar keeps only the hidden pending
  list the scheduler reads.
- **Calendar toolbar** — a three-column grid: period navigation, view switcher,
  New event. Month is the default view; Agenda, Day and Week are explicit. The
  colour filter is a fieldset whose dot is decoration; event colours come from
  CalDAV and are deliberately not mapped onto the palette.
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
  content inherit the application's styles.
- Do respect `prefers-reduced-motion`; don't animate unless it was asked for.
