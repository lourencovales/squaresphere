# 05: Message-row legibility at 390px

**Status:** open
**Type:** task
**Blocked by:** 04

Every row in `mail-390x844-light.png` truncates twice: sender "Dev Fix…" inside a
72px lane and subject "Fixture me…" inside a ~96px lane, so all 50 rows are
pixel-identical and the pair is not enough to identify a message. On rows with no
attachment a permanent empty glyph slot leaves a 54px blank gap (x≈144–198)
between sender and subject ([`../../ui-audit/visual-phone.md`](../../ui-audit/visual-phone.md)
items 1, 7, 8 and "Not in the list" item 1). There are also no row separators and
no alternating tone, so nothing but the pitch divides one row from the next.

04 has settled the space above the list; this ticket spends part of those pixels
on the row's own lanes. The reader view is out of scope for visual review in this
phase ([`../spec.md`](../spec.md) "Scope decisions"), so nothing here may be
accepted from a message or thread screenshot.

## Design

- The phone track list gives the two glyph slots back to the text. Today it is
  `1rem minmax(0, 4.5rem) var(--glyph-slot) var(--glyph-slot) minmax(0, 1fr)
  4.5rem` (and the `data-bulk` and `.search-results` variants); at ≤48rem it
  becomes one glyph track that holds both glyphs, with the sender lane widened
  from `4.5rem` to `5.5rem` and the subject taking the rest of the 348px content
  box. The template wraps the flag and attachment glyphs in one
  `.message-glyphs` span whose track is `auto`, so a row with no glyphs spends
  nothing on them.
- The glyph box itself does not change: `.message-row .message-glyph` keeps
  `width: 1rem; height: 1rem`, the attention ink and the two mask URLs, so
  `TestAppCSSGlyphsAreAttentionInkInReservedSlots` passes unchanged.
- Rows get a separator below the one breakpoint only:
  `.message-row + .message-row { border-top: 1px solid var(--border) }` inside
  the 48rem query, with the desktop list unchanged (DESIGN.md's "there are no
  row separators" describes the wide grid and is 11's sentence to correct).
- No change to the row pitch or the density blocks: `2.75rem` default, `2rem`
  compact, `3.25rem` comfortable remain the only differences between densities
  (`TestAppCSSAutoDensityDeclaresNothing`, `TestAppCSSDensityAdjustsOnlyThePitch`).
- **Flagged unknown, not decided here.** ADR-0018 reserves the glyph slots as
  fixed tracks "so text never shifts when a glyph appears or disappears", and
  DESIGN.md's message-row component restates it. Moving to one `auto` glyph
  track at phone reintroduces that shift at 390px. The row of evidence is the
  audit's, not the ADR's, so the two conflict. The implementer picks one and
  records the pick plus its ADR/DESIGN consequence in `## Comments`; if the
  reservation must survive, the phone row keeps both tracks and the widening
  comes from the sender/subject split alone, in which case the acceptance
  thresholds below are re-derived and the change is recorded as such.

## Acceptance

- `TestAppCSSPhoneRowGivesTheSubjectTheWidestLane`
  (`messages_row_phone_css_test.go`) is co-edited to the new templates (all three
  selectors) and its arithmetic is extended: at the 348px content box the
  subject's computed share is ≥ 150px, against a `5.5rem` sender lane and a
  `4.5rem` time lane (today the measured subject ink is ~96px,
  [`../../ui-audit/visual-phone.md`](../../ui-audit/visual-phone.md) item 1).
- Same test: the phone track list contains exactly one glyph-bearing track and
  the template renders both glyphs inside the one `.message-glyphs` cell
  (asserted by the rendered-row test below).
- `TestAppCSSGlyphsAreAttentionInkInReservedSlots` and
  `TestAppCSSUnreadIsTwoSignals` pass unchanged (1rem box, attention ink, two
  unread signals).
- New `TestAppCSSPhoneRowsAreSeparated` in `messages_row_phone_css_test.go`:
  `phoneRule(t, css, ".message-row + .message-row")` contains
  `border-top: 1px solid var(--border)`, and the base `.message-row` rule still
  declares no border.
- Render test (no screenshot needed): a row with no glyphs renders no
  `.message-glyph` element, and a row with flag + attachment renders both inside
  one `.message-glyphs` cell.
- Rendered: re-capture `mail-390x844-light.png` at 390×844 and read the first ten
  rows — at most one of the sender/subject lanes may show a trailing ellipsis in
  any row (today both do in every row), and every row boundary must be visible
  as a rule in both themes (`-light` and `-dark`).
- `go build ./...`, `go vet ./...`, `go test ./...` green.

## Files likely touched

`static/app.css`, `templates/partials/message-list.html`,
`internal/server/messages_row_phone_css_test.go`.

## Comments

- No passes yet.
