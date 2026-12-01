# 16: Nothing fails if the CSRF guard is deleted from seven mutating routes

**Status:** resolved
**Type:** task
**Lane:** B — audit lane 2 (server-auth) finding 5.
The whole-repo audit's report is not carried on `main`; the finding is restated
under **Brief**.
**Report finding:** 16 (should fix)
**Blocked by:** (none)

## Brief

Every POST handler is guarded, but coverage is per handler and incomplete.
The report names seven routes with no refusal test: `POST /contacts/delete`
(`internal/server/contacts.go:292`), `POST /settings/identities/delete`
(`internal/server/settings.go:415`), `POST /calendar/visibility`
(`internal/server/calendar.go:991`), and `POST /filters/{check,activate,delete,build}`
(`internal/server/filters.go:187,210,312,336`). The guard is one line per
handler, so deleting it from `handleContactDelete` leaves the whole suite green
while that route then accepts a cross-site form post that deletes a card. With
one user, that guard is the whole of "no writes without the session".

**The seven-route claim has not been checked rowwise, and it is load-bearing.**
Before writing the table, verify each of the seven against the existing tests
(a row whose route already has a refusal test is redundant): `grep` the
`internal/server` tests for each path and handler, and record the per-route
result in `## Comments`. If any route already has one, correct this ticket's
list and the count assertion below rather than adding a duplicate row.

**Decided:** a **route-table test** that fails if the guard is removed from any
listed route, plus a **count assertion** for completeness. Completeness is
asserted mechanically, by **introspecting the router's registered patterns at
runtime**: the number of `POST ` patterns the router actually registered equals
the number of rows in the table. Scanning the source is not the mechanism —
reading `routes.go`, grepping it for `mux.Handle("POST `, or parsing it is the
same artefact as the source gate the report offers and this ticket rejects: it
asserts what the file says a route is, not what the router registered, and it
mis-counts the moment a route is registered from a table, a loop or a helper.
Since `*http.ServeMux` exposes no pattern list, the seam is a one-method
registration interface in `routes.go`: `routes(static)` keeps its signature and
delegates to `registerRoutes(reg routeRegistrar, static fs.FS)`, which registers
the whole table through `reg`; serving still passes `s.mux`. The test calls
`registerRoutes` with a recording `routeRegistrar` and counts what it received.
Nothing about the served routes or the middleware order changes. Both of the
report's fallbacks stay rejected: a source gate scanning handler bodies for the
guard, and a hand-maintained, commented list of routes "covered elsewhere",
which is exactly the artefact that rots silently.

## Reproduce first

`TestMutatingRoutesRefuseAWrongCSRFToken` in
`internal/server/csrf_routes_internal_test.go`: one table, one row per listed
route, each a method, path, form body and the store fake it would touch; each
request sent through the real router with a valid session cookie and a wrong
`csrf_token`, asserting `403` and that the fake recorded no call.

At HEAD the table does not exist, so this test is green when it is written —
which is why its red state must be demonstrated rather than assumed: delete one
handler's guard locally, watch that row fail, restore it, and record both in
`## Comments`. That deletion experiment is the reproduction; it is not
committed.

## Acceptance

- One table-driven test builds the server once, mounts the real router
  (`internal/server/routes.go`), and asserts for each listed route that a
  request with a valid session and a wrong token gets `403` and reaches no store
  method. The store fakes record calls, so "the guard returned 403 but the
  handler also wrote" cannot pass.
- The test names the routes explicitly and fails with the route in the message,
  so a removed guard points at its route rather than at a generic assertion.
- A companion row per route asserts the **valid**-token path still succeeds, so
  the test cannot pass by refusing everything.
- **Completeness is the count assertion, full stop:** the test counts the
  `POST ` patterns the router registered, obtained by introspection — the same
  registration function the server runs, driven once against a recording
  `routeRegistrar` — and fails unless the table has a row for every one (routes
  that take no CSRF token at all, such as `POST /login`, are named in the table
  as exceptions with the reason they are exempt). Adding a mutating route
  without a row therefore fails the test with the new route named. No grep, no
  source scan and no read of `routes.go` is part of the check: a route the file
  no longer registers cannot be counted, and a route it registers through a
  helper is counted. No hand-maintained "covered elsewhere" list exists.
- The per-route audit from `## Comments` is recorded: which routes had a refusal
  test already, and the corrected row list if it is not exactly the seven above.
- `go test ./internal/server -run TestMutatingRoutesRefuseAWrongCSRFToken`
  green after the change; no handler is modified, because the guards are already
  present. If a row fails, the handler's guard is the bug and the ticket fixes
  it and says so.
- `go test ./internal/server/` green.

## Files likely touched

`internal/server/csrf_routes_internal_test.go` (new),
`internal/server/routes.go` (the `routeRegistrar` seam and, only if a route needs
it, reachability), and whichever handler turns out to be missing its guard.

## Resolution

**Merged:** `1b96eab` (`merge v1.11-lane-b`); seam `d2c4e64`, test `6006651`,
widened probe coverage `53cbd32`.

**Pinning test:** `TestMutatingRoutesRefuseAWrongCSRFToken`
(`internal/server/csrf_routes_internal_test.go`). Completeness is runtime
introspection, not a source scan: `registerRoutes` is driven into a recording
`routeRegistrar`, the registered `POST` patterns are compared with the table both
ways plus a count equality, and the table has 27 rows against 27 registered
patterns (the count is computed, not hard-coded). Each row drives `s.Handler()`
with a wrong token and then a valid one; the deletion experiment recorded in the
lane report (removing one guard fails its row with `status 200, want 403`) is the
reproduction.

**Review:** lane B verdict **OK with P2 notes**; the reviewer's P2 — the
zero-store-call assertion held on only 9 of the rows — was fixed before landing
by `53cbd32`, which is why the post-landing test asserts "refused before it
touched a store" on the probe-wired rows.

**Per-route audit held:** none of the seven named routes had a refusal test, so
the ticket's list was correct and unchanged.
