// Command squaresphere-rotate-key re-encrypts every session vault row under the
// configured active key, as described in docs/configuration.md and ADR-0003.
//
// Run it offline against a stopped or quiesced server. The configuration names
// the new active key plus every key being retired; the retired keys are held
// decryption-only so a rotation interrupted partway still leaves every row
// readable. The command is idempotent: a version-2 row already under the active
// key is skipped, so a failed run can simply be repeated, while a version-1
// row is re-sealed as version 2 so the row binding is applied.
package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/config"
	"git.assilvestrar.club/lourenco/squaresphere/internal/session"
	"git.assilvestrar.club/lourenco/squaresphere/internal/storage"
)

// configEnv names the environment variable that points at the TOML config
// file, matching the webmail server. An empty value means "defaults plus
// environment overrides only".
const configEnv = "SQUARESPHERE_CONFIG"

// connectTimeout bounds the database connection check at startup.
const connectTimeout = 10 * time.Second

func main() {
	configPath := flag.String("config", configPathDefault(), "path to the TOML config file (defaults to $SQUARESPHERE_CONFIG)")
	dryRun := flag.Bool("dry-run", false, "report what a rotation would change and write nothing")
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

	if *dryRun {
		os.Exit(reportPlan(ctx, backend.Sessions, keyring, slog.Default()))
	}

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

// reportPlan prints what a rotation would do, writing nothing, and returns the
// process exit code. It is non-zero when a real run would fail, so the dry run
// is a check rather than a formality: rotation is a security operation an
// operator should trigger knowingly. It takes a logger rather than using the
// default so its behaviour is testable.
func reportPlan(ctx context.Context, store session.RotationStore, keyring *session.Vault, logger *slog.Logger) int {
	plan, err := session.PlanRotation(ctx, store, keyring)
	if err != nil {
		logger.Error("session vault rotation plan failed", "error", err)
		return 1
	}

	for _, keyID := range plan.KeyIDs() {
		logger.Info("vault rows sealed under key",
			"key_id", keyID,
			"rows", plan.PerKey[keyID],
			"active", keyID == plan.ActiveKeyID)
	}
	logger.Info("session vault rotation plan",
		"active_key_id", plan.ActiveKeyID,
		"rows", plan.Rows,
		"to_rotate", plan.Planned(),
		"unreadable", len(plan.Unreadable),
		"dry_run", true)

	if len(plan.Unreadable) > 0 {
		logger.Error("rotation would fail: the configured keyring cannot open these rows",
			"rows", plan.Unreadable)
		return 1
	}
	return 0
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
