# 06: Search — colour the matches

**Status:** resolved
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

## Comments

- Implemented in-session by the `worker` subagent, tdd (red: `matches_internal_test.go`,
  `matches_render_internal_test.go`, `search_match_css_test.go`; then green). Not
  committed — the working tree is left dirty for review.
- **Helper** (`internal/server/matches.go`): `span{start,end}` over the raw text,
  and `markMatches(terms, text) []span` — case-insensitive contains per term
  (Unicode simple folding via `unicode.SimpleFold`, not `strings.ToLower`, so the
  offsets stay byte offsets into the original text), first-wins on overlap
  (sorted by start, the terms' order breaking ties), `maxMarks = 16` spans per
  field, blank/absent/longer-than-text terms mark nothing. A match whose last
  byte cuts a character is extended to the whole rune, so a `<mark>` tag can
  never fall between the bytes of one character.
- **Escaping.** `markText(terms, text) template.HTML` escapes the text itself
  (`html.EscapeString` per stretch) and emits only `<mark class="search-match">`
  around a matched range; the no-match case is the same escaped text. The helper
  is the only producer of that markup, so auto-escaping is never bypassed — a
  subject reading `<script>` reaches the browser as text, matched or not, and a
  term carrying quotes cannot leave the element (`#nosec G203` documents the
  invariant). Tests pin both the helper and a full row render with hostile
  subject/sender.
- **Template seam.** `message-rows` (the partial both surfaces share) now renders
  `{{$.MarkMatches .From}}`, `{{$.MarkMatches .Subject}}` and
  `{{$.MarkMatches .Snippet}}`. Both page models carry the same method, so one
  seam covers both paths: `SearchPage.matchTerms()` is the free-text criteria
  (subject, from, to, text — the fields the store matched), `MessagePage.matchTerms()`
  is the quick filter's one term (`listFilter.Text`). `templates/partials/search.html`
  needed no edit: it renders the same partial.
- **Not marked, on purpose:** the row's `visually-hidden` "From X:" name and the
  bulk checkbox's `aria-label` keep the plain text, and nothing else in the app
  (reader, bodies, other pages) renders a mark.
- **CSS** (`static/app.css`, search-page surface): `.search-match` is
  `color: var(--accent)`, `background: none`, `text-decoration: none` — the UA's
  `<mark>` fill and forced ink are both overridden, the element stays for its
  semantics, and the weight is inherited (subject 600, snippet 400) so a match
  is the accent inside the row's own text, per parcel §4.2.
- **Tests.** `markMatches` table (single, multiple, every occurrence, overlap
  first-wins, cap, empty query, blank term, empty text, longer-than-text,
  non-ASCII folding); `markText` escaping table (`<script>`, quote/attribute
  breakout, markup around a match); render tests for the search rows (subject +
  snippet + sender marked, unmarked when no text criterion, hostile subject) and
  for the quick-filtered list (marked with the term, unmarked when unfiltered);
  CSS-seam test pins the three declarations and that the weight is untouched.
  Two existing search tests asserted the contiguous subject string and now
  assert the marked form (`TestSearchRendersResultsAndSource`,
  `TestSearchRendersOnlyTheFragmentForAnHTMXRequest`).
- `go build ./...`, `go vet ./...`, `gofmt -l .`, `go test ./...` (env sourced)
  green.

## Comments

- Implemented by a worker subagent (tdd, use-modern-go, worktree; synced to
  main and committed as "v1.9 ticket 06: colour the search matches in the
  accent", 8 files, +604/−5). `markMatches` (simple-fold case-insensitive
  contains, first-wins, 16-span cap, whole-rune spans) + `markText`
  (self-escaping, fixed `<mark class="search-match">` pair only — the
  unmatched path is identical escaped text, so auto-escaping is never
  bypassed); one seam in the shared message-rows partial marks From, Subject
  and Snippet for both the search page and the quick filter; accessible
  names stay unmarked.
- Independent review (reviewer subagent, fresh context): **APPROVED** — all
  six criteria PASS with evidence, including the escaping proof (breakout
  terms covered in unit and end-to-end render tests). Gate run by the
  supervisor: build/vet + ./internal/server green (full ./tests/... deferred
  while the browser-smoke worker holds the dev INBOX). Two P2s: (1) the
  character-boundary test's comment claimed more than the case proves —
  comment reworded to "held by construction"; (2) report-only: html.EscapeString
  passes NUL through where html/template rewrote it to U+FFFD — no practical
  vector, HTML5 tokenizer maps it anyway. Resolved.
