# v1.9 — browser-smoke phase 1 (gates + visual pass)

Run context: dev app on `http://127.0.0.1:8080`, Postgres `127.0.0.1:55432`, fixtures
seeded (`test1`, 50 messages, corpus "Fixture message 000–049"). Chrome for Testing
`chrome-headless-shell` driven through `tools/browser-smoke`. The disproven v1.9
cache-wipe suspicion was not re-investigated.

## 1. Gate results

### 1.1 `cd tools/browser-smoke && go run ./cmd/smoke` — exit status 1

```
CHECK            RESULT  EVIDENCE
LOGIN            PASS    URL /mail; folder list rendered with 5 folder(s)
CSP              PASS    header="default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; worker-src 'self'; manifest-src 'self'; frame-ancestors 'none'"; script-src 'self' present=true; inline script ran=false (typeof __cspRan=undefined)
SANDBOX-IFRAME   PASS    message row 2: sandbox=""; parent contentDocument readable=false (threw=false)
FRAME-REBIND     SKIP    inline iframe height is "" (unset): sandbox="" gives the frame an opaque origin, so message-frame.js fitFrame() cannot read scrollHeight. message row 2: sandbox=""; parent contentDocument readable=false (threw=false)
LONGPOLL         PASS    request http://127.0.0.1:8080/mail/updates?folder=INBOX&page=1 is held open (not finished)
REALTIME-OOB     PASS    appended "spike-realtime-1794918401259088442" to INBOX during the long poll; #message-list showed it=true; unread badge "" -> "" (rows 50)
HISTORY          FAIL    opening a message rendered no message view
SEARCH           FAIL    query "Fixture" matched nothing in the seeded corpus
IMIP             PASS    appended iMIP REQUEST "spike-invite-1794918421043491303"; message view rendered the RSVP banner with an "Accept" control
KEYBOARD         FAIL    Enter opened "Fixture message 049 (multipart-alternative)", not the focused row's "From Dev Fixture: Fixture message 049 (multipart-alternative)"
MESSAGE-ACTIONS  PASS    message row 0: at 1280x900 7 actions painted in one flat row [Reply Reply all Forward Flag Reply Later Set Aside Delete] with no summary; at 390x844 the disclosure starts closed (1 action painted at rest), its summary takes focus, and toggling it reveals all 7 actions; scrollWidth 390 <= clientWidth 390 both before and after the toggle
SW-REGISTERED    PASS    service worker controlling the page: http://127.0.0.1:8080/sw.js (activated)
LOGIN-FAILURE    PASS    rejected login re-rendered #login with #login-error (role="alert") in place: "Incorrect email address or password." (POST /login -> 401)
CSRF-FAILURE     PASS    corrupted token produced a rendered error fragment: "Your session expired. Please try again." (POST /compose/draft -> 403)
FILTERS          PASS    filter editor rendered (raw Sieve textarea present); CRUD SKIP: ManageSieve unreachable ("The filter server could not be reached. Please try again.")
CALENDAR         PASS    agenda rendered (0 day heading(s)); created and deleted one probe event via CalDAV
CALENDAR-VIEWS   PASS    month grid 42 cells ("November 2026"), Next/Prev moved the window, week hour grid 7 columns, day view rendered; clicking 2026-10-26 opened the create form prefilled with that date and exposing the organizer/attendees invite fields
CALENDAR-GRID    PASS    dragged "spike-grid-1794918442995962098" down one hour (start shifted 3600000 ms) and dragged its resize handle down another (end shifted 3600000 ms); two keyboard moves advanced the start 900000 then 900000 ms with focus retained on the block across both swaps; the server-rendered block reflects the persisted times
ALARMS           PASS    settings carries the reminder consent row, reports "Reminders are on." with the button hidden, and loads calendar-alarms.js; the calendar keeps the hidden pending list and has no consent button
CONTACTS         PASS    contacts page rendered: search box and address-book list region present
COMPOSE-UPLOAD   PASS    class timeline (relative to observer install) [+3024ms:true +3237ms:false]
COMPOSE-SEND     PASS    whole-page compose (no #mail-pane=true) sent "spike-compose-send-1794918451152110125": #compose-sent replaced the form, 1 POST to /compose/send, summary "Your message “spike-compose-send-1794918451152110125” to test1@assilvestrar.club was sent.", and "Compose another message" returned the form in place
OFFLINE-PAGE     PASS    offline reload served the cached page (folder list present) and the offline banner is visible (navigator.onLine=false)
```

Exit: `exit status 1` / `EXIT=1`. 3 FAIL (HISTORY, SEARCH, KEYBOARD), 1 SKIP
(FRAME-REBIND), 18 PASS. No re-run was taken: none of the three looks like a
transport flake, and the visual pass below shows two of the three are probe-side.

