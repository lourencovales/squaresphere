# 16: A mode switch is a location, not a pane swap

**Status:** resolved
**Type:** task
**Blocked by:** (none)

Reported by the maintainer: switching to the calendar leaves the URL unchanged, so a refresh
(or a browser Back/Forward) returns to the inbox, or to the message the user had open. The
browser's history state does not describe where the user is.

## Diagnosis

Every mode the mailbox toolbar can switch to is a real route and a real page. The defect is
in the anchor, not in the route or the handler.

**The nav** — `templates/partials/mail.html:8-12` (the toolbar row) and
`templates/partials/mail.html:18-22` (the same five links again in the phone `<details>` menu):

```html
<a class="mail-calendar" href="/calendar" hx-get="/calendar" hx-target="#mail-pane" hx-swap="innerHTML">Calendar</a>
```

The `href` is right (scripting off still navigates to `/calendar`), and the `hx-get` is right,
but the swap carries **no `hx-push-url`**. htmx 4 (`static/htmx.min.js`, `hx-push-url` read in
`determineMethodAndAction`/`push` handling) only touches history for a request that asks it to,
so the address bar keeps whatever the mail page holds: `/mail`, or `/mail/message?folder=…&uid=…`
when a message is open — which is why a refresh returns to the inbox *or* to the opened message.
Two navigations, one history entry.

**The routes already exist and already render a page.** `internal/server/routes.go:101`
(`/settings`), `:107` (`/help`), `:110` (`/contacts`), `:119` (`/calendar`), `:129` (`/filters`).
Their handlers call `s.render.Render`, and `internal/web/render.go:78-96` decides full page vs
fragment from `HX-Request` alone (`IsHTMX`, `internal/web/render.go:71-73`, deliberately excludes
`HX-History-Restore-Request`). So a direct GET of `/calendar` already wraps the calendar surface
in `templates/base.html`, and a history restore gets that same document. Nothing has to be added
to the server.

**The correct patterns are already in this tree**, and this ticket only has to take them:

| surface | how it addresses | where |
| --- | --- | --- |
| folder switch | `hx-push-url="true"` + `hx-target="#main"` | `templates/partials/folder-list.html:10-13` |
| list pager | `hx-push-url="<page URL>"`, `hx-get` the fragment route | `templates/partials/message-list.html` (`message-pager`) |
| open message / back | `hx-push-url="{{.BackURL}}"` | `templates/partials/message.html:9` |
| section back link | `hx-target="#main"` + `hx-push-url="true"` | `templates/partials/settings.html:3` and its siblings |
| **mode nav** | `href` + `hx-get` + `hx-target`, **no push** | `templates/partials/mail.html:8-12`, `:18-22` |

**Broken vs already correct, per view:**

- **Broken, identically, all five:** Calendar, Settings, Filters, Contacts, Keyboard shortcuts
  (`/help`) — ten anchors (five wide, five in the phone menu), none pushes.
- **Correct:** Search (`templates/partials/mail.html:7`) is a plain `<a href>` with no `hx-get`,
  so it is an ordinary document navigation and the URL is right. Folders, pager, opening a
  message and the message's back link all push (ticket v1.7.1/01 and the folder fix).
- **Deliberately untouched:** the Compose button (`templates/partials/mail.html:6`) also swaps
  into `#mail-pane` without a URL. That is not this bug: a compose form is mid-task state with
  its own recovery path (`/compose/draft`, `/compose/draft/resume`), and giving it a history
  entry is a separate product question. Recorded here, not changed.

