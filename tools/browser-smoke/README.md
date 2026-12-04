# browser-smoke

Browser-side smoke and diagnostic probes for the running webmail app.

This is a **nested Go module** (`git.assilvestrar.club/lourenco/webmail/tools/browser-smoke`)
so the main webmail module never depends on browser tooling. A nested module is
excluded from the parent's `go build ./...` / `go test ./...`, and `chromedp`
never enters the root `go.mod`. The probes are **not wired into CI**: the CI
runners have no Chrome, so this is an agent-run, on-demand tool.

Every command drives a real Chrome for Testing `chrome-headless-shell` through
[`chromedp`](https://github.com/chromedp/chromedp) over CDP
(`--remote-debugging-pipe`) — there is no Node dependency. They read dev
credentials from `/home/claude/webmail-dev/dev.env` at runtime.

`smoke`, `diag` and `shots` default to the app at `http://127.0.0.1:8080`:
`shots` takes `-base` (else `WEBMAIL_SMOKE_BASE`), `smoke` honours
`WEBMAIL_SMOKE_BASE`, and `diag` takes no override. `geometry` has **no
default** — it requires an explicit `-base` (else `WEBMAIL_SMOKE_BASE`) and
exits 2 with the command to run when neither is set; see
[The geometry baseline](#the-geometry-baseline). The browser and credential
plumbing they share lives in the `probe` package.

## Commands

- `cmd/smoke` — the **pass/fail gate**. A `FAIL` in any implemented check yields
  a non-zero exit code. Covers login, the app CSP engine (an inline script is
  actually blocked), the sandboxed message iframe, the `/mail/updates` long poll
  (asserted to be held open), realtime out-of-band delivery, search,
  keyboard nav (`j`/`k`/`?`), the history a navigation creates (a folder is an
  entry, Back restores the list, Forward restores the message inside the shell,
  and each mode the toolbar switches to pushes its own page URL so a reload and
  Back land where the user is), the message action row at desktop and phone width,
  the action layer (`Esc` closing an open message, `d` opening the checked set's
  delete confirmation, and a move to Trash announcing the undo toast that moves
  the message back), login failure (the 4xx fragment swaps in place), CSRF
  failure (a rendered error fragment, not plain text), the settings save, filters
  (including a real save when the editor renders), calendar (agenda +
  month/week/day views, a real view switch and day-cell create, and a
  `CALENDAR-GRID` that opens an event by a real press on the block's body and
  again by Tab plus Enter), open-tab alarm reminders, contacts (search plus a
  real save), the iMIP invitation (RSVP) banner, the compose upload indicator,
  the compose send completion, the mailbox's one control row (`ROW-FILTER`: the
  row is the pane's first block above the list, holding Compose, Search and the
  filter with the list's own swap target; typing keeps the field's value, focus
  and caret; the row goes with the pane a message replaces; and at phone width
  Compose and Search are 44×44 glyph buttons with those accessible names while
  the disclosure reveals the toggles), the message round trip
  (`MESSAGE-ROUNDTRIP`: Esc leaves one `main#main`, one bar, one footer and one
  folder list, and a second Esc changes nothing), and the one-composition
  invariant across entry paths (`COMPOSITION`: seven surfaces entered by a click,
  by the browser's Back button and by a page load must compose the same document —
  same chrome counts, same bar destinations with the same current surface, same
  content-band count, no duplicate ids).
  A `SKIP` is expected where a dependency is absent (see gotchas).
- `cmd/diag` — the **diagnostic counterpart**. Each check prints the raw measured
  evidence (pixels, DOM state, CDP network records). A `FAIL` is a finding, not a
  crash: the process exits non-zero only on an unexpected CDP/browser/driver
  error. Covers iframe auto-fit height, a console crawl, a malicious email,
  no-JS browsing, htmx semantics, compose autosave, and full keyboard nav.

- `cmd/shots` — the **screenshot capture** for visual review; see
  [`docs/dev-environment.md`](../../docs/dev-environment.md) and the command's
  own doc comment for its page list and output layout.
- `cmd/geometry` — the **geometry drift guard**: it measures rendered chrome
  heights, row pitches, lane widths, alignment edges and horizontal overflow,
  compares them with the committed [`geometry-baseline.json`](geometry-baseline.json),
  and exits non-zero on any drift past tolerance. See
  [The geometry baseline](#the-geometry-baseline).

`smoke` and `diag` print a `PASS`/`FAIL`/`SKIP` table with per-check evidence;
`geometry` prints one line per metric.

## Provision Chrome for Testing

`chrome-headless-shell` is the real Blink engine without the UI/X11 layer.
Provision it without npm: read the Chrome for Testing
`last-known-good-versions-with-downloads.json`, take the `chrome-headless-shell`
`linux64` zip, and unzip it. Both commands expect the binary at:

```
/home/claude/.cache/chrome-headless-shell/chrome-headless-shell-linux64/chrome-headless-shell
```

(`probe.ChromePath`; change it there if you provision elsewhere.)

The checks are known-good against **Chrome for Testing 155.0.8059.39**
(`chrome-headless-shell-linux64`). Record or pin that version when provisioning:
a Chrome/chromedp change can alter the synthetic-input behaviour the
`CALENDAR-GRID` check relies on (see the gotcha below), which would surface as a
product `FAIL`.

System libraries (Arch): `nss nspr at-spi2-core libxcomposite libxdamage`.
Confirm with `ldd <binary> | grep 'not found'` (must be empty).

The chromedp allocator uses `NoSandbox` + `DisableGPU`, and
`chromedp.Flag("headless", false)` because `chrome-headless-shell` is already a
headless binary and rejects the default `--headless` flag.

## Run

Start the dev app first (Postgres on `127.0.0.1:55432`, the app on `:8080`) and
seed a test account; see
[`docs/dev-environment.md`](../../docs/dev-environment.md#browser-smoke-testing-agent-toolchain--not-integrated)
for the full procedure.

**There is no committed binary.** `smoke`, `diag`, `shots` and `geometry` are all
built from the sources in this module — `go run` as below builds and runs in one
step, and a `go build -o <path> ./cmd/<name>` (`go build ./cmd/smoke` for the
in-tree `./smoke`) is the only way to get a runnable file. Nothing under
`tools/browser-smoke/` named `smoke` or `minprobe` is tracked: those two were
checked in by accident and are now `.gitignore`d build output, so a fresh
checkout has no binary until you build one.

```sh
cd tools/browser-smoke
go run ./cmd/smoke     # expect 33 PASS / 2 SKIP (FRAME-REBIND, FILTERS) against a healthy dev app
go run ./cmd/diag      # expect all PASS
go build -o /tmp/geometry ./cmd/geometry && /tmp/geometry -base http://127.0.0.1:8081 -check
go run ./cmd/shots -out /tmp/shots
```

Build `cmd/geometry` once and run the binary; `go run` on a capture command is
slow enough to look like a hang, and piped output has held these probes open for
minutes. Redirect to a file and close stdin if you script a run.

The smoke probe appends and then expunges a real IMAP message for the realtime
OOB check, appends and expunges an iMIP REQUEST for the invitation (IMIP) check,
and creates/deletes a CalDAV event, so reruns are idempotent. Its `COMPOSE-SEND`
check runs one real SMTP transaction to the probe's own mailbox under a unique
subject, then expunges the delivered INBOX copy and the \Sent copy the app filed,
so it is idempotent too. It drives that send from a whole-page `/compose` (no
`#mail-pane`), which is the shape whose completion used to vanish: a retarget to
`#mail-pane` matches nothing there, and htmx drops a response whose retarget
matches nothing. Its
`CALENDAR-VIEWS` check switches the calendar between month, week, and day,
asserts the grid cell counts (the month grid's 42 cells and the week hour
columns), navigates Next/Prev, and opens the prefilled create form from a day
cell; it leaves the create form open, which the later compose check does not
depend on. Its `CALENDAR-GRID` check creates a probe event through that same
form, opens the day hour grid for it, presses the block's box body with a real
mouse press at a hit-tested point below its title and asserts the edit form
opens, then repeats with Tab and Enter to prove the block is reachable and
operable from the keyboard, and deletes the event afterwards. Its `ALARMS` check grants the notifications
permission over CDP, then asserts the settings page carries the reminder
consent row — `.settings-reminders` with its `[data-reminders-enable]` button
and `[data-reminders-state]` line, the button hidden once the choice is made
and the line reporting the granted sentence — that `calendar-alarms.js` loads,
and that the calendar keeps its hidden `[data-reminders]` container with the
pending `[data-reminders-list]` and carries no consent button. Actual OS
notification display is not observable over CDP, so the check is honest about
asserting the app's own state reporting rather than a popup.
Its `SW-REGISTERED` check waits for the service worker to control the page, and
its `OFFLINE-PAGE` check caches `/mail` online, cuts the network through CDP
(network-conditions rule + `OverrideNetworkState`), reloads, and asserts the
cached page plus the offline banner — the guard against reintroducing a
stale-fragment cache policy (see ADR-0014).

## Probe rows are prefix-namespaced

Every row a probe writes on the test account must carry a probe prefix:
`spike-contact-*` for a contact, `spike-event-*` or `spike-grid-*` for a
calendar event, `spike-filter-*` for a Sieve script, `spike-identity-*` for a
settings send-as identity. That is what makes the sweep possible. Each check
removes its own row with a `defer`, but a run that is
killed, times out (the watchdog exits) or crashes never reaches those defers,
and its rows stay for good — one interrupted evening left 5 contacts and 156
events behind. So `cmd/smoke` **sweeps before it checks**: it signs in over HTTP
(session cookie and CSRF token scraped from a rendered page, not a browser),
enumerates those four surfaces, deletes the rows whose names carry a prefix,
and re-reads them to print one `SWEEP` line saying what it removed and what is
left. It is bounded (a whole-sweep budget, a per-request timeout, a cap on
deletions) and it reports failure loudly rather than cleaning up silently. It
also touches nothing else: a row without a prefix is never deleted, only
reported. **Do not introduce a probe that writes a row without a prefix** — the
next run cannot find it, and the debris accumulates.

The sweep's own delete paths are proved on demand with `go run ./cmd/smoke
-selftest`: it creates one `spike-contact-selftest-*`, `spike-event-selftest-*`,
`spike-filter-selftest-*` and `spike-identity-selftest-*` row over the same HTTP
routes the sweep deletes through, runs the normal sweep, asserts the `SWEEP`
line reported each category and that every row it created is gone, and exits
non-zero if any of the four
fails. It is opt-in — the default run never sets it — and it is the only
exercise the filter-script delete branch gets, since no ordinary probe leaves a
`spike-filter-*` script for the sweep to find.

## The geometry baseline

`cmd/geometry` is the answer to "every rendered number in v1.10 was checked by
an agent squinting at a PNG". It renders the app in the real engine, reads the
boxes with `getBoundingClientRect`, and compares each number with a committed
baseline. A stylesheet edit that moves a chrome height, a row pitch, a lane
width or an alignment edge fails the command instead of being found by eye.

```sh
cd tools/browser-smoke
go build -o /tmp/geometry ./cmd/geometry          # build ONCE, never `go run` a capture
/tmp/geometry -base http://127.0.0.1:8081 -check  # the guard: exit 0 green, 1 drift, 2 cannot measure (no target included)
/tmp/geometry -base http://127.0.0.1:8081 -update # regenerate the baseline (see below)
```

**`-check` must be green before a layout change merges.** It is the only rendered
gate on the stylesheet — the CSS tests in `go test` read the sheet's declarations,
not a page — so a layout ticket is not done until this passes against a server
built from the tree that changed.

`-base` (or `WEBMAIL_SMOKE_BASE`) is **required**: there is no default target.
Run bare, the command exits 2 and prints the line to run. The base is not a
convenience — `static/` is `go:embed`ed, so every process serves the sheet it was
built with, and measuring a server built from another tree returns a green run
about a tree you never edited. Both the run summary and the baseline's provenance
name the base, and a run whose base differs from the baseline's prints a
`WARN:` block saying so (a worker's `:8082` and the `:8081` the baseline was
captured against legitimately differ; that is exactly when you need to know).

`-baseline PATH` selects another baseline file (default `geometry-baseline.json`
in this directory).

### What it measures

352 numbers: 10 whole-page routes × 4 viewports × 2 colour schemes, less the
metrics a viewport does not have. The calendar is five of those routes — the
month grid, the week, day and agenda views, and the event form — because its
views size themselves independently: the month and week grids follow the window's
height, the day grid and the agenda cap themselves at a reading measure, and a
guard that measured only the first two passed while the day view compressed 24
hours into 541px and left 750px of window empty beside it. The form is a route
because it is the surface's one measured column that is not a grid: until it was
one, a stylesheet change could un-centre every form in the app with the guard
green. The search page is a route of its own
because its results are the list it exists for: the search is fixed to the
fixture corpus, so the run measures rows rather than an empty page.

| group | metrics | measured on |
| --- | --- | --- |
| chrome and row pitch | `mail.chrome-above` (top of the first message row — every pixel of chrome above the list), `mail.modebar-height`, `mail.footer-height`, `mail.row-pitch`, `calendar.week-row-height` | `/mail`, `/calendar` |
| footer stickiness | `mail.footer-gap` = the gap between the footer's bottom edge and the viewport bottom, with `/mail` scrolled 600px down | `/mail` |
| lane width and edges | `mail.subject-lane`, `search.subject-lane`, `page.content-left`, `compose.content-left`, `search.content-left`, `compose.field-pitch` | `/mail`, `/mail/search`, `/contacts`, `/settings`, `/compose` |
| content fill | `mail.content-fill`, `calendar.content-fill`, `search.results-fill`, `compose.content-fill` = the surface's width ÷ `window.innerWidth`, as a percentage | `/mail`, `/calendar`, `/mail/search`, `/compose` |
| height taken | `calendar.grid-height` (the month table), `calendar.week-column-height` (the hour grid's day column), each in px | `/calendar`, `/calendar?view=week` |
| hour pitch | `calendar.hour-row-height` = the day's 24-hour row ÷ 24, so one number says what an hour is worth: `--hour-row-min` (`2.5rem`) is its floor and a tall window grows it | `/calendar?view=day` |
| reading column | `calendar.day-grid-width` and `calendar.day-grid-left` (the day view's hour grid and its inset from the section's content edge), `calendar.agenda-width` and `calendar.agenda-left` (the agenda's day heading and its inset) = the measure one day or one list keeps, and how much of the section sits on each side of it | `/calendar?view=day`, `/calendar?view=agenda` |
| form measure and centring | `calendar.form-width` (the event form's width: `--measure-form` on a window wide enough for it, the section's whole content width below that), `calendar.form-left` (its inset from the section's content edge) and `calendar.form-inset-delta` (that inset minus the one on the right) = 0 while the form is centred and −(the leftover) while `margin-inline: auto` is gone; the width is what catches a form centred as a shrink-wrapped box | `/calendar/new` |
| content gap | `calendar.grid-gap`, `calendar.week-gap` = the empty page between the content's bottom edge and the footer's top edge | `/calendar`, `/calendar?view=week` |
| horizontal overflow | `overflow.horizontal` = `documentElement.scrollWidth − window.innerWidth` | every route |
| contacts columns | `contacts.form-x`, `contacts.form-width`, `contacts.list-x`, `contacts.list-width` (the two boxes' left edges and widths), `contacts.list-form-x` (the list's x minus the form's = the form's width plus the gap while they share a row, 0 once stacked) and `contacts.list-form-top` (the list's top minus the form's) | `/contacts` |

Viewports 390×844, 768×900, 1440×900 and 2560×1440; colour schemes emulated
per pass through `prefers-color-scheme`, so `meta name="color-scheme"` and the
dark `@media` block both resolve before the first paint. The reference figures
this pins come from the v1.10 tickets: the phone chrome above the first row,
ticket 04's 44px row pitch, ticket 05's 156 / 534 / 590px subject lane at
390 / 768 / 1440, ticket 02's compose field pitch, ticket 09's 80px calendar
week-row floor, ticket 15's 95.9px and 185.9px week rows (the same floor grown to
its share of a 1440×900 and a 2560×1440 window), the bounded search results column
(516px of subject lane at every width above the phone, against 944px and 2064px
while the results ran the full window), and ticket 01's content edge.

2560×1440 is the **large-display** width, added because 1440 is exactly where a
page cap is nearly invisible: the 84rem shell leaves 48px gutters there, so a
cap that turns two-thirds of a 2560 window into margin reads green. Every
absolute number in the table above holds still while the content beside a growing
gutter shrinks, so that viewport alone would still not say *how much* of the
window a surface takes — hence the three `content-fill` proportions, each the
surface's border-box width over the window's, as a percentage. They are measured
only above the 48rem width query, and their notes say which element is the
surface (`.mail-body` for the mailbox, `.search-page .search-results` for the
search page's results column, the route's own section for the other two),
because "fill" means something different for a grid, a results column, a page
section and a form. The mailbox and the calendar take the window (99.1% and 100%
at 2560 — the mailbox's remainder is its own inset), and the search page's
results column and the whole-page composer take the page column (38% at 2560,
67.5% at 1440), which is a number a reviewer can check against `DESIGN.md`
instead of inferring: both are measured columns, and the search page releases the
shell's page measure only so the two of them can sit in it at different widths.

The same argument runs vertically (ticket 15): an edge or a pitch holds still
while a surface stops short of the window's foot, so `calendar.grid-height` and
`calendar.week-column-height` pin what the surface takes and `calendar.grid-gap` /
`calendar.week-gap` pin what it leaves empty — 24px (the two page insets) when the
grid meets the footer's edge, 659px of a 2560×1440 window before ticket 15. Both
are measured only above the 48rem query, and the all-day band is *not* pinned: its
height follows the fixture's all-day events, not the stylesheet.

`page.content-left` is the content edge of the route's *own* root section — its
border box plus the border and padding it carries — which is the edge ticket 01
made stop moving between routes. The selector is declared per route
(`#main > section.mail`, `.calendar`, `.contacts`, `.settings`, `.compose`), not
discovered as "the first section in `#main`", so a new or reordered section
cannot re-point the metric while the note keeps naming an element that was never
measured; a route whose selector stops matching fails the run (exit 2).

`mail.footer-gap` is what makes `.app-footer`'s `position: sticky` a pinned
number instead of an assumption: with the page scrolled 600px down, a footer that
sticks sits at 0 against the viewport bottom, and one that has been un-stuck
scrolls away with the document and reads far negative. 600px is well short of
the document bottom, where even a static footer would coincidentally reach the
viewport bottom and pass. Height alone (`mail.footer-height`) would not notice.

The search route is a fixed query (`/mail/search?folder=INBOX&subject=Fixture&scope=all`)
against the fixture corpus `scripts/seed-mail.sh test1` appends to INBOX. An INBOX
without the corpus fails the run at the ready selector instead of pinning an empty
result page, so seed the fixture first (see the gotchas below).

The agenda route needs a calendar with at least one event in its 30-day window:
the view renders no day heading for a day with nothing on it, so an empty calendar
never matches the route's ready selector. The run no longer leaves that to a
hand-made fixture, because that fixture ages out: the events that let the capture
run on 2026-12-01 were yesterday's by 2026-12-02, so every route's step waited on
a heading that could not appear and the whole run aborted with exit 2 and no
metrics. `cmd/geometry` now signs in over HTTP with the dev credentials, puts a
`spike-event-geometry-agenda` event at tomorrow noon — inside `[today, today+30)`
whenever the run starts — through the app's own create form, reuses one an
interrupted run left behind, and deletes it again after the capture. The title
carries the probe's `spike-event-` prefix, so a killed run's leftover is still
swept by `cmd/smoke`.

### Tolerances, and why they are what they are

- **2px for every edge, pitch and height.** Subpixel layout puts a few tenths
  between two runs of the same stylesheet (fractional rems, baseline centring,
  font metrics), and 2px is still finer than any deliberate spacing change: the
  smallest rung above zero on the spacing ladder is 4px. A tolerance wide enough
  to hide a 4px move would be hiding the step the design system actually has.
- **2 percentage points for a content-fill proportion**, which is 51px of a
  2560 window: the same argument in the metric's own unit — finer than any
  deliberate change to a cap, wide enough to absorb subpixel layout.
- **0px for horizontal overflow.** The grammar forbids a page that scrolls
  sideways, so the only correct value is exactly zero. `scrollWidth` is an
  integer count of layout overflow, so the browser rounds it: overflow below
  half a pixel can read as 0 and pass. The tolerance is zero because the correct
  value is zero — no rounding is allowed for in the metric — not because the
  number is exact; a half-pixel of overflow is a page that scrolls that simply
  can't be seen from this reading.

A metric the baseline has no entry for is a failure, not a new pass: adding a
metric obliges a deliberate `-update` with the new number reviewed in the diff.
A baseline entry nothing measures any more is also a failure — the guard says
which coverage it lost instead of quietly measuring less.

### The baseline file

`geometry-baseline.json` carries, per metric: the value, its tolerance, the
route, the viewport and the colour scheme, and a note saying what the number
is. At the top it carries the **provenance** the numbers were captured against —
the Chrome version (asked of the binary itself), the `captured` timestamp, the
base URL, the fixture, the commit and the command. The viewport set is not part
of it: every metric carries its own `viewport`, so the set is the derived list,
not a claim the provenance makes. A number without provenance is an opinion:
re-running `-update` under a different Chrome or against a different server must
be recorded, not silently absorbed — and a `-check` whose base differs from the
recorded `base` says so in a `WARN:` block rather than trusting the match.

**Regenerating is a deliberate act.** `-update` rewrites the baseline, so it is
run when a geometric change is *intended* — a ticket that moves a height, or a
deliberate retune — and the new numbers are reviewed in the diff beside the CSS
that produced them. It is never the response to a failing `-check`: a failure is
either a regression to fix or a change to accept on purpose, and accepting it
means saying so in the commit. A guard regenerated to silence it is a guard that
has stopped guarding.

### Proving the guard still fails

A drift check nobody has seen fail is a guess. When you touch this command,
mutate one real geometric value in `static/app.css` (a row pitch, a panel inset,
the calendar cell height), rebuild the app binary — `static/` is `go:embed`ed,
so the running process serves the *old* sheet until you do — restart it on your
own port, run `-check`, read the `FAIL` line naming the metric, the got/want and
the page, then revert and re-run to green. Do the same for a second, unrelated
metric: one failure proves the check runs, two on different pages prove it is not
pinned to one route.

Start your own server on a spare port (`:8081`, `:8082`); `:8080` is the
maintainer's dev server. The capture tool launches at most three pages per
browser invocation (the sign-in page included), never visits `compose-sent` or
the delete-confirmation flows, and bounds every navigation step and the whole run
so a page that never settles costs one bounded command.

### Reproducibility, honestly

Two consecutive `-check` runs against the same server on this machine produced
byte-identical output, and the baseline was re-captured against `:8081` with all
104 earlier values landing on the same numbers. That is a measurement, not a
property: the harness's only structural defences against a page still moving are
a 400ms settle after the ready selector and `document.fonts.ready` resolving
before it is read, plus rounding each value to 0.1px before it is compared. The
sheet declares no `@font-face`, so there is no webfont to arrive late and shift
text metrics; a run under a different font stack, a slower machine or a Chrome
change is not guaranteed to reproduce to the tenth of a pixel, and a diff of a
tenth is what `-update` is for. The 2px tolerance is what absorbs the rest.

### What this does not cover

Limits, not plans:

- **Hover and focus states are never rendered here.** The harness sends no
  pointer or key events, so nothing about `:hover`, `:focus-visible` or the
  keyboard cursor's paint is measured — the same classes of defect that needed a
  human eye still do.
- **Rows carrying both a flag and an attachment are not measured.** The fixture
  mail has no real attachment, so `mail.subject-lane` pins the no-glyph lane
  only; the 0/16/36px subject-origin drift is a recorded open debt
  (`.scratch/webmail-v1.10/backlog.md` item 5) that a fixture without an
  attachment cannot exercise.
- **The reader and an in-pane compose are not measured.** The harness never
  opens a message or clicks Compose, so `.message-view` inside a wide
  `.mail-pane` and a reply's compose section have no metric: their centring and
  their pane fill were read once, by hand, at 2560 (ticket 13's `## Implementation`).
- **The footer is pinned only on `/mail`.** `mail.footer-gap` proves the footer
  sticks on one route at one scroll offset per viewport; it does not measure the
  footer at other routes' scroll positions, nor the `body:has(.bulk-actions)`
  variant that grows the footer's bottom padding while the bulk bar is up (`/mail`
  renders no selected rows here, so that state is never entered).
- **Motion is not measured at all.** No transition, keyframe or scroll is
  observed; the sheet currently declares none, and this command would not notice
  the first one added.
- **The stacked month grid's row height is deliberately not pinned.** Below
  48rem `.calendar-cell` is `height: auto`, so a week row follows the fixture's
  events rather than the stylesheet; pinning it would flap the next time a probe
  event lands in that week. The week view's all-day band is out for the same
  reason: it grows with the window but its own height is its fixture's all-day
  events, so the rule that keeps it out of the surplus is
  `TestAppCSSCalendarFillsThePageHeight`, not a number here.
- **It is not in CI.** The runners have no Chrome. This is an agent-run and
  human-runnable lane, and it stays in the nested module.

## Gotchas

- **htmx 4 ignores synthetic `input` events** (`dispatchEvent` and
  `htmx.trigger` are no-ops). The probes raise real input via CDP `SendKeys`.
- The message iframe has an **opaque origin** (its sandbox is
  `allow-popups allow-popups-to-escape-sandbox`), so no parent script can measure
  it. `FRAME-REBIND` in `cmd/smoke` therefore `SKIP`s; `cmd/diag`'s
  `IFRAME-HEIGHT` instead verifies the stylesheet's deliberate height for
  `.message-body.message-html` and `FAIL`s if the frame falls back to the
  browser default. `cmd/smoke`'s `LEAVE-LINK` check opens a message with an
  external link, clicks it inside the frame with a real mouse press, and asserts
  the leave warning, its Continue tab and its Go back.
- ManageSieve (4190) is unreachable on the reference server: the filter editor
  renders, but its write path `SKIP`s with the observed reason. Against a
  ManageSieve server (a local double is enough) `FILTERS` saves a throwaway
  script through a real press and deletes it again, so the write path is gated
  too.
- **Warm cache:** the message-list checks read the app's envelope cache. After a
  re-seed (`scripts/seed-mail.sh test1`), restart the app
  so its first long poll reconciles the cache before you run the probes (it does
  so in well under a second). The integration suite no longer empties `test1`'s
  INBOX — it seeds and resets its own `FixtureCorpus` folder — so a re-seed is
  only needed after an experiment that changed INBOX, not after `go test ./...`.
- **`CALENDAR-GRID` presses and types for real.** The box-body press goes over CDP
  mouse input and the keyboard rung goes over CDP key events (`pressKey`, which
  dispatches keydown/keyup rather than typing runes), so the check depends on
  Chrome synthesising the matching `pointerdown`/`pointerup` and `keydown`/
  `keyup` events the browser's own activation uses. A Chrome for Testing or
  chromedp upgrade that changed that synthesis would fail the check for an
  environment reason and misattribute it to the product. The checks are
  known-good against Chrome for Testing **155.0.8059.39**; if either rung starts
  failing after a toolchain change, confirm the version before filing a product
  bug.
- **Press controls like a user, not from inside the page.** The smoke checks
  that press something measure the target's box, hit-test candidate points with
  `document.elementFromPoint` (walking from the centre outward) and dispatch a
  real CDP press/release only at a point that reaches the control
  (`clickElementLikeUser` / `elementHitPointJS`). This is what keeps a press
  honest where the sticky `.app-footer` covers a control's box centre, and it
  still fires `pointerdown`/`pointerup`, which a programmatic `.click()` does
  not. Use it for new controls; a programmatic click keeps the blind spot that
  let the day/week grid regression through.

- **Click tight inline boxes from inside the page.** `chromedp.Click`
  synthesises a mouse event from the node's box model, and for a snug inline
  anchor it can land a pixel or two outside the element: `cmd/shots`'
  `compose-reply` step clicked `.message-link`, hit the row's
  `.message-subject` span instead, issued no request and spent the whole 60 s
  capture budget waiting for `.message-reply`. The reader step now dispatches
  the click in-page (`link.click()`). Prefer that for any other tight target.
- This tool is **on demand**. Do not add it to `go test`, and keep it in this
  nested module so the main module stays free of browser tooling.
