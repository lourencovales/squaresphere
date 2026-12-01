# 10: Every authenticated request does four database round trips, one a write

**Status:** resolved
**Type:** task
**Lane:** B — audit lane 2 (server-auth) finding 6.
The whole-repo audit's report is not carried on `main`; the finding is restated
under **Brief**.
**Report finding:** 10 (should fix)
**Blocked by:** (none)

## Brief

`requireAuth` → `loadUser` (`internal/server/auth.go:198-244`) runs a session
SELECT, a session UPDATE (`touchSession`), a user SELECT and a settings SELECT
for every authenticated request — every page fragment, every part image, and
every re-arm of the 25-second update poll
(`internal/server/realtime.go:80-120`). An idle open tab therefore writes
`sessions.last_seen` forever, and the report's arithmetic puts a mail page at
about 20 queries and 5 UPDATEs before any mail work. `internal/server/auth.go:213-222`
also checks `sess.ExpiresAt.After(now)`, which cannot fire, because both session
queries already filter on expiry in SQL (`internal/session/session.go:97`,
`internal/storage/sqlite/session.go:57`).

**The numbers are a hypothesis.** The audit ran no benchmark and no profile; it
read the call graph (lane 2, "Load/perf measurement: no benchmarks were run; the
per-request query counts above are read from the code, not profiled"). This
ticket opens with a trace, not with the report's counts.

## Reproduce first

A query trace, not a test. Postgres is available in the dev environment: start
the cluster with the command `docs/dev-environment.md` records,

```sh
pg_ctl -D /home/claude/webmail-pg/data -l /home/claude/webmail-pg/postgres.log -o "-p 55432 -k /tmp" start
```

enable statement logging on it (`ALTER SYSTEM SET log_statement = 'all';` then
`SELECT pg_reload_conf();`), render one mail page and one long-poll re-arm, read
the statements out of `~/webmail-pg/postgres.log`, and record the count per
request shape in `## Comments` — naming the toggle used. The DSN is in
`WEBMAIL_POSTGRES_DSN` in `/home/claude/webmail-dev/dev.env`: read that file by
path, never print or commit a value from it. Reset `log_statement` afterwards.

Then `TestRequireAuthSkipsTheTouchWhenRecentlySeen` in
`internal/server/auth_internal_test.go`: a fake session store counts
`Touch` calls over two requests inside a minute and asserts one, and a second
case crossing the threshold asserts two. Reproduce before fixing: the trace is
the first commit's evidence and decides whether the settings read is memoised.

## Acceptance

- Per-request statement counts are recorded from the trace, with the request
  shapes named and the `log_statement` toggle described. The report's "20
  queries and 5 UPDATEs" is not used as an acceptance value.
- The session touch is skipped when the session was last seen under a short
  interval (one minute, as a named constant) — the idle expiry window is 12
  hours, so a minute cannot change when a session expires. A re-arm inside the
  minute does no UPDATE, asserted by the counting test.
- The unreachable `sess.ExpiresAt.After(now)` branch is deleted, with a comment
  stating that both `Get` implementations filter expiry in SQL. If a store
  without SQL-side filtering turns out to be a real case, the ticket stops and
  asks rather than keeping a branch that cannot fire.
- **The settings read is memoised only if the trace shows at least two settings
  reads per authenticated request.** Count them over the trace's request shapes;
  at two or more, memoise for a few seconds and name the invalidation path (a
  save on the same connection must not serve a stale setting). At one or zero,
  record the count, leave the read alone, and close the ticket — a measured
  "not worth it" is a result, not a failure. There is no third branch and no
  "meaningful share" judgement.
- The skipped touch cannot extend a session's life: expiry is still enforced by
  the SQL filter and by the sweeper, and a session idle past the window still
  fails `Get`. Asserted with a session whose `last_seen` is older than the idle
  window.
- `go test ./internal/server/ ./internal/session/` green, and the full suite
  green.

## Files likely touched

`internal/server/auth.go`, `internal/server/auth_internal_test.go`,
`internal/server/login.go` only if the touch helper is shared.

## Resolution

**Merged:** `1b96eab` (`merge v1.11-lane-b`); trace `e632791`, fix `71bd858`.

**Pinning test:** `TestRequireAuthSkipsTheTouchWhenRecentlySeen`
(`internal/server/auth_internal_test.go`) — two cases (seen now → 0 touches,
seen outside the interval → exactly 1), red at HEAD with 2 touches for 2
re-arms inside a minute. `TestMailRejectsExpiredAbsoluteSession` and
`TestMailRejectsIdleSession` pin the expiry paths the deleted branch used to
cover.

**Review:** lane B verdict **OK with P2 notes**; the reviewer confirmed no
memoisation was slipped in.

**Closed with the measurement only.** With `log_statement = 'all'` on the dev
cluster, an authenticated request issued 4 statements — session load, user load,
`last_seen` update, settings load — of which **exactly 1 was a settings read**,
for both a fresh request and a second one inside the minute. That is below the
ticket's two-read threshold, so **no memoisation was added**: the count is the
result. The dead `ExpiresAt` branch was deleted, and `touchSession` now skips the
write inside a one-minute interval.

**Accepted P2:** the ticket's optional third table case (two requests spaced
past the interval, asserting 2 touches) was not implemented; the table asserts 0
and 1, both revert directions fail, and the positive branch is pinned by
`TestMailRefreshesIdleSessionOnActivity`.
