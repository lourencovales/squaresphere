# Phase 0 visual baseline

Captured 2026-11-18 from the current tree (HEAD `50f6856`, worktree clean) with
`tools/browser-smoke` `cmd/shots`. **48 images: 8 pages x 3 viewports x 2 themes.**
The ninth page, `compose-reply` (the only way this tool reaches the reader view),
failed to capture in every run — see [Compose-reply failure](#compose-reply-reader-capture-failed-48-of-the-expected-54).
So this set is 48 of the 54 files the baseline was meant to hold.

**Server.** Built from this tree: `cd /home/claude/webmail && CGO_ENABLED=0 go build -o /tmp/webmail-shots ./cmd/webmail`
(built 19:15, `-version` reports `dev`), started on `127.0.0.1:8081` (pid 149095) with
`WEBMAIL_CONFIG=/tmp/webmail-smoke.toml`, `WEBMAIL_SERVER_LISTEN_ADDR=127.0.0.1:8081`,
`WEBMAIL_SERVER_BASE_URL=http://127.0.0.1:8081`, credentials/DSN from
`/home/claude/webmail-dev/dev.env`, and `WEBMAIL_SESSION_ENCRYPTION_KEY` inherited
from the running dev server so the session rows stay readable. `cmd/shots` accepts
`-base`, so the pre-existing dev server on `:8080` (pid 127071, `/tmp/v19d`) was
never stopped; it still answers 200 at `/login`, as does `:8081`.

**Method.** `go run ./cmd/shots -base http://127.0.0.1:8081 -out . -pages login,mail,search,compose,calendar,settings,contacts,filters`
run from `tools/browser-smoke`. Each image is a full-page screenshot
(`FullScreenshot`) in one fresh browser context per (viewport, scheme) pass, with
`prefers-color-scheme` emulated before first navigation. Frame widths are the three
the v1.7 grammar acceptance names — 1440x900, 390x844, 3072x1728. The tool also always
captures an 820x1180 "band" width; those 16 files were deleted from this set.
`index.md` is the tool's own untouched output and still lists those deleted files.

**Rendered size** below is the PNG's actual pixel size; pages longer than the viewport
are captured full-height, so rows taller than the nominal viewport are normal.

| page | viewport | theme | file | bytes | rendered size (px) |
| --- | --- | --- | --- | ---: | --- |
| login | desktop 1440x900 | light | `login-1440x900-light.png` | 15661 | 1440x900 |
| login | desktop 1440x900 | dark | `login-1440x900-dark.png` | 15630 | 1440x900 |
| login | phone 390x844 | light | `login-390x844-light.png` | 12146 | 390x844 |
| login | phone 390x844 | dark | `login-390x844-dark.png` | 12129 | 390x844 |
| login | 4k 3072x1728 | light | `login-3072x1728-light.png` | 29339 | 3072x1728 |
| login | 4k 3072x1728 | dark | `login-3072x1728-dark.png` | 29317 | 3072x1728 |
| mail | desktop 1440x900 | light | `mail-1440x900-light.png` | 375022 | 1440x2477 |
| mail | desktop 1440x900 | dark | `mail-1440x900-dark.png` | 375540 | 1440x2477 |
| mail | phone 390x844 | light | `mail-390x844-light.png` | 178232 | 390x2546 |
| mail | phone 390x844 | dark | `mail-390x844-dark.png` | 179039 | 390x2546 |
| mail | 4k 3072x1728 | light | `mail-3072x1728-light.png` | 404768 | 3072x2477 |
| mail | 4k 3072x1728 | dark | `mail-3072x1728-dark.png` | 404525 | 3072x2477 |
| search | desktop 1440x900 | light | `search-1440x900-light.png` | 32138 | 1440x900 |
| search | desktop 1440x900 | dark | `search-1440x900-dark.png` | 31819 | 1440x900 |
| search | phone 390x844 | light | `search-390x844-light.png` | 22613 | 390x844 |
| search | phone 390x844 | dark | `search-390x844-dark.png` | 22439 | 390x844 |
| search | 4k 3072x1728 | light | `search-3072x1728-light.png` | 46220 | 3072x1728 |
| search | 4k 3072x1728 | dark | `search-3072x1728-dark.png` | 45846 | 3072x1728 |
| compose | desktop 1440x900 | light | `compose-1440x900-light.png` | 34065 | 1440x994 |
| compose | desktop 1440x900 | dark | `compose-1440x900-dark.png` | 34928 | 1440x994 |
| compose | phone 390x844 | light | `compose-390x844-light.png` | 27326 | 390x1082 |
| compose | phone 390x844 | dark | `compose-390x844-dark.png` | 28243 | 390x1082 |
| compose | 4k 3072x1728 | light | `compose-3072x1728-light.png` | 47578 | 3072x1728 |
| compose | 4k 3072x1728 | dark | `compose-3072x1728-dark.png` | 48472 | 3072x1728 |
| calendar | desktop 1440x900 | light | `calendar-1440x900-light.png` | 345274 | 1440x2591 |
| calendar | desktop 1440x900 | dark | `calendar-1440x900-dark.png` | 347283 | 1440x2591 |
| calendar | phone 390x844 | light | `calendar-390x844-light.png` | 227388 | 390x3512 |
| calendar | phone 390x844 | dark | `calendar-390x844-dark.png` | 243348 | 390x3512 |
| calendar | 4k 3072x1728 | light | `calendar-3072x1728-light.png` | 369984 | 3072x2591 |
| calendar | 4k 3072x1728 | dark | `calendar-3072x1728-dark.png` | 371758 | 3072x2591 |
| settings | desktop 1440x900 | light | `settings-1440x900-light.png` | 84982 | 1440x1066 |
| settings | desktop 1440x900 | dark | `settings-1440x900-dark.png` | 85609 | 1440x1066 |
| settings | phone 390x844 | light | `settings-390x844-light.png` | 76292 | 390x1621 |
| settings | phone 390x844 | dark | `settings-390x844-dark.png` | 77045 | 390x1621 |
| settings | 4k 3072x1728 | light | `settings-3072x1728-light.png` | 100834 | 3072x1728 |
| settings | 4k 3072x1728 | dark | `settings-3072x1728-dark.png` | 101298 | 3072x1728 |
| contacts | desktop 1440x900 | light | `contacts-1440x900-light.png` | 35496 | 1440x900 |
| contacts | desktop 1440x900 | dark | `contacts-1440x900-dark.png` | 35532 | 1440x900 |
| contacts | phone 390x844 | light | `contacts-390x844-light.png` | 28343 | 390x844 |
| contacts | phone 390x844 | dark | `contacts-390x844-dark.png` | 28550 | 390x844 |
| contacts | 4k 3072x1728 | light | `contacts-3072x1728-light.png` | 50347 | 3072x1728 |
| contacts | 4k 3072x1728 | dark | `contacts-3072x1728-dark.png` | 50406 | 3072x1728 |
| filters | desktop 1440x900 | light | `filters-1440x900-light.png` | 75092 | 1440x1227 |
| filters | desktop 1440x900 | dark | `filters-1440x900-dark.png` | 74628 | 1440x1227 |
| filters | phone 390x844 | light | `filters-390x844-light.png` | 66173 | 390x1508 |
| filters | phone 390x844 | dark | `filters-390x844-dark.png` | 66475 | 390x1508 |
| filters | 4k 3072x1728 | light | `filters-3072x1728-light.png` | 89011 | 3072x1728 |
| filters | 4k 3072x1728 | dark | `filters-3072x1728-dark.png` | 88385 | 3072x1728 |

## Compose-reply (reader) capture failed — 48 of the expected 54

`cmd/shots -pages compose-reply` fails reproducibly with

```
FAIL compose-reply-1440x900-light.png: context deadline exceeded
exit status 3
```

after the tool's 60 s per-capture context timeout; `exit 3` aborts every remaining
image in the run, which is why the first full attempt produced only 8 files.

- **Not this run's binary or port.** The same failure reproduces with
  `-base http://127.0.0.1:8080`, i.e. against the pre-existing dev server.
- **Not a slow server.** The request logs for the attempt (`/tmp/webmail-shots.log`
  for `:8081`, `/tmp/app5.log` for `:8080`) show `GET /logout 405`, `GET /login 200`,
  `POST /login 204`, `GET /mail 200` twice, then nothing for the rest of the capture:
  no `GET /mail/message` and no `GET /compose/reply`. The click on `.message-link`
  that should drive the htmx swap into `#mail-pane` never issued a request, so the
  step that hangs is inside the tool's `reply` interaction, not the server.
- **The pages themselves are healthy over plain HTTP.** With a curl session:
  `GET /mail` → 200 with 50 `.message-link` rows; `GET /mail/message?...&uid=34124`
  → 200, 17 KB, two `.message-reply` anchors; `GET /compose/reply?folder=INBOX&uid=34124`
  → 200 with `#compose-to`. All nine `/static/*.js` assets the page references return 200.
- **Not fixed here.** `tools/browser-smoke` is outside this task's write boundary
  (no edits made). This needs a ticket; until then the reader view cannot be baselined
  with this tool.

## What this set does and does not show

Covered: login (anonymous), mail list, empty search, whole-page compose, calendar
month view, settings, contacts, filters — each at three widths in both palettes.
No capture in the set shows horizontal document overflow (the tool reports
`scrollWidth` vs viewport for every shot and printed "no horizontal overflow" for all).

Gaps, by surface:

- **Reader / message view: absent.** It is only reachable through the failed
  `compose-reply` page (reader with a reply form open below the message body).
  Message rendering, the sandboxed HTML frame, the action row and the thread view
  are therefore not in this baseline at all.
- **Compose:** the empty whole-page `/compose` form only. No prefilled reply, no
  attachments, no upload indicator, and no send-completion state — `compose-sent`
  was deliberately never run because it performs a real SMTP send.
- **Settings:** the read-only view. No identity create/delete confirmation
  (`settings-confirm` omitted: it mutates).
- **Contacts:** the read-only view. No delete confirmation (`contacts-confirm`
  omitted: it mutates). Its density is debris, not a populated address book: **two
  identical `Shots Probe <shots-probe@example.test>` rows** left by earlier probe
  runs. This run created none.
- **Filters:** the ManageSieve-unavailable state — "The filter server could not be
  reached. Please try again.", an empty script picker, `Server SIEVE: none advertised`,
  an empty rules builder. **Not** a rule list; `filters-confirm` was omitted because
  ManageSieve :4190 is closed (it hangs 60 s, then mutates).
- **Search:** the tool captures `/mail/search?folder=INBOX&scope=all` with no query,
  so every search image is the empty search form ("Enter a search term to find
  messages."), not a result list or a body-search result.
- **Calendar:** month view only (the default), November 2026. Agenda, day and week
  views, the event create form and drag/keyboard editing are absent. **The month
  grid is populated largely with `spike-event-*` and `spike-grid-*` events written by
  `cmd/smoke` runs — fixture noise, not a UI defect.** Density there is not
  representative of a real calendar.
- **No interaction states anywhere:** no hover, focus, keyboard cursor, selected row,
  open menu, dialog, toast, undo, loading skeleton, empty-mailbox or error state
  (the filters notice is the one error surface present).
- **Fixed viewports only:** 1440x900, 390x844, 3072x1728. The 820x1180 band width
  between the 48rem query and the old search-grid floor was captured and deleted
  from this set, so that regression window is not represented here.
- **Full-page, not above-the-fold:** long pages exceed the nominal height
  (mail 1440x2477, calendar 1440x2591, filters 390x1508), so what a 900/844/1728 px
  viewport actually shows first must be read off the top of each image.

## Hygiene

- No mail sent; no probe messages: `compose-sent` was never passed.
- No contacts/settings/filters rows created or deleted: no `*-confirm` page was ever
  passed. The contacts debris predates this run.
- No seeding: `scripts/seed-mail.sh` was not run.
- Server-side effects limited to sign-ins (a session row per capture context) and
  read-only GETs of `/mail`, `/mail/message`, `/compose/reply` used for diagnosis.

## Reader capture restored

`compose-reply` now captures, so this directory holds **50** images. Added:
`compose-reply-1440x900-light.png` (52200 bytes, 1440x994 rendered) and
`compose-reply-390x844-light.png` (41220 bytes, 390x1082), taken from the same
`cmd/shots` run as the rest (`-base http://127.0.0.1:8081`). The tool defect was
its own click, not the app: `chromedp.Click` synthesises a mouse event from the
link's box model and, on a tight inline box like `.message-link`, landed 1px left
and 2px above the anchor's top-left corner — on the row's `.message-subject` span,
which matches no htmx trigger and follows no href. Nothing was requested, so
`WaitVisible(.message-reply)` burned the whole 60s capture budget. The tool now
clicks the row from inside the page. See
[`../../webmail-v1.10/issues/12-reader-baseline-tooling.md`](../../webmail-v1.10/issues/12-reader-baseline-tooling.md).

Now covered: the reader as the tool reaches it — message header, body column and
action row, with the reply form open below the message in `#mail-pane`, at desktop
and phone width in the light palette.

Still not covered: the reader at 4K or in dark (captured by the tool, not added
here); a **clean** reader with no reply form below it; the thread/expanded message
view; hover, focus and disabled states on the action row; open dialogs; loading
states; and an empty mailbox. This is a reader with a reply form open, not the
clean reader.

**Fixture note.** Both reader images (and all 48 pre-existing ones) were captured
against a seeded `test1` INBOX. The root module's `go test ./...` runs
`tests/integration`, which resets that INBOX; it was re-seeded with
`scripts/seed-mail.sh test1` (50 fixture messages) and `/mail` verified back at 50
`.message-link` rows before the two reader images above were re-captured. So every
PNG in this set was taken against a populated mailbox — but any future capture run
must re-seed first if a full test suite ran in between. Images already on disk are
unaffected by a later reset.
