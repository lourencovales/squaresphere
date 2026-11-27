# Lane 2 — server / session / auth / config / entry points / plugin seam

Read-only quality audit. Ranked: correct → safe → load → tested → fast → lean.
Load assumed: one person's accounts, low concurrency, network-facing server.

Terms first use:
- **CSRF token** — a per-session secret that a form must echo back so another site cannot submit it for you.
- **Idle expiry** — killing a session whose `last_seen` is older than `session.idle_ttl`.
- **Eviction cap** — `session.max_per_user`, the number of live sessions one account may hold.
- **Level 2 (L2) cache** — the persisted `message_render` table behind the in-memory render cache.

---

## 1. correct — the session cap can delete the session that just logged in

**What**
`internal/server/login.go:249-257` calls `CapSessionsPerUser(userID, max)` straight after `Create`, and both stores pick the survivors with
`ORDER BY last_seen DESC, created_at DESC, id DESC` (`internal/session/session.go:143-160`, `internal/storage/sqlite/session.go:118-139`).
The caller's own session is never named, so it is kept only if it sorts first.

**Problem**
On SQLite both timestamps are `unixepoch()` — whole seconds (`internal/storage/sqlite/session.go:33-52`). Two logins in the same second tie, and the
tie-break falls to `id DESC`, which is a random base64 token. With `session.max_per_user = 1` on SQLite, one of the two rows is deleted at random:
a user who signs in on a phone and a laptop within the same second has a ~50% chance that the *fresh* session is the one deleted. The login
looks successful (cookie set, 302 to `/mail`), then the next request finds no row and bounces to `/login`. The same tie also makes "least
recently seen" arbitrary between sessions active in the same second, so a cap of 5 can drop the row the user is typing in.

**Fix**
Pass the new session id and exclude it: `CapSessionsPerUser(ctx, userID, max, keepID)` with `AND id <> $keep` in the inner `NOT IN`, then
`... ORDER BY last_seen DESC, created_at DESC, id DESC LIMIT $max`. Give the SQLite timestamp sub-second precision (`unixepoch('subsec')` or
store nanoseconds) so ordering stops being a coin flip. Both are small and both change together — the seam is in `internal/server/auth.go:134-136`,
`internal/storage/storage.go:76`, the two repositories, and the conformance test at `internal/storage/conformance/conformance.go:254`.

**If we skip**
A login that silently does not work, reachable only under the SQLite backend with a low cap. Auth correctness is the one thing the brief says
must be airtight, and this is the only case I found where a correct password produces a dead session.

---

## 2. safe — raw internal error text reaches a page, and the taxonomy gate cannot see it

**What**
`internal/server/invitation.go:565-578` (`invitationFailure`) ends in `default: return err.Error()`, and its one caller puts that string straight on
the page: `view.Invitation.Error = invitationFailure(actionErr)` (`internal/server/invitation.go:524`).
The gate that forbids exactly this — `internal/server/error_text_internal_test.go:78` — matches only `\.Error…= err.Error()` and `Message: err.Error()`,
so a `return err.Error()` helper passes it.

**Problem**
Concrete case: an RSVP "Accept" on a message whose `ORGANIZER` line carries an unusable address (e.g. `ORGANIZER:mailto:` or an address with a
stray comma). `sendReply` → `buildReply` → `compose.Write` fails by parsing the address (`internal/server/calendar_invite.go:356-381`), the error is
returned unwrapped (`internal/server/invitation.go:372-381`), and the banner renders `mail: invalid address "…"` — developer text plus the
attacker's own address string — in the "error" line of the message view. The package doc of `internal/uerr` and the gate's own comment both claim
this cannot happen ("There are no exceptions"). The page is the least harmful place for it (templates escape), but it is exactly the taxonomy hole
the repo believes it has closed.

**Fix**
Wrap the build step where the cause is known (`uerr.WithMessage(err, "The response email could not be prepared.")` in `sendReply`) and make the
`default` branch of `invitationFailure` return the generic sentence instead of `err.Error()`. Then widen the gate regex to
`err\.Error\(\)` inside any function whose name starts with `handle`/`render`/`…Failure` in non-test server files — or, cheapest and safest,
forbid `err.Error()` anywhere in the server package outside `_test.go` (today there are only two sites: `invitation.go:576` and
`filters.go:356`, the latter being a Sieve compile message that is deliberately shown verbatim).

