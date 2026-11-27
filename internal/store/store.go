// Package store is the Postgres persistence layer for webmail: the pgxpool
// connection wrapper and the migration runner. The runner applies either
// embedded migration set — Store.Migrate the Postgres one over pgx, and
// MigrateSQLite the SQLite one over database/sql — from shared ordering and
// schema_migrations logic.
//
// Table names are unqualified and resolve through the connection's search_path,
// which lets tests run against a private schema without touching shared data.
package store

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Pool sizing policy: the pool is sized from the number of accounts the
// instance serves instead of from a constant, because the accounts are what the
// read path fans out over. A page render reads one account's mailbox index and
// its envelope page, so demand grows with the account count, not with the
// machine.
//
// The numbers are ours, not aerion's. Aerion sized a SQLite pool by account
// count (MaxOpenConns 12, IdleConnsPerAccount 1, MaxIdleConns 6) and re-tuned it
// with UpdateIdleConns, because SQLite serialises writers behind one lock, so its
// pool is sized for writing. Postgres serves a connection per backend
// concurrently and its scarce resource is max_connections, so the derived size
// here funds concurrent readers and stops well short of the server's limit.
const (
	// BasePoolConns is the floor of the derived size: it covers the hourly
	// maintenance sweep, the readiness probe and an operator's psql alongside one
	// request. Four is the floor pgxpool itself uses on a machine with fewer than
	// four CPUs.
	BasePoolConns int32 = 4

	// ConnsPerAccount is what one account needs at once: the mailbox-index read
	// and the envelope-page read of a list render overlap (docs/benchmarks.md),
	// so two connections per account covers the overlap without inventing traffic
	// the app does not generate.
	ConnsPerAccount int32 = 2

	// MaxDerivedConns caps the derived size so a large installation cannot take
	// one replica past Postgres's max_connections.
	MaxDerivedConns int32 = 40
)

// poolLimits is a derived MaxConns/MinConns pair.
type poolLimits struct {
	max int32
	min int32
}

// PoolLimits derives the pool's connection limits from the number of accounts
// the instance serves. MaxConns is BasePoolConns plus ConnsPerAccount per
// account, capped at MaxDerivedConns; MinConns keeps one connection warm per
// account — the transferable part of aerion's IdleConnsPerAccount 1, which is
// that the idle side follows a quantity the app knows rather than a constant.
//
// An explicit setting bounds the derivation rather than being overridden by it:
// explicitMax is a ceiling an operator sets, and explicitMin caps the warm
// count. With the shipped defaults (max_conns 10, min_conns 1) a small
// installation gets the smaller derived pool while the warm count stays 1, and
// an operator who raises min_conns warms one connection per account up to it.
//
// A non-positive numAccounts means "no account signal": the configured values
// are returned unchanged, which is what every caller had before the derivation.
func PoolLimits(numAccounts int, explicitMax, explicitMin int32) (maxConns, minConns int32) {
	if numAccounts <= 0 {
		return explicitMax, explicitMin
	}
	// Clamping the account count before multiplying keeps the product far from
	// int32 overflow on a path that runs at boot.
	accounts := int32(min(numAccounts, int(MaxDerivedConns)))
	maxConns = min(BasePoolConns+ConnsPerAccount*accounts, MaxDerivedConns)
	if explicitMax > 0 && explicitMax < maxConns {
		maxConns = explicitMax
	}
	minConns = min(accounts, maxConns)
	if explicitMin > 0 && explicitMin < minConns {
		minConns = explicitMin
	}
	return maxConns, minConns
}

// Store wraps a pgx connection pool. It is safe for concurrent use.
type Store struct {
	pool *pgxpool.Pool
}

// Config holds the Postgres connection settings
// from config.Postgres.
//
// MaxConns and MinConns bound the limits derived from the account count (see
// PoolLimits) instead of replacing them; a zero value leaves the derived value
// in place. With NumAccounts zero and both limits zero, pgx's own defaults
// apply, unchanged.
type Config struct {
	DSN string
	// NumAccounts is how many accounts the instance serves, when the caller
	// already knows. Zero — the app's case — makes Open count the users table once
	// the pool is up.
	NumAccounts int
	MaxConns    int32
	MinConns    int32
}

// Open creates a pool for dsn and verifies connectivity before returning.
// It is OpenWithConfig with the connection limits left to their derivation.
func Open(ctx context.Context, dsn string) (*Store, error) {
	return OpenWithConfig(ctx, Config{DSN: dsn})
}

