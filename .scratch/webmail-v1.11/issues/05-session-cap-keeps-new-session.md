# 05: The session cap can delete the session that just logged in

**Status:** resolved
**Type:** task
**Lane:** B — audit lane 2 (server-auth) finding 1.
The whole-repo audit's report is not carried on `main`; the finding is restated
under **Brief**.
**Report finding:** 5 (must fix)
**Blocked by:** (none)

## Brief

`capUserSessions` (`internal/server/login.go:243-259`) caps a user's sessions
immediately after creating one, and both stores choose the survivors with
`ORDER BY last_seen DESC, created_at DESC, id DESC` without naming the caller's
own row (`internal/session/session.go:142-160`,
`internal/storage/sqlite/session.go:117-139`). On SQLite both timestamps are
`unixepoch()` — whole seconds — so two logins in the same second tie and the
tie-break falls to `id`, a random token. With `session.max_per_user = 1`, two
logins in the same second can leave a brand-new session as the victim: the
cookie is set, the redirect to `/mail` happens, and the next request bounces
back to `/login`.

**Decided: the fix is the `keepID` seam and nothing else.**
`CapSessionsPerUser` takes the id of the session that was just created; that
session is never evicted, and other sessions drop oldest-first. The existing
tie-break behaviour stays covered rather than replaced.

**Not decided, and explicitly out of scope: sub-second `last_seen`.** The
report offered it as an alternative, and it is rejected for three reasons: it
does not fix the case where the fresh session *is* oldest by the tie-break (the
eviction would still pick the wrong row), it changes `last_seen` from an integer
unix second to a real, which changes the copy tool's `kindUnixTime` conversion
(`internal/storage/migratestore/tables.go:24-27`), and it therefore needs a
`schema_test.go` pin edit and a migration — lane D's boundary, inside a lane B
ticket. None of that is in this ticket: no column changes type, no schema test
is edited, no file under `migrations/` is read or written, and the ticket needs
no database beyond the Postgres conformance leg the seam already runs.

## Reproduce first

`TestCapSessionsPerUserKeepsTheNewSessionOnATie` in `internal/session/session_test.go`:
two sessions created in the same second, `CapSessionsPerUser(ctx, userID, 1, keepID)`
called with the second one's id, asserting the survivor is `keepID`. At HEAD the
signature has no `keepID`, so the case cannot even be stated — the reproduction
is the seam change plus the assertion, and the assertion is what must be shown
to fail: with `keepID` threaded through and the store ignoring it, the survivor
is whichever id sorts last. The same table is added to the SQLite store's own
session test so both dialects are covered, and
`internal/storage/conformance/conformance.go` gains the `keepID` case.

## Acceptance

- The seam's signature carries the id to keep:
  `CapSessionsPerUser(ctx, userID, max, keepID string)`, updated in
  `internal/storage/storage.go`'s `SessionStore` interface, both dialect
  implementations, and the caller (`internal/server/login.go`).
- The just-created session is never evicted, for any cap value: with
  `max_per_user = 1` the survivor is always the new session; with a cap of 2
  the new session plus the most recently seen other one survive.
- Other sessions drop **oldest-first**: the eviction order is still
  `last_seen DESC, created_at DESC, id DESC` for the survivors, so the session
  least recently seen goes first.
- **Tie-break behaviour stays covered.**
  `TestCapSessionsPerUserBreaksTiesByID` (`internal/session/session_test.go:395`)
  is co-edited to pass a `keepID` that is not part of the tie and still asserts
  a deterministic survivor; the test is not deleted and the determinism it pins
  is not lost.
- `TestCapSessionsPerUserRejectsNonPositiveMax` and
  `TestCapSessionsPerUserAtCapIsNoOp` pass unchanged; `keepID` of `""` behaves
  as "keep nothing in particular" so the no-op and reject paths are unchanged.
- No schema change: `last_seen` keeps its type, `migrations/schema_test.go` is
  not edited, and `internal/storage/migratestore/tables.go` is not touched.
  The ticket does not need the dev cluster; the conformance leg is the one it
  already runs.
- `go test ./internal/session/ ./internal/storage/sqlite/ ./internal/server/`
  green, and the full suite green.

## Files likely touched

`internal/session/session.go`, `internal/session/session_test.go`,
`internal/storage/sqlite/session.go`, `internal/storage/sqlite/session_test.go`,
`internal/server/auth.go`, `internal/server/login.go`,
`internal/server/login_internal_test.go`, `internal/storage/storage.go`
(`SessionStore.CapSessionsPerUser` only),
`internal/storage/conformance/conformance.go` (the session-cap case only).

## Resolution

**Merged:** `1b96eab` (`merge v1.11-lane-b: tickets 05, 08, 10, 16, 17`);
reproduction `8ae7d7f`, fix `97c9eb8`.

**Pinning test:** `TestCapSessionsPerUserKeepsTheNewSessionOnATie`
(`internal/session/session_test.go`), with
`TestCapSessionsPerUserKeepsTheNewSessionAndTheMostRecentOther`,
`TestCapSessionsPerUserKeepsTheNewSession` (SQLite),
`TestLoginCapKeepsTheSessionItJustCreated` (`internal/server`) and the `keepID`
leg of the conformance case `session_touch_and_cap` for both dialects.
`TestCapSessionsPerUserBreaksTiesByID` was co-edited and still pins the old
id tie-break.

**Review:** lane B verdict **OK with P2 notes**; none of the P2s attaches to this
ticket, and the reviewer verified the ordering is sound in both dialects with no
under-fill.

**No schema change:** `last_seen` keeps its type, `migrations/` was not touched,
and the report's sub-second `last_seen` alternative stays rejected.