**If we skip**
One leak path stays open and the gate keeps reporting "clean", so the next unwrapped error that reaches `invitationFailure` also lands on a page
with nobody the wiser.

---

## 3. correct + lean — `limits.page_size` is documented, validated, and never used

**What**
`limits.page_size` is in `config.example.toml:78`, documented in `README.md:193` ("Rows one message-list page and one OOB realtime swap render")
and `docs/configuration.md:169` ("Messages per list page"), env-overridable (`internal/config/config.go:517`) and validated
(`internal/config/config.go:668-670`). `cmd/webmail/main.go` never passes it to the server. The actual page size is the hardcoded
`defaultMessagePageSize = 50` (`internal/server/messages.go:22-23`) unless the *per-user* settings row has one (`messages.go:594-604`).

**Problem**
An operator who sets `limits.page_size = 200` for a big monitor gets 50-row pages, and the benchmark table in `README.md` claims a knob that does
nothing. The rule for "how many rows is a page" now lives in three places that disagree: the config key (ignored), the constant, and the user's
`settings.page_size`. `internal/server/realtime.go:161` even passes the constant to `reconcile` while the same response renders through
`messagePageSize(user)` — the same rule, two answers.

**Fix**
Pick one source. Cheapest correct wiring: add a `Server` field (e.g. `pageSize int` via `WithPageSize(cfg.Limits.PageSize)`) and make
`messagePageSize` fall back to it instead of `defaultMessagePageSize`; use `messagePageSize(user)` in `realtime.go:161` too. If the per-user
setting is meant to be the only knob, delete the config key, both doc rows, the validate block and the env override instead — deletion is smaller
and removes a lie.

**If we skip**
Operators tune a number that is inert, and the docs keep asserting performance behaviour the code does not produce.

---

## 4. correct — the saved-draft label ignores the reader's timezone

**What**
`internal/server/compose_draft.go:93`: `SavedLabel: dateLabel(draft.Date, nil)`. Every other date on screen is converted into the user's zone
(`internal/server/message.go:558` via `readerDateLabel(…, loc)`, `internal/server/messages.go:103-125` via `m.Location`).

**Problem**
`dateLabel` formats in whatever zone the timestamp already carries. A draft's `Date` is written from the server's clock at save time, so on a
UTC host a reader whose `settings.timezone` is `Europe/Lisbon` sees "Draft saved 2026-03-04 22:30" on the compose page while the same message
shows "23:30" everywhere else. The `loc` parameter of `dateLabel` now has exactly one caller, and it passes `nil`, so the signature documents a
capability nothing uses.

**Fix**
Thread `user.Location` into `savedDraft`/`draftNotice` (`compose_draft.go:63-95`) and call `dateLabel(draft.Date, user.Location)`; add a test
that sets a non-UTC location and asserts the label. (Or drop `dateLabel` and call `readerDateLabel`, which already exists.)

**If we skip**
One date on one surface is wrong by the UTC offset for every reader not on the server's zone — silent, because nothing fails.

---

## 5. tested — nothing fails if a CSRF guard is deleted from four mutating routes

**What**
Every POST handler is guarded (verified by reading all 26; `filters.go:374-400` centralises the filter writes). Coverage is per-handler
and incomplete: bad-token tests exist for delete/flag/bulk/attention/undo/send/compose-draft/discard/settings/identity-save/invitation/
load-images/calendar-save/calendar-delete/filter-save and `/logout`. There is **no** refusal test for
`POST /contacts/delete` (`internal/server/contacts.go:292`; the tests at `contacts_errors_internal_test.go:47-84` all send `csrf_token: csrf-1`),
`POST /settings/identities/delete` (`settings.go:415`), `POST /calendar/visibility` (`calendar.go:991`), or
`POST /filters/{check,activate,delete,build}` (`filters.go:187,210,312,336` — only `/filters/save` is tested, and the sharing of
`beginFilterWrite` is invisible to the test name).

**Problem**
The guard is one line in each handler; deleting it from `handleContactDelete` keeps the whole suite green, and the route would then accept a
cross-site form post that deletes a card. With one user this is the difference between "no writes without the session" and "any site can delete".

