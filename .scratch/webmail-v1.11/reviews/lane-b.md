# Review — lane B (tickets 05, 08, 10, 16, 17)

Lane worktree `/home/claude/webmail-v1.11-lane-b`, branch `v1.11-lane-b`, based on
`b449993`. Landed on `ponytail-audit` as merge `1b96eab`, third of the four.

Review verdict: **OK with P2 notes**; no P0/P1. Two of the P2s were addressed by
follow-up commits on the branch before landing: ticket 08's gate now catches
`Error()` on any identifier rather than the literal receiver `err` (`19f39bf`),
and ticket 16's zero-store-call assertion was widened. The remaining P2s are
recorded in the verdict below.

The lane's own `review/` and `report/` directories were untracked in its
worktree, so this file is the consolidated record; the transient
`review/inputs.md` patch dump is not kept.

## Lane report

## Lane B report — tickets 05, 08, 10, 16, 17

Worktree `/home/claude/webmail-v1.11-lane-b`, branch `v1.11-lane-b`, off
`b449993`. Nothing pushed, nothing merged.

| Ticket | Status |
|--------|--------|
| 05 | done (2 commits) — the grant was extended to `internal/storage/storage.go` and `internal/storage/conformance/conformance.go`, both in the ticket's own file list |
| 08 | done (2 commits) |
| 10 | done, settings read **not** memoised — the trace measured one read per request (2 commits) |
| 16 | done (2 commits) |
| 17 | done (2 commits) |

---

### 05 — the session cap can evict the fresh session

**Reproduction (commit `8ae7d7f`).** The seam carries the id
(`CapSessionsPerUser(ctx, userID, max, keepID string)`) across
`storage.SessionStore`, `server.SessionCapper`, both dialect implementations and
the login caller, while both stores still ignore it — so the case can be stated
and fails on the assertion the ticket names:

```
--- FAIL: TestCapSessionsPerUserKeepsTheNewSessionOnATie
    get sid-a = session not found, want nil (the session just created must survive the tie)
--- FAIL: TestCapSessionsPerUserKeepsTheNewSessionAndTheMostRecentOther
--- FAIL: TestCapSessionsPerUserKeepsTheNewSession            (sqlite)
--- FAIL: TestLoginCapKeepsTheSessionItJustCreated            (server)
--- FAIL: TestConformancePostgres/session_touch_and_cap       (the named keep session was evicted)
--- FAIL: TestConformanceSQLite/session_touch_and_cap
```

The two tied Postgres rows are created `sid-b` first and `sid-a` second, so the
session the caller is holding sorts lowest and the old `ORDER BY … id DESC`
evicts exactly it. On SQLite the same second *is* the tie — `last_seen` is
`unixepoch()` — so its test needs no staged timestamps.

**Fix (commit `97c9eb8`).** One ordering change in each store, no arithmetic and
no extra round trip:

```sql
DELETE FROM sessions
WHERE user_id = $1 AND id NOT IN (
	SELECT id FROM sessions
	WHERE user_id = $1
	ORDER BY (id = $2) DESC, last_seen DESC, created_at DESC, id DESC
	LIMIT $3
)
```

The named row sorts ahead of every other one, so it takes the first slot and the
remaining `max-1` go to the most recently seen others; the rest still drop
oldest-first. A `keepID` that names no row changes nothing, so it costs the user
no slot — which is what lets `TestCapSessionsPerUserBreaksTiesByID` keep pinning
the id tie-break while passing a `keepID` outside the tie. `keepID` of `""` is
the no-op the ticket requires. The login handler passes `sess.ID` it just
created; the server's in-memory double applies the same rule.

**No schema change:** `last_seen` keeps its type, `migrations/` is untouched,
`migrations/schema_test.go` and `internal/storage/migratestore/tables.go` are
not edited. The decided rejection of sub-second `last_seen` stands as written.

**Pinning tests:** `TestCapSessionsPerUserKeepsTheNewSessionOnATie`,
`TestCapSessionsPerUserKeepsTheNewSessionAndTheMostRecentOther`,
`TestCapSessionsPerUserKeepsTheNewSession` (sqlite),
`TestCapSessionsPerUserBreaksTiesByID` (co-edited, still pins the tie-break),
the `keepID` leg of the conformance `session_touch_and_cap` case (both dialects),
`TestLoginCapKeepsTheSessionItJustCreated`.

