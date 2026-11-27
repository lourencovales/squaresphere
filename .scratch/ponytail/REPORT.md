What this repo does: A self-hosted webmail for one person's accounts, written in Go 1.27, whose
server renders htmx pages and whose storage speaks Postgres and SQLite from one SQL seam; it
talks IMAP, SMTP, CalDAV, CardDAV and ManageSieve to the user's own providers. Untrusted email
HTML is rendered inside a sandboxed frame. Load assumed: one user, low concurrency, a
background IMAP sync that runs continuously, and a network-facing server.

# Findings

## Must fix

### 1. A text attachment that has a filename is dropped

**What this is.** In `internal/mailparse/walk.go:146` — and in the same rule at
`internal/imap/open.go:256` — any `text/plain` or `text/html` part whose
`Content-Disposition` is missing or `inline` counts as message body text.

**Problem.** Only the first plain and first HTML part become the body, so a second part such as
`text/plain; name="log.txt"` is neither body nor attachment. The lane's probe returns
`Attachments=[]` for both the no-disposition and the `inline; filename=` shapes, so the file
vanishes from the UI with no attachment row and no download link. Older Outlook and several
list mailers send exactly that shape.

**Fix.** Treat a text part as an attachment when it carries `filename=` or `name=`, and require
"not named" for the body branch; doing it through one shared classifier (finding 13) fixes both
call sites in one edit.

**If we skip it.** A `.txt`, `.log` or `.csv` the reader mailed themselves never appears in the
webmail, nothing is logged, and it looks as if the sender forgot to attach it.

### 2. Deleting or moving one message makes the next sync re-fetch the whole folder

**What this is.** The sync decides whether a folder only needs a patch by arithmetic on
`mailbox_index.exists_count` (`internal/imap/incremental.go:52-59`), and only a sync ever
writes that column (`internal/cache/index.go:92-98`).

**Problem.** A local delete (`internal/imap/delete.go:136-140`) and a local move
(`internal/imap/move.go:172-176`) drop the affected message rows but leave the count, so the
next reconcile sees `exists = N-1` against an index saying `N` and picks the rebuild rung: wipe
the folder, then fetch every header again. Deleting one newsletter from a 5,000-message INBOX
costs 5,000 header fetches plus 5,000 upserts.

**Fix.** Add one index method, `RecordExpunge(ctx, userID, mailbox, uidValidity, n int)`,
issuing `UPDATE mailbox_index SET exists_count = exists_count - n` floored at zero, and call it
with `len(result.Expunged)` and `len(result.Moved)`.

**If we skip it.** The commonest triage action — delete, or move to Archive — silently turns
into a full folder re-fetch every time.

### 3. The rebuild runs inside the request's 60-second budget, so big folders never finish

**What this is.** A folder with no index row takes the cold-sync path, which writes one page on
the request and fills the rest from a detached 10-minute context; a folder that *has* an index
but whose ladder picks rebuild runs `Syncer.Sync` on the caller's own context
(`internal/imap/sync.go:249-257`), bounded at `coldSyncTimeout` = 60 s
(`internal/server/messages.go:25-27`).

**Problem.** In a 20,000-message folder a rebuild writes page 1, the deadline fires, `Sync`
returns an error and the page says "This folder could not be loaded." The index is left marked
`syncing` with about 50 rows, so the next render re-enters the cold path, which starts over —
`startColdSync` wipes again (`internal/imap/sync.go:312`). Every attempt re-wipes, so the folder
never converges and a browser refresh loop makes it worse.

**Fix.** When `chooseBranch` returns rebuild or wipe inside `CachedMessageStore.SyncFolder`, take
the same `flight.do` path the cold case uses; that path already means "page 1 written, fill runs
detached", so this is a branch deletion, not new machinery.

**If we skip it.** Folders above roughly one page per 60 seconds get permanently stuck wiping,
and the user sees an error page instead of a partial list.

### 4. The wipe is committed before the "syncing" mark, so a folder can be left blank-looking for good

