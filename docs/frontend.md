# How the client works

The UI is server-rendered: Go's `html/template` plus two vendored runtime files,
htmx 4.0.2 at `static/htmx.min.js` (sha256
`fd25ba3fe5e44768756f23862a6daa4f928192199a121e825e882e719bc8aabd`) and its
first-party SSE extension at `static/ext/hx-sse.min.js` (sha256
`650d88a96a017a50ca0e16ffcf8663ca9ebd12a7e2e73ab22086540e5924ce5f`), shipped in
the binary with no CDN and no frontend build step. htmx is Zero-Clause BSD, which
asks for no attribution; its licence text is vendored beside it at
`static/htmx.LICENSE` and covers the extension file, which is from the same
project and release.

The `templates/` directory is excluded from HTML linting (`.pi-lens.json`
`ignore`): the HTML linter parses Go template actions as text, so every
templated attribute reads as an unescaped character and every script tag's
close as orphaned — dozens of false positives per file, with no templated line
that passes. The exemption is re-read whenever the surface moves: a plain-HTML
file added under `templates/` would want linting back, and the `ignore` entry
is the first thing to revisit if the linter gains template awareness.
What comes back is chosen from
the request header, not from a second route: `HX-Request: true` gets the fragment
the handler rendered, anything else that same fragment wrapped in the shell
(`internal/web.IsHTMX`, `Renderer.RenderPage`).

The decisions behind this shape are in the ADRs and are not argued here: htmx
rather than datastar ([ADR-0006](adr/0006-htmx-server-rendered.md),
[ADR-0012](adr/0012-htmx-4-runtime.md)), the interaction model
([ADR-0017](adr/0017-v1.5-interaction-model.md)), the two CSP scopes that keep a
message body sandboxed in its own iframe ([ADR-0005](adr/0005-two-csp-scopes.md),
[ADR-0009](adr/0009-message-frame-csp-origin.md)) and the design language
([ADR-0018](adr/0018-design-language-evolution.md)).

## The scripts

`templates/base.html` is the only template that loads one, and it loads twelve,
all `defer`, all at content-addressed `/static/<hash>/` URLs. Each owns one
thing:

