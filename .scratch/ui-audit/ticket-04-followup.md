# Ticket 04 — follow-up pass on the two reviews (worker)

## Reply (≤18 lines)

- **P1 rotation trap (A/F1)** → `static/nav.js`: `adjust()` split into `shape()` + `narrow.addEventListener("change", shape)`; above the breakpoint it opens and drops `data-open-by-user`, below it collapses unless `data-filter-active`/user-opened. Pinned by `TestNavScriptFollowsTheBreakpointWhenTheWindowChanges`.
- **Rotation caveat: the rotate itself was NOT exercised in a browser** — the harness cannot resize a live page; verified structurally only.
- **P1 `.quota-bar { width: 100% }` (B)** → `static/app.css` phone query: `.folder-quota .quota-bar { flex: 0 1 auto; width: auto; min-width: 0 }` + `.folder-quota { max-width: 100% }`; base rule keeps `width: 100%`. Pinned by `TestAppCSSPhoneSizesTheQuotaBarFromTheRow`. **Quota-present render: NOT MEASURABLE** (no `QUOTA` advertised; no screenshot faked).
- **P2 `.search-filters` dead (A/F2)** → removed from the query and the `matches` list; header comment names only the quick filter; ticket paragraph corrected. Pinned by `TestNavScriptManagesOnlyTheQuickFilter`. `.search-more` deliberately untouched.
- **P2 load shift (A/F3)** → recorded in the ticket, not mitigated: ~107px on every phone load (307 open → 200 closed); no-JS direction left as is.
- **P2 settle re-centring (A/F4)** → centring moved off the shape path, gated on `detail.newContent` containing `#folder-list`. Pinned by `TestNavScriptCentresTheFolderStripOnlyWhenASwapReplacedIt`.
- **P2 wording (B)** → the `~105px` claim corrected in `app.css`, `mail.html` and the test's doc comment to the measured 200 vs 307 delta (~107px).
- **390 re-measured:** chrome 200px (row-1 ink 216–229), **13 rows** fully inside the 811px footer fold (14th clipped 5px). Unchanged from the pre-review pass.
- **820×1180:** summary hidden, caption + field + three chips visible, no click. **1440×900:** same, no summary row. Both from `/tmp/t04-fix3/mail-*` (8 images, 0 failed, no horizontal overflow).
- **Captures ran against a tree build on :8082, not :8080** — the :8080 process embeds a stale asset set (its 390 render still shows pre-ticket 295px chrome); :8080 untouched.
- **Gate:** `go test -count=1 ./internal/server/` 0 · `gofmt -l .` 0 · `CGO_ENABLED=0 go build ./...` 0 · `go vet ./...` 0 · `go test -count=1 ./...` 0 (30 packages, integration green). Post-seed IMAP **MESSAGES 50**.
- **Incident, recorded:** a stray `shots sent-view probe` copy left by an accidental full `shots` run against :8080 made `TestFixtureCorpusSeedAndReset` fail once; expunged, gate re-run green.
- **NOT MEASURED:** quota-available layout, browser rotation, any click/folder-switch/refinement path, bulk-action bar (still unbracketed).

---

## What was changed and why

### 1. P1 — rotation trap (review A, F1)

`static/nav.js` collapsed `.list-filters` at load and on `htmx:after:settle` only,
with no `matchMedia` change listener. A phone loaded in portrait had the block
script-closed; rotating past the 768px breakpoint left it closed while
`.list-filters > summary` is `display: none` there, i.e. the quick-filter surface
unreachable until a header-replacing swap or a reload.

- `adjust()` → `shape()`: one function that renders the shape the *current* width
  asks for. Narrow: `collapse()` (unchanged semantics — `data-open-by-user` and
  `data-filter-active` still win). Wide: `delete details.dataset.openByUser;
  details.open = true`, which cannot fight a user because above the breakpoint
  there is no summary to click.
