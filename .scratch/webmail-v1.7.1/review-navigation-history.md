# Review — navigation, URLs and browser history

**Status:** review complete; drives tickets 01 and 02.
**Method:** static read of every `hx-*` attribute in `templates/partials/` (102
occurrences), the handlers in `internal/server/`, and a real-browser walk under
Chrome for Testing `chrome-headless-shell` (155.0.8059.39) against the dev app
(Postgres 55432, `:8080`, `test1` seeded with 50 fixtures). The browser walk
records `location`, `history.length` and the DOM after every step.

## The contract this app implies

1. The URL identifies the surface the user is looking at.
2. A navigation that takes the user somewhere new **pushes** a history entry; a
   refinement of the current surface (filter, page within the same folder)
   **replaces** it; a mutation (flag, delete, move, draft save) touches neither.
3. Any URL the app pushes or replaces must, loaded cold, render the same surface
   the user was looking at — with the application shell, not a bare fragment.
4. A history restore (`HX-History-Restore-Request`) is answered with a whole
   page, and htmx swaps it into the body; that page must satisfy (3).

Rule 4 is what v1.6 built (`docs/frontend.md`, "Deliberate history, without a
client router"). Rules 1–3 are what it assumes and never enforced.

## Surface-by-surface audit

| Surface | Markup | URL effect today | Verdict |
| --- | --- | --- | --- |
| Folder / attention-folder link | `folder-list.html:9` `hx-get=href hx-target=#main` | **none** — swaps `#main`, URL stays whatever it was | **broken**: no entry, URL lies |
| Message open | `message-list.html:48` `hx-push-url="true"` | pushes `/mail/message?…&back=…` | correct |
| Message prev / next | `message.html:80,81` `hx-push-url="true"` | pushes the neighbour's message URL | correct |
| Message Back to list/results | `message.html:82` `hx-push-url="{{.BackURL}}"` | pushes the full origin page URL | correct |
| List pager (newer/older) | `message-list.html:56,58` no push, `href` = fragment route | **none**; `href` itself is a fragment URL | **broken**: URL lies, and the no-JS fallback renders a shell-less bare list |
| Quick filter | `mail.html:47` `hx-replace-url="true"` | replaces with **`/mail/messages?…`** (the fragment route) | **broken**: the address bar becomes a fragment URL; reload/bookmark renders a shell-less bare list |
| Toolbar (Compose, Settings, Filters, Contacts, Calendar, Help) | `mail.html:6-16` `hx-get` → `#mail-pane` | none — pane swap, URL stays `/mail` | **deferred**: the URL cannot name a pane surface until those pages can render inside the shell (see below) |
| Search | `mail.html:7` plain `href` (no `hx-get`) | full document navigation to `/mail/search` | correct, but `search-page.html` renders its own bar, not the folder pane |
| Calendar internals (period, view, day cell, form) | `calendar.html` 30+ `hx-get`/`hx-post` → `#calendar` | none | **deferred**: period/view state is not URL state; calendar is a self-contained surface |
| Bulk / flag / move / delete / attention | `bulk-actions.html`, `actions.go` | none (swaps the list) | correct — mutations |
| Compose sent → "Back to Inbox" | `compose.html:125` `hx-get /mail` → `#main` | none; URL stays `/compose` | same defect as the folder link |
| Logout | `mail.html` `hx-post /logout` → `#main` | none (the response is the login page) | correct |

## Defect 1 — folder selection is invisible to the URL and to history

`FolderNode.Href()` is the right page URL (`/mail?folder=Sent`), and it is used
for both the `href` and the `hx-get`. But the anchor carries no
`hx-push-url`/`hx-replace-url`, so htmx swaps `#main` and leaves the location
alone, creating no history entry.

Measured walk (browser, real clicks):

```
01  list                 url=/mail                                   history=3  rows=50  (INBOX)
00b click "Sent"         url=/mail    (unchanged)                     history=3  rows=34
02  open message         url=/mail/message?back=%2Fmail%3Ffolder%3DSent%26page%3D1&folder=Sent&uid=34   history=4
03  browser BACK         url=/mail                                   history=4  rows=50  (INBOX)
```

This is the reported bug in its exact form: *go to Archive, open a message, Back
→ you are in the inbox.* The folder was never a history entry, so Back restores
the only entry there is — `/mail`, which means INBOX.

Note the message URL itself carries the right origin (`back=/mail?folder=Sent`),
so the in-app **Back to list** link is correct; only the browser's Back is
wrong. That asymmetry is why the bug survived review: the deliberate path was
tested, the address bar was not.

Same root cause on the pager and the quick filter (defect 2), and on the compose
"Back to Inbox" link.

## Defect 2 — the address bar can hold a fragment route

Two controls write a URL the server only answers as a fragment:

- the pager's `href` and htmx request are `/mail/messages?…` (`PrevURL`/`NextURL`
  → `pageURL`), with no push at all;
