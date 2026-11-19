# Ticket 05 — message-row legibility at 390px: pass report

Tree: `f1c5ac0` + uncommitted changes (no commit, no stash). Ticket status left
`open` for the reviewer.

## ADR outcome (ADR-0018 vs the audit evidence)

ADR-0018 §1 reserves the glyph slots as fixed tracks "so text never shifts when a
glyph appears or disappears". The atomic decision: **the reservation holds above
the breakpoint and yields below it.**

- Template: both glyphs now live in one `<span class="message-glyphs">`; the base
  sheet gives it `display: contents`, so above 48rem the flag/attachment glyphs
  keep their own fixed `1.25rem` tracks and the desktop grid is untouched
  (`TestAppCSSMessageRowIsAFixedOriginGrid`,
  `TestAppCSSGlyphsAreAttentionInkInReservedSlots` pass unmodified).
- Inside the single `@media (max-width: 48rem)` query the row spends one `auto`
  glyph cell instead of two `1.25rem` tracks, because at 390px the reservation
  cost 54px of a 348px content box and the message's identification.
- Consequence, recorded rather than hidden: at phone width a row with a glyph
  starts its subject up to 1rem later than a row without one. The wide grid still
  guarantees fixed origins.

## Which lane yields, and why

- **Flag/attachment slot — yields completely**: two `1.25rem` tracks → one `auto`
  cell, 0px with no glyphs, 36px (2×1rem + 4px) with both.
- **Sender — grows** `4.5rem` → `5.5rem`: the sender is half of the identifying
  pair, and "Dev Fixture" now renders whole for the first time.
- **Time — unchanged** at `4.5rem`: "Jan 2, 2006" is the longest label `AgeLabel`
  prints and already fills it; taking 0.5rem would push that label out of its own
  right-aligned lane.
- **Subject — takes the rest**, as the row's only flexible track.

## Threshold re-derivation (supervisor decision, option B)

The ticket's ≥150px came from the 5-track `.message-row` template, which the app
never lays out: `ViewList.Bulk = s.bulk != nil` is always true, so every rendered
phone row is the `[data-bulk]` row and pays 28px + a 4px gap for the selection
checkbox out of the 348px content box.

Pinned in `TestAppCSSPhoneRowGivesTheSubjectTheWidestLane`:

| rule | tracks | subject, no glyph | floor |
| --- | --- | --- | --- |
| `.message-row` | `1rem minmax(0,5.5rem) auto minmax(0,1fr) 4.5rem` | 156px | ≥150px |
| `.message-rows[data-bulk] .message-row` | `1.75rem 1rem minmax(0,5.5rem) auto minmax(0,1fr) 4.5rem` | **124px** | ≥120px |
| `.search-results .message-row` | `1rem minmax(0,4.5rem) auto minmax(0,1fr) 6rem` | 148px | ≥140px |

**Known limitation, not asserted:** flag + attachment together leave 88px of
subject lane on the rendered bulk row (96px before). The test logs that number
(`t.Logf`) rather than folding it into the floor.

Open question for a future ticket, not acted on: whether the always-present
selection column should be hidden at phone width — it spends 28px of every row on
an action most sessions never use.

## Tests (red first, then green)

Failing before the change, passing after:

- `TestAppCSSPhoneRowGivesTheSubjectTheWidestLane` (extended: new track lists, one
  `auto` glyph track, no `var(--glyph-slot)` at phone, subject floor).
- `TestAppCSSPhoneRowsAreSeparated` (new): `.message-row + .message-row` is
  `border-top: 1px solid var(--border)`; base `.message-row` still declares no
  border.
- `TestAppCSSPhoneRowDistinctionsSurviveGreyscale` (new): the boundary is a
  border-token hairline, never a hue or a fill; unread keeps a weight signal
  (400→700) plus a filled 0.5rem disc that read rows do not render.
- `TestMessageListRowsWrapTheirGlyphsInOneCell` (new, render): both glyphs inside
  one `.message-glyphs` cell, and a row with no glyph renders no cell.

Co-edited pinned assertions (each genuinely superseded, no desktop geometry
touched): the phone track lists above, and the `<span class="message-from">`
literals in `messages_internal_test.go` / `matches_render_internal_test.go`
because the sender cell gained `title="…"`.

Recovery for remaining truncation: the **sender** carries `title` (hover / long
press), the **subject** is the row's link and opens the reader.

## Measurements (PIL background-differenced scanlines)

Before = `.scratch/ui-audit/phase0-shots/mail-390x844-light.png` (HEAD 50f6856).
After = a build of this tree served on :8082, `/tmp/shots-05/mail-390x844-light.png`
and `mail-390x844-dark.png` (the shots binary writes them; the PNGs were not added
to the repo).

