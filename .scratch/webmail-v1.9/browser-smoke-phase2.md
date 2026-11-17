# v1.9 — browser-smoke phase 2 (final visual pass)

Run context: HEAD `cd9644d`, one dev app on `http://127.0.0.1:8080` (binary
`/tmp/v19d`, not restarted), Postgres `127.0.0.1:55432`, Chrome for Testing
`chrome-headless-shell` via `tools/browser-smoke`. This pass is **visual only** —
the gate was already green in phase 1 / ticket 07, and no gate was re-run here.

Method: three fixture messages were IMAP-APPENDed to test1's INBOX with the
`cmd/smoke` helper's pattern (python3 `imaplib.IMAP4_SSL`, creds via
`/home/claude/webmail-dev/dev.env`), then captured by a throwaway chromedp probe
(`tools/browser-smoke/cmd/v19probe2`, deleted after the run — **its source was
not preserved this round**, unlike phase 1; the recipe is login `/logout` →
`/login` → fill `#login` → `#folder-list`, `emulation.SetEmulatedMedia`
`prefers-color-scheme` set before navigation, `NoSandbox` + `NoFirstRun`,
full-page `FullScreenshot(100)`, plus a per-shot DOM/geometry dump). All fixture
messages were expunged afterwards (`removed 3`); the repo working tree is clean.

## 1. Fixtures

| Subject | What it exercises | Flags |
|---|---|---|
| `V19VISUAL-quote-plain` | top-level paragraph + `>`/`>>` two-level quoted reply, `text/plain` | unread |
| `V19VISUAL-quote-html` | top-level paragraphs + `<blockquote>` nested two deep, `text/html` | unread |
| `V19VISUAL-flagged-read` | read + flagged row treatment | `\Seen \Flagged` |

## 2. Screenshot inventory (`/tmp/v19-shots2/`)

| File | Surface | Viewport | Theme | Status |
|---|---|---|---|---|
| `list-desktop-dark.png` | INBOX page 1, mixed read/unread/flagged | 1440×900 | dark | captured (50 rows, `scrollWidth` 1440 = `innerWidth`) |
| `list-desktop-light.png` | same | 1440×900 | light | captured |
| `list-phone-dark.png` | list | 390×844 | dark | captured (no h-overflow, `scrollWidth` 390) |
| `reader-quote-html-dark.png` | `V19VISUAL-quote-html` open | 1440×900 | dark | captured (`#message-view`, uid 34166) |
| `reader-quote-html-light.png` | same | 1440×900 | light | captured |
| `reader-quote-plain-dark.png` | `V19VISUAL-quote-plain` open | 1440×900 | dark | captured (`<pre>` body — no bars, see §3.4) |
| `search-desktop-dark.png` | `/mail/search?folder=INBOX&subject=Fixture` | 1440×900 | dark | captured; `mark.search-match` = **100** |
| `search-phone-dark.png` | same, navigated directly (no nav link) | 390×844 | dark | captured (phase 1 missed this) |
| `modebar-mail-dark.png` | footer bar on `/mail` | 1440×900 | dark | captured |
| `modebar-read-dark.png` | footer bar on an open message | 1440×900 | dark | captured |
| `modebar-hintclick-dark.png` | `j` hint clicked, then `?` help dialog open | 1440×900 | dark | captured (`helpOpen=true`) |
| `modebar-back-dark.png` | after browser Back from the message | 1440×900 | dark | captured (badge `MAIL`) |
| `diag-rowclick.png`, `diag-phone-rows.png`, `diag-colors-*.png` | diagnostic states for §3.6 / §3.2 | 1440/390 | dark+light | captured |
| `crop-*.png` (8 crops) | 2–4× zooms used for the verdicts below | — | — | inspection crops |

## 3. Per-surface verdicts

### 3.1 List, mixed states — PASS (desktop), two-signal unread confirmed at the computed-style layer

The flagged/read row (`Cid Starred`) shows **no dot, sender at weight 400 in
`rgb(157,169,160)` (muted), amber star in its own slot**; the unread rows around
it show **dot + weight 700 in `rgb(211,198,170)`**, and the subject stays weight
600 in both. Snippet runs on the subject's line in `rgb(157,169,160)` with a gap
only (no dash/colon), date right-aligned (`7m`, `Oct 6`), and there are no row
separators anywhere. Light theme mirrors it (`crop-mixed-rows-light.png`).
Evidence: `crop-mixed-rows-dark.png`, `crop-mixed-rows-light.png`, diag dump
`diag-colors-mail`.

### 3.2 List, phone 390 — PASS on the subject lane (phase-1 finding 1 resolved)