**Why the fix is `hx-push-url` and not a different swap target.** The calendar has two homes on
purpose — `static/app.css:2447-2452` says so ("The calendar is one surface with two homes: the
standalone /calendar page … and the mail pane, where an htmx swap drops it inside a panel that is
already padded"), and `static/app.css:2465-2478` styles both. Retargeting the nav at `#main`
would delete the pane home and change what a click looks like; the CSS work in ticket 15/13 is
built on both homes existing. So the mode views keep `hx-target="#mail-pane"`, and only the
history entry is added. The consequence is stated plainly: a click renders the surface inside the
pane, while a refresh of the pushed URL renders it as the standalone page — the two homes the
stylesheet already describes. The URL is truthful either way, and the view on screen after
Back/Forward is the one the URL names.

## Acceptance

- Each of the five mode links (both copies) states its URL in `href` and pushes it with
  `hx-push-url="true"`, keeping `hx-target="#mail-pane"`.
- A direct GET of each mode URL renders the full document (`<!doctype html>`, `<main id="main">`)
  carrying that surface's `data-mode`, so the footer's keymap bar shows that mode's group; the same
  URL under `HX-Request` returns only the fragment.
- Browser: Calendar → URL is `/calendar`; refresh → the calendar renders, not the inbox; Back →
  mail again. Same for the sibling views.
- No `app.css` / calendar-CSS edit (ticket 15's surface).
- `go build ./... && go vet ./... && go test ./internal/server/ -count=1`.

## Files likely touched

`templates/partials/mail.html`, a new `internal/server/mode_nav_internal_test.go`.

## Comments

**Verification environment, 2026-11-27 (worth knowing before re-running the probe).** The
first browser-smoke run failed this ticket's check with "the address bar shows /calendar but the
pane still renders the mail list", and every check after it failed with `context deadline
exceeded`. The cause was the environment, not the page: the probe logs in as `test1`, a shared
account, and `session.max_per_user = 5` evicts the least-recently-seen session on each login. Two
other lanes were logging in as `test1` every few seconds, so this lane's session was being deleted
under it — `SELECT count(*) FROM sessions` showed five rows for one user, all seconds old, and the
app log showed `/mail/updates` returning `303` one second before the calendar request. Re-running
the same probe against `test2` (this lane's own account, per `dev-environment.md`) passed every
time: three runs, 0 `FAIL`. The failure mode itself is pre-existing and outside this ticket — a
session that dies mid-request leaves an htmx link's history push applied with no swap, exactly as
it does for the folder links, the pager and the message links — so it is recorded here rather than
fixed.

## Implementation note

**Change.** `templates/partials/mail.html:8-12` and `:18-22` — the five mode anchors in the toolbar
row and in the phone `<details>` menu each gain `hx-push-url="true"`, keeping their `href` (the
no-JS path) and their `hx-target="#mail-pane"`. Nothing else changed: the routes, the handlers and
`internal/web/render.go`'s full-page-vs-fragment decision were already right, which is what the
second test below proves.

**Tests.** `internal/server/mode_nav_internal_test.go` (red first: the link test failed on all ten
anchors, naming each one as missing `hx-push-url="true"`):

- `TestModeNavigationLinksStateAndPushTheirURL` renders the `mail` template and, for each of the
  five modes, requires exactly two anchors (toolbar + phone menu) carrying `href`, `hx-get`,
  `hx-target="#mail-pane"` and `hx-push-url="true"`.
- `TestModeRoutesRenderTheirOwnFullPageOnADirectGET` drives the real handlers for `/settings`,
  `/filters`, `/contacts`, `/calendar`, `/help` (plus `/mail` as the contrast row) and requires a
  direct GET to return `<!doctype html>` + `<main id="main">` + that surface's own
  `data-mode="<mode>"`, and the same URL under `HX-Request` to return only the fragment, still
  naming its mode. This is what makes the pushed URL a page: a refresh or a history restore gets
  the view, and the footer's mode bar follows it.

**Browser (real Chrome for Testing `chrome-headless-shell`, `cmd/smoke` against a server built from
this tree on `:8083`, three runs, 0 `FAIL`).** `MODE-NAV` — new check, `cmd/smoke/main.go` — reports:

> clicking each mode pushed its own URL (/settings, /filters, /contacts, /calendar, /help) with the
> mode bar following, Back restored /mail each time, and a reload of /calendar rendered the
> calendar, not the inbox

so the reported path is covered end to end: click Calendar → `/calendar`; reload → the calendar,
not the inbox; Back → the mail view; and the same for the four sibling views that were broken the
same way. The check reads `#main [data-mode]` and the visible `.mode-group`, not the anchor markup,
so it fails if the surface or the bar stops agreeing with the URL. `/tmp/smoke16b.log` (run 1),
`/tmp/smoke16b-1.log`, `/tmp/smoke16b-2.log` are the run outputs; they are in `/tmp` because a bulk
log is re-derivable, per the evidence policy.

**Gate.** `go build ./...` ok, `go vet ./...` ok, `go test ./internal/server/ -count=1` ok (5.0s).
The nested module: `go vet ./...` and `go build ./cmd/smoke` ok.