### 1.2 `cd tools/browser-smoke && go run ./cmd/diag` — exit status 0

```
CHECK             RESULT  EVIDENCE
LOGIN             PASS    URL /mail; folder list rendered
IFRAME-HEIGHT     PASS    visible iframe height 418px (deliberate CSS height, not the default). Content scrollHeight 2176px scrolls within the frame (opaque origin: auto-fit impossible by design). clicked htmx .message-link; frame.clientHeight=418 offsetHeight=420 rect=420 computed="420px" inline="" heightAttr="" sandbox=""; #mail-pane client=744 rect=746; inner[about:srcdoc]: scrollHeight=2176 clientHeight=418 body.scrollHeight=2144
CONSOLE-CRAWL     PASS    crawled 12 authenticated routes; no console errors, failed assets, or CSP violations
MALICIOUS-EMAIL   PASS    open=clicked htmx .message-link; frame=about:srcdoc; example.invalid requests=0 []; parent.__pwned=undefined; frame.__pwned=undefined/undefined; frame img src="/static/blocked.svg" blockedSrc="http://example.invalid/track.gif"; scripts-in-frame=0; banner="blocked: Remote images in this message are blocked.\n\n\nLoad images"; frame CSP meta="default-src 'none'; img-src http://127.0.0.1:8080 data:; style-src 'unsafe-inline'"
NO-JS             PASS    server-rendered flow works: native POST /login -> response-not-emitted-by-CDP (followed by GET /mail) -> GET /mail HTTP 200; followed to http://127.0.0.1:8080/mail and rendered [data-message-row] rows; net=REQ POST http://127.0.0.1:8080/login; REQ GET http://127.0.0.1:8080/mail; RESP 200 http://127.0.0.1:8080/mail
HTMX-SEMANTICS    FAIL    no POST /mail/message/delete observed. open=clicked htmx .message-link inList=true | FLAG: aria-pressed false -> true, POST=1, docNav=0, urlChanged=false | DELETE: POST=0, paneSwappedToList=false, markerGone=true, docNav=0 | fullReload=false
COMPOSE-AUTOSAVE  PASS    POST /compose/draft count=1 (status=200 found=true); first request ~3s after last keystroke (trigger=input delay:3s); draft cleanup=removed 1 draft(s)
KEYBOARD-FULL     PASS    [o] opened message (GET /mail/message x1 into #mail-pane, docNav=0) (shortcuts=[] msgReqs=1 docNav=0) | [r] webmail:shortcut CustomEvent action="reply" (shortcuts=[reply] msgReqs=0 docNav=0) | [d] webmail:shortcut CustomEvent action="delete" (shortcuts=[delete] msgReqs=0 docNav=0) | [f] webmail:shortcut CustomEvent action="forward" (shortcuts=[forward] msgReqs=0 docNav=0) | [s] webmail:shortcut CustomEvent action="flag" (shortcuts=[flag] msgReqs=0 docNav=0) | [?] #keyboard-help dialog toggled (open false -> true -> false)

=== FAIL root-cause hypotheses ===
- HTMX-SEMANTICS: the control's hx-* wiring is missing/mistargeted, or the click caused a full document navigation.
```

Also printed above the table: `(pre-run cleanup removed 0 leftover spike-diag
message(s) from INBOX)`, plus a per-route crawl table (`/mail`, `/mail/messages`,
`/compose` … all `HTTP 200 clean (console=0 failed=0 csp=0)`).

Exit: `EXIT=0` (diag exits 0 even with its one FAIL — it reports, it does not gate).

## 2. Screenshot inventory

Written to `/tmp/v19-shots/` by a throwaway chromedp probe
(`tools/browser-smoke/cmd/v19probe`, deleted after the run; source kept at
`/tmp/v19-shots/v19probe-main.go.txt`). Same login flow as `cmd/shots`
(`/logout` → `/login` → fill `#login` → `#folder-list`), `prefers-color-scheme`
emulated before navigation, `NoSandbox` + `NoFirstRun`, headless shell binary,
full-page capture, plus a structural dump (`scrollWidth`/`innerWidth`, row
count, `mark.search-match` count) per shot.