- the quick filter replaces the current entry with the *response* URL, which is
  that same fragment route.

`MessagePage.fullURL` already exists for exactly this reason and says so: *"the
href and history entry a message opened from the list returns to. The fragment
route is not a page: pushing it would reload as a bare list with no shell."*
It is used for the message `back` parameter and nowhere else.

Consequence: filter a folder, reload → `<main>` holds only the list fragment —
no toolbar, no folder pane. Same for a bookmark or a Back/Forward traversal into
that URL. It is also why the no-JS pager path is broken: the `href` a browser
without htmx follows is the fragment route.

## Defect 3 — a whole page of a message has no shell

`handleMailMessage` (`internal/server/message.go:270`) always renders the
`message` fragment; `base.html` wraps it as `<main id="main">{{.Body}}</main>`.
Only `mail.html` renders the app shell (toolbar, folder pane, `#mail-pane`, the
keyboard-help dialog). Measured: `GET /mail/message?…` without htmx headers
returns 5,819 bytes with **zero** occurrences of `mail-toolbar`, `folder-list`
or `mail-body`.

v1.6 answers a history restore with a whole page, and htmx swaps the whole body,
so a Forward — or a Back into a message from any other surface — replaces the
application with a bare `<article>`:

```
04  browser FORWARD      url=/mail/message?…   folders=0  #mail-pane absent  main > article.message-view
05  /calendar (full load) url=/calendar        folders=0
06  browser BACK         url=/mail/message?…   folders=0  main > article.message-view
```

The same is true of `/compose`, `/calendar`, `/settings`, `/contacts`,
`/filters` and `/help` loaded as documents. That is tolerable for a surface that
is only ever reached by htmx (it is a deep-link degradation), but the message
view is *pushed by the app*, so a browser traversal must land on the app.

**Why no test caught it.** `TestMessageViewHistoryRestoreRendersAFullPage`
(`internal/server/message_internal_test.go:785`) is documented as proving "a
fragment swapped into the body would drop the app shell", and then asserts only
`<!doctype html>` and the literal substring `"body"` — both true of the
shell-less page. It could not fail.

## Scope taken

**Ticket 01 — history and URL contract for the mailbox.**
Folder links push their page URL; the pager's `href` and pushed URL become the
full page URL while its `hx-get` stays the fragment route; the quick filter
replaces with the full page URL. Guarded by tests on the rendered markup and by
a browser check that Back returns to the folder the message was opened from.

**Ticket 02 — a message document is the mailbox.**
A non-htmx message render answers with the mail shell and the message in
`#mail-pane`, so the restore lands on the same composition the user left. The
existing guard test is strengthened to assert the shell it claims to assert.

## Deliberately out of scope (recorded, not silently dropped)

- **Pane surfaces keep no URL.** Compose, Settings, Filters, Contacts, Calendar
  and Help render into `#mail-pane` with no history entry, so Back leaves the
  app rather than returning to the list. Giving them URLs needs a shell that can
  host an arbitrary pane surface *and* a decision about whether a pane is a
  location; the page-only renders of those surfaces are shell-less for the same
  reason. Their own internal state (calendar period/view, contacts search,
  filters script) is likewise not URL state.
- **Calendar surface deep-links** (`/calendar?view=week&date=…`) remain
  fragment-shaped: the handler renders a whole `<section class="calendar">`
  page, not the shell.
- **The service-worker offline banner is lost after any body swap.** `pwa.js`
  inserts `#offline-banner` once at load; a history restore replaces the body and
  the banner does not come back until a real reload. Pre-existing, unrelated to
  the reported flows, and cheap to fix by re-running the insert on
  `htmx:after:settle` — but it belongs to the PWA lane, not this ticket.
- **`static/nav.js` runs once**, so after a restore the narrow-width shell
  adjustments (filter `<details>` closed, selected chip scrolled into view) do
  not re-apply.
