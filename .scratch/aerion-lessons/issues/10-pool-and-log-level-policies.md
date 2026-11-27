# 10: Pool tuning by account count, and a written log-level policy

**Status:** resolved
**Type:** task
**Blocked by:** (none)

Two ops decisions we have not made, both borrowed from aerion's written-down habits.

**Pool.** Our `pgxpool` configuration is static at boot: `internal/store/store.go:25-46`
takes `MaxConns` / `MinConns` from `Config` and leaves the rest to pgx's defaults, with no
notion of how many accounts the instance serves. Aerion tunes its SQLite pool by account
count — `MaxOpenConns 12`, `BaseIdleConns 3`, `IdleConnsPerAccount 1`, `MaxIdleConns 6`,
plus `UpdateIdleConns(numAccounts)` re-tuning `SetMaxIdleConns` when an account is added
or removed (`internal/database/database.go:18-38,92-112`, quoted in
`../../aerion-go-verification.md` §M9). The transferable part is not the numbers: it is
that **the idle pool follows a quantity the app knows** (accounts) instead of being a
constant. Account count changes rarely and is already read at startup.

**Logging.** We use `log/slog` and have no written level policy, so levels are chosen ad
hoc per call site. Aerion writes one down: `info` = one line per decision or outcome
(sync finished, connection replaced, token refreshed); `debug` = per-message, per-IMAP
command, per-batch, per-autosave, or timer-driven; `warn`/`error` = carried on / broke
(`CONTRIBUTING.md:74-78`). Also worth copying in spirit: log the thing that silently
degrades — their WAL checkpoint logs `busy/walFrames/checkpointed` so "the WAL never
resets" is observable instead of theoretical (`internal/database/database.go:122-141`).
What we do **not** copy is their default level: `main.go:61` defaults to `fatal`, so a
plain `make dev` prints nothing. Ours defaults to `info`.

**Where the policy belongs is a decision this ticket must make, not assume.** This repo
has `DESIGN.md` (visual/structural rules, test-guarded), `AGENTS.md` (working
agreements), `docs/dev-environment.md` (host and dev-loop facts), `docs/compatibility.md`
(which explicitly says at `:247` that log *wording* is not a contract) and
`docs/configuration.md`. The policy is a coding/review convention, not a visual rule and
not a host fact; the likely home is `AGENTS.md` beside "modern Go is mandatory", with
`internal/store`, `internal/imap` and `internal/server` call sites as the worked examples.
Confirm against those documents' own self-descriptions before writing, and record the
choice.

## Acceptance

- **Decision recorded first** (in `## Comments`): which document owns the log-level
  policy, with the sentence from each candidate doc that justifies the choice. If the
  answer is `AGENTS.md`, the policy is 4–6 lines: the three tiers above, "default `info`",
  and the "log the degraded state" rule with one example from our code.
- Policy applied where it bites today, each change justified in the diff:
  - `internal/store` — the pool's health (acquired/idle counts, wait time) logged at
    `debug`, one line per pool resize at `info`;
  - `internal/imap` — a reconnect or a dropped-from-pool connection at `info`, per-command
    traces stay `debug` (if any exist, they are demoted);
  - `internal/cache` — a validation-ladder miss at `info`, a per-entry re-validate at
    `debug`.
  No call site moves to a level the policy does not name, and no new log line is added
  per-message at `info`.
- **Pool tuning**: `Config` gains the account-count-driven derivation (suggested
  `BaseIdleConns` + `IdleConnsPerAccount`, with `MaxConns` still capped by the explicit
  config field when set), and a `UpdateConns(numAccounts)`-shaped method or a re-open on
  account change re-tunes `MaxConns`/`MinConns` the way `UpdateIdleConns` does upstream.
  Numbers are chosen from the pgx docs and the observed account count, not copied from an
  embedded-SQLite pool: state the reasoning, including why the aerion numbers do not
  transfer 1:1 (SQLite writes serially; Postgres does not).
- Tests: a `internal/store` test asserting the derived `MaxConns`/`MinConns` for 1, 5 and
  20 accounts and that an explicit `Config.MaxConns` still wins; a test that the
  re-tune path is idempotent. Log-level behaviour is not unit-testable through `slog`
  defaults — a test may assert a line's level and fields through a `slogtest`-style
  handler for the two or three call sites changed, if the repo's existing handler makes
  that cheap; otherwise say so in `## Comments` rather than adding a test harness.
