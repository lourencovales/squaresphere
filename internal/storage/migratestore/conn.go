package migratestore

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	sqliteStore "git.assilvestrar.club/lourenco/squaresphere/internal/storage/sqlite"
)

// openSQLite opens the source database for the copy. It uses the SQLite
// backend's exported DSN builder so the copy sees the same connection
// parameters the app uses, but it owns its own pool: the backend's pool is
// unexported, and this package must not change a storage interface to reach
// it. The handle is read-write because the caller migrates the source in place
// before reading it.
func openSQLite(ctx context.Context, path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", sqliteStore.DSN(path))
	if err != nil {
		return nil, fmt.Errorf("open sqlite source %q: %w", path, err)
	}
	// One reader is enough for a sequential per-table scan, and a single
	// connection keeps the source from opening a pool of file handles.
	db.SetMaxOpenConns(1)
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping sqlite source %q: %w", path, err)
	}
	return db, nil
}

// openPostgres opens the destination pool, applying the optional search_path.
// The caller runs the store migration runner on it before copying.
func openPostgres(ctx context.Context, cfg Config) (*pgxpool.Pool, error) {
	poolCfg, err := pgxpool.ParseConfig(cfg.PostgresDSN)
	if err != nil {
		return nil, fmt.Errorf("parse postgres dsn: %w", err)
	}
	if cfg.MaxConns > 0 {
		poolCfg.MaxConns = cfg.MaxConns
	}
	if cfg.MinConns > 0 {
		poolCfg.MinConns = cfg.MinConns
	}
	if cfg.PostgresSearchPath != "" {
		poolCfg.ConnConfig.RuntimeParams["search_path"] = cfg.PostgresSearchPath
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