- `var narrow = window.matchMedia(NARROW); narrow.addEventListener("change",
  shape);` — the same query string the stylesheet uses, held once.
- The `toggle` listener now only records an opening while `narrow.matches`, so the
  programmatic wide-width open cannot read back as user intent on the next
  rotation.

Red first: `TestNavScriptFollowsTheBreakpointWhenTheWindowChanges` failed against
the pre-fix file with `missing "addEventListener(\"change\""` and
`missing "details.open = true"`.

### 2. P1 — `.quota-bar { width: 100% }` against the row layout (review B)

Ticket 04 made `.folder-quota` a content-sized `flex: 0 0 auto` row segment, so
the stack rule's percentage resolved against the very box the meter's width
decides. The stack keeps `width: 100%` (it fills the sidebar column); the phone
query states the row geometry:

```css
  .folder-quota { max-width: 100%; /* … */ }
  .folder-quota .quota-bar { flex: 0 1 auto; width: auto; min-width: 0; }
```

`max-width: 100%` resolves against `.folder-pane`'s definite content box (no
cycle) and bounds the segment; `min-width: 0` plus `flex-shrink: 1` lets the
meter give way instead of pushing the strip or the panel. The reviewer's
suggested `flex: 0 1 8rem` basis was **not** used: the phone query takes no new
raw rem (the ticket's own rule), and `width: auto` removes the cycle without one.

Red first: `TestAppCSSPhoneSizesTheQuotaBarFromTheRow` failed with
`the 48rem query has no ".folder-quota .quota-bar" rule`.

**Quota-present render: NOT MEASURABLE.** The reference server advertises no
`QUOTA`, so `.folder-quota` renders "Quota unavailable" and no `<progress>`
element exists on any capture. The geometry is pinned structurally instead
(stack `100%` asserted, phone `width: auto`/no `100%` asserted, segment bounded
by the pane). No screenshot was fabricated.

### 3. P2 — `.search-filters` dead code and false precedent (review A, F2)

Repo-wide there is no template with `class="search-filters"`; the only other
reference is the assertion that bans it
(`messages_filter_internal_test.go:314`). Removed from the `querySelector` and
from the `toggle` listener's `matches` list; the file header comment now names
the quick filter alone. The search page's disclosure is `.search-more`, and
nav.js does not manage it (asserted, so nobody re-adopts it as precedent).

Red first: `TestNavScriptManagesOnlyTheQuickFilter` failed with
`manages "search-filters"`.

`ticket-04-pass.md` (the previous pass's artifact) still cites the retired class;
it is outside this pass's edit boundary.

### 4. P2 — phone load shift (review A, F3)

Recorded in the ticket's follow-up comment, not mitigated: `nav.js` is `<head>` +
`defer`, so first paint shows the open block (307px chrome) and the script
collapses it to 200px — **~107px of layout shift on every phone load**. The
mechanism is the sheet's pre-existing load-time collapse; inverting the no-JS
direction was rejected because Angle A judged the current direction harmless and
the inversion would trade an honest shift for a phone that never gets the
reclaimed fold.

### 5. P2 — settle-hook strip re-centring (review A, F4)

`scrollIntoView` no longer rides on every settle. `centerSelectedFolder()` is
called once at load and, on settle, only when `event.detail.newContent` contains
`#folder-list` (`ui.js:151`'s pattern) — i.e. the folder switch that replaced the
strip, not a quick-filter refinement, which settles `#message-list` alone.

Red-then-green: the new assertion
`TestNavScriptCentresTheFolderStripOnlyWhenASwapReplacedIt` fails against
`HEAD:static/nav.js` (`missing "newContent"`, `missing "#folder-list"`) and
passes against the fixed file — the probe was run by temporarily restoring the
HEAD file and restoring the fixed one afterwards.

### 6. P2 — comment/geometry wording (review B)

The `~105px` claim was stated as what the summary reclaims; no rule produces
105px. All three sites (`static/app.css`, `templates/partials/mail.html`, the doc
comment of `TestAppCSSPhoneCollapsesTheFilterCriteria`) now state the measured
delta: opening the disclosure costs ~107px (200px closed against 307px open at
390×844).

## Re-measurement

Seeded first (`scripts/seed-mail.sh test1`, IMAP `MESSAGES` non-zero — verified by
IMAP, never by `curl /mail`). Captures: `/tmp/shots-bin -base
http://127.0.0.1:8082 -pages mail -out /tmp/t04-fix3`, output redirected.

The `:8080` process (`/tmp/v19d`) embeds a stale asset set — its 390 render still
shows the pre-ticket 295px chrome — so the captures were taken from a binary
built from this tree (`CGO_ENABLED=0 go build -o /tmp/webmail-8082 ./cmd/webmail`)
served on **port 8082**. `:8080` was never touched.

| image | measured |
| --- | --- |
| `/tmp/t04-fix3/mail-390x844-light.png` | chrome above row 1 **200px** (sender ink 216–229; bands 9–52 title card, 67–95 folder strip, 136–146 summary label, 177–190 count line); **13 rows fully inside the 811px footer-bounded fold** (row 14 box top 772, bottom 816, clipped 5px); 14 fit the raw 844 fold |
| `/tmp/t04-fix3/mail-390x844-dark.png` | identical |
| `/tmp/t04-fix3/mail-820x1180-light.png` | above the 768px breakpoint: **summary hidden, caption + field + three chips visible, no click** |
| `/tmp/t04-fix3/mail-1440x900-light.png` | caption + field + three chips visible, **no summary row, no click** |

Scanlines were computed with PIL, per-row background-differenced (mode colour per
scanline, x 24–366 at 390, tolerance 12 per channel). Capture log: `captured 8
images, 0 failed`, `no horizontal overflow` on all eight (390, 820, 1440, 3072).

## Gate (in the required order)

1. `go test -count=1 ./internal/server/` — **exit 0**.
2. `gofmt -l .` — **exit 0** (no output); `CGO_ENABLED=0 go build ./...` — **exit
   0**; `go vet ./...` — **exit 0**; `go test -count=1 ./...` — **exit 0**, 30
   packages ok, `tests/integration` included.
3. Immediately after: `scripts/seed-mail.sh test1` appended 50; IMAP `MESSAGES
   50`.

`tests/integration` verbose re-run: `TestDevEnvironmentSMTP` PASS (test1/2/3),
`TestSendRoundTrip` PASS, `TestComposeSendCopiesToSentFolder` PASS — no SKIP.

## Incident, recorded

The first `go test ./...` of this pass failed `TestFixtureCorpusSeedAndReset`
("INBOX has 1 messages after reset, want 0"): an accidental full `/tmp/shots-bin`
run against `:8080` had left a `shots sent-view probe` copy in `test1`'s INBOX,
which survived the reset. The message was expunged, and the whole gate was re-run
in the required order and is green.

## Constraints checked

- `z-index` values still exactly 10 / 2 / 5 / 100 (4 total); no `box-shadow`,
  `transition`, `@keyframes`, `backdrop-filter` or `!important` in `app.css`.
- One `(max-width: 48rem)` family (8 occurrences, unchanged); no new media query.
- No new raw rem in the diff (the only `48rem` hit is prose).
- Tickets 01–03 untouched: the diff contains no `.panel`, `.field`,
  `--text-title`, page-column, footer or `#main` rule.
- `**Status:**` left `open`. No commit, push, tag or stash; nothing staged.

## Not measured / not claimed

- The rotation transition itself (harness cannot resize a live page).
- The quota-*available* layout (no `QUOTA` on the reference server).
- Any click, folder-switch or refinement path — the settle gate is asserted from
  source shape only.
- The bulk-action bar (still not baselined).