**What this is.** `startColdSync` deletes every cached row (`internal/imap/sync.go:312`), then
lists the folder's UIDs, and only then writes the index row that marks the folder `syncing`
(`internal/imap/sync.go:331-334`). (Lane 1 and Lane 4 both reported this; their cases differ.)

**Problem.** Between those statements the index still says "complete, 50 messages" over zero
rows. A crash, cancelled request or dropped connection in that window persists the state, and
the next open sees unchanged UIDVALIDITY and HIGHESTMODSEQ, picks "valid", and reports the old
count over an empty list — a permanently blank folder that never repairs itself (Lane 4's case).
Even without a crash, every rebuild flashes an empty folder with no progress signal while
`UID SEARCH ALL` runs (Lane 1's case).

**Fix.** Move the `index.Update(cs.state(true))` call above `DeleteMailbox`, and leave
`syncing = true` set if the UID listing fails, so the gap shows "syncing 0 of M" and the ladder
repairs it on the next request.

**If we skip it.** One unlucky disconnect leaves a folder that looks empty with a plausible
message count, with no log line and no way to reproduce it.

### 5. The session cap can delete the session that just logged in

**What this is.** `internal/server/login.go:249-257` caps a user's sessions right after
creating one, and both stores keep the survivors chosen by
`ORDER BY last_seen DESC, created_at DESC, id DESC` (`internal/session/session.go:143-160`,
`internal/storage/sqlite/session.go:118-139`) without naming the caller's own row.

**Problem.** SQLite stores both timestamps as `unixepoch()`, i.e. whole seconds, so two logins in
the same second tie and the tie-break falls to `id`, a random token. With
`session.max_per_user = 1`, signing in on a phone and a laptop within a second gives roughly
even odds that the *fresh* session is the one deleted: cookie set, redirect to `/mail`, then
bounced back to `/login`.

**Fix.** Pass the new session id and exclude it (`CapSessionsPerUser(ctx, userID, max, keepID)`
with `AND id <> ?`), and give the SQLite timestamps sub-second precision so "least recently
seen" stops being a coin flip.

**If we skip it.** A correct password produces a dead session — the one place found where login
does not actually work.

### 6. Editing a contact deletes every address but the first

**What this is.** `writeAddress` builds one address and calls `card.SetAddress(next)`
(`internal/addressbook/addressbook.go:417`); in go-vcard v0.1.0 `SetAddress` replaces every
`ADR` property on the card.

**Problem.** The lane's probe: a card with `ADR;TYPE=home` and `ADR;TYPE=work` comes back with a
single ADR after any edit, including one that only adds a note, and the write replaces the whole
server copy. That contradicts the stated contract at `addressbook.go:66-72` ("an edit must
neither show nor drop them").

**Fix.** Edit the preferred ADR in place — `fields[0] = next.field()`, keeping the existing
parameters — the same technique `internal/calendar/reply.go:18` already uses for ATTENDEE, and
delete the field when everything is blank.

**If we skip it.** Contacts silently lose addresses on edit and the user blames the CardDAV
server.

### 7. Stopping an IDLE watcher can block forever while the realtime manager's lock is held

**What this is.** `Watcher.Stop` cancels and waits for its goroutine
(`internal/imap/watcher.go:145-153`), and that goroutine's cancellation branch closes the IDLE
command and then waits for its reply with no bound (`internal/imap/watcher.go:242-250`). The
manager calls it while holding its mutex (`internal/server/realtime_lifecycle.go:289-297`).

**Problem.** When the server or a middlebox drops the socket without a FIN (a laptop resumes, a
VPN flaps) the pending read never returns, so `Stop` blocks, the manager's lock stays held, and
every acquire from every open mail page for every user blocks behind it. Realtime dies until the
process restarts and the blocked handlers pile up.

**Fix.** Unblock the wait the way the pool already does in `boundedWait`
(`internal/imap/pool.go:388-403`) — close the client, or wait on the done channel with a short
timeout — and collect the victims under the lock but call `Stop` after unlocking it.

**If we skip it.** One dead socket wedges realtime for the whole install and nothing logs it,
because the blocker is a mutex rather than an error path.

### 8. Raw internal error text reaches a page, and the gate meant to stop it cannot see this shape

**What this is.** `invitationFailure`'s `default` branch returns `err.Error()`
(`internal/server/invitation.go:565-578`) and its caller puts that string straight on the page
(`internal/server/invitation.go:524`). The guard that forbids exactly this
(`internal/server/error_text_internal_test.go:78`) only matches `= err.Error()` assignments.

**Problem.** An RSVP on a message whose `ORGANIZER` line is unusable fails while building the
reply, and the banner shows `mail: invalid address "…"` — developer text plus the sender's own
string — even though the `internal/uerr` package doc and the gate both say this cannot happen.
The only two sites are `invitation.go:576` and the deliberate Sieve compile message at
`filters.go:356`.

**Fix.** Wrap the known cause with `uerr.WithMessage(err, "The response email could not be
prepared.")` in `sendReply`, return a generic sentence from the `default` branch, and widen the
gate to forbid `err.Error()` anywhere in the server package outside tests.

**If we skip it.** One leak stays open, the gate keeps reporting clean, and the next unwrapped
error lands on a page unnoticed too.

## Should fix

### 9. The Postgres date index does not match the ORDER BY every list and search uses

**What this is.** Every envelope read pages with
`ORDER BY internaldate DESC NULLS LAST, uid DESC` (`internal/cache/envelopes.go:205,259`,
`internal/cache/search.go:70,131`), but the index in both dialects is
`(user_id, mailbox, uidvalidity, internaldate DESC)`
(`migrations/postgres/0001_init.sql:63-64`).

**Problem.** SQLite sorts NULLs last under DESC, so its index matches; Postgres puts NULLs
*first* for a DESC key and has no `uid` tiebreak, so its index is not the query's order and the
planner must sort the whole mailbox range before applying LIMIT. A 50,000-message folder pays
that on every page and every search page. The DDL is byte-identical, so
`TestMigrationSetsMatchSchema` cannot see it.

**Fix.** One migration pair replacing the index with
`(user_id, mailbox, uidvalidity, internaldate DESC NULLS LAST, uid DESC)` in both sets, plus the
pinned index line in `migrations/schema_test.go:557`.

**If we skip it.** The layer whose whole job is a fast message list does a full sort per render,
and dev-sized folders never show it.

### 10. Every authenticated request does four database round trips, one of them a write

**What this is.** `requireAuth` → `loadUser` (`internal/server/auth.go:198-244`) runs a session
SELECT, a session UPDATE, a user SELECT and a settings SELECT — for every page fragment, every
part image, and every re-arm of the 25-second update poll
(`internal/server/realtime.go:80-120`).

**Problem.** A mail page with the shell, the list, two swaps and a part is about 20 queries and 5
UPDATEs before any mail work, and an idle open tab rewrites `sessions.last_seen` every 25
seconds forever. `auth.go:213-222` also checks `sess.ExpiresAt.After(now)`, which can never fire
because both session queries already filter on expiry in SQL.

**Fix.** Skip the update when the session was last seen under a minute ago (idle expiry is 12
hours, so it cannot notice), memoise the settings read for a few seconds, and delete the
unreachable expiry branch.

**If we skip it.** Nothing breaks; the pool does three to five times the work it needs per page
and the sessions table takes a write per poll per tab.

### 11. Two mail tabs on different folders keep tearing down each other's IDLE connection

**What this is.** At most two folders per user are watched, INBOX pinned, and acquiring a new
folder evicts the least recently used non-INBOX watcher
(`internal/server/realtime_lifecycle.go:236-258`). Each poll re-arm asks for a fresh watcher, and
a newly created watcher sets `started = true`, which triggers a full sync reconcile
(`internal/server/realtime.go:109-112`).

**Problem.** With tabs on INBOX and Archive, the Archive poll evicts a third folder's watcher,
dials, logs in, selects and reconciles; 25 seconds later the other poll does the same in
reverse. One dial plus login plus SELECT plus a sync ladder per folder per 25 seconds, from one
idle browser. The cap test asserts only the live count, so the churn is invisible.

**Fix.** Delete the eviction path: when the cap is reached, leave the requested folder unwatched
— the behaviour already implemented and tested for a cap of one
(`internal/server/realtime_lifecycle.go:244-248`).

**If we skip it.** Continuous re-dial and re-auth churn against the mail server, each round able
to escalate into a rebuild (findings 2 and 3).

### 12. Every message open re-does expensive work the render cache does not cover

**What this is.** Two calls sit outside the render cache on every open:
`sanitize.SelfDarkStyling(args.HTML)` (`internal/server/message.go:660`, three regular
expressions over the raw part, capped only by the 1 MiB part limit) and
`sanitize.MessageDocument(body, …)` (`internal/server/message.go:663`, a full parse, four tree
walks and a serialize).

**Problem.** Measured in the lane: 45 ms + 23 ms per 715 KB body and 138 ms + 68 ms per 2.1 MB,
paid again on every open including cache hits, against a documented "~0.28 ms" measured on a
1.6 KB message (`docs/benchmarks.md:35,237`). At the part cap one open is ~135 ms of sanitize
plus these two — for a body whose sanitized form is already cached.

**Fix.** Answer "does this mail style itself dark" once inside `Render` and store the boolean on
the cache entry, and cache the finished frame document under a key extended with its two
per-message inputs; the dark check can also drop from three regexes to one lowercased scan,
which the lane measured 30× faster.

**If we skip it.** Browsing a folder of large mail queues a core for 70–200 ms per open, and the
documented cost claim stays two to three orders of magnitude off for big mail.

### 13. Two copies of "is this part an attachment" already disagree

**What this is.** `internal/mailparse/walk.go:130-215` and `internal/imap/open.go:169,240` each
decide what counts as the body, what counts as an attachment, and which HTML part wins.

**Problem.** Probe-confirmed: for `multipart/alternative` holding plain text plus HTML A and
HTML B, `mailparse.Parse` returns B (last wins) while `selectTextParts` picks A (first wins); an
`image/png` with a `Content-ID` and no disposition is inline in one and not in the other, and
inline is rendered (`templates/partials/attachment-list.html:7`). Finding 1 has to be fixed in
both places.

**Fix.** Export one predicate from `mailparse` — `Classify(mediaType, disposition, params)` —
and call it from all three sites, with one test table.

**If we skip it.** Every MIME policy change needs two edits in two packages, and the attachment
list keeps differing by which path built the model.

### 14. A Sieve script name is quoted into a protocol line without a CR/LF check

**What this is.** `quote` (`internal/managesieve/client.go:833`) escapes only backslash and
double quote, and `PutScript`/`SetActive`/`DeleteScript` (`client.go:416`) pass it the free-form
form field `r.FormValue("name")` (`internal/server/filters.go:163`).

**Problem.** A name containing a line break emits extra command lines and desynchronises the
Sieve stream. The connection is cached per account and reused
(`internal/managesieve/manager.go:74-97`), so the break can poison a later request, not just this
one. The same package already rejects CR/LF for generated rules (`build.go:76-83`), so the two
quoting paths disagree.

**Fix.** Reject CR, LF and NUL at the top of those three commands, mirroring `build.go`, plus one
table test with a name containing `\r\n`.

**If we skip it.** A stray paste into the script-name box leaves the account's shared Sieve
connection desynced until it reconnects, and the next filter save fails with a confusing server
error.

### 15. Toggling one calendar's visibility can lose another tab's toggle

**What this is.** `mergeCalendarPref` (`internal/server/calendar.go:1683-1706`) reads every
calendar preference for the user, replaces one entry, and writes the whole set back through
`SaveCalendarPrefs`, which deletes every row and re-inserts it
(`internal/store/settings.go:102-126`, same shape in `internal/storage/sqlite/store.go:198`).
`mergeCalendarPref` is the only production caller. (Lane 2 and Lane 4 both reported this.)

**Problem.** Two tabs toggling different calendars read the same old set and both replace it, so
the later write silently drops the earlier toggle. Each replace is atomic, so a reader never
sees half a set — the bug is modelling "upsert one row" as "replace the set".

**Fix.** Add a single-row `UpsertCalendarPref` (`INSERT … ON CONFLICT (user_id, calendar_path)
DO UPDATE`) and call it from the handler; `SaveCalendarPrefs` then has no caller and can go,
removing a method from the storage seam.

**If we skip it.** A setting silently resets and reads to the user as "the colour keeps changing
on its own".

### 16. Nothing fails if the CSRF guard is deleted from seven mutating routes

**What this is.** A CSRF token is a per-session secret a form must echo back so another site
cannot submit it for you. Refusal tests exist for many routes, but not for
`POST /contacts/delete` (`internal/server/contacts.go:292`), `POST /settings/identities/delete`
(`internal/server/settings.go:415`), `POST /calendar/visibility`
(`internal/server/calendar.go:991`), or `POST /filters/{check,activate,delete,build}`
(`internal/server/filters.go:187,210,312,336`).

**Problem.** The guard is one line per handler, so deleting it from `handleContactDelete` leaves
the whole suite green while that route would accept a cross-site form post that deletes a card.
With one user, that guard is the whole of "no writes without the session".

**Fix.** One table test in `internal/server` listing every POST route with a valid session and a
wrong token, asserting 403 and that the store was not called — or, since routes cannot be
enumerated, a source gate in the style of `error_text_internal_test.go:78` that scans handler
bodies for form parsing without a CSRF check.

**If we skip it.** One careless edit opens a write path and no test will say so.

### 17. One calendar save or delete renders the whole agenda twice

**What this is.** `handleCalendarSave` builds a full page before validating
(`internal/server/calendar.go:620-624`) and again after the write (`:669`);
`handleCalendarDelete` does the same (`:850`, `:978`).

**Problem.** `calendarPage` loads every calendar, every visible calendar's events over the view
window (a CalDAV time-range query or multiget), preferences and identities, then expands
recurrences. A successful write therefore costs two full window loads, and a rejected write pays
one that existed only to render a validation message.

**Fix.** Build the echo page lazily — validation only needs the chosen calendars, which needs
the calendar list — and call `buildPage` only on the paths that render.

**If we skip it.** Writes stay about twice as expensive as they need to be, on the surface where
the user is already waiting for a CalDAV round trip.

## Nice to have

### 18. Seven schema columns nothing reads — and three of them hold a value that is wrong

**What this is.** `decode_state`, `decode_error` and `decode_attempts` are written by two
adapters and covered by conformance, but no template, handler or query reads them;
`mailbox_index.uid_list`, `sort_field`, `valid` and `envelope_cache.decode_last_attempt` are
never written at all (the migration comment at
`migrations/postgres/0010_envelope_decode_state.sql:23` admits "no writer sets it yet").

**Problem.** The bookkeeping serves a hand-written query the app never performs, and its value
is wrong twice over: an empty header section is recorded as a clean decode with empty subject
and sender (`internal/imap/envelope.go:86-101`, `internal/imap/sync.go:596-603`), and the
conflict rule keeps a failure mark forever (`internal/cache/envelopes.go:117-121`) while the
"attempts" column can only ever read 1.

**Fix.** Prefer deleting the three decode columns and their plumbing — keep the salvage
behaviour and the log line at `internal/imap/sync.go:425-434` — and drop the four never-written
columns from both migration sets and the copy tool
(`internal/storage/migratestore/tables.go:103-105,126`).

**If we skip it.** Every row write pays for columns nobody reads, and the next reader written
against them trusts a mark that cannot be cleared.

### 19. Dead exports with no caller

**What this is.** `store.Open` (`internal/store/store.go:111`), `Duration.MarshalText` and
`Duration.String` (`internal/config/config.go:42,50`), `RebuildSearchIndex`
(`internal/storage/sqlite/cache.go:401`, documented as the search-index repair path but called
only from its own test), `loadMigrations` (`internal/store/migrate.go:81`, test-only), and a
dangling comment about a symbol that no longer exists
(`internal/storage/storage.go:24-26`).

**Problem.** `deadcode -test ./...` plus grep finds no caller for any of them. `store.Open`
invites a second way to build a pool with the sizing derivation skipped, and the search-index
repair path cannot be reached by an operator or a sweep.

**Fix.** Delete `store.Open`, both `Duration` methods, `loadMigrations` (repointing its two test
callers) and the stale comment; either wire `RebuildSearchIndex` into the maintenance sweep or
delete it.

**If we skip it.** Someone builds a pool the wrong way, and a repair path stays documentation
that looks like code.

### 20. Postgres writes its filter predicates four times where SQLite factored them once

**What this is.** The same JSON text predicate, flag masks and ordering appear inline in
`ListFiltered` (`internal/cache/envelopes.go:246-263`), `CountFiltered` (`:269-287`), `Search`
(`internal/cache/search.go:57-68`) and `SearchAll` (`:114-127`). SQLite builds each once
(`internal/storage/sqlite/cache.go:240-259,296-335`). (Lane 1 and Lane 4 both reported this;
Lane 4 found the two search sites as well.)

**Problem.** The header count and the rows it labels must agree — the comments say so — but on
Postgres that is a promise kept by hand in four places, and the conformance suite compares
dialects, so a Postgres-only drift between the pair would pass unnoticed.

**Fix.** Extract `listFilterConds` and `searchConds` in `internal/cache`, mirroring SQLite's, so
each predicate exists once.

**If we skip it.** A page can say "3 matches" over a list of 2, with no test standing in the way.

15 smaller lane findings were dropped to stay at 20: dead config and stored state
(`limits.page_size`, `server.base_url`, `sessions.ip`/`user_agent`), the lookahead fetch, the
third sanitize policy copy, the dark-mode false positive, the duplicated helpers (schema-too-new
logging, the maintenance sweep, the config env parsers, the three "user's timezone" helpers),
the service-worker precache drift, the missing lint config, the god-file split judgement, and the
`make dev` doc line. Several of them are further one-commit deletions, so the lean figure below
counts only what this report keeps.

Verdict: a sound, unusually well-tested app whose real bugs cluster where the cache, the sync
ladder and the request deadline meet — fix 1–8, then 12, before adding features.

Lean: -~225 lines, -0 dependencies possible.

Not checked: no database was started, no tests or benchmarks were run, and no Postgres
conformance leg, real SMTP relay or live Pigeonhole server was available, so every dialect,
wire-protocol and timing claim is read from code, DDL or a single-run measurement. IMAP paths
outside `sync.go`, `incremental.go`, `watcher.go`, `pool.go`, `move.go`, `envelope.go` and
`open.go` were not audited — `part.go`, `search.go`, `folders.go`, `quota.go`, `sent.go`,
`drafts.go`, `registry.go`, `client.go`, the pool's per-account connection budget, and the
message-open fetch cost. Search and FTS internals were skimmed: `internal/cache/search.go`, the
`SetFlags`/search tail of `internal/storage/sqlite/cache.go`, the FTS trigger and migration SQL,
and the full `internal/storage/conformance/conformance.go`. Not verified: cross-dialect ordering
for a non-UTC `INTERNALDATE`, and whether a valid UTF-8 body mislabelled as latin-1 is handled
as documented. Calendar was only partly read: invite and occurrence write paths, recurrence
maths in `internal/calendar`, `calendar/event.go` beyond lines 320-470, `calendar/reply.go`
beyond the cancel ledger, and the parts of `internal/server/calendar.go` outside the preference
and handler sections. Mail was partly read: `addressbook/discovery.go` and `cache.go`, the
SMTP client against a real relay (unit tests fake the connection), the ManageSieve state machine
beyond the quoting and manager code, and no `govulncheck` run against the dependency versions.
Server was partly read: the `internal/web` renderer, `cmd/webmail-rotate-key` and
`internal/storage/migratestore` logic, `bulk.go`, `matches.go`, `actions.go`, `contacts.go`
beyond its handlers, and `message.go` beyond the open path. Client-side was not checked:
`app.css` visual correctness, `static/*.js` behaviour, offline mode, and whether the CSRF cookie
survives Safari/ITP or `__Host-` works behind the documented reverse proxy. Tests and tooling
were not exercised: `tests/faketier`, `tests/integration`, and `tools/browser-smoke` (read for
structure only). Release and deployment prose was read only where it mentions the schema gate.
