# 02: List row anatomy — inline flow with fixed origins

**Status:** open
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