| File | Surface | Viewport | Theme | Status |
|---|---|---|---|---|
| `list-desktop-dark.png` | INBOX list | 1440×900 | dark | captured (50 rows, scrollWidth 1440 = innerWidth) |
| `list-desktop-light.png` | INBOX list | 1440×900 | light | captured (50 rows, no h-overflow) |
| `list-phone-dark.png` | INBOX list | 390×844 | dark | captured (50 rows, no h-overflow) |
| `reader-desktop-dark.png` | opened message 049 | 1440×900 | dark | captured via keyboard `o` (`/mail/message?…&uid=33903`, `#message-view` present) |
| `reader-desktop-light.png` | opened message 049 | 1440×900 | light | captured |
| `search-desktop-dark.png` | `/mail/search` results for `Fixture` | 1440×900 | dark | captured; 45 result rows visible, `mark.search-match` = **0** |
| `search-phone-dark.png` | — | 390×844 | dark | **not captured**: 2 attempts, `context deadline exceeded` (the probe waits for `a.mail-search-link`, which the phone layout hides behind the `Menu` disclosure) |
| `crop-search-marks.png`, `crop-phone-rows.png` | 2× zooms of the above | — | — | inspection crops |

Notes on coverage: the reader shot is message 049, whose body is one plain line
(`Plain alternative for fixture-049.`) — the seeded corpus contains **no message
with a quoted reply** (corpus cases: multipart-alternative, malformed-base64,
rfc2047-subject, missing-charset, rfc822-attachment, html-only, empty-body), so
ticket 04's quote-depth bars could not be exercised visually. All 50 fixture
messages are **unread** and **unstarred**, so the read-state half of the
two-signal unread treatment and the star slot's filled state are likewise not
observable from these fixtures.

## 3. Per-surface visual verdicts

### 3.1 List — PASS at desktop, FAIL at phone width

Desktop (dark and light): the row is an inline flow with fixed origins as
`parcel-analysis.md` §1 asks — unread dot slot, sender at one x, an attachment
glyph in a reserved slot (amber paperclip, subject does not shift), subject in a
consistent weight, then the muted snippet 13px later with no dash or colon, and
the date right-aligned in its own column; there are no row separators anywhere
(`list-desktop-dark.png`). Both themes read cleanly: dark puts cream subject on
`#23262b`-class surfaces, light puts olive-black on an everforest cream page, and
in both the snippet is one clear tone below the subject — no low-contrast text.