```
ok  internal/session  internal/storage/sqlite  internal/server  internal/storage/conformance
```

---

### 08 — raw internal error text reaches a page

**Reproduction (commit `d1d24a0`).** Two red assertions:
- The gate is widened first: `error_text_internal_test.go` now forbids
  `err.Error()` anywhere in the package outside `_test.go`, matched on the call
  rather than on the `= err.Error()` assignment shape the old regex matched. Red
  at HEAD: `invitation.go:576: return err.Error() calls err.Error()`.
- `TestInvitationFailureNeverRendersAnInternalError` drives the mapper with a
  reply cause carrying `mail: invalid address "Bob <bob@example.org"`; at HEAD it
  renders that text on the banner, in both the wrapped and the unwrapped case.

**Fix (commit `76ca78c`).**
- `sendReply` wraps the `buildReply` cause:
  `uerr.WithMessage(err, "The response email could not be prepared.")`; the cause
  stays on the existing `error` log line at the decision point.
- `invitationFailure`'s default branch returns `uerr.PageMessage(err)` — the
  sentence a step vouched for, else the taxonomy's generic fallback; never a
  cause's own text.
- `errStaleInvitation` is wrapped with `uerr.WithMessage` at its return site, so
  its pinned sentence ("older revision") survives the default branch change.
- The gate's one exception is a comment beside the gate in
  `error_text_internal_test.go` (`errTextAllowance`): the Sieve compile message
  at `filters.go:356`, matched by its full assignment prefix, so a second
  `err.Error()` in `filters.go` still fails. `filters.go` is untouched.
- Widened-gate experiment (not committed): adding
  `func gateProbe(err error) string { return err.Error() }` to `help.go` fails the
  gate naming `help.go:41`; reverted.

**Ticket correction (claim verified).** The two-site claim is right: `grep` finds
exactly `invitation.go:576` and `filters.go:356`. But the **mechanism** the
ticket states is stale: an `ORGANIZER` address that cannot be parsed does **not**
fail the reply build. I drove accepts over ORGANIZER values
`alice example.org`, `mailto:Bob <bob@example.org`, `no-at-sign`, `a@b@c` and a
control-character address: every one is written into the reply and the accept
**succeeds** (1 message sent, "Your response was sent to the organizer."). The
reachable failure is the store's, which is mapped to `errCalendarWrite`; the
`buildReply` cause itself is unreachable through the handler today. The defect is
defence-in-depth plus the gate's blind spot, which is what the fix addresses, and
`TestInvitationAcceptWithUnusableOrganizerKeepsTheBannerClean` guards the
sender-chosen text on the page regardless.

**Pinning tests:** `TestInvitationFailureNeverRendersAnInternalError`,
`TestServerSourceNeverRendersRawErrorText` (widened),
`TestInvitationAcceptWithUnusableOrganizerKeepsTheBannerClean`.

---

### 10 — four round trips per authenticated request

**Reproduction (commit `e632791`).** The trace, on the dev cluster
(`pg_ctl … start`, clusters already up), with
`ALTER SYSTEM SET log_statement='all'; SELECT pg_reload_conf();` and reset with
`ALTER SYSTEM RESET log_statement` afterwards. A throwaway test built the real
`storage` Postgres stack (private schema, `store.Migrate`), a real session, and
drove `requireAuth` through the real router. Statements per authenticated
request, read from `~/webmail-pg/postgres.log`:

```
SELECT … FROM sessions WHERE id = $1 AND expires_at > now()
SELECT id, username FROM users WHERE id = $1
UPDATE sessions SET last_seen = now() WHERE id = $1
SELECT … FROM user_settings WHERE user_id = $1
```

**4 statements, 1 of them a write, and exactly 1 settings read** — both a fresh
request and a second one inside the minute. That is **below the ticket's
two-read threshold**, so per the ticket the settings read is **not memoised**;
the count is the result. (The report's "20 queries and 5 UPDATEs" is a page
render's arithmetic including mail work, which this trace did not include —
only the auth chain.)

The counting test `TestRequireAuthSkipsTheTouchWhenRecentlySeen` was red at HEAD
(2 touches for 2 re-arms inside a minute).