- `go build ./... && go vet ./... && go test ./...` pass.

## Files likely touched

`internal/store/store.go` (+ test), `AGENTS.md` or `docs/dev-environment.md` (the policy),
`internal/store/*.go`, `internal/imap/pool.go`, `internal/cache/*.go` (level corrections),
`config.example.toml` if a pool knob becomes user-visible.

## Comments

**Decision: the log-level policy lives in `AGENTS.md`.** Each candidate's own self-description
rules it out: `DESIGN.md` is the token-palette/visual-and-structural layer, every rule naming the
CSS test that enforces it (its front matter is a palette, and its body is the flat visual system) —
a level policy is not visual and no CSS test can hold it. `docs/dev-environment.md` is
"How the webmail is exercised against real services during development: the provided IMAP/SMTP
server and a local Postgres cluster" — host and dev-loop facts, not a code convention.
`docs/configuration.md` documents one TOML file's keys and environment overrides; the level policy
has no key. `docs/compatibility.md` says at :247 that "Log message *wording* is not a contract …
do not build parsers on them beyond the level and message presence", which makes the *level* the
one part of a log record that is a promise — and a promise needs an owner, but `compatibility.md`
owns what is frozen, not how to choose a level. `AGENTS.md` is the working-agreements document and
already carries the neighbouring coding convention ("Modern Go style is mandatory"), so the policy
sits beside it as two bullets: the three tiers, "default `info`, never quieter", and "log the thing
that degrades silently" with `Store.LogPoolStats` as our example.

**Re-derivation, per `docs/agents/engineering-lessons.md` lesson 1 (three of the ticket's premises
are false for this code, and the supervisor approved the resulting change of plan).**

1. *"Account count … is already read at startup."* It is not. Accounts are `users` rows created
   lazily by `store.EnsureUser` on first login (`internal/store/users.go`), so nothing counts them,
   the count is not static (a new user appears at login), and on an un-migrated database the query
   can fail — `cmd/webmail` does not migrate Postgres at boot. `internal/store/store.go` therefore
   sizes from `Config.NumAccounts` when a caller knows the count and otherwise counts
   `SELECT count(*) FROM users` once, right after the first pool opens.
2. *"a `UpdateIdleConns`-shaped method re-tunes the pool."* No such mechanism exists in pgxpool
   v5.11: `Pool` exposes only `Config`/`Stat`/`Reset`/`Close`, and `MaxConns`/`MinConns` are fixed
   when the pool is built. `UpdateIdleConns` maps to `database/sql`'s `SetMaxIdleConns`, an idle
   *list* a SQLite pool can re-tune in place. The only re-tune available to us is to build a new
   pool, which means re-wiring the five repositories that hold the old one (`store.Store`,
   `session.Repository`, `cache.{Index,Envelope,Render}Repository`) — the boot path, outside this
   ticket. So the one re-tune implemented is the startup one: count, close, reopen when the count
   moves the limits (verified live: 4 accounts, no configured caps → `max_conns=12 min_conns=4`
   after the reopen). A per-login re-tune would need a pool indirection in five types; it is
   recorded here as deliberately not built rather than left for someone to re-attempt blind.
3. *"`internal/cache` — a validation-ladder miss at `info`."* `internal/cache` has no logger and no
   ladder; it is the SQL repositories. The ladder is `internal/imap`'s (`incremental.go`
   `chooseBranch`, driven from `server/cache_messages.go`), so the level work landed in
   `internal/imap/sync.go` with a `Syncer` logger (default `slog.Default()`, so no boot wiring
   changed). `internal/cache` is untouched.

**Why the aerion numbers do not transfer 1:1.** Aerion's pool is SQLite: `MaxOpenConns 12`,
`IdleConnsPerAccount 1`, `MaxIdleConns 6` are chosen around a single writer lock, so they budget
for write serialisation. Our pool is Postgres, which serves a backend per connection concurrently;
its scarce resource is the server's `max_connections`, not a lock. The transferable part is the
shape, not the arithmetic: size the pool from a quantity the app knows. Ours is
`BasePoolConns 4 + ConnsPerAccount 2` (a list render overlaps one mailbox-index read with one
envelope-page read — `docs/benchmarks.md`), `MinConns` = one warm connection per account (the
`IdleConnsPerAccount 1` idea), capped at `MaxDerivedConns 40` so one replica cannot exhaust
Postgres's default 100. Configured `max_conns`/`min_conns` bound the derivation instead of
replacing it (`max_conns` a ceiling, `min_conns` a cap on the warm count), which keeps the shipped
defaults 10/1 meaningful: a small installation gets a smaller pool, and raising `min_conns` warms
one connection per account up to it. `docs/configuration.md`'s two rows now say so.