// OpenWithConfig creates a pool from cfg, sizes it from the account count, and
// verifies connectivity before returning.
//
// pgxpool fixes MaxConns and MinConns when the pool is built, so a pool cannot be
// re-tuned in place the way database/sql's SetMaxIdleConns re-tunes an idle list.
// The account count lives in the users table, so it is only reachable once a pool
// exists: Open sizes from cfg.NumAccounts when the caller knows it, and otherwise
// counts once, closing and reopening that single time when the count moves the
// limits.
func OpenWithConfig(ctx context.Context, cfg Config) (*Store, error) {
	limits := poolLimitsFrom(cfg, cfg.NumAccounts)
	pool, err := openPool(ctx, cfg.DSN, limits)
	if err != nil {
		return nil, err
	}

	accounts := max(cfg.NumAccounts, 0)
	if accounts == 0 {
		counted, err := countAccounts(ctx, pool)
		switch {
		case err != nil:
			// An un-migrated database has no users table, and a migration tool
			// opening one wants its configured limits rather than a boot failure.
			slog.Default().Debug("store: account count unavailable; keeping the configured pool limits", "error", err)
		case counted > 0:
			accounts = counted
			if retuned := poolLimitsFrom(cfg, counted); retuned != limits {
				pool.Close()
				if pool, err = openPool(ctx, cfg.DSN, retuned); err != nil {
					return nil, fmt.Errorf("reopen postgres pool at %d/%d connections: %w", retuned.max, retuned.min, err)
				}
				limits = retuned
			}
		}
	}

	logPoolSizing(ctx, limits, accounts)
	return New(pool), nil
}

// poolLimitsFrom derives cfg's limits for numAccounts.
func poolLimitsFrom(cfg Config, numAccounts int) poolLimits {
	maxConns, minConns := PoolLimits(numAccounts, cfg.MaxConns, cfg.MinConns)
	return poolLimits{max: maxConns, min: minConns}
}

// openPool builds and verifies one pool at the given limits. A zero limit leaves
// that pgx setting at its default.
func openPool(ctx context.Context, dsn string, limits poolLimits) (*pgxpool.Pool, error) {
	poolCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse postgres dsn: %w", err)
	}
	if limits.max > 0 {
		poolCfg.MaxConns = limits.max
	}
	if limits.min > 0 {
		poolCfg.MinConns = limits.min
	}
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("open postgres pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	return pool, nil
}

// countAccounts reports how many accounts the instance serves. The users table
// is the account register — store.EnsureUser inserts the row on first login — so
// its row count is the quantity the read path fans out over.
func countAccounts(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n); err != nil {
		return 0, fmt.Errorf("count accounts: %w", err)
	}
	return n, nil
}

// logPoolSizing records the pool's chosen size once per open. Sizing the pool is
// a boot outcome, so it is one info line, and the account count is named so the
// numbers can be checked against the derivation.
func logPoolSizing(ctx context.Context, limits poolLimits, accounts int) {
	attrs := []any{"max_conns", limits.max, "min_conns", limits.min}
	if accounts > 0 {
		attrs = append(attrs, "accounts", accounts)
	}
	slog.Default().InfoContext(ctx, "store: postgres pool sized", attrs...)
}

// LogPoolStats writes the pool's health — how many connections are acquired,
// idle and open, and how many acquirers have had to wait and for how long — at
// debug. It is what makes an exhausted pool observable before slow page renders
// force someone to guess, and it costs nothing at the default level: the record
// is dropped unless debug is enabled, and the snapshot is not even taken then.
func (s *Store) LogPoolStats(ctx context.Context) {
	logger := slog.Default()
	if !logger.Enabled(ctx, slog.LevelDebug) {
		return
	}
	stat := s.pool.Stat()
	logger.DebugContext(ctx, "store: postgres pool health",
		"acquired", stat.AcquiredConns(),
		"idle", stat.IdleConns(),
		"total", stat.TotalConns(),
		"max", stat.MaxConns(),
		"empty_acquires", stat.EmptyAcquireCount(),
		"empty_acquire_wait", stat.EmptyAcquireWaitTime(),
	)
}

// New wraps an existing pool. The caller retains ownership of pool and is
// responsible for closing it; Store methods only borrow it. Tests use this to
// supply a pool with a private search_path.
func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Pool returns the underlying connection pool so other persistence packages
// (internal/session, internal/cache) can run their own queries. The caller
// borrows the pool and must not close it.
func (s *Store) Pool() *pgxpool.Pool {
	return s.pool
}

// Close releases the underlying pool.
func (s *Store) Close() {
	s.pool.Close()
}