| item | before | after |
| --- | --- | --- |
| sender ink | x74–139 (66px), "Dev Fix…" | x74–155 (82px), "Dev Fixture" (complete, no ellipsis) |
| subject ink | x198–286 (89px), "Fixture me…" | x170–283 (114px), "Fixture messa…" |
| subject lane (rendered bulk row) | 96px | 124px |
| characters visible | subject 10 + "…"; sender 7 + "…" | subject 13 + "…"; sender 11, no ellipsis |
| blank gap sender→subject, no-attachment row | 58px (x139→198; audit's 54px slot region x144–198) | 14px (x155→170) |
| rules between rows | 0 (7 border scanlines, all chrome: y8/66/75/143/152/2504/2513) | 50 rule lines, modal pitch 44px (light y245,289,333…; dark y245,289,333,377) |
| time column | x337–367 | x337–367 |

Row distinction: a 1px `--border` hairline between adjacent siblings (light
`#e0dcc7` on `#fdf6e3`, dark `#475258` on `#2d353b`). Row fills are the same
`--surface` in both, so the background difference between consecutive rows is
**0 px** — the boundary is the rule, not a tone. First ten rows at 390 in both
themes show at most one lane with a trailing ellipsis per row (`ten-light.png`,
`ten-dark.png` crops).

## Desktop unchanged (1440×900, both themes)

New capture vs `phase0-shots/mail-1440x900-light.png`: **0 differing pixels** in
the row region (y205–820 and y900–2395, full width). The only differing bands are
y194–204 (count line), y823–899 (keymap/mode-bar overlay present in the new run
only) and y2400–2464 (footer). Row anchors identical: checkbox x78–110, unread dot
x341–353, sender ink x402, subject x690, time x1335–1365.

## Gate (in this order)

| command | exit |
| --- | --- |
| `go test -count=1 ./internal/server/` | 0 |
| `gofmt -l .` | 0 (no files listed) |
| `CGO_ENABLED=0 go build ./...` | 0 |
| `go vet ./...` | 0 |
| `go test -count=1 ./...` (incl. `tests/integration`, 47.9s) | 0 |

Immediately after: `scripts/seed-mail.sh test1` → "appended 50 fixture messages";
IMAP `INBOX` MESSAGES = **50**.

## Not measured

- The 88px both-glyph case is arithmetic plus one attachment-only capture row; the
  fixture has no row with flag *and* attachment.
- The native tooltip from `title` is asserted in the render test only; a headless
  capture cannot show it.
- No capture exercising a year-old "Jan 2, 2006" label.
- 3072px shots written but not analysed.
- The reader view is out of scope per the spec, so subject recovery is claimed as
  "the row opens the reader", not screenshotted.

## Files changed

`static/app.css`, `templates/partials/message-list.html`,
`internal/server/messages_row_phone_css_test.go`,
`internal/server/messages_row_internal_test.go`,
`internal/server/messages_internal_test.go`,
`internal/server/matches_render_internal_test.go`,
`.scratch/webmail-v1.10/issues/05-row-legibility-phone.md`.

## Correction — worker follow-up after review (2026-02, appended, not rewritten)

Two statements above were wrong. They are corrected here and left in place: the
record of what we believed at pass time is evidence, and deleting it would hide
the error that review caught.

1. **The sender's `title` is not a touch affordance.** "Recovery for remaining
   truncation: the **sender** carries `title` (hover / long press)" is false.
   Native `title` tooltips render on **hover only**: iOS Safari and Android Chrome
   never surface `title`, long-press on a link opens the share sheet, and
   long-press on this non-interactive `<span class="message-from">` starts text
   selection. Corrected record: **recovery is hover-only; on touch the sender is
   recoverable by opening the row — the row link opens the reader, where the full
   sender shows.** No code change: the attribute is harmless and useful on
   desktop.
2. **The raggedness is 36px, not "up to 1rem".** "starts its subject up to 1rem
   later than a row without one" understates it: the glyph cell is 0px (no
   glyphs), 16px (flag or attachment alone) and 36px (both), so a list mixing
   bare, flag-only and both-glyph rows drifts **0 / 16 / 36px** (worst 36px =
   2.25rem), not 16px. Corrected in the ticket `## Comments`; the trade itself
   stands (ADR-0018's fixed origins yield at phone width), and it is not mitigated
   here — a `min-width` cap would re-spend the width this ticket just won.
3. **The 88px both-glyph lane is now asserted, not logged.**
   `TestAppCSSPhoneRowGivesTheSubjectTheWidestLane` gained `minSubjectBoth: 88` on
   `.message-rows[data-bulk] .message-row` with a `t.Errorf` on failure, so the
   lane cannot regress further. 88px remains the current truth and is still below
   the 96px the audit found unreadable; the floor pins it, it does not fix it.
4. **Two CSS comments corrected** (`static/app.css`): "a row with no state glyph
   pays nothing there" and "the sender and the subject are one gap apart" ignored
   that the `glyphs` track persists at 0 width, so two `var(--space-1)` gaps (8px)
   still apply — which is why the measured gap is 14–15px. Both now say it costs
   nothing beyond the two gaps it sits between (8px).
5. **Stale doc comment corrected** (`internal/server/messages_row_internal_test.go`):
   "the slot is a grid track, so nothing shifts" holds only above 48rem; at phone
   width a both-glyph row starts its subject 36px later.