**Fix (commit `71bd858`).**
- `sessionTouchInterval = time.Minute`, documented: the idle window is 12 hours,
  so deferring the write cannot move a session's expiry. `touchSession` takes the
  loaded session and returns early when it was seen inside the interval.
- The unreachable `sess.ExpiresAt.After(now)` branch is deleted, with a comment
  naming both SQL-side filters.
- `fakeSessionStore.Get` now mirrors the seam (an expired row reads as
  `ErrNotFound`), which is what made the deletion honest; the
  `TestMailRejectsExpiredAbsoluteSession` doc now says refusing is the store's job
  and deleting is `PurgeExpired`'s.

**Pinning tests:** `TestRequireAuthSkipsTheTouchWhenRecentlySeen` (two cases:
seen-now → 0 touches, seen outside the interval → exactly 1),
`TestMailRejectsExpiredAbsoluteSession`, `TestMailRejectsIdleSession`.

---

### 16 — nothing fails if a CSRF guard is deleted

**Per-route audit (claim verified, list unchanged).** None of the seven named
routes had a refusal test: `StatusForbidden` assertions exist only for
`/contacts/save`, `/settings/identities`, `/calendar/save`, `/calendar/delete`
and `/filters/save`. The ticket's list stands.

**Seam (commit `d2c4e64`).** `routes(static)` keeps its signature and delegates
to `registerRoutes(reg routeRegistrar, static)`. `routeRegistrar` is
`Handle(pattern, http.Handler)` + `HandleFunc(pattern, func(http.ResponseWriter, *http.Request))`
(the second is spelled as the raw func type because that is what
`*http.ServeMux` declares). Serving passes `s.mux`; nothing about the served
routes or middleware changed.

**Test (commit `6006651`).** `TestMutatingRoutesRefuseAWrongCSRFToken` in the new
`csrf_routes_internal_test.go`:
- **Completeness is runtime introspection**: `registerRoutes` is driven into a
  recording `routeRegistrar`; the `POST ` patterns it receives are sorted and
  compared with the table both ways (a row without a route and a route without a
  row are both failures naming the pattern), plus a count equality. 27 rows, 27
  registered `POST` patterns. No grep, no source read, no "covered elsewhere"
  list.
- One row per registered `POST` route, each driven through `s.Handler()` (the
  real router and middleware) with a live session whose id/token the test seeds
  before every request: a wrong token must give the route's refusal and leave its
  store probe at zero calls; then the valid token must not be refused and must
  reach the probe. Mounted probes: contacts, identities, calendar prefs, filters,
  drafts, and a session store that counts deletions.
- `POST /login` is the named exemption (no session exists before it logs in).
- Two routes refuse without 403 **by design**, recorded per row: `/logout`
  answers 303 to `/login`, and `/compose/draft/discard` re-renders its region with
  the expired-session message. Both delete nothing, which their probes assert.
- **Deletion experiment (not committed):** removing
  `!validCSRF(r, user.CSRFToken)` from `handleCalendarVisibility` fails its row
  with `status 200, want 403` **and** "the store was touched 3 times despite the
  wrong token"; restored.

---

### 17 — one calendar write renders the agenda twice

**Reproduction (commit `cff7dcb`).** `TestCalendarWriteBuildsOnePage` counts
`QueryObjects` calls on a fake DAV store. Red at HEAD: a successful save and a
successful delete each load the event window **2** times; a rejected save and a
rejected delete load it **1**. The branch text assertions pass at HEAD, which is
what pins the markup the fix must not change.

**Fix (commit `8a5890e`).**
- New `s.calendarChoices` loads `ListCalendars` + the visibility preferences and
  returns the legend **without** querying any event window; `handleCalendarSave`
  validates the chosen calendar against it and passes it to `saveEvent` (all
  `saveEvent` used `page.Calendars` for was `calendarNameForPath`).
- Both handlers now build the page only on the paths that render (`fail` /
  `fail(&form, …)` closures in save and delete). The unavailable-calendar path
  still builds a page but `calendarPage` returns before any query, and it does so
  before and after.
- `renderCalendar` and `mergeCalendarPref` are untouched; `calendar.go` changed
  only inside the two handlers plus the new helper.