**Fix**
One table test in `internal/server` listing every POST route with a valid session and a wrong token, asserting 403 and (where a fake exists) that
the store was not called — `middleware_test.go` or `error_responses_internal_test.go` is the natural home. If the route list is not reachable
(`http.ServeMux` cannot be enumerated), mirror the repo's own idiom: a source gate like `error_text_internal_test.go:78` that scans
`func (s *Server) handle*` bodies for `ParseForm`/`PostFormValue` without a `validCSRF` or `beginFilterWrite` call.

**If we skip**
A silent authz hole is one careless edit away, and no test will say so.

---

## 6. load — four database round trips on every authenticated request, one of them a write

**What**
`requireAuth` → `loadUser` (`internal/server/auth.go:198-244`) does: `Sessions.Get` (SELECT), `touchSession` (UPDATE), `Users.GetUser` (SELECT),
`applyUserSettings` → `GetUserSettings` (SELECT). That is true for every htmx fragment, every image part, and every `/mail/updates` long-poll
re-arm (`internal/server/realtime.go:80-120`, one re-arm per 25 s per open tab).

**Problem**
A mail page that loads the shell, the list, two swaps and a part is ~5 requests = 20 queries + 5 UPDATEs before any mail work happens, and an idle
open tab keeps writing `sessions.last_seen` every 25 seconds forever. `auth.go:213-222` also carries a `sess.ExpiresAt.After(now)` branch that
cannot fire, because both `Get` implementations already filter `expires_at > now()` in SQL (`internal/session/session.go:97`,
`internal/storage/sqlite/session.go:57`) — a misleading extra check, not a cost.

**Fix**
Two small changes: (a) touch only when it matters — `loadUser` already has `sess.LastSeen`, so `if time.Since(sess.LastSeen) > idleTTL/20` (or a
flat 1 minute) skips the UPDATE for the long-poll re-arms and the burst of fragment requests that follow one click; idle expiry still measures
inactivity because the 12 h window is nowhere near a minute. (b) memoise `GetUserSettings` per user for a few seconds (or hang the needed fields
off the session row), so a fragment burst reads it once. Keep the unreachable expiry branch only if a store without SQL-side filtering is a real
case; otherwise delete it.

**If we skip**
Nothing breaks; the pool does 3-5x the work it needs to for every page, and the sessions table gets a row update per poll per tab.

---

## 7. fast — a calendar write renders the whole agenda twice

**What**
`handleCalendarSave` builds a full page before validating (`internal/server/calendar.go:620-624`, `buildPage`) and then builds another one after
the write (`calendar.go:669`). `handleCalendarDelete` does the same (`calendar.go:850` then `978`).

**Problem**
`calendarPage` loads every calendar, every visible calendar's events over the view window (CalDAV multiget / time-range query), the user's
preferences and identities, then expands recurrences. So one successful save or delete costs two complete CalDAV window loads, and a *rejected*
save costs one full load that only ever existed to render a validation message. On a large agenda this is the slowest thing on the page, and half
of it is thrown away.

**Fix**
Build the error/echo page lazily: replace the up-front `page := buildPage(...)` with the bits validation needs (`chosen calendars`, which needs
`ListCalendars` only) and call `buildPage` on the paths that render. That halves the cost of a write and removes the wasted load from the error
path.

**If we skip**
Writes stay ~2x more expensive than they need to be, on the surface where the user is already waiting for a CalDAV round trip.

---

## 8. load — toggling one calendar's visibility can lose another tab's toggle

**What**
`mergeCalendarPref` (`internal/server/calendar.go:1683-1706`) reads all prefs, replaces one entry, and writes the whole set back through
`SaveCalendarPrefs`, which `DELETE`s every row for the user and re-inserts (`internal/store/settings.go:102-126`).

**Problem**
Two tabs toggling different calendars at the same moment: both read the same old set, then both delete-and-insert, and the later write wins — the
earlier toggle is silently gone. Also the write is not idempotent under a retry, unlike every other settings write in the app (which are upserts).

**Fix**
Add a per-calendar upsert (`INSERT … ON CONFLICT (user_id, calendar_path) DO UPDATE`) to the store and call it from the handler; keep the
replace-all variant only for the code path that genuinely rewrites the set (if any). Failing that, wrap the read-modify-write in a transaction with
a `SELECT … FOR UPDATE` on the user's rows.

**If we skip**
A rare lost setting. Low severity, but it is the one place in the settings surface that is check-then-write rather than atomic.

---

## 9. lean — dead state and near-copies

Small, each independently deletable:

