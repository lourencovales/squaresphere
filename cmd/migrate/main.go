// Command migrate applies pending database migrations and exits. It is the
// manual counterpart to the storage seam's migration runner: since ADR-0033 the
// server applies pending migrations itself at startup (the default), so this
// command is off the required deployment path — an operator opts out with
// storage.auto_migrate = false and runs it by hand, or uses it for an explicit,
// journaled DDL step. Its staleness relative to the server binary can no
// longer break a deploy, because the server no longer depends on it.
//
// The backend is selected by the configuration (storage.driver), exactly as the
// server selects it, so a Postgres or SQLite deployment uses the same command.
// The -dsn flag remains a Postgres shortcut: when set it forces the Postgres
// driver, so existing Postgres deployments need no config change.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"git.assilvestrar.club/lourenco/squaresphere/internal/config"
	"git.assilvestrar.club/lourenco/squaresphere/internal/storage"
	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
)

// configEnv names the environment variable that points at the TOML config file,
// matching the webmail server.
const configEnv = "SQUARESPHERE_CONFIG"

func main() {
	configPath := flag.String("config", configPathDefault(), "path to the TOML config file (defaults to $SQUARESPHERE_CONFIG)")
	dsn := flag.String("dsn", "", "Postgres DSN shortcut (overrides the configured backend with postgres)")
	flag.Parse()

	storageCfg, err := migrationConfig(*configPath, *dsn)
	if err != nil {
		slog.Error("failed to load configuration", "error", err)
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	backend, err := storage.Open(ctx, storageCfg)
	if err != nil {
		slog.Error("open storage", "error", err)
		os.Exit(1)
	}
	defer backend.Close()

	if err := backend.Migrate(ctx); err != nil {
		if !logSchemaTooNew(slog.Default(), err) {
			slog.Error("apply migrations", "error", err)
		}
		os.Exit(1)
	}
	slog.Info("migrations applied", "driver", storageCfg.Driver)
}

// logSchemaTooNew logs err as a schema-too-new refusal, with the database's and
// this build's migration versions as fields, and reports whether it was one.
// The error text carries the remedy, so the operator reads an instruction
// rather than a stack trace. It takes a logger rather than using the default so
// the refusal is testable.
func logSchemaTooNew(logger *slog.Logger, err error) bool {
	tooNew, ok := errors.AsType[store.ErrSchemaTooNew](err)
	if !ok {
		return false
	}
	logger.Error("database schema is newer than this build",
		"error", err,
		"db_version", tooNew.DBVersion,
		"build_version", tooNew.BuildVersion)
	return true
}

// migrationConfig resolves the backend the command opens. A non-empty -dsn
// forces the Postgres driver with that DSN (the historical
// `squaresphere-migrate -dsn ...` invocation); otherwise it loads the config file,
// which also honours SQUARESPHERE_POSTGRES_DSN and the other environment overrides.
func migrationConfig(configPath, dsn string) (storage.Config, error) {
	if dsn != "" {
		return storage.Config{
			Driver:   storage.DriverPostgres,
			Postgres: storage.PostgresConfig{DSN: dsn},
		}, nil
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		return storage.Config{}, err
	}
	return storage.Config{
		Driver: cfg.Storage.Driver,
		Postgres: storage.PostgresConfig{
			DSN:      cfg.Postgres.DSN,
			MaxConns: cfg.Postgres.MaxConns,
			MinConns: cfg.Postgres.MinConns,
		},
		SQLite: storage.SQLite{Path: cfg.SQLite.Path},
	}, nil
}

// configPathDefault resolves the config path: the SQUARESPHERE_CONFIG value,
// else the legacy WEBMAIL_CONFIG spelling a pre-rename deployment still
// exports (ADR-0034; the fallback goes at v2.1).
func configPathDefault() string {
	if v, ok := os.LookupEnv(configEnv); ok {
		return v
	}
	return os.Getenv("WEBMAIL_CONFIG")
}
