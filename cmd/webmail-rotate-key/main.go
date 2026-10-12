// Command webmail-rotate-key re-encrypts every session vault row under the
// configured active key, as described in docs/configuration.md and ADR-0003.
//
// Run it offline against a stopped or quiesced server. The configuration names
// the new active key plus every key being retired; the retired keys are held
// decryption-only so a rotation interrupted partway still leaves every row
// readable. The command is idempotent: a row already sealed under the active
// key is skipped, so a failed run can simply be repeated.
package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"git.assilvestrar.club/lourenco/webmail/internal/config"
	"git.assilvestrar.club/lourenco/webmail/internal/session"
	"git.assilvestrar.club/lourenco/webmail/internal/storage"
)

// configEnv names the environment variable that points at the TOML config
// file, matching the webmail server. An empty value means "defaults plus
// environment overrides only".
const configEnv = "WEBMAIL_CONFIG"

// connectTimeout bounds the database connection check at startup.
const connectTimeout = 10 * time.Second

func main() {
	configPath := flag.String("config", os.Getenv(configEnv), "path to the TOML config file (defaults to $WEBMAIL_CONFIG)")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		slog.Error("failed to load configuration", "error", err)
		os.Exit(1)
	}

	keyring, err := session.NewVault(cfg.Session)
	if err != nil {
		slog.Error("failed to build session password vault", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	connectCtx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	backend, err := storage.Open(connectCtx, storage.Config{
		Driver: cfg.Storage.Driver,
		Postgres: storage.PostgresConfig{
			DSN:      cfg.Postgres.DSN,
			MaxConns: cfg.Postgres.MaxConns,
			MinConns: cfg.Postgres.MinConns,
		},
		SQLite: storage.SQLite{Path: cfg.SQLite.Path},
	})
	if err != nil {
		slog.Error("failed to open database", "error", err)
		os.Exit(1)
	}
	defer backend.Close()

	rotated, err := session.RotateKey(ctx, backend.Sessions, keyring)
	if err != nil {
		// Rows are rewritten one at a time, so a failed run leaves the vault
		// readable under the active or a retired key. Re-running resumes.
		slog.Error("session vault key rotation failed; vault remains readable, rerun to resume",
			"error", err, "rotated", rotated)
		os.Exit(1)
	}
	slog.Info("session vault key rotation complete",
		"active_key_id", keyring.KeyID(), "rotated", rotated)
}
