# v1.9: Port parcel's UI lessons to webmail

**Goal:** raise the perceived quality of the webmail UI to the level of
[parcel](https://tangled.org/rockorager.dev/parcel) (rockorager's native mail
client), by porting its **information design and interaction affordances** —
not its pixels — onto this project's server-rendered htmx + one-stylesheet
architecture.

**Evidence:** [`parcel-analysis.md`](parcel-analysis.md) — a pixel-measured
design analysis of parcel's four marketing screenshots (worker subagent, vision),
plus a source read of parcel (Zig + the `siv` toolkit) and this repo. Both live
in this directory; the analysis is the source of the numbers cited below.

## What parcel is, and why it looks better

Parcel is a **native Wayland app** drawn through the author's own GPU-first
toolkit (siv: custom text stack, theme system, compositor-thread animation).
Its visual quality rests on (a) a toolkit that subsidizes typography, motion
and theming, and (b) deliberate information design. (a) is not portable;
(b) is, almost entirely.

The portable lessons, in order of impact:

1. **The list row is an inline flow with fixed origins, not a table.** Sender
   at a fixed origin, flags as glyph slots, then subject and snippet flow
   inline separated by air; the time pinned right. Hierarchy comes from
   weight and tone, not column headers or size steps.
2. **Chroma is a currency.** Two chroma sources per screen (one accent for
   state, one for starring); everything else a neutral ramp. Today every
   element in a row is equally loud.
3. **The keyboard is drawn.** A permanent mode-labelled bar with the live
   key map, every key clickable, `^K commands` on the right.
4. **Unread is a two-signal state.** Dot + bold sender vs no dot + muted
   sender; subject keeps its weight either way.
5. **Structure is encoded in the quotes.** Reply depth gets indent + a
   coloured bar + a faint tint per level; you see the thread's shape before
   reading it.
6. **Search matches are coloured, not highlighted.** The matched substring
   renders in the accent inside subject and snippet.

## Scope decisions

- **Design language evolves via ADR** (user decision): keep everforest
  surfaces, flatness (no shadows), contrast discipline, one stylesheet, no
  build step; **add**: glyph slots (inline SVG) for flag/attachment, a second
  accent for starred, monochrome label chips, quote-depth bars, the mode bar.
  Ticket 01 records this as ADR-0018 and rewrites the DESIGN.md sections that
  forbid it.
- **Not ported, recorded here so nobody re-litigates it:** threading and
  thread counts (the data model is per-message; threading is its own future
  version), Gravatar avatars (network + PII for no data gain), GPU animation,
  custom fonts, `z`-style undo (needs a server-side command log), the search
  completion popover (needs a local index; the existing search page is
  server-side by design — a match-coloring pass only).

## Tickets

| # | Ticket | Surface |
|---|--------|---------|
| 01 | [ADR-0018: evolve the design language](issues/01-adr-design-language.md) | DESIGN.md, docs/adr |
| 02 | [List row anatomy](issues/02-list-row-anatomy.md) | message-list, app.css |
| 03 | [Snippet column](issues/03-snippet-column.md) | envelope cache, sync, rows |
| 04 | [Reader quote depth](issues/04-reader-quote-depth.md) | message rendering |
| 05 | [Mode hint bar](issues/05-mode-hint-bar.md) | footer, keyboard.js |
| 06 | [Search match coloring](issues/06-search-match-coloring.md) | search results |

Every ticket: tdd skill, use-modern-go, baseline-ui and fixing-accessibility
applied; `go build ./...`, `go vet ./...`, `go test ./...` green; independent
reviewer pass before it counts as done. Note the scale caveat in
parcel-analysis.md §0: all sizes there are image px at a ~×1.11 upscale —
tune against CSS px by eye before pinning tests.
