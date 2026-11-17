# 02: List row anatomy — inline flow with fixed origins

**Status:** resolved
**Type:** task
**Blocked by:** 01

Replace the message-list `<table>` (From | Subject | Date columns, unread dot,
the literal words "Flagged"/"Attachment") with parcel's row anatomy
([`../parcel-analysis.md`](../parcel-analysis.md) §1.1–1.5, §7.1–3, §7.9).

## Target anatomy

One row, CSS grid with fixed-origin tracks (no `<table>`):

```
[dot 1rem] [sender minmax(8rem, 14rem), ellipsized] [flag glyph slot 1.25rem]
[attachment glyph slot 1.25rem] [subject + snippet, inline flow, minmax(0,1fr)]
[time ~3.5rem right-aligned]
```

- **Unread is two signals:** accent dot (1rem slot, reserved so read rows
  don't shift) **and** bold sender in `text`; read rows drop to regular
  sender in `text-muted`. The subject keeps its weight in both states
  (bold-ish/600 either way; parcel keeps subject constant, sender varies).
- **Flagged / HasAttachment** render as `attention`-coloured SVG glyphs
  (star / paperclip from `static/icons`) in reserved slots, each with an
  accessible name; empty slot when absent.
- **Date** becomes a relative label: `3h`, `4d` under a week, `Nov 1` within
  the year, `Nov 1, 2025` older (parcel `kit.age` semantics — the server
  renders it via the existing `MailMessage.DateLabel` seam, localized with
  `Location`).
- **No row separators** in the unread+read flow; the existing "Earlier"
  divider stays (it is semantic, see parcel-analysis §6.4).
- The selection checkbox column (bulk mode) keeps its slot at the row head;
  `selection.js` hooks (`data-message-row`, checkbox `name="uid"`, form
  wiring) must keep working unchanged.
- Row pitch ≈44px at default density; the existing `data-density` values
  keep working (compact/comfortable adjust pitch only).

## Acceptance

- `templates/partials/message-list.html` renders the new row structure;
  `message-rows`, bulk form wiring, the `Earlier` divider, pager and count
  line are untouched in behavior.
- `static/app.css` carries the grid tracks, glyph slots, two-signal unread,
  relative-time column; no `<table>` styling remains for the message list.
- `internal/server/messages.go`: `DateLabel` (or a new `AgeLabel`) renders the
  relative format; tested at the `MailMessage` seam.
- Accessibility: each row's link keeps its accessible name (from + subject);
  glyphs carry `title`/`aria-label` with the words they replaced; focus ring
  unchanged; table-semantics loss is compensated by the row link + checkbox
  labels (baseline: rows were links inside a table, not row-scoped).
- Template-render tests pin the new structure (glyph slots present/absent by
  flags; two-signal unread classes); a CSS-seam test pins the grid tracks and
  the `attention` glyph color; existing message-list and bulk tests pass.
- `go build ./... && go vet ./... && go test ./...` green.

## Files likely touched

`templates/partials/message-list.html`, `static/app.css`,
`internal/server/messages.go`, `static/icons/` (reuse or add star/paperclip
SVGs), tests in `internal/server/`.

## Comments

- Implemented in-session by the `worker` subagent, tdd (red: `messages_age_internal_test.go`,
  `messages_row_internal_test.go`, `messages_row_css_test.go`; then green). Not committed —
  the working tree is left dirty for review.
- **Template** (`templates/partials/message-list.html`): the `<table>`/`<thead>` is gone.
  `.message-rows` is the rows' container and carries `data-bulk` when the bulk seam is on;
  a row is `<div class="message-row[ unread]" data-message-row="UID">` with cells
  `message-select` (bulk only), `message-unread-dot`, `message-from`, the two glyphs,
  `message-subject` (holding the `message-link`) and `message-date`. Bulk-form wiring,
  `name="uid"` + `form="bulk-form"`, the Earlier divider, the pager and the count line are
  unchanged in behaviour. `templates/partials/search.html` lost its table too, because the
  shared `message-rows` partial now emits rows; a result row is the same row with a wider
  time track (it names its folder).
- **Slots and glyphs**: every cell names its grid area instead of relying on auto-placement.
  That is what keeps the sender's origin fixed when a read row has no dot and a row without
  an attachment has no glyph — a missing cell cannot pull its neighbours left. `Flagged` /
  `Has attachment` are empty `<span role="img" aria-label title>` in 1.25rem
  (`--glyph-slot`) tracks, painted by a CSS mask over `static/icons/icon-flag.svg` and
  `static/icons/icon-attachment.svg`, so the sheet owns the ink (`--attention`) the same way
  it owns every other colour; an `<img>` cannot be tinted by a token. The words survive as
  the accessible name and tooltip.
- **Accessible name**: the row link is the subject, so it now carries a visually hidden
  "From <sender>: " prefix. The table's `<th scope="col">From</th>` used to supply the sender
  to the accessibility tree; with the table gone the name has to carry it (acceptance:
  "from + subject").
- **Date** (`internal/server/messages.go`): new `AgeLabel(now time.Time)` seam plus
  `DateLabel()` = `AgeLabel(time.Now())`. Buckets: `Nm` under an hour, `Nh` under a day,
  `Nd` under a week, `Jan 2` within the calendar year, `Jan 2, 2006` older, `""` for a zero
  date; `Location` still localizes (the age buckets are offsets, so only the calendar ones
  can shift by zone). Two deliberate test updates: `TestMessageRowsUseUserTimezone` moved to
  the `AgeLabel(now)` seam with a July instant in Lisbon (the label is now a calendar day, so
  that is the only bucket a zone can change), and the search timezone test does the same.
- **CSS** (`static/app.css`): `.message-row` is the grid —
  `1rem | minmax(8rem, 14rem) | var(--glyph-slot) | var(--glyph-slot) | minmax(0, 1fr) | 3.5rem`,
  `min-height: 2.75rem`, `align-content: center` + `align-items: baseline` so one line of
  cells centres in the pitch. No row separators anywhere. Densities now retune the pitch only
  (`compact` 2rem, `comfortable` 3.25rem); `auto` declares nothing. Every old `.message-table`
  / `.search-table` rule is deleted, including the 48rem two-line card shape.
- **Deviations / decisions beyond the ticket** (all flagged here rather than taken silently):
  1. *Phone widths.* Dropping the card shape left the sender's 14rem ceiling eating the whole
     subject lane at 390px, so the one width query now narrows the tracks
     (`minmax(5rem, 8rem)` sender, `3rem` time, `6rem` for result rows) instead of restacking
     the row. The anatomy stays one row at every width, which is what "compact/comfortable
     adjust pitch only" implies, but the ticket did not say what a phone does.
  2. *Minutes under an hour.* The ticket's buckets start at "3h under 24h"; a row seconds old
     would print `0h`, so there is one more bucket: `Nm` under an hour (and a future/skewed
     timestamp reads `0m`, never a negative count).
  3. *Subject ink.* `.message-link` now inherits the row's ink instead of the sheet-wide
     accent on `a`. An accent on every subject spends the list's one state colour and would
     make the unread dot stop being the only accent in the flow (parcel §6.2). Weight does the
     work: sender 700 when unread, subject 600 always.
  4. *`DESIGN.md`.* The "Message row", "Earlier divider", "Selection checkbox" and "Search
     page" bullets still described the table and the two-line phone card, so they were
     rewritten to the new anatomy; the noun changed from "table" to "row flow" in the width
     query paragraph. No token changed, so the DESIGN.md ↔ app.css parity test is untouched.
- **Tests touched** (old design's contract, updated on purpose, each keeping its intent):
  `messages_internal_test.go` (rows, not columns; relative date), `messages_earlier_internal_test.go`
  (divider is a `<p>`, survives every density, still the only decoration-free label),
  `bulk_internal_test.go` (`<span class="message-select">`, `data-bulk`), `search_internal_test.go`
  (rows + relative date), `settings_internal_test.go` (timezone at the new seam),
  `mail_density_css_test.go` (pitch-only densities; the divider assertions moved to the new
  row CSS test), `bulk_css_test.go` (selection cell is a track, card-shape test retired),
  `mail_layout_css_test.go` (result rows keep the row origins with a wider time track). New:
  `messages_age_internal_test.go`, `messages_row_internal_test.go`, `messages_row_css_test.go`,
  and `TestGlyphIconsAreServed` in `assets_test.go` (the SVGs are in the embedded tree and are
  what the sheet masks in).
- Still open for ticket 03: the subject cell has no snippet yet (by design), and the glyph
  SVGs are not in the service worker's `SHELL_ASSETS` precache list — adding them means a
  cache-version bump, which is not this ticket.

## Comments

- Implemented by a worker subagent (tdd, use-modern-go, worktree), commit
  "v1.9 ticket 02: the list as fixed-origin grid rows with glyphs and relative
  ages" (20 files, +828/−464): table/thead removed for `.message-rows` grid
  rows (tracks `1rem | minmax(8rem,14rem) | glyph ×2 | minmax(0,1fr) | time`),
  SVG glyph slots masked in `--attention`, two-signal unread, `AgeLabel`
  (Nm/Nh/Nd/Jan 2/Jan 2, 2006), 3 new test files + 9 legacy tests updated in
  intent. Worker decisions (all accepted by review): phone track-narrowing
  not restacking; an `Nm` bucket under an hour; the row link keeps row ink so
  the unread dot is the list's only accent.
- Independent review (reviewer subagent, fresh context): **APPROVED**, all
  seven criteria PASS at source level, gate run by the supervisor (green).
  Two P2s fixed in "v1.9 ticket 02: review follow-ups": the time track widened
  3.5rem→5rem (4.5rem phone) so `Nov 1, 2025` cannot collide with the subject
  lane; the link-ink rule documented in DESIGN.md's Message row bullet.
  Noted for ticket 03: glyph SVGs are not in the service worker's SHELL_ASSETS
  precache (needs a cache-version bump).
