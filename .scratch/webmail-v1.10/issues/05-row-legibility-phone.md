# 05: Message-row legibility at 390px

**Status:** resolved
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

### Pass 1 — worker (implementation + capture)

**ADR check.** ADR-0018 §1 reserves the glyph slots as fixed tracks "so text never
shifts when a glyph appears or disappears", which is the conflict this ticket
flags. Outcome: the reservation survives above the breakpoint and yields below it.
The template now wraps both glyphs in one `.message-glyphs` span; the base sheet
gives that span `display: contents`, so above 48rem the two glyphs keep their own
fixed `1.25rem` tracks, the desktop grid is untouched (`.message-row` tracks,
`min-height` and areas unchanged; `TestAppCSSMessageRowIsAFixedOriginGrid` and
`TestAppCSSGlyphsAreAttentionInkInReservedSlots` pass unmodified) and the ADR's
rule still holds where it was decided. Inside the one 48rem query the row spends
one `auto` glyph cell instead, because at 390px the reservation cost 54px of a
348px content box and the message's identification. **ADR consequence, recorded
rather than denied:** at phone width the row no longer guarantees fixed origins
across rows whose glyph set differs — a row with a flag starts its subject 16px
later than a bare row and a row carrying both glyphs 36px later (worst case
2.25rem), so a list mixing bare, flag-only and both-glyph rows drifts
0 / 16 / 36px. The wide grid still guarantees it.

**Which lane yields, and why.** The flag/attachment slot yields completely (two
`1.25rem` tracks → one `auto` cell: 0px when the row has neither glyph, 36px with
both). The sender lane grows `4.5rem` → `5.5rem` because the sender is half of the
identifying pair, and "Dev Fixture" now renders whole. The time lane keeps its
`4.5rem`: "Jan 2, 2006" is the longest label `AgeLabel` can print and already
fills it, so taking 0.5rem from it would push that label out of its own
right-aligned lane. The subject takes what is left.

**Threshold re-derivation (supervisor decision, option B).** The ticket's ≥150px
was computed from the 5-track `.message-row` template, which the app never lays
out: `ViewList.Bulk = s.bulk != nil` is always true, so every rendered phone row
is the `[data-bulk]` row and pays 28px + a 4px gap for the selection checkbox out
of the 348px content box. Pinned instead: ≥150px on the plain 5-track rule
(computes 156px) and ≥120px on the `[data-bulk]` rule (computes and measures
124px). **Known limitation, not asserted:** a row carrying both a flag and an
attachment holds 88px of subject lane (it was 96px); the test logs that number
instead of implying the floor covers it. Open question for a future ticket, not
acted on here: whether the always-present selection column should be hidden at
phone width, since it spends 28px of every row on an action most sessions never
use.

