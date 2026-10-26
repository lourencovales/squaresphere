---
version: alpha
name: Webmail
description: A server-rendered htmx mail client with a token-driven light/dark theme and a flat, single-stylesheet visual system.
colors:
  bg: "#f5f6f8"
  surface: "#ffffff"
  surface-muted: "#eef0f4"
  text: "#1b1f24"
  text-muted: "#5a6472"
  border: "#d6dae0"
  accent: "#2354a8"
  accent-contrast: "#ffffff"
  selected: "#dbe6fb"
  danger: "#a4232a"
  focus: "#b45309"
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
`surface-muted` marks a hovered row or a recessed strip inside a panel. `text`
carries content, `text-muted` carries metadata that is present but secondary
(timestamps, sizes, help text) — never primary content. `border` is the only
separator: every panel edge is a one-pixel border, not a shadow.

`accent` marks the one primary action or current link on a surface, paired with
`accent-contrast` for text drawn on top of it. `selected` is a filled background
for the current folder or row and is not used for emphasis elsewhere. `danger`
is reserved for destructive intent and error text. `focus` belongs to the focus
ring alone and must not be borrowed as a decorative colour.

Use at most one accent-bearing element per view. A second accent is a design
change, not a detail.

## Themes

The theme follows `prefers-color-scheme`; there is no in-app switch and no
JavaScript involved. A token declared in the light palette must be given a dark
counterpart, and only these two palettes may exist.

| Token | Light | Dark |
| --- | --- | --- |
| `bg` | `#f5f6f8` | `#14171b` |
| `surface` | `#ffffff` | `#1d2127` |
| `surface-muted` | `#eef0f4` | `#262b33` |
| `text` | `#1b1f24` | `#e8eaed` |
| `text-muted` | `#5a6472` | `#a3acba` |
| `border` | `#d6dae0` | `#3a4048` |
| `accent` | `#2354a8` | `#7aa5ee` |
| `accent-contrast` | `#ffffff` | `#10131a` |
| `selected` | `#dbe6fb` | `#2a3a58` |
| `danger` | `#a4232a` | `#f0a0a5` |
| `focus` | `#b45309` | `#f0b866` |

`color-scheme` is declared on the document so form controls and scrollbars
follow the same choice as the tokens.

## Typography

There is one body scale and one mono stack. Body text sets the rhythm for the
whole application; surface headings are the body face one step larger, and no
component restates a font stack. Code, shortcuts and anything the user must
read character-by-character use the mono stack.

Dense surfaces reduce size rather than typeface: metadata, badges and table
cells step down from body size. Subject lines and folder names truncate instead
of wrapping, and numeric columns — counts, sizes, timestamps — use tabular
figures so they align down the column.

Headings balance their line breaks and body copy balances ragged edges; spacing
between letters is never adjusted by hand.

## Layout

The application is a single column at narrow widths and a fixed-sidebar,
two-pane grid above one width breakpoint: folder navigation stays at a stable
narrow width while the message list takes the remaining space, with an opened
message occupying that pane as a separate view. Panels never scroll the page
horizontally; the pane that overflows scrolls inside itself.

Spacing comes from one ladder of quarter-rem steps. Gaps inside a control are
the small steps, panel padding the middle step, and the gap between panels the
same step as their outer margin, so panels align on a common grid.

Layering is a short, closed stack: in-grid affordances, an element being
dragged, the skip link, and the sticky offline banner, in that order. Nothing
else takes a layer.

Sticky and fixed elements respect the device safe area. Full-height surfaces
use dynamic viewport units so mobile browser chrome cannot clip them.

## Elevation & Depth

There is no elevation: no shadows, no blurs, no gradients. Separation is a
one-pixel `border` plus `rounded.base` on a `surface` panel against `bg`.
Anything that needs to read as raised uses `surface` on top of `surface-muted`,
not a shadow. An element that needs to read as transient (the offline banner)
positions itself, it does not float.

## Shapes

Panels, inputs and buttons share a single corner radius, which is the only
radius in the system. Badges are pills — a full-round radius at their own size.
Circular dots mark calendar colours. Nothing else is rounded, and an element is
never partially rounded.

## Components

- **Panel** — `surface` fill, `border` edge, `rounded.base`, middle-step
  padding. Both the folder pane and the message pane are panels; a new surface
  joins them rather than inventing a new container.
- **Toolbar** — a panel holding a surface heading and a row of actions that
  wraps at narrow widths; the heading is the surface's only larger-than-body
  text.
- **Folder link** — full-width row; hover uses `surface-muted`, the current
  folder uses `selected` with a heavier weight, and the unread count sits in an
  `accent` pill aligned to the trailing edge.
- **Focus ring** — a two-pixel `focus` outline offset from the control, drawn
  by one global rule for every interactive element. No component overrides it.
- **Empty state** — a muted line of text plus exactly one next action. It
  occupies the pane it replaces and never collapses the layout.
- **Error state** — `danger` text placed at the point of failure, with the
  control that caused it still visible and correctable.

## Do's and Don'ts

- Do add a new colour as a named token in both palettes; don't write a literal
  colour into a component rule.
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
