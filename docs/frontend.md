# Frontend: htmx, not datastar

The UI is server-rendered with Go's `html/template` plus htmx 4.0.0, vendored
under `static/htmx.min.js` (no CDN). The server detects fragments by the
`HX-Request` header (`internal/web.IsHTMX`) and returns either a full page or
just the fragment a handler swapped in. This note records why htmx was chosen
over datastar; the decision itself is
[ADR-0006](adr/0006-htmx-server-rendered.md).

## Requirements that decide it

1. **The whole application is Go.** No client-side template engine owns state.
   The server remains the source of truth for every region of the page.
2. **Untrusted message HTML stays sandboxed.** Message bodies render inside a
   sandboxed iframe (`templates/partials/message-body.html`) with the
   message-scope CSP ([ADR-0005](adr/0005-two-csp-scopes.md),
   [ADR-0009](adr/0009-message-frame-csp-origin.md)). The less client-side
   templating the app has, the smaller the surface that can ever interpolate
   message content.
3. **Roundcube-class interactions, no SPA.** Folder switching, message-list
   pagination, search, compose status, settings, and realtime updates are all
   partial swaps or out-of-band updates — not a client-side router.
4. **Vendored, auditable, small.** The asset tree ships with the binary; there
   is no build step for the frontend and no npm dependency.

## htmx

- Fits all four: attributes on server-rendered HTML, fragment responses, OOB
  swaps, and `HX-Trigger` for client events. `HX-Request` alone distinguishes
  full page from fragment.
- The app already leans on the exact features htmx documents: `hx-get` folder
  and pagination links, `hx-post` compose/settings, `hx-swap-oob` for realtime
  mailbox changes, and a long-poll endpoint (chosen over SSE because htmx does
  not own an EventSource transport; see the note in `internal/server/realtime.go`).
- Large corpus of mail/admin-shaped examples. This note reflects the
  **2.x-era** choice; the runtime was upgraded to htmx **4.0.0** in v0.4
  ([ADR-0012](adr/0012-htmx-4-runtime.md)) with upstream declaring 2.x support
  indefinite, so the corpus rationale still holds.
- Cost: hypermedia attributes are a smaller mental model than a reactive
  runtime, but the app needs nothing more.

## Vendored runtime

- **Version:** htmx 4.0.0.
- **Source URL:** <https://unpkg.com/htmx.org@4.0.0/dist/htmx.min.js>.
- **sha256:** `e484d9171a9db30a39c8f16e3d709d4137f3211c659f8e6125816635033d593f`.
- **SRI (sha384):**
  `sha384-BvJpBiO8Kh31EqtJe5DRIeWrHWnCGkwytKs9NKFi86Hhw96dEqdEMzZDeK9iEGTc` —
  verified against the published SRI for `htmx.min.js` when vendoring.

The file ships with the binary (ADR-0006); no CDN is referenced at runtime.

## datastar

- A viable alternative: server-sent events for updates, signals for client
  state, `data-*` attributes for bindings. Its SSE model would map naturally
  onto the realtime update bus.
- Rejected for v0.1 because it is younger and has a thinner corpus of
  mail-client-shaped examples, and its signal model invites client-side state
  that this app deliberately keeps on the server. The realtime path here is a
  long poll precisely because it needs no client runtime beyond htmx.
- Revisit if the realtime surface grows past what a long poll plus OOB swaps
  handles cleanly; the server-rendered fragments would carry over either way.

## The v1.5 boundary: fragments, native controls, one script

v1.5 turned the list into a triage surface (ADR-0017) without moving the client
model. The rule it applied, and the rule a later ticket should apply, is: a
server-rendered fragment first, a native control second, JavaScript only where
neither can express the state.

### What is a fragment

- **The list.** `GET /mail/messages` returns the `message-list` partial: the
  count line, the quick filter's Clear link, the rows, the Earlier divider, the
  pager, and the action bar's form. The quick filter swaps it with
  `hx-target="#message-list" hx-swap="outerHTML" hx-replace-url="true"`, which is
  why the filter state lives in the URL and why the count and the way out of the
  filter cannot go stale in the header above it.
- **Batch results.** Flag, Unflag, delete, move and the attention endpoints all
  answer with the re-rendered list, so the partition, the page, the active filter
  and the counts are the server's answer and not a client bookkeeping problem.
- **The confirmation.** Batch delete answers a **GET** with a confirmation view
  that replaces the pane and names the count and folder; the POST that follows
  renders the list. Nothing client-side decides what is about to be destroyed.
- **The search page.** `GET /mail/search` returns a whole page for a plain
  request and the results fragment for an htmx request, from the same result
  partial the pager and the chip links swap into `#mail-pane`, so the two render
  paths cannot drift.