**Counts after:** success 1, rejected 1 for both handlers. The ticket's prose
says "a rejected save pays no event window load"; its own reproduction says the
rejected case is 1 at HEAD, and a rejected write still has to render the agenda
that carries the message, so 1 is the reachable number. Flagged, not decided.

**Pinning test:** `TestCalendarWriteBuildsOnePage` (4 sub-cases).

---

### Files changed

```
internal/server/auth.go                        (05, 10)
internal/server/auth_internal_test.go          (10, new)
internal/server/login.go                       (05)
internal/server/login_internal_test.go         (05, 10)
internal/server/invitation.go                  (08)
internal/server/invitation_internal_test.go    (08)
internal/server/error_text_internal_test.go    (08)
internal/server/routes.go                      (16)
internal/server/csrf_routes_internal_test.go   (16, new)
internal/server/calendar.go                    (17, handlers + calendarChoices)
internal/server/calendar_internal_test.go      (17)
internal/session/session.go                    (05)
internal/session/session_test.go               (05)
internal/storage/storage.go                    (05, SessionStore seam only)
internal/storage/conformance/conformance.go    (05, session-cap case only)
internal/storage/sqlite/session.go             (05)
internal/storage/sqlite/session_test.go        (05)
```

No file under `migrations/`, `internal/imap/`, `internal/store/` or
`filters.go` was touched. No staged files.

### Residual risks / open questions

1. `go test ./...` is green with no DSN. With
   `WEBMAIL_POSTGRES_DSN` sourced, `internal/storage` fails
   `TestMigrateThroughTheSeam/postgres` — the shared dev database's public schema
   is at migration 12 while this build's newest is 11 (a sibling lane applied its
   Postgres migration 0012 to the shared cluster). Expected cross-lane drift, not
   this lane's change: the Postgres legs of `internal/session` and
   `internal/storage/conformance` pass, including the session-cap case.
2. Ticket 08's stated concrete path (unusable ORGANIZER) is not reachable at
   HEAD; the fix is defence-in-depth plus the gate. Recorded above; the ticket
   text should be corrected by whoever owns it.
3. Ticket 17's "rejected save pays no event window load" contradicts its own
   reproduction (1 at HEAD); implemented as 1/1.
4. `TestMutatingRoutesRefuseAWrongCSRFToken` asserts "no store call" for the seven
   routes this ticket wires probes for (plus drafts and logout); the other twenty
   rows assert the refusal and the valid-token pass, and keep their store-call
   assertions in their own per-handler tests. The completeness count covers all
   27 regardless.

## Review verdict

## Review verdict — LANE B (v1.11-lane-b, b449993..97c9eb85)

Scope: tickets 05, 08, 10, 16, 17. Evidence: review/inputs.md (full patch) + the 8 named
verify files read on disk + patch-visible test files. No shell available; tests were NOT
run — supervisor should run:
  go build ./... && go vet ./...
  go test ./internal/session/ ./internal/storage/sqlite/ ./internal/storage/conformance/ ./internal/server/
  go test ./...
(With WEBMAIL_POSTGRES_DSN set, TestMigrateThroughTheSeam/postgres fails from shared-cluster
 drift at migration 12 — cross-lane, not this diff; this lane touches no migrations file.)

### Review

