# Phone row geometry — the selection column, resolved

Backlog item 5 (`.scratch/webmail-v1.10/backlog.md` §5), lever (a): hide the
selection column below `48rem` and give the width to the subject. Lever (b) — the
glyph cell's 0/16/36px subject-origin drift — is **not** touched and stays open.

Status: implemented, measured, reviewed by the gate. One commit.

## The change

`static/app.css`, inside the sheet's existing `@media (max-width: 48rem)` mail
block — the eighth and only breakpoint family; no new query, and the sheet's
invariants are intact (8 `48rem` blocks, four `z-index` values 2/5/10/100, no
`filter:`, `box-shadow`, `transition`, `@keyframes` or `!important`):

1. `.message-rows[data-bulk] .message-row` at ≤48rem now states the same five
   tracks as the plain rule — `1rem minmax(0, 5.5rem) auto minmax(0, 1fr) 4.5rem`,
   areas `"dot from glyphs subject time"`. The rule is kept rather than deleted
   because the wide grid's `[data-bulk]` rule is more specific than
   `.message-row` and would otherwise win inside the query.
2. `.message-row .message-select` at ≤48rem takes `display: none`.

No template change. Removing a column is not removing a control: `display: none`
takes the checkbox out of the tab order and the accessibility tree, verified by
keyboard below. The trade — a phone has no way to select a row — is stated in one
sentence in `DESIGN.md`'s "Selection checkbox and action bar" bullet.

## Method

- **Before** = `/tmp/v110row-before`, built from this tree with `static/app.css`
  restored to its committed state; **after** = `/tmp/v110row`, built from this
  tree (`CGO_ENABLED=0 go build -o … ./cmd/webmail`). Both served on `:8082` with
  `WEBMAIL_CONFIG=/tmp/v110row.toml` (a copy of `config.example.toml` with
  `listen_addr = ":8082"`). The `:8080` dev server was never touched.
- **Numbers** = `getBoundingClientRect()` in `chrome-headless-shell` (Chrome for
  Testing, `--headless` off, `NoSandbox`+`DisableGPU`) through a throwaway
  chromedp probe in the `tools/browser-smoke` module, built once to
  `/tmp/rowprobe-bin` (`go build`, never `go run`) and deleted before the commit.
  Subject lane = `.message-subject` rect **width**; subject origin = its
  **left**; content box = `.message-row` rect width minus its computed
  `padding-left/right`; pitch = difference of consecutive `.message-row` tops;
  overflow = `document.documentElement.scrollWidth` vs `window.innerWidth`, plus
  `row.scrollWidth` vs `row.clientWidth`.
- Viewports: **390×844**, **768×900** (the breakpoint exactly), **1440×900**.
  Light scheme; the change is geometry only.
- The fixture has **no row carrying both glyphs** (the `rfc822-attachment` corpus
  case does not register as an attachment; ticket 05 pass 1 recorded the same), so
  the both-glyph case is measured by putting the second glyph
  (`.message-glyph-attachment`) into a flagged row's existing glyph cell and
  re-reading the same rects. The sheet's resolved layout is what the product would
  resolve for such a message; the row was flagged over IMAP for the measurement
  and unflagged afterwards.
- PNGs: `/tmp/shots-bin -base http://127.0.0.1:8082 -out /tmp/row-shots -pages
  mail` (one page, eight images, all "no horizontal overflow"), and the same run
  against the before binary into `/tmp/row-shots-before`, diffed with PIL.

## Measured (before → after)

Subject lane is the `.message-subject` track width; content box is the row's
inner width; every figure is px as read from the rects, nothing rounded.

| viewport | subject lane, no glyph | subject lane, both glyphs | row pitch | content box | overflow |
| --- | --- | --- | --- | --- | --- |
| 390×844 | 124 → **156** (×169→×137) | 88 → **120** (×205→×173) | 44 → 44 | 348 → 348 | none → none |
| 768×900 | 502 → **534** (×169→×137) | 466 → **498** (both injected; ×205→×173) | 44 → 44 | 726 → 726 | none → none |
| 1440×900 | 590 → 590 (×689→×689) | 590 → 590 (×689→×689) | 44 → 44 | 1026 → 1026 | none → none |

Single-glyph (flag only), 390: 108 → **140** (origin ×185→×153). Time lane
unchanged everywhere (72px at phone, 80px at 1440; left edge ×297 / ×1287,
identical before and after) — no reflow, no pushed timestamp. Row height 44px and
pitch 44px unchanged at all three widths; the preview snippet stays in the same
cell as the subject, so it rides with the lane.

PNG corroboration: row hairlines at y268, 312, 356, 400… (`mail-390x844-light.png`)
— 44px pitch. **Desktop: 0 differing pixels** in the row region (y205–2395, full
width) at 1440×900 against the before binary, in **both** themes.

## Budget reconciliation

Before, the rendered row was the `[data-bulk]` one — six tracks, five 4px gaps:

```
348 = 28 (select) + 4 + 16 (dot) + 4 + 88 (sender) + 4 + 0 (glyph cell) + 4
      + 124 (subject) + 4 + 72 (time)          => 124 ✓ (measured 124)
```

After, five tracks, four gaps:

