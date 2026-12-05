# webmail-v1.9

Closed 2026-11-17: parcel's information design was ported onto the server-rendered htmx stack — fixed-origin
list rows, a second chroma for starred state, a drawn keyboard bar, quote-depth bars and colour-matched search
ink — with the design language evolving through ADR-0018.
Full ticket bodies, the parcel analysis and both browser-smoke phase notes are in git history under
`.scratch/webmail-v1.9/`.

## Decisions

Dates are the phase's recorded dates; where a decision carries none of its own, the date is
the phase close recorded in `CHANGELOG.md`.

- 2026-11-17 — The design language evolves via ADR (0018): everforest surfaces, flatness, contrast discipline,
  one stylesheet and no build step stay, and glyph slots, a second accent, monochrome chips, quote-depth bars
  and the mode bar are added.
- 2026-11-17 — Only information design is ported, not pixels: threading and thread counts, Gravatar avatars,
  GPU animation, custom fonts, `z`-style undo and a search completion popover are recorded as not ported.
- 2026-11-17 — A snippet arrives through the envelope cache and is absent until a message's body has been
  fetched once, which is the ticket's stated design rather than a defect.
- 2026-11-17 — The phase-2 visual pass's single synthetic-click failure is judged a probe defect, not a
  product one: the smoke gate's own dispatched click opens rows deterministically over two green runs.
- 2026-11-17 — Carried forward, not ticketed: the HTML message frame does not follow the app theme, search
  rows keep four content columns at 390px, and the reader date line needs an RFC 5322 `Date:` fixture.

## Superseded

The table-shaped message list with text-only flagged/attachment markers, the illegible reply quoting, and the
search highlight that was not tied to the match ink.

## Tickets

One line per ticket, taken from its own title, `Status:` and `Type:`. Full ticket bodies, the phase's spec/map/plan and its review notes are in git history under `.scratch/webmail-v1.9/`.

### 01-adr-design-language

**Status:** resolved · **Type:** task — Recorded ADR-0018 and rewrote the `DESIGN.md` sections that forbade glyph slots, a second chroma, chips and quote-depth bars.

### 02-list-row-anatomy

**Status:** resolved · **Type:** task — Rebuilt the list row as an inline flow with fixed origins — sender, glyph slots, subject and snippet inline, time pinned right — instead of a table with column headers.

### 03-snippet-column

**Status:** resolved · **Type:** task — Shipped: snippet column — a preview line on every row.

### 04-reader-quote-depth

**Status:** resolved · **Type:** task — Shipped: reader — quote-depth encoding and an interpunct meta line.

### 05-mode-hint-bar

**Status:** resolved · **Type:** task — Shipped: mode hint bar — draw the keyboard.

### 06-search-match-coloring

**Status:** resolved · **Type:** task — Shipped: search — colour the matches.

### 07-smoke-fixes

**Status:** resolved · **Type:** task — Shipped: phase-2 fixes from the browser-smoke visual pass.
