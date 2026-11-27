# 10: Pool tuning by account count, and a written log-level policy

**Status:** open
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