- Correct:
  - 05: `ORDER BY (id = $2) DESC, last_seen DESC, created_at DESC, id DESC` is sound in both
    dialects (Postgres boolean DESC puts true first; SQLite `id = ?` yields 1/0, same order).
    The keep row is forced into slot 1 under any tie, including whole-second SQLite
    timestamps. Empty/absent keepID degenerates to the original order and `LIMIT max` still
    keeps max rows — no under-fill; pinned by the co-edited tie test (n==1 deleted, sid-b/sid-c
    kept, sid-a evicted — the test is strengthened, not weakened). SQLite test pins the
    whole-second tie; conformance gained the keepID case; login.go passes `sess.ID`
    (login.go:245), pinned by TestLoginCapKeepsTheSessionItJustCreated. No schema change.
  - 08: sendReply wraps with `uerr.WithMessage` (invitation.go:387); invitationFailure default
    returns `uerr.PageMessage(err)`; gate forbids any `err.Error()` in non-test package files
    (grep confirms the only hit is the exception, filters.go:356, matched by full assignment
    prefix, so a second err.Error() beside/elsewhere fails). Reverting the fix fails both the
    unit test and the gate.
  - 10: no memoisation added — applyUserSettings unchanged, no cache in auth.go; the 1-read
    count is recorded in the report per the ticket's one-or-zero branch. ExpiresAt branch
    deleted with the SQL-filter comment; fakeSessionStore.Get now mirrors the SQL expiry
    filter; touch-skip test fails under revert (want 0) and under touch-removal (want 1);
    idle-expiry life not extended is pinned by TestMailRejectsIdleSession; the positive branch
    by TestMailRefreshesIdleSessionOnActivity.
  - 16: completeness is genuine runtime introspection — `routeRegistrar` interface
    (routes.go:28), serving passes `s.mux` (routes.go:35), test drives `registerRoutes(rec, nil)`
    and counts 27 registered POST patterns against 27 table rows, with duplicate, missing-row,
    extra-row and exact-count assertions in both directions. Each row asserts refusal with the
    route named plus a valid-token companion; the two non-403 rows (/logout 303,
    /compose/draft/discard 200) are exactly the probe-wired ones, so a removed guard fails
    every row.
  - 17: both handlers build the page only on render paths (calendarChoices loads list+prefs,
    zero event windows); calendarChoices is new and renderCalendar/mergeCalendarPref appear
    only as unchanged usage — untouched. Reverting to double-build fails the load-count test.
- Fixed: nothing applied (review-only lane; no edits made).
- Finding: P2 (16) — csrf_routes_internal_test.go: zero-store-call assertion exists only on 9
  of 26 driven rows (probe nil elsewhere); 17 rows incl. /calendar/save, /calendar/delete,
  /contacts/save, /settings, /settings/identities pin refusal status only, so a guard that
  runs after the work escapes there. Smallest fix: wire the already-mounted fakes
  (calendar factory, contacts, identities) into counting probes for those rows.
- Finding: P2 (08) — error_text_internal_test.go: gate matches the literal receiver `err` only;
  `x.Error()` under another name escapes (proof: `errStaleInvitation.Error()`, invitation.go
  ~292, is itself unflagged — benign fixed text, but the helper-shaped blind spot recurs).
  Smallest fix: match any identifier before `.Error()` (still skipping the one prefix exception).
- Finding: P2 (08) — the ticket's reproduce-first premise is factually wrong at HEAD: an
  unusable ORGANIZER does not fail the reply build (accept succeeds; lane drove five values).
  The acceptance bullets themselves are met (unit reproduction TestInvitationFailure... fails
  at HEAD); the lane documented the reinterpretation rather than hiding it. Smallest fix:
  ticket owner corrects the reproduce-first text.
- Finding: P2 (17) — ticket prose ("a rejected save pays no event window load") contradicts its
  own reproduction ("the rejected case is one at HEAD") and its rendered-output-unchanged
  criterion; the lane implemented the only self-consistent reading (1/1/1/1) and flagged it.
  Smallest fix: correct the ticket prose.
- Finding: P2 (17) — rendered-unchanged is asserted by fragment `strings.Contains`, not the
  byte comparison the acceptance words. Smallest fix: extend the test to compare full rendered
  bytes per branch, or record the fragment basis as accepted.
- Finding: P2 (10) — the ticket's "second case crossing the threshold asserts two" is not
  verbatim implemented (table asserts 0 and 1); not hollow — both revert directions fail it and
  the positive branch is pinned elsewhere. Smallest fix: optional third case, two requests
  spaced > interval, asserting 2 touches.
- Note (16): the recorded red-state deletion experiment and the per-route audit live in the
  ticket file's ## Comments, outside this review's read budget — not verified; the structural
  guarantees were verified from source.

No P0/P1 findings. No test passes while failing to pin its ticket's requirement.

### Merge verdict: OK (with the P2 notes above; none block merge)

## Landing note

Lane B extends `SessionStore.CapSessionsPerUser` with a `keepID` argument in
`internal/storage/storage.go`; lane D removes a dead comment and rewrites the
calendar seam in the same file. Both survive the merge: the merged seam declares
`CapSessionsPerUser(ctx, userID, max, keepID)` and
`SaveCalendarPref(ctx, userID, pref)`.