**Not unit-tested, by the ticket's own allowance.** `Store.LogPoolStats`'s debug record needs a real
`pgxpool.Pool`, so it is covered by the DSN-gated manual run below rather than a test; the derivations
and the two `internal/imap` level decisions are asserted through a capture handler
(`internal/imap/sync_log_test.go`, `internal/imap/pool_log_test.go`), which was cheap because both
loggers are injectable.

## Implementation

- `internal/store/store.go`: `PoolLimits(numAccounts, explicitMax, explicitMin)` (pure, documented
  against the pgx defaults it respects), `Config.NumAccounts`, `openPool`/`countAccounts`/
  `logPoolSizing`, and `Store.LogPoolStats` (debug: acquired/idle/total/max, empty acquires and
  their wait).
- `internal/store/pool_test.go` (new): `TestPoolLimitsFollowsAccountCount` (1/5/20 accounts →
  6/1, 14/5, 40/20), `TestPoolLimitsConfiguredBoundsWin` (20 accounts under `max_conns 10` →
  10; `min_conns 1` → 1), `TestPoolLimitsWithoutAccountSignalKeepsConfigured` (0 and -1 accounts
  keep the configured pair, `0/0` stays pgx defaults), `TestPoolLimitsIsAFixedPoint` (re-deriving
  from a derived pair returns it, so a re-tune cannot drift).
- `internal/store/store_test.go`: the existing DSN-gated test now names `NumAccounts: 4`, because
  with the derivation in place the asserted `7/2` would otherwise depend on how many users the test
  database happens to hold.
- `internal/storage/postgres.go`: the readiness probe samples `LogPoolStats` after a successful
  ping — the one place the process already asks the database a question, so pool health is
  observable without a new ticker.
- `internal/imap/sync.go`: `Syncer` takes a logger (`NewSyncerWithLogger`, `NewSyncer` keeps
  `slog.Default()`), and `logLadderBranch` logs a rebuild/wipe — the miss that refetches a mailbox
  — at `info`, and valid/patch re-validates at `debug`.
- `internal/imap/pool.go`: `PoolOptions.Logger` (nil → `slog.Default()`); a replaced dropped
  connection at `info` (`imap: pool reconnected a dropped connection`) and a discarded unusable
  connection at `info`; an idle expiry at `debug`. No per-command trace exists in this package, so
  nothing needed demoting.
- `internal/imap/watcher.go`: the idle watcher's routine reconnect moves `Warn` → `Info` (it carries
  `error` and `backoff`, so the degradation stays in the fields while the level matches its
  firing frequency).
- `internal/imap/sync_log_test.go`, `internal/imap/pool_log_test.go` (new): a capture `slog.Handler`
  plus `TestSyncerLogsLadderMissAtInfo`, `TestSyncerLogsRevalidateAtDebug`,
  `TestPoolLogsReconnectAtInfo`, `TestPoolLogsIdleExpiryAtDebug`.
- `AGENTS.md`: the two policy bullets (tiers, default `info`, log-the-degraded-state).
- `docs/configuration.md`: `max_conns`/`min_conns` rows now describe them as bounds on the
  account-count derivation.
- Gate (worktree, package-scoped per the lane's fixture rule): `go build ./...` and `go vet ./...`
  clean, `go test ./internal/store/... ./internal/imap/... ./internal/storage/...` green (6
  packages, exit 0). Postgres-backed paths checked live against `WEBMAIL_POSTGRES_DSN`: the DSN-gated
  store test passes (`max_conns=7 min_conns=2 accounts=4`), and a throwaway run confirmed the reopen
  applies the derived `12/4` for 4 accounts with no configured caps. Two mutations were checked red:
  `MaxDerivedConns = 100` (20 accounts → 44) and a disabled `explicitMin` cap (MinConns 10, want 1).
- **Full suite: not run in this worktree, deferred to the parent** — `go test ./...` and
  `tests/integration` were excluded because the shared test1/test2/test3 IMAP fixtures are in use by
  a concurrent lane.