- **The sidebar after a move.** The attention response carries the folder tree as
  an out-of-band swap beside the list (`hx-swap-oob`), the same mechanism the
  realtime poll already used, so a folder created by the click appears without a
  reload.

### What is native

The controls are the platform's, which is why the release adds so little script:
the help map is a `<dialog>` with `method="dialog"`; the move destination is a
nested, indented `<select>`; row selection is `<input type="checkbox">` inside the
list's form; the quick filter's chips are checkboxes behind pill labels; the
search page's extra criteria sit behind `<details>`; and every one of them has a
plain `href`/`method="get"` path for a browser with JavaScript off (Apply filter,
Search, the delete confirmation, a chip's removal, the pager).

### What `static/selection.js` owns

Exactly one piece of state: the selected UIDs, as a `Set` of the values the
checkboxes already carry, plus the folder they belong to. The script syncs the
boxes, writes the count, shows and hides the action bar, announces every change
of count through `#announce-polite`, and re-checks boxes after an htmx settle. It
posts nothing — the list's form does that — and it is not a store, a router or a
framework (ADR-0006, ADR-0017). `static/keyboard.js` reaches it through two
events (`webmail:selection-toggle` with a row, `webmail:selection-clear`) so `x`,
`;` and `Esc` take the same code path as the checkbox and the Clear button.

Selection is keyed by **folder + UID**, not by UID: the list root carries
`data-folder`, the folder is recorded when the set becomes non-empty, and a swap
into another folder clears the set first. A second mailbox that reuses a UID
therefore starts unchecked instead of inheriting a selection whose Flag would act
on the wrong message.

### Why a realtime OOB swap preserves the selection

The long poll re-renders the whole list out of band, so every checkbox in the DOM
is a new element and arrives unchecked. The `Set` does not live in the DOM, so it
survives; after `htmx:after:settle` the script re-checks the boxes for UIDs the
new list still shows and drops the ones it does not. That gives the two
behaviours the release promises: a refresh that only adds mail leaves a selection
being built intact, and a row that was deleted (here or elsewhere) leaves the set
silently instead of lingering to be acted on. A swap that leaves no list on
screen — an opened message, the delete confirmation — keeps the set, because the
rows are not gone, the list is only not rendered.

### The rest of the client additions

- `static/keyboard.js`: the new keys (`/`, `x`, `;`, `Esc`, `l`, `a`, `Ctrl+K`),
  the native help dialog's open/close and focus return, and the gate that makes an
  open dialog own the keyboard.
- `static/ui.js`: the footer's online/offline line, read from `navigator.onLine`
  and the browser's two events — no polling, no endpoint, no announcement of a
  state that did not change.

No new client state beyond that ephemeral selection: the filter, the page, the
search criteria and the remembered scope are URL parameters or a server-set
cookie, and every answer is HTML from the server.

## The v1.6 boundary: focus, history, recovery, confirmations

v1.6 keeps the fragment/native/script split and adds no new client state.
`static/selection.js` still owns the only `Set`; the changes below stay inside
`static/ui.js` and `static/keyboard.js`, and every new answer is still HTML from
the server.

### Focus after a self-replacing swap

`static/ui.js` already moved focus into a fragment marked `data-focus-after-swap`.
v1.6 makes the target explicit: a marked root may carry `data-focus-target` (or
contain a descendant with it), and that wins over the first heading. The message
list marks itself `data-focus-after-swap data-focus-target` **only** when the
request asks for it (`focus=list`), so a Back or pager swap lands focus on the
re-rendered list while a quick-filter swap keeps focus in the filter input. The
message view, the calendar section, the search results and the two new delete
confirmations are marked as focus-after-swap roots, so focus lands on their
heading rather than `<body>`.

### Deliberate history, without a client router

Message open, Previous/Next and Back now call `hx-push-url`, and Back pushes the
full page URL of the origin. The origin travels in the message URL as a `back`
parameter: a list origin carries the filtered list URL, a search origin carries
the full search URL, and `resolveBackTarget` accepts only a same-origin `/mail/`
path. A message opened from search therefore renders **Back to results** instead
of **Back to list**, and prev/next walk the results while carrying every
criterion and scope. When htmx restores a history entry it sends
`HX-History-Restore-Request`; `web.IsHTMX` deliberately excludes that header, so
a history restore gets the full page rather than a fragment.

### Compose: completion and draft recovery

A successful send no longer re-renders a status line inside the form; it renders
a separate `compose-sent` view (the summary, any `\Sent` filing warning, and the
next actions) and, for an htmx submit, retargets the enclosing `#compose`
section with `outerHTML`, which works both on a whole-page compose and inside
`#mail-pane`. The editable form
— and its Send button — is gone, so nothing can transmit the same message twice;
a failed send still swaps only the status region, keeping typed content and
chosen attachments.

The existing saved draft became discoverable and resumable. Compose shows a
notice naming the draft, with **Resume draft** and **Discard draft** actions;
resume refills recipients, subject, body and format, send identity, threading
headers and attachments. A resumed draft's attachments travel as hidden
`kept_attachment` fields (a file input cannot be pre-filled) and rejoin newly
chosen files under the same count and size caps; the request budget accounts for
the base64 expansion without raising the message cap. Discard is a
server-rendered confirmation step that deletes only the saved draft, leaving what
is typed in the form untouched.

### Keyboard focus, not ARIA

`j`/`k` now move DOM focus onto each row's `.message-link` while the row keeps
the `.selected` visual class; ordinary table rows no longer carry the unsupported
`aria-selected` attribute. Enter activates the focused link natively, `x`/`o`
take the same code path, and the cursor clamps at both ends. Inputs, dialogs and
the existing shortcuts are gated as before.

### Delete confirmations are a pattern, now complete

Sieve-script and calendar-event deletion each gained a server-rendered
confirmation view (`filter-delete-confirm`, `calendar-delete-confirm`) that names
the object, states the permanent effect, carries CSRF, and offers a Cancel that
restores the origin — the same GET-confirm/POST-act pattern message, contact and
identity deletion already used. The calendar confirmation re-asks the
occurrence-or-series scope for a recurring event so the destructive scope is
explicit where it is made.

### Mobile disclosure, not a hidden row

At phone width Reply stays primary and Reply all/Forward/Flag/Delete fold behind
a native `<details class="message-actions-more">` disclosure; above `48rem` the
same markup flattens with `display: contents` and the summary is hidden, so the
desktop action row is unchanged. The disclosure works with JavaScript off, every
action keeps its shortcut marker, and touch targets grow to `2.75rem` at phone
width without a new token.

## The v1.7 boundary: layout is CSS, the client model is unchanged

v1.7 is a layout release, so it adds nothing to the client model: no new
partial, no new htmx target, no new script and no new client state. Everything
below lives in `static/app.css` plus class-list and structure-only template
edits, which is why the fragment/native/script split of the two sections above
still describes the app exactly.

### The grammar is declared once

Geometry is a set of custom properties on `:root`, not a rule per component: the
shell measure, the prose/form/dialog measures, the control scale (with the
phone's second step), the quarter-rem spacing ladder, and the pane proportions.
A template therefore never carries a width, a height or a gap — a surface opts
into a measure or into the pane grid by its class, and `DESIGN.md` (`## Layout`)
records the five rules those properties encode. The seam tests read
`static/app.css` itself and assert that the surfaces the grammar enumerates
consume the properties rather than numbers of their own, so a literal that
drifts from its token — or a restated value the grammar does not sanction —
fails the suite instead of drifting quietly.

### The shell and the panes are geometry only

`#main` takes `max-width: var(--shell-measure)` and `margin-inline: auto`, so a
wide window shows a centred page; the offline banner and the status footer stay
outside it and full-bleed. `.mail-body` is the pane grid — a navigation sidebar
between `--pane-sidebar-min` and `--pane-sidebar-width` beside one flexible
column floored at `--pane-list-min` — and an opened message occupies that
flexible column in place of the list rather than claiming a third track.

That is deliberate: the swap targets and attributes are untouched, so
`#mail-pane`, `#message-list`, the `back` parameter, `hx-push-url` and the
history-restore handling all behave exactly as the v1.6 section above describes,
and opening a message never reflows the shell. Nothing in the client decides
which pane is on screen; the server still answers with the list, the message or
the search results, and `static/ui.js` still moves focus into whatever fragment
carries `data-focus-after-swap`.

### What the templates gained

- **The `.page` class on three roots.** Settings, contacts and filters gained one
  class each, so the shared account-page column (two form measures and a
  `--pane-gap`, centred in the shell) can carry them. Their ids, headings, swap
  targets and handlers are unchanged.
- **Explicit label pairs in the calendar form.** The event form now renders a
  `<label for>` beside its control and an `id` on the control, instead of nesting
  the control inside the label. The accessible name is the same either way; the
  difference is that each row can be laid out as a two-column grid, and the
  form's field names — everything the handler reads — are unchanged.
- **A `data-single-day` marker on the hour grid.** The server emits it only when
  it really rendered one day, which is what scopes the prose-measure rule; a week
  grid keeps the pane's width.

### One breakpoint, still

The only width query in the stylesheet is `max-width: 48rem`. Below it the mail
pane grid stacks, the folder pane becomes a chip strip, the message list becomes
the v1.10 single-line phone row — 44px tall with one line of text, adjacent rows
divided by a `--border` hairline (`TestAppCSSPhoneRowsAreSeparated`) — the search
page's two columns become one, the account pages drop to a single column, and the
shared control scale takes its second step. No second breakpoint was added; below
it the phone design is v1.6's rhythm plus v1.10's density work (the single-line
row, the folded chrome), and nothing else.

### How the rendered result is checked

The `baseline-ui` skill checks the grammar on templates, the focused CSS seam
tests check `static/app.css`, and the nested `tools/browser-smoke/cmd/shots` tool
captures the surfaces at 1440×900, 390×844 and 3072×1728 in both schemes and now
reports the document's `scrollWidth` against the viewport, so horizontal
overflow is measured rather than eyeballed. Browser smoke stays outside CI.

Two rules for a UI change, learned the hard way (details in
[`dev-environment.md`](dev-environment.md#gotchas-for-the-next-agent)): **use the
harness, not a hand-written `chromedp` probe** — an ad-hoc probe that leaves
stdout open deadlocks the shell it was launched from, and `timeout` does not
reap the child; and **know what is in the mailbox before you capture** — the
integration suite seeds and resets its corpus in `test1`'s own `FixtureCorpus`
folder, so a full `go test ./...` no longer empties the capture fixture, but
`curl /mail` still cannot exonerate an empty-looking page because the row list
comes from an envelope cache that reconciles on the page's first long poll.
Check the mailbox over IMAP (`SELECT INBOX` → `MESSAGES = 50`) and the render
through the app.

**Corrected 2026-11-19.** This paragraph used to say "re-seed before you
capture": `TestFixtureCorpusSeedAndReset` reset `test1`'s INBOX, so a screenshot
taken after a full suite run showed an empty mailbox. The fixture test now owns a
folder instead of INBOX, which removes the trap and the workaround with it.

## The v1.7.1 boundary: the URL names the page

v1.6 made message open, prev/next and Back deliberate history entries, but only
those: a folder selection, a pager step and a quick-filter refinement moved the
pane without ever writing a URL, and a whole-page message render answered with
the bare article instead of the mailbox. The two defects met in the reported
flow — select Archive, open a message, press Back, and the browser restored the
last URL it knew, `/mail`, which is INBOX.

The contract now, applied by ticket 01 and 02 of v1.7.1:

- **Folder selection pushes its page URL.** The folder anchor's `href` was
  already `/mail?folder=…`; it now carries `hx-push-url="true"`, so Back from a
  message returns to that folder. Attention folders ride the same anchor.
- **The pager keeps two URLs.** `hx-get` is the list fragment route (the swap),
  while `href` and `hx-push-url` are the mail page (`PrevPageURL`/`NextPageURL`).
  A browser without htmx therefore follows a page URL, not a fragment.
- **A quick-filter refinement replaces, it does not push.** The form sends a
  `refine=1` marker; the list route answers with `HX-Replace-Url` naming the mail
  page carrying the filter, so the address bar never holds `/mail/messages…`.
  The marker is not part of the URL.
- **A whole-page message is the mailbox.** `Renderer.Fragment` renders the
  message for the shell, and `mailPage.Pane`/`PaneLabel` place it in
  `#mail-pane`; the htmx path still receives only the message fragment. A history
  restore (htmx swaps the whole body) therefore lands on the same composition the
  user left.

Still out of scope, and unchanged: Compose, Settings, Filters, Contacts,
Calendar and Help render into the pane with no history entry, so Back leaves the
app rather than returning to the list; their whole-page renders have no shell.
Giving those surfaces URLs needs a shell that can host an arbitrary pane and a
decision about whether a pane is a location. The full audit, including the
defects this boundary does not fix, is
[`.scratch/webmail-v1.7.1/review-navigation-history.md`](../.scratch/webmail-v1.7.1/review-navigation-history.md).

## Service worker

The client is otherwise deliberately thin (ADR-0006), but v0.6 adds one
browser-side component: a service worker (`static/sw.js`, see
[ADR-0014](adr/0014-offline-service-worker.md)). It precaches the shell and
whole-page navigations so a visited page stays readable offline; it never
intercepts htmx fragments or mutations, because a fragment is an interactive
answer and a cached one would show the previous result for every click. A failed
fragment therefore surfaces as a network error, not a stale pane.

## Consequence for plugins

Because the transport is HTML fragments, a plugin contributes UI by serving a
server-rendered partial into a named container slot rather than by shipping a
client-side component. That keeps plugin UI inside the trusted server layer and
matches Roundcube's `template_container` model. See
[docs/plugins.md](plugins.md#ui-extension-design).