- **`sessions.ip` and `sessions.user_agent` are written and never read.** `login.go:227-233` stores both; nothing in `internal/server`,
  `internal/session` or either repository ever reads them for a decision (grep for `sess.IP`/`sess.UserAgent` finds only Create/Get plumbing).
  Either verify them in `loadUser` (an explicit decision — it would break mobile sessions that hop networks) or drop the columns, the
  `TruncateUserAgent` helper and its tests. Storing untrusted data nothing reads is pure cost.
- **`server.base_url` is validated and logged, never used.** `internal/config/config.go:534-536` fails startup over a malformed value;
  `cmd/webmail/main.go:237` prints it; the server ignores it (`internal/server/message.go:800-807` says so explicitly). Either consult it — the
  `requestOrigin` comment names exactly the future ticket that would — or drop the validation so operators are not refused at startup over a key
  with no effect.
- **`logSchemaTooNew` is duplicated verbatim** in `cmd/webmail/main.go:271-287` and `cmd/migrate/main.go:64-74`. One copy in a shared package
  (`internal/store` already owns `ErrSchemaTooNew`).
- **Three ways to say "the user's location, or UTC":** `locationName` (`settings.go:253-259`), `viewerLocation` (`calendar.go:1031-1038`) and
  `defaultTimezone` (`calendar.go:1864-1870`). The calendar calls `defaultTimezone` 16 times and `viewerLocation` 5 times for the same quantity.
  Keep `viewerLocation` plus one string formatter.
- **`dateLabel`'s `loc` parameter is dead** (one caller, passing `nil` — see finding 4); fold it into `readerDateLabel` or fix the caller.

**If we skip**
Nothing breaks; the surface keeps advertising capabilities it does not have, which is what made findings 3 and 4 hard to see.

---

## Not checked

- `internal/imap`, `internal/cache`, `internal/store` query plans, `internal/calendar` recurrence maths, `internal/sanitize` policy internals
  (other lanes' surfaces; I only read enough of them to judge a caller).
- The full `calendar.go` (2506 lines) and `contacts.go` beyond the handlers listed: calendar invite/occurrence write paths, recurrence override
  semantics, and iTIP sequencing were skimmed for CSRF/error-text only, not for correctness.
- `internal/web` renderer (template caching, `RenderStatus` buffering) — accepted on the comments' word.
- `cmd/webmail-rotate-key` and `internal/storage/migratestore` — read only their `main` shape, not their logic.
- Browser behaviour: whether the double-submit CSRF cookie survives a Safari/ITP reload, and whether `__Host-` is honoured behind the documented
  reverse proxy. Not testable here.
- `requestOrigin`'s accepted Host trust: I re-checked the three claims and they still hold — the origin only shapes the requester's own frame CSP,
  the render-cache key includes it (`message.go:504-508`), and the persisted L2 key excludes it only for the body, which contains no origin. I did
  not find a way to turn it into cross-user cache poisoning or CSP injection (a `Host` header cannot carry the space a `script-src` source list
  would need).
- SSRF: the leave redirector navigates nothing (`leave.go:79-94`), part URLs are same-origin and section-validated (`part.go:66,120`), DAV
  endpoints come from config, and cid images are rewritten to root-relative paths. I found no server-side fetch driven by message content.
- Load/perf measurement: no benchmarks were run; the per-request query counts above are read from the code, not profiled.

---

## Files read fully vs skimmed

Fully: `internal/server/routes.go`, `middleware.go`, `auth.go`, `login.go`, `leave.go`, `part.go`, `compose_draft.go`, `health.go`,
`internal/session/session.go`, `vault.go`, `rotate.go`, `internal/auth/auth.go`, `internal/plugins/hookbus.go`,
`internal/storage/sqlite/session.go`, `cmd/migrate/main.go`, `internal/store/identities.go`, `internal/uerr` (`message.go` + test).
Partly: `settings.go` (1-120, 190-633), `contacts.go` (160-420), `calendar.go` (~560-1080, 1681-1710, 1864-1870), `compose.go` (100-400),
`send.go` (60-140), `message.go` (470-913), `messages.go` (60-160, 420-618), `realtime.go` (1-200), `invitation.go` (1-60, 265-400, 460-632),
`filters.go` (300-470), `internal/config/config.go` (1-300, 530-687), `cmd/webmail/main.go` (80-299), `templates/partials/leave.html`,
`docs/plugins.md`.
