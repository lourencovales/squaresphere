# 11: The three-entry-path check, and the message round trip

**Status:** done
**Type:** task
**Label:** ready-for-agent
**Lane:** 2.0 thesis — "One composition: every surface is a page." (browser proof)
**Blocked by:** (none)
**Scope doc:** `.scratch/recon/one-composition-scope.md` §1.2 (the invariant),
§7 (the ticket table). Recon artefacts are not committed; ticket 01 states the
invariant in Go and this issue states the browser-level half of it.

## Brief

Two defects landed in this release that every existing test missed:

- a **second top bar** the operator could see and the suite could not (the
  mailbox drew the layout's bar and, under it, a row of its own);
- **Esc duplicated the whole surface** — the message view's Back link lacked
  `hx-select`, so the whole document the route answers with was inserted into
  `#mail-pane` and the page carried two of everything.

Both got past the suite for one reason: it asserted *"the chrome exists"* and
never *"the composition is identical however you arrived"*. Ticket 01 pinned the
invariant in the renderer, on three request shapes through the real handlers.
This ticket is the browser-level version: real input, real history, a full
signature compared across three entry paths, and the two red proofs that show
each check fails on its own defect.

No production code changes. No layout changes (so the geometry sweep was not
run: it measures pixels, and this ticket moves none).

## What lands

`tools/browser-smoke/cmd/smoke/main.go`:

- **`COMPOSITION`** — the three-entry-path check. For seven surfaces
  (`/mail`, `/calendar`, `/contacts`, `/settings`, `/filters`, `/mail/search`,
  `/compose`) it drives three paths with real input and compares one signature:

  a. **CLICK** — the surface is opened by a hit-tested press on the control that
     offers it: the bar's destination for the five places, the mailbox band's
     `Search` link and `Compose` button for the two refinements.
  b. **BACK** — the bar takes the reader to another place (a real press), then the
     browser's own Back button returns to the surface
     (`chromedp.NavigateBack`, i.e. `Page.navigateToHistoryEntry` — the
     navigation the Back button performs — and **not** `history.back()` in page
     JS, which is the in-page path this check must not pass off as the
     browser's; chrome-headless-shell has no browser UI to send an Alt+Left chord
     to).
  c. **DIRECT** — a full page load of the surface's own address.

  The signature compared is: the number of `main#main`, `header.app-bar` and
  `footer.app-footer` elements; the bar's ordered `href`s with the one carrying
  `aria-current="page"` marked `*`; the number of content bands drawn above the
  surface's own content; and every id the document repeats (sorted, with counts).
  All three readings must be identical, and each must independently be one
  document — equality alone would pass three copies of the same broken page.

  The band count is asserted **absolutely** as well as for equality, so a second
  band is a failure on a single path and not only a disagreement between two. The
  counted classes are the rows a surface draws above its content
  (`.mail-band`, `.search-toolbar`, `.calendar-toolbar`) *plus the two the
  mailbox used to draw a second row with* (`.mail-toolbar`, `.list-header`): a
  swap that still ships the old markup has to change a count rather than render
  quietly. Measured on this tree: `/mail` 1, `/calendar` 1, `/contacts` 0,
  `/settings` 0, `/filters` 0, `/mail/search` 2 (the mailbox band plus the
  search toolbar), `/compose` 1.

- **`MESSAGE-ROUNDTRIP`** — the defect the operator hit. The first row is opened
  by a real hit-tested press, Escape is dispatched as a real key event, and the
  mailbox must come back once: exactly one `main#main`, one `header.app-bar`, one
  `footer.app-footer`, one `#folder-list` and one `#mail-pane`, the list painted,
  the reader gone, no duplicate ids. A second Escape must change nothing (the
  reading is compared field for field, address included).

  It drives the **key**, not `static/keyboard.js`'s `closeMessage()`, which
  activates the Back link with an in-page `.click()`: that synthetic activation
  is the blind spot, not the proof.

- **`BAND-FILTER`** (adopted from `/tmp/ticket11-bandfilter-check.patch`, v2.0
  ticket 08c's owed browser proof) — one band above the list with the folder as
  the document's only `h1` and no `.mail-toolbar`/`.list-header` left; the filter
  flattened into the row (`display: contents`) with the typed query in it; the
  filter hidden (`display: none`) once a message replaces the list while the
  folder title, Compose and Search stay visible; and the filter back with its
  value after the message's own Back link. Real input throughout: typed
  keystrokes, a hit-tested press on a row, a hit-tested press on the Back link.

- Two stale expectations fixed (see "Reconciliation" below), and the README's
  check list and reference count.

## The patch's check: adopted, adapted in one place

The head start at `/tmp/ticket11-bandfilter-check.patch` was coherent and is
adopted: `bandFilterState`/`readBandFilterState`/`checkBandFilter` land as
written, including the two readings that make it a proof rather than a smoke
test (the filter's computed `display` on both sides of the swap, and the left
over `.mail-toolbar`/`.list-header` count that is 0). Nothing in it was a
baseline, so no stale baseline was reintroduced; the `.mail-toolbar` →
`.mail-band` selector fixes it mentions were already committed in `7eef172`.

One field was added while wiring it up: `contentBands` in `COMPOSITION` had to
spell its classes out, because the first version's `[class*="-band"]` also
matched the band's own `.mail-band-actions` and counted two bands on the
mailbox. That is the only correction; the adopted check needed none.

## Red proofs, both required, both run

Both are temporary edits to a template, reverted in the same session; the app was
rebuilt and restarted between them, so the change was really served.

**1. `hx-select="#mail-pane"` removed from the message view's Back link**
(`templates/partials/message.html`, the `.message-back` anchor). `MESSAGE-ROUNDTRIP`
fails:

```
FAIL MESSAGE-ROUNDTRIP      Esc on an open message duplicated the surface: 2 main#main
elements, want exactly 1; 2 header.app-bar elements, want exactly 1; 2 footer.app-footer
elements, want exactly 1; 2 #folder-list elements, want exactly 1; the document repeats
ids, so a selector picks one of two elements: announce-assertive ×2, announce-polite ×2,
app-bar-menu-body ×2, connectivity ×2, folder-Drafts ×2, folder-INBOX ×2, folder-Junk ×2,
folder-Sent ×2, folder-Trash ×2, folder-list ×2, folder-quota ×2, keyboard-help ×2,
keyboard-help-title ×2, mail-title ×2, main ×2, toast ×2 (at "/mail?folder=INBOX&page=1")
```

**2. `hx-select="#mail-pane"` removed from the mailbox band's Compose button**
(`templates/partials/mail.html`) — the compose surface then renders a whole
document on its swap path while still rendering one on a page load. `COMPOSITION`
fails, naming the surface and the entry path:

```
FAIL COMPOSITION            /compose via CLICK at "/mail": 2 main#main elements, want
exactly 1; 2 header.app-bar elements, want exactly 1; 2 footer.app-footer elements, want
exactly 1; 2 content bands above its content, want 1; the document repeats ids, so a
selector picks one of two elements: announce-assertive ×2, announce-polite ×2,
app-bar-menu-body ×2, connectivity ×2, folder-Drafts ×2, folder-INBOX ×2, folder-Junk ×2,
folder-Sent ×2, folder-Trash ×2, folder-list ×2, folder-quota ×2, keyboard-help ×2,
keyboard-help-title ×2, mail-title ×2, main ×2, toast ×2
```

Both templates were restored (`git diff templates/` empty) and the suite re-run
green.

## Reconciliation, and what "three entry paths" means for a swap

- **`/compose` is not a place in the bar.** Its band control is
  `hx-get="/compose" hx-select="#mail-pane"` with no `hx-push-url`, so the press
  is a pane swap that leaves the address bar on `/mail`. The check records that
  in the surface's `kept` field: the CLICK path must land on `/mail` with the
  compose form in the pane, while BACK and DIRECT are the `/compose` document.
  The signature deliberately excludes the address, because that difference is a
  *location* defect (compose has no URL of its own) and not a composition one;
  what the three readings compare is the chrome, the bar, the bands and the ids,
  which are identical on all three paths.
- **`/mail/search`'s clickable address is its link's**, `/mail/search?folder=INBOX`,
  and that is what DIRECT loads and BACK restores. The bar marks `/mail` current
  on it, on the swap and on the page load alike, because search is a refinement
  of the mailbox and has no destination of its own.
- **`shell` on the calendar (CALENDAR-VIEWS) was stale.** `calendarViewsProbeJS`
  asked `!!document.querySelector('.mail-band, .app-bar')` — a disjunction naming
  a class the calendar never draws, left over from before ticket 08c merged the
  mailbox's two rows. It could not fail on a missing bar while any band was on
  screen, so it now asks for `header.app-bar` alone. `describePane` carried the
  same dead key in a probe whose struct has no such field; it is gone.
- **COMPOSE-SEND needed no change.** It was checked against the band-merged tree
  before touching anything and passes unchanged: it already asserts the
  post-ticket-07 shape (the completion inside `#mail-pane`, one `main#main`, one
  `POST /compose/send`, and "Compose another message" returning the form in
  place), and it names neither `.mail-toolbar` nor `.list-header`. Rather than
  invent an edit, the ticket records that it was verified, not "updated".
- The README's reference count (`27 PASS / 1 SKIP`) was stale before this ticket
  (the band-merged tree runs 33 checks) and its check list did not name the three
  new ones; both are corrected to what a run reports.

## Run discipline

- The smoke suite was run **once** end to end on the finished tree:
  **33 PASS / 2 SKIP / 0 FAIL** (`FRAME-REBIND` — no script sizes the frame by
  design; `FILTERS` — no ManageSieve server), 181s of the 300s watchdog.
- The two red proofs and the intermediate greens ran with the harness trimmed to
  the three ticket-11 checks (a temporary `T11_ONLY` gate in `main()`, removed
  before the commit), because the harness cannot select checks and the full
  suite is three minutes.
- The geometry sweep was **not** run: this ticket changes no layout.
- `go test ./internal/server/ ./internal/web/` (the root packages this touch
  cannot reach) and `go vet ./...` + `go build ./...` in the nested module.
- The dev app had to be rebuilt and restarted first: the binary serving `:8080`
  was built at 17:57 and predated the band merge (18:44), so a suite run against
  it would have measured the tree this ticket is about *before* the change.

## Acceptance

- Three entry paths per surface, driven with real input, compared on a full
  signature that includes the chrome counts, the bar's destinations and current
  surface, the content-band count and duplicate ids: identical, on seven
  surfaces, and each path one document.
- The message round trip is one surface after Esc, and a second Esc changes
  nothing.
- Both red proofs fail their check, with the failure text naming the duplicate
  surface and, for the composition, the surface and the entry path.
- No production code, no template and no stylesheet changed; no temporary edit
  left behind; the geometry baseline untouched.

## Files touched

`tools/browser-smoke/cmd/smoke/main.go`,
`tools/browser-smoke/README.md`,
`.scratch/webmail-v2.0/issues/11-three-entry-path-check.md` (this file).

## Comments

**What this check still cannot see.** It compares composition, not content: two
pages that draw the same chrome around different text are the same signature, by
design (scope doc §1.3). It reads the DOM after a swap, so it cannot tell a swap
that re-rendered the whole region from one that re-rendered part of it — only
that the result is one document. And it runs at one viewport (the harness
default), so a second surface that only appears at a narrow width is
`MESSAGE-ACTIONS`/`SESSION-MENU`'s business, not this check's.