**Red tests first** (each failed before the change):
`TestAppCSSPhoneRowGivesTheSubjectTheWidestLane` (old track list, `auto` cell
missing, subject budget), new `TestAppCSSPhoneRowsAreSeparated` (no
`.message-row + .message-row` rule), new
`TestAppCSSPhoneRowDistinctionsSurviveGreyscale` (row boundary drawn in a hue at
all), and new `TestMessageListRowsWrapTheirGlyphsInOneCell` (no `.message-glyphs`
cell). Pinned assertions co-edited, with reasons: the phone track lists in
`messages_row_phone_css_test.go` (superseded by this ticket's design), and the
`<span class="message-from">` literals in `messages_internal_test.go` and
`matches_render_internal_test.go` (the sender cell gained `title="…"`, the
truncation-recovery affordance). Desktop geometry assertions untouched.

**Measured** (PIL background-differenced scanlines; before = 
`.scratch/ui-audit/phase0-shots/mail-390x844-light.png`, after = a shot of this
tree on :8082, `mail-390x844-light.png` / `-dark.png`):

| item | before | after |
| --- | --- | --- |
| sender ink | x74–139 (66px), "Dev Fix…" | x74–155 (82px), "Dev Fixture" — complete, no ellipsis |
| subject ink | x198–286 (89px), "Fixture me…" | x170–283 (114px), "Fixture messa…" |
| subject lane (bulk row) | 96px | 124px |
| characters before truncation | subject 10 + "…", sender 7 + "…" | subject 13 + "…", sender 11 (no ellipsis) |
| blank gap sender→subject (no-attachment row) | 58px (x139→198; the audit's 54px slot+gap region x144–198) | 14px (x155→170) |
| rules between rows | 0 (7 border scanlines, all chrome: y8/66/75/143/152/2504/2513) | 50 rule lines, modal pitch 44px (light y245,289,333…; dark y245,289,333,377) |
| time column | x337–367 | x337–367 (unchanged) |

Rows are distinguishable by a 1px rule in `--border` between adjacent siblings
(light `#e0dcc7` on `#fdf6e3`, dark `#475258` on `#2d353b`); the row fills are the
same `--surface` in both, so the background pixel difference between consecutive
rows is 0 and the boundary is the hairline, not a tone. Greyscale: the boundary is
lightness, the unread state keeps a weight change (400→700) plus the presence of a
filled 0.5rem disc (read rows render none), so no signal is hue-only. First ten
rows at 390, both themes: at most one lane carries a trailing ellipsis per row.

**Desktop unchanged.** 1440×900, both themes, vs
`phase0-shots/mail-1440x900-light.png`: **0 differing pixels** in the row region
(y205–820 and y900–2395, full width). The only differing bands are y194–204 (the
count line), y823–899 (the keymap/mode-bar overlay, present in the new run only)
and y2400–2464 (footer) — chrome and run state, not rows. Row anchors identical:
checkbox x78–110, unread dot x341–353, sender ink x402, subject x690, time
x1335–1365.

**Gate** (in order): `go test -count=1 ./internal/server/` exit 0;
`gofmt -l .` exit 0 (no files); `CGO_ENABLED=0 go build ./...` exit 0;
`go vet ./...` exit 0; `go test -count=1 ./...` exit 0 (incl. `tests/integration`,
47.9s). Immediately after: `scripts/seed-mail.sh test1` → "appended 50 fixture
messages"; IMAP `INBOX` MESSAGES = 50.

**NOT MEASURED.** The 88px both-glyph case is arithmetic plus a capture row with
an attachment only — the fixture has no row with flag *and* attachment. The
tooltip the `title` attribute produces is asserted in the render test only (a
headless capture cannot show a native tooltip). No capture of a year-old "Jan 2,
2006" label. The 3072px shots were written but not analysed. The reader view is
out of scope per the spec, so subject recovery is claimed only as "the row opens
the reader", not screenshotted.

### Pass 2 — worker (review findings: records, comments, one added floor)

Closes the ticket-05 review: Angle A's P1 plus three P2s, Angle B's two P2s. No
track list, glyph mechanism, separator or desktop rule was changed; Angle B
confirmed the CSS.

1. **P1 (A) — the `title`-on-touch claim was false, corrected in both records.**
   `title` renders on hover only: iOS Safari and Android Chrome never surface it,
   long-press on a link opens the share sheet, and long-press on this
   non-interactive `<span class="message-from">` starts text selection. Corrected
   record: **recovery is hover-only; on touch the sender is recoverable by
   opening the row — the row link opens the reader, where the full sender shows.**
   The entry above was left standing and corrected in
   `.scratch/ui-audit/ticket-05-pass.md` "Correction — worker follow-up", appended
   rather than rewritten. No code change: the attribute is harmless and useful on
   desktop; the claim, not the markup, was wrong.
2. **P2 (A) — the 88px both-glyph lane is now a real floor.**
   `TestAppCSSPhoneRowGivesTheSubjectTheWidestLane` gained `minSubjectBoth: 88` on
   `.message-rows[data-bulk] .message-row`, asserted with `t.Errorf` in the same
   style as `minSubject` (the other two selectors pin nothing there, `0` = no
   floor). It computed 88px and passed. **Red probe:** the bulk sender track was
   temporarily widened `minmax(0, 5.5rem)` → `minmax(0, 6rem)`, which took 16px off
   the subject; the run failed with
   `messages_row_phone_css_test.go:260: .message-rows[data-bulk] .message-row at 348px leaves the subject 80px on a row carrying both a flag and an attachment, under the 88px it holds today; the glyph cell may not grow at the subject's expense`
   (exit 1), alongside the pre-existing 120px floor failure. The sheet was
   restored from a byte copy and the test re-ran green. 88px is the current truth,
   pinned so it cannot get worse — and it is still below the 96px this ticket
   called unreadable.
3. **P2 (A+B) — raggedness corrected to 36px.** The ADR-consequence paragraph
   above now reads 16px for flag-only and **36px (2.25rem) worst case** across a
   list mixing bare, flag-only and both-glyph rows (drift 0 / 16 / 36px), not "up
   to 1rem". Not mitigated here: any `min-width` on the glyph cell re-spends width
   this ticket just won, so it is a backlog item instead.
4. **P2 (A) — stale doc comment corrected.**
   `TestMessageListRowsRenderFlagAndAttachmentAsGlyphs` (`internal/server/messages_row_internal_test.go`)
   said "the slot is a grid track, so nothing shifts", which now holds only above
   48rem; it states the phone-width 36px shift instead.
5. **P2 (B) — CSS comments corrected** (`static/app.css`, the 48rem row rules).
   "a row with no state glyph pays nothing there" and "the sender and the subject
   are one gap apart" both ignored that the `glyphs` column persists at 0 width,
   so two `var(--space-1)` gaps (8px) still apply — the reason the measured gap is
   14–15px, not 4. Both now say the row pays nothing beyond the two gaps the empty
   cell sits between (8px).
6. **P2 (B) — report-only, no action.** The unmitigated drift is the trade this
   ticket records.

**Backlog line for a future ticket (not this one):**
> Row glyphs cost the subject its fixed origin at phone width (0 / 16 / 36px
> drift) and the selection column spends 28px on every row. Two levers, either of
> which buys back the space: (a) hide the always-on 28px selection column at phone
> width, which would pay for a fixed glyph lane; (b) move the glyphs to a trailing
> position (after the time lane) so they stop affecting the subject's origin.

**Gate** (re-run after these edits): `go test -count=1 ./internal/server/` exit
**0**; `gofmt -l .` exit **0** (no files); `CGO_ENABLED=0 go build ./...` exit
**0**; `go vet ./...` exit **0**; `go test -count=1 ./...` exit **0** (incl.
`tests/integration`, 48.5s). Immediately after: `scripts/seed-mail.sh test1` →
"test1: appended 50 fixture messages"; IMAP `SELECT INBOX` → **50** messages.

(Note on item 5: the same wording in the `## Design` bullet above ("a row with no
glyphs spends nothing on them") carries the same imprecision — the row spends the
two 4px gaps around the empty cell. Left as written because the Design section is
the approved contract of this ticket; the sheet's comments and the test's doc
comment state the 8px.)

### Pass 3 — close-out (2026-11-19)

Status set to **resolved** after the review chain closed. No code, test, template,
styles, docs or other ticket was touched in this pass; this section is the record.

**Artifacts and verdicts.**

1. `.scratch/ui-audit/review-ticket-05-templates.md` — Angle A (template markup,
   tests, accessibility): **CHANGES REQUESTED**, 1 P1 + 3 P2. The P1 was the false
   `title`-on-touch claim; the P2s were the unasserted 88px both-glyph lane, the
   ragged subject origin, and the stale doc comment. The other 7 checks passed.
2. `.scratch/ui-audit/review-ticket-05-css.md` — Angle B (static/app.css only):
   **APPROVED**, 9/9 checks PASS, 2 P2 at comment/report level (two inaccurate
   comments; the 0/16/36px drift recorded as the ticket's trade). Its arithmetic
   reconciled the 124px bulk lane: 348 − 28 − 16 − 88 − 72 − 20 = 124.
3. `.scratch/ui-audit/ticket-05-followup.md` — the fix pass: six items landed
   (records, comments, one added assertion), no track list, glyph mechanism,
   separator or desktop rule changed.
4. `.scratch/ui-audit/review-ticket-05-followup.md` — closure review: **APPROVE**,
   all six items **CLOSED**, **no regressions**; its residual truths match the
   ones parked below.

**Measured outcome** (PIL background-differenced scanlines, 390×844, before =
`phase0-shots/mail-390x844-light.png`, after = this tree on :8082, light and dark):

- Subject lane on the rendered row: **96px → 124px**.
- Sender renders **"Dev Fixture" whole** — 11 characters, no ellipsis; it was
  7 characters + "…" (x74–139, 66px → x74–155, 82px).
- Characters visible before truncation: subject **10 → 13** (still ellipsised,
  "Fixture messa…"), sender 7 + "…" → 11 whole.
- Blank gap between sender and subject on a no-attachment row: **58px → 14px**
  (x139→198 became x155→170; the audit's slot+gap region was x144–198).
- Row separators: 0 → 50 rule lines, one 1px `--border` hairline per boundary at
  the modal 44px pitch, in both themes.
- Desktop 1440×900: **unchanged** — 0 differing pixels in the row region versus
  `phase0-shots/mail-1440x900-light.png`; row anchors identical (checkbox x78,
  unread dot x341, sender x402, subject x690, time x1335).

**ADR-0018 resolution.** The ADR's fixed two-slot reservation holds **above**
48rem and yields **below** it. The template wraps both glyphs in one
`.message-glyphs` span; the base sheet gives that span `display: contents`, so
above the breakpoint the two fixed `1.25rem` tracks are exactly as they were and
the desktop grid is untouched — `TestAppCSSMessageRowIsAFixedOriginGrid` and
`TestAppCSSGlyphsAreAttentionInkInReservedSlots` pass unmodified. Inside the one
48rem query the row spends a single `auto` glyph cell instead, because at 390px
the reservation cost 54px of a 348px content box and the message's
identification. Recorded, not denied: below 48rem the row no longer guarantees
fixed origins across rows whose glyph sets differ.

**The trade and its limits.** Subject origin drifts **0 / 16 / 36px** (bare /
flag-or-attachment / both; worst case 36px = 2.25rem) between rows in one list.
The both-glyph lane is **88px**, pinned as a **≥88 floor** in
`TestAppCSSPhoneRowGivesTheSubjectTheWidestLane` (`minSubjectBoth`) so it cannot
regress further — but 88px is **still below the 96px** this ticket called
unreadable, so the floor pins the truth, it does not fix it. Both belong to the
backlog line below, not to this ticket.

**Corrected records.** The `title`-on-touch claim was false and is superseded:
`title` is hover-only, and on touch the sender is recovered by opening the row
(the row link opens the reader, where the full sender shows). The "up to 1rem"
raggedness figure was corrected to **36px (2.25rem)**. The `## Design` bullet
"a row with no glyphs spends nothing on them" keeps its original wording because
the Design section is this ticket's approved contract; the sheet's comments and
the test's doc comment state the 8px of surrounding gaps.

**Gate** (final, in order): `go test -count=1 ./internal/server/` exit **0**;
`gofmt -l .` exit **0** (no files); `CGO_ENABLED=0 go build ./...` exit **0**;
`go vet ./...` exit **0**; `go test -count=1 ./...` exit **0** (incl.
`tests/integration`, 48.5s). Immediately after: `scripts/seed-mail.sh test1` →
"test1: appended 50 fixture messages"; IMAP `SELECT INBOX` → **50** messages.

**Backlog line for a future ticket (not this one):**
> Row glyphs cost the subject its fixed origin at phone width (0 / 16 / 36px
> drift) and the selection column spends 28px on every row. Two levers, either of
> which buys back the space: (a) hide the always-on 28px selection column at phone
> width, which would pay for a fixed glyph lane; (b) move the glyphs to a trailing
> position (after the time lane) so they stop affecting the subject's origin.
