# 06: Search — colour the matches

**Status:** open
**Type:** task
**Blocked by:** 02, 03

Parcel's search results mark the matched substring in the accent inside both
subject and snippet — coloured text, no background highlight
([`../parcel-analysis.md`](../parcel-analysis.md) §4.2; source `Desk.zig`
`markSpans`/`bindLine`).

## Design

- On the search results row (the same row anatomy as ticket 02), the query's
  terms wrap in `<mark class="search-match">` inside subject and snippet
  spans: `accent` color, same weight as the surrounding text, no background.
- Matching is word-boundary-insensitive contains, per term, for the plain
  text only (the sanitizer owns HTML; matches are computed on the escaped
  text before templating — a small helper with tests, parcel's own
  `max_marks=16` cap).
- When the row has no snippet yet (ticket 03 populates opportunistically),
  the subject still matches; the chip/list areas are not searched (parcel
  matches who/subject/snippet; our who = From — include it: matched senders
  get the mark too).

## Acceptance

- `internal/server` gains a pure `markMatches(terms, text) []span` helper
  (or template function) with table tests: multiple terms, overlapping
  terms (first wins), cap at 16 spans, empty query returns no spans.
- The search-results and quick-filter list templates wrap matches in
  `<mark class="search-match">`; render tests pin the spans for a known
  fixture message.
- CSS-seam test pins `search-match` as accent-colored, no background.
- `<mark>` default UA styling is fully overridden; the element is semantic
  (screen readers announce it) — keep it, style it.
- Existing search tests pass; build/vet/test green.

## Files likely touched

`internal/server/search*.go` (or a new `matches.go`),
`templates/partials/search.html`, `templates/partials/message-list.html`,
`static/app.css`, tests.