Phone (390×844): every row is `Dev Fixture   Fix…   Oct 6` — the subject is
truncated after three characters while ~55px of empty space sits between the
ellipsis and the right-aligned date, and the snippet never appears
(`list-phone-dark.png`, zoom `crop-phone-rows.png`). That inverts §1.2/§7 item 1
("the subject is the widest thing in the row and is never truncated before the
snippet").

### 3.2 Reader — PASS with a meta-line blemish; quote depth unverified

The message view renders inside `#mail-pane` with a framed panel, subject
heading, a compact action row with leading stroke glyphs (`Reply`, `Reply all`,
`Forward`, `Flag`, `Reply Later`, `Set Aside`, `Delete`), the body, and a
`Next` / `Back to list` row — no clipping, no overlap, and the header block lines
up with the body column at 1440
(`reader-desktop-dark.png`, `reader-desktop-light.png`). The meta line does use an
interpunct between the sender and the date (`From Dev Fixture
<fixture@webmail.test> · 2026-10-06 12:49`), but the two sender actions
(`From this sender`, `Add to contacts`) then run on in the same line with no
separator, and the date is raw ISO rather than a humanised `Oct 6, 12:49`.
Contrast is fine in both themes; the body line is set in the app's monospace face,
which is legible at one line but would be tiring for a long message. Quote-depth
encoding (4px bar + tint + square corners) is not present in this message because
it has no quoted text — unverified, not failed.

### 3.3 Search — rows render, but the v1.9 accent match marks are absent

45 result rows render for `subject=Fixture` with the same row anatomy as the
list, unread dots in accent blue, the attachment glyph slot, `INBOX` as the
folder column, right-aligned dates, and a `Subject: Fixture ×` query chip above
them (`search-desktop-dark.png`). Against ticket 06: no match is coloured — the
zoomed crop shows `Fixture` and `message 047 (html-only)` in one identical ink
(`(211, 198, 170)`), and a pixel scan of the whole result area (x 700–1200,
y 120–1000) finds **0** blue-dominant pixels (b−r>30, b>80), while the same
screenshot's unread dots are blue. So `--accent` resolves correctly and the rows
simply carry no `<mark>` (the per-shot DOM probe also counted
`mark.search-match = 0`). Phone search could not be captured (probe limitation,
see §2), so the narrow-width search layout is unverified.

## 4. Findings

1. **HIGH — list (phone 390px): subject truncated to `Fix…` with dead space
   beside it.** The fixed sender track consumes roughly half the row, so the
   subject collapses to ~3 characters, the ellipsis lands mid-row with ~55px of
   unused width before the date, and the snippet is dropped entirely. Violates
   §1.2 "never truncated unless it must be" / §7 item 1.
   Evidence: `list-phone-dark.png`, `crop-phone-rows.png`.
2. **HIGH — search: v1.9 match colouring is not present in the rendered
   results.** `static/app.css:466` declares `.search-match { color:
   var(--accent) }` and `markMatches`/`markText` exist, but the shipped search
   page renders zero `<mark class="search-match">` elements and zero
   blue-dominant text pixels across 45 rows; matches read as plain subject text.
   Ticket 06's visual acceptance (accent ink, no background) is not met in the
   browser, on `/mail/search?folder=INBOX&subject=Fixture&…`.
   Evidence: `search-desktop-dark.png`, `crop-search-marks.png`.
3. **MEDIUM — smoke `SEARCH` FAIL is probe drift, not a product regression.**
   The gate reports `query "Fixture" matched nothing in the seeded corpus`, yet
   the same query through the same page renders 45 result rows
   (`search-desktop-dark.png`). The check's row-counting selector no longer
   matches ticket 06's search-results markup, so the gate under-reports.
   Evidence: smoke table row `SEARCH`, `search-desktop-dark.png`.
4. **MEDIUM — smoke `HISTORY` FAIL: a click on `.message-link` produced no
   message view.** The probe waited 90s for `#message-view` after clicking the
   first row and timed out twice; the keyboard path (`o`) opened the same
   message immediately (`/mail/message?…&uid=33903`, `#message-view` present),
   and diag's own click on `.message-link` succeeded. So opening by click is
   at best intermittent — worth a bounded look, not a rewrite.
   Evidence: smoke row `HISTORY`; `reader-desktop-dark.png` (keyboard path).
5. **MEDIUM — smoke `KEYBOARD` FAIL: row accessible name lost its sender
   prefix.** `Enter opened "Fixture message 049 (…)", not the focused row's
   "From Dev Fixture: Fixture message 049 (…)"` — the row's announced/accessible
   name no longer carries `From <sender>:`, which is the shape the check pins.
   Most likely ticket 02's row restructure changed the label generation.
   Evidence: smoke row `KEYBOARD`.
6. **MEDIUM — diag `HTMX-SEMANTICS` FAIL: Delete does not POST.**
   `FLAG: aria-pressed false -> true, POST=1` but `DELETE: POST=0,
   paneSwappedToList=false, markerGone=true` — the message-delete control
   removes the marker without issuing `POST /mail/message/delete`. Since
   tickets 02/04 reshaped the row and message action markup, this needs a
   decision on whether it is a v1.9 regression or pre-existing.
   Evidence: diag row `HTMX-SEMANTICS`, `/tmp/diag.log`.
7. **LOW — reader meta line: sender actions are not separated.** `From Dev
   Fixture <fixture@webmail.test> · 2026-10-06 12:49 From this sender Add to
   contacts` — the interpunct joins sender↔date, then the two actions collide
   with no separator; the date is raw ISO rather than `Oct 6, 12:49`
   (ticket 04 item 2 asks for one interpunct-joined meta line).
   Evidence: `reader-desktop-dark.png`, `reader-desktop-light.png`.
8. **INFO — quote-depth encoding unverified.** No seeded message contains a
   quoted reply, so ticket 04's 4px bar + tint + square corners cannot be
   judged from a screenshot. A fixture with a nested `>` quote is needed for the
   visual half of that acceptance.
   Evidence: `reader-desktop-dark.png` (single-line body).
9. **INFO — two-signal unread and the star slot's filled state unverified.**
   All 50 fixture messages are unread and unstarred: every row shows the blue
   dot and the same sender weight, so the *read* state (no dot + muted sender)
   and a filled star cannot be compared. The empty reserved slot is correct (no
   text shifts).
   Evidence: `list-desktop-dark.png`, `list-desktop-light.png`.
10. **INFO — no mode hint bar in the footer.** The footer shows only `Online`;
    ticket 05 is still `**Status:** open` and the working tree carries
    uncommitted mode-bar artifacts (`templates/partials/mode-bar.html`,
    `mode_bar_*_test.go`), so this is expected and out of scope for the v1.9
    visual pass rather than a defect.
    Evidence: `list-desktop-dark.png` footer, `reader-desktop-dark.png` footer.
11. **INFO — `search-phone-dark.png` missing.** Two probe attempts timed out
    because the phone layout hides the nav's search link behind `Menu`; the
    narrow-width search surface therefore has no screenshot in this pass.
    Evidence: `/tmp/phonedark.log`.

Working tree was left as found: the throwaway probe directory was removed after
the run; the only pre-existing modifications are the uncommitted ticket-05
artifacts listed above.