Measured row geometry: `select 21+28 | dot 57+8 | from 73+72 | flag 151+16 |
subject 197+96 | date 297+72` — the subject lane (96px) is now the widest track,
ahead of the 72px sender, and `scrollWidth` = `innerWidth` = 390 (no
overflow). The subject truncates at ~11 characters (`Fixture me…`) with the date
immediately after it — **the ~55px dead space and the three-character truncation
from phase 1 are gone**. The snippet is not visible at this width (the subject
owns the shared lane), which matches the CSS comment at `static/app.css:1904`.
Evidence: `list-phone-dark.png`, `crop-phone-rows.png`, `diag-phone-rows`.

### 3.3 Search — PASS; ticket 06's accent marks now render (phase-1 finding 2 resolved)

100 `<mark class="search-match">` elements on the results page, and the computed
style is the accent with **no background**: dark `color: rgb(127,187,179)` on
`rgb(35,42,46)`, light `color: rgb(17,119,166)` on `rgb(244,240,217)`
(`mark bg: rgba(0,0,0,0)` in both). Pixel scan of the result area finds the teal
ink, so the phase-1 "0 blue pixels" result is gone. Phone search renders at 390
with the folder column added to the row (`search-results .message-row` tracks),
no horizontal overflow, and no clipped chip (`Subject: Fixture ×` wraps above the
rows).
Evidence: `search-desktop-dark.png`, `search-phone-dark.png`,
`diag-colors-search`, `diag-colors-search-light`.

### 3.4 Reader, nested quotes — PASS on the ramp, one theme caveat

Both levels render as asked in both themes: 4px bar in the level hue
(level 1 blue/teal, level 2 green), 10% tint of the same hue, **square corners**,
16px-per-level indent, and the deeper level's ink one step dimmer; the
attribution/tail paragraphs keep the message's own ink. Level 3+ was not
exercised (fixture has two levels). Ticket 04 item 2 also verifies: the meta line
now reads `From Html Quote <html@v19visual.example> · From this sender · Add to
contacts` — interpunct-separated, phase-1 finding 7 resolved.
**Caveat:** the message frame paints its own white background in *both* themes,
so in dark mode the reader is a white island inside the dark app; text contrast
inside it is fine (dark ink on white), but the frame does not follow the app
theme. The plain-text fixture renders in a `<pre>`, so `>` quotes get no bars
there by design (the ramp lives in `internal/sanitize/message.css`, the frame
document only).
Evidence: `reader-quote-html-dark.png`, `reader-quote-html-light.png`,
`reader-quote-plain-dark.png`.

### 3.5 Mode bar — PASS (badge, hints, hint action, history restore)

Mail page: solid accent badge `MAIL` flush in the corner (square outer corners),
six hint pairs (`j next message` … `/ filter`), right-aligned `? shortcuts`; key
glyphs in accent monospace, labels muted, no keycap boxes, no truncation, 44px
band. Contrast checked from computed styles: label `rgb(157,169,160)` on
`rgb(45,53,59)` (≈5.0:1) and badge `rgb(35,42,46)` on `rgb(127,187,179)` — both
AA for their size. Open message: badge `READ` with the four read-mode pairs
(`r reply f forward s flag d delete`). Clicking the `j` hint moved the selection
from row −1 to row 0 — the button presses the same key rather than reimplementing
it — and `?` opened the `Keyboard shortcuts` dialog. **Ticket 05's deferred P2 is
fixed:** opening a row gives badge `READ`, browser Back returns to `/mail` with
50 rows and the badge back to `MAIL`. At 390×844 the bar is deliberately
`display: none` (`static/app.css:2771`, "no keyboard to describe on a phone") —
verified intended, not a regression.
Evidence: `crop-modebar-mail-2x.png`, `modebar-read-dark.png`,
`crop-hintclick-top.png`, `modebar-back-dark.png`.

### 3.6 Reader open path — synthetic mouse click does not open the message

`document.elementFromPoint` at the link rect's centre returns `A.message-link`
itself (rect 689,190 183×19 → centre 781,200, `href` and `hx-get` both
`/mail/message?…uid=34167`), yet a CDP synthetic click there leaves
`#message-view` absent and the URL at `/mail` after 4s. The element's own
`.click()` opens it immediately, and the keyboard path opens it, so this is the
same shape as phase-1 finding 4 (`HISTORY` FAIL) — it is **not** a phase-1 probe
artifact, and ticket 07 changed the smoke's click point rather than the product.
Evidence: `diag-rowclick.png` (dump above).

## 4. Findings