| script | what it owns |
| --- | --- |
| `htmx.min.js` | the runtime: attribute requests, `hx-select`, out-of-band swaps, history |
| `ext/hx-sse.min.js` | the SSE extension: holds the realtime stream open, reconnects with backoff, replays via `Last-Event-ID` |
| `compose.js` | cancels a queued draft autosave once a send has succeeded |
| `dialog-guard.js` | the page's open-modal counter; the next two files ask it |
| `keyboard.js` | every shortcut, the Esc ladder, revealing the mode bar |
| `realtime.js` | gates the stream's change events: drops them under a modal (with one catch-up refresh on close) and while a compose form owns the pane |
| `nav.js` | phone shaping: closes the quick filter, centres the current folder chip |
| `session-menu.js` | the app bar's session disclosure: Escape, `aria-expanded` |
| `ui.js` | live-region announcements, post-swap focus, `aria-busy`, error/field pairing |
| `toast.js` | removes the undo toast after the server's 30s undo window |
| `selection.js` | the selection — see [Selection](#selection) |
| `calendar-alarms.js` | hands pending reminders to the service worker |
| `pwa.js` | registers the worker, draws the offline banner, signals session end |

`static/sw.js` has no `<script>` tag: `pwa.js` registers it at scope `/`. A file
that must also act on a fragment the server swapped in re-registers after the
swap (`dialog-guard.js` through `data-dialog-guard`, `nav.js` on the folder
strip), rather than a page-level hook owning every fragment.

## What is a fragment, what is native

The order is fixed (ADR-0017): a server-rendered fragment first, a native control
second, script only where neither can express the state. So a control works with
JavaScript off — every one carries a plain `href` or a form `method`/`action`,
and the filter row adds a `<noscript>` Apply button.

What is a **fragment**:

- **The list.** `GET /mail/messages` answers the `message-list` partial: the
  count line, the Clear link, the rows, the pager, the action bar's form. Every
  list mutation (flag, unflag, delete, move, attention) answers that same
  partial, so the partition, page, filter and counts are the server's answer. A
  whole-page answer is carved down with `hx-select="#message-list"`; a fragment
  answer is swapped as it comes and names no `hx-select`.
- **The confirmations.** Message, batch, identity, contact and calendar
  deletion each answer a **GET** naming the object and its permanent effect, and
  the **POST** that follows renders the result (`GET /mail/bulk/delete/confirm`
  → `POST /mail/bulk/delete`, and the same pair on the other five).
- **The realtime answer.** The stream (`GET /mail/events`) carries named
  `squaresphere:change` events naming the mailbox that changed; the page's own
  elements re-fetch their regions from the view state they carry, so a change
  anywhere in the mailbox updates regions away from the connection element
  without a server-rendered swap ever going stale.
- **The search results.** `GET /mail/search` answers a whole page for a plain
  request and the results fragment for an htmx one, from one partial.

What is **native**: the help map is a `<dialog>` closed by a `method="dialog"`
form; the move destination is a `<select>`; rows are `<input type="checkbox">`
inside the list's form; the filter chips are checkboxes behind pill labels;
disclosures (the filter criteria, the message's lower-frequency actions, the app
bar's session menu) are `<details>`.

## Selection

`static/selection.js` owns the only client-side state in the app: a `Set` of the
selected UIDs, as the values the checkboxes already carry. It syncs the boxes,
writes the count, shows and hides the action bar, announces every change through
`#announce-polite`, and posts nothing — the list's form does that. `keyboard.js`
reaches it through two events (`squaresphere:selection-toggle`,
`squaresphere:selection-clear`), so `x` and `Esc` take the checkbox's and Clear's path.

The set is keyed by **folder + UID**: the list root carries `data-folder`, the
folder is recorded when the set becomes non-empty, and a list rendered for
another folder clears the set first, so a second mailbox reusing a UID starts
unchecked instead of inheriting a selection whose Flag would act on the wrong
message. The set lives outside the DOM, so the realtime swap — which replaces
every row with a fresh, unchecked element — leaves it intact; after
`htmx:after:settle` the boxes still on screen are re-checked and the UIDs that
are gone are dropped. A refresh that only adds mail keeps a selection being
built; a row deleted here or elsewhere leaves the set silently.

## Focus after a self-replacing swap

Where a swap replaces the control that opened it, the fragment's root carries
`data-focus-after-swap` and `static/ui.js` moves focus into it, because the
element the user was on no longer exists. The target is explicit and the order is
fixed: the marked root's own `data-focus-target`, or a descendant carrying it (a
region with no heading of its own, such as the message list); otherwise the
root's first heading; otherwise `#main`.

The marker is opt-in per surface, never a default: a folder switch only
re-renders the list under the link, so htmx restores focus to that link by id and
nothing here fires. The message list marks itself
`data-focus-after-swap data-focus-target` only when the request asks for it
(`focus=list`), so a Back or pager swap lands focus on the re-rendered list while
a quick-filter refinement keeps focus in the filter field. The message view, the
search results, the calendar, settings, contacts, compose-sent and the
delete confirmations are marked roots, so a swap never drops focus to `<body>`.
`internal/server/swap_census_test.go` is the guard: it lists every htmx site with
its target, swap and answer shape, and fails on an undeclared new one.

## History: the URL names the page

Every navigation writes the URL a reader would bookmark, and no client router
exists — each answer is HTML from the server.

- **Folder selection, message open, Previous/Next and Back push.** The folder
  anchor and the row's `.message-link` carry `hx-push-url` beside their `hx-get`,
  so Back from a message returns to that folder. Back pushes the origin's page
  URL, which travels in the message URL as a `back` parameter: a list origin
  carries the filtered list URL, a search origin the full search URL, and
  `resolveBackTarget` accepts only a same-origin `/mail/` path.
- **The pager keeps two URLs.** `hx-get` is the fragment route (the swap), while
  `href` and `hx-push-url` are the mail page (`PrevPageURL`/`NextPageURL`); a
  browser without htmx follows the page, not the fragment.
- **A quick-filter refinement replaces, it does not push.** The form sends a
  `refine=1` marker; the list route answers `HX-Replace-Url` naming the mail page
  carrying the filter, so the address bar never holds `/mail/messages…` and the
  marker itself never reaches the URL.
- **A history restore is not an htmx request.** htmx sends
  `HX-History-Restore-Request` and no `HX-Request`, so `web.IsHTMX` declines it
  and the restore gets a whole page — the composition the user left.
- **Compose is the one surface with no history entry**: it swaps `#mail-pane` and
  pushes nothing, so Back leaves the mailbox rather than reopening the draft.
  Settings, Contacts, Calendar and Search are locations, reached by a
  plain link or a pushed swap, each rendering one document.

## The service worker

`static/sw.js` ([ADR-0014](adr/0014-offline-service-worker.md)) caches public
static assets only. The shell it precaches (the stylesheet, some of the scripts,
the icons, `manifest.webmanifest`, `offline.html`) is served cache-first, and a
same-origin `/static/` miss fills the cache on the way through. It deliberately
refuses everything else: a navigation goes to the network every time and is never
stored, because a rendered page is authenticated content carrying message text
and a session CSRF token; when the network is gone the worker answers
`offline.html`, which says mail is not available offline. htmx fragments are not
intercepted — a cached fragment would show the previous result for every click —
and non-GET and cross-origin requests are left alone. Caches older versions
filled with rendered mail are deleted on activate and again on every session-end
signal, which `static/pwa.js` posts from a sign-out, a sign-in and the appearance
of the sign-in form.

## One breakpoint

The stylesheet has one layout breakpoint, `max-width: 48rem`, and `static/nav.js`
watches the same number. Below it the mail pane grid stacks, the folder pane
becomes a chip strip, the message row becomes the single line of the phone row,
the calendar's month grid becomes one column of days, the account pages drop to
one column, the message view folds its lower-frequency actions behind a
`<details>`, and the control scale takes its second step
(`--control-height-touch`).

Two component-scoped width queries sit beside it, both derived from their own
measures rather than chosen: the app bar's session menu folds at `44rem`, where
its row would otherwise wrap, and the contacts page splits at `50.25rem`, the
width at which form, gap and list floor first fit its column.