```
348 = 16 (dot) + 4 + 88 (sender) + 4 + 0 (glyph cell) + 4 + 156 (subject) + 4
      + 72 (time)                              => 156 ✓ (measured 156)
with both glyphs the cell is 2×16 + 4 = 36:    => 120 ✓ (measured 120)
```

**The lane gains 32px, not 28.** The ticket's expected 152/116 counted the
1.75rem track alone; removing a track also removes one `4px` gap, so the row gives
back 28 + 4. Both measured numbers (156/120) are that arithmetic, and no
neighbouring track was adjusted to make a number work: the sender stays
`minmax(0, 5.5rem)` = 88, the time stays `4.5rem` = 72, the dot stays `1rem`.
768 is the same arithmetic with a 726px content box (534 / 498; the both-glyph
figure is 534 − 36 = 498).

## The drift, re-measured (not fixed)

Subject origin at 390px, `.message-subject` left: **137** bare, **153** flag only,
**173** flag and attachment → **0 / 16 / 36px**, exactly as before the change
(it was 169 / 185 / 205). At 768: 137 / 153 → 0 / 16. At 1440: 689 / 689 → the wide
grid's reserved glyph slots still hold the origin fixed. Lever (b) remains the
open half of backlog item 5.

## The hidden control leaves the tab order

At 390px, `getComputedStyle(.message-select).display` = `none`, its rect width = 0,
the checkbox's `getClientRects().length` = 0 and `offsetParent === null`. Keyboard
check: focus the first row's `.message-link`, then Tab 12 times — every landing is
`{"tag":"A","cls":"message-link","rendered":true}`; focus never enters the
checkbox, and cannot: an unrendered element is not a tab stop. (Its `tabIndex`
property still reads 0 in the DOM, which is why the render-state checks, not
`tabIndex`, are the evidence.)

## Tests

- New `TestAppCSSPhoneRowSpendsNoTrackOnSelection`
  (`internal/server/messages_row_phone_css_test.go`, `server_test` package,
  `cssRuleInMedia`/`cssRule`/`cssValue`/`gridTracks` helpers): at ≤48rem both
  `.message-row` and `.message-rows[data-bulk] .message-row` state the five
  bulk-free tracks and name no `select` area; `.message-row .message-select`
  declares `display: none`; and the companion desktop assertions — the wide bulk
  row still opens with `1.75rem`, still names `select`, and the base cell declares
  no `display`. The desktop assertions were written first and pass unchanged
  before the change; the phone ones failed.
- **Red** (`go test -count=1 -run TestAppCSSPhoneRowSpendsNoTrackOnSelection
  ./internal/server/`, exit 1, before the CSS edit):
  ```
  .message-rows[data-bulk] .message-row tracks at ≤48rem = "1.75rem 1rem minmax(0, 5.5rem) auto minmax(0, 1fr) 4.5rem", want "1rem minmax(0, 5.5rem) auto minmax(0, 1fr) 4.5rem"
  .message-rows[data-bulk] .message-row at ≤48rem still names a select area: "\"select dot from glyphs subject time\";"
  app.css has no "@media (max-width: 48rem) {" block declaring ".message-row .message-select"
  ```
  **Green** after the CSS edit: `ok … internal/server 0.010s`.
- Co-edited, with reasons: `TestAppCSSPhoneRowGivesTheSubjectTheWidestLane` (the
  bulk row's pinned track list and its floors: `minSubject` 120→150,
  `minSubjectBoth` 88→116, both met at 156/120); the `reasonRowTrack` inventory in
  `page_shell_css_test.go` (the frozen literal for the bulk row's phone track list
  changed with the sheet); and `TestAppCSSSelectionCellIsVisibleAndNarrow`'s doc
  comment (it now names the phone override, so "always visible" is not read as
  every width).

## Gate

- `go test -count=1 ./internal/server/` → **exit 0** (`ok … 4.9s`).
- `gofmt -l .` → **exit 0**, no files.
- `go vet ./...` → **exit 0**.
- `CGO_ENABLED=0 go build ./...` → **exit 0**.
- The root `go test ./...` was **not** run: it is no longer required to re-seed
  the capture fixture (`2c24e57` isolates it in its own folder), but the ticket's
  ask was `internal/server`; the INBOX was checked over IMAP after every
  measurement pass instead — `SELECT INBOX` → **50** messages, no `\Flagged` left
  behind.

## Residual risks

- **The both-glyph row is measured, not rendered by the fixture.** Two `1rem`
  glyphs plus the `4px` between them come out of the subject lane; the second
  glyph was injected into a flagged row. A future fixture with a real attachment
  would confirm it end to end.
- **Bulk selection is gone at phone width** — the accepted trade, recorded in
  `DESIGN.md`. A hardware keyboard attached to a ≤48rem window still toggles the
  (unrendered) box through `x` / `static/selection.js`, because that path clicks
  the input programmatically; nothing visual breaks, and the docked bar then
  appears. Not asserted anywhere.
- **The drift is untouched** (0/16/36px at 390), so a mixed list still starts its
  subject at three different x positions; 156px of lane with three origins is
  better than 124 with three, not the end state.
- The selection column's 28px is now spent on the subject only below `48rem`;
  between `48rem` and the desktop grid's comfortable width the wide row still
  carries it, by design.