1. **MEDIUM — a synthetic mouse click on a row link still does not open the
   message.** Hit test lands on the link, `href`/`hx-get` present, no view after
   4s, URL unchanged; JS `click()` and the keyboard both work. Reproduced twice
   in this pass (`modebar-read-dark`, `modebar-back-dark` both timed out on
   `chromedp.Click` and had to fall back to an in-page click) and once in phase 1.
   Root cause unknown — likely a pointer-driven re-render between mousedown and
   mouseup. If a real pointer behaves the same, clicking a row is broken; if not,
   the smoke's own click is. Needs a decision, not a rewrite.
   Evidence: `diag-rowclick` dump, phase-1 `browser-smoke-phase1.md` §4.4.
2. **MEDIUM (design gap, not a regression) — the HTML message frame does not
   follow the theme.** In dark mode the reader shows a white body panel inside the
   dark app; both quote levels are legible on it, but the surface break is
   jarring and the quote tints are computed against white. `message.css` styles
   chrome only, so this is a gap between ADR-0018's reader and the frame's own
   background, not a v1.9 ticket miss.
   Evidence: `reader-quote-html-dark.png` vs `reader-quote-html-light.png`.
3. **LOW — list snippets appear only for messages whose body has been fetched.**
   A message appended and never opened renders subject-only (`1m`, no snippet);
   after opening it the snippet appears on the same row (`crop-mixed-rows-dark.png`
   vs `list-desktop-dark.png` from the earlier capture). This is ticket 03's
   stated design ("written when a message body is already fetched"), but the
   first-run list therefore reads as snippet-less for the whole corpus.
   Evidence: the two captures of the same rows 7 minutes apart.
4. **LOW — search results at 390px keep four content columns.** `INBOX` (folder),
   `Oct 6`, sender and subject share 356px, so the subject truncates at ~11
   characters (`Fixture mess…`) even though the subject lane is the widest. No
   overflow or clipping; flagging only because the ticket set did not size this
   surface at 390.
   Evidence: `search-phone-dark.png`.
5. **INFO — reader meta line dropped the date for all three fixtures.** The rows
   showed relative times (`7m`), the message header showed `From … · From this
   sender · Add to contacts` with no date. Almost certainly the fixture's own
   `Date:` header (`imaplib.Time2Internaldate`, i.e. `17-Nov-2026 15:14:00
   +0000`, not RFC 5322) failing the app's parse — **unverified**, so not counted
   as a product finding. Re-run with an RFC 5322 `Date:` to close it.
6. **INFO — probe source not archived this round.** `cmd/v19probe2` was deleted
   after the run without copying `main.go` to `/tmp`, unlike phase 1. The
   captures and the diagnostics quoted above are the evidence; the harness is
   reproducible from `cmd/smoke` + `cmd/shots`.

## 5. Phase-1 finding status after this pass

| Phase-1 finding | Status now |
|---|---|
| 1 HIGH phone subject truncated with dead space | **resolved** (§3.2: subject lane 96px > sender 72px, no dead space) |
| 2 HIGH search marks absent | **resolved** (§3.3: 100 marks, accent ink, no background) |
| 3 MEDIUM smoke `SEARCH` probe drift | not re-checked (no gate run this pass) |
| 4 MEDIUM smoke `HISTORY` click opens nothing | **reproduced outside the smoke** (§3.6 / finding 1) |
| 5 MEDIUM `KEYBOARD` accessible name lost `From …:` | not re-checked by the gate; the row's accessible name still carries it (`message-subject` cell text was `From Cid Starred: V19VIS…` in the geometry dump) |
| 6 MEDIUM diag `HTMX-SEMANTICS` delete makes no POST | not re-checked (visual pass only) |
| 7 LOW reader meta line unseparated / raw ISO date | **resolved** (interpuncts present; date absent for fixtures, finding 5) |
| 8 INFO quote depth unverified | **verified** (§3.4, both themes, two levels) |
| 9 INFO two-signal unread / star slot unverified | **verified** (§3.1, computed styles + crops) |
| 10 INFO no mode hint bar | **verified** (§3.5, MAIL/READ, hint click, help dialog, Back restore) |
| 11 INFO phone search missing | **captured** (§3.3) |

## 6. Unverified

- Quote level 3+ (the ramp's third band) — fixture had two levels.
- Whether a *real* pointer click opens a row (§3.6 is a CDP synthetic click).
- The reader date field, pending an RFC 5322 `Date:` fixture (finding 5).
- Any behaviour at widths between 390 and 1440 (the mode bar's 48rem cut and the
  phone grid's breakpoints were not sampled in between).
