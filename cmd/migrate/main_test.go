package main

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"git.assilvestrar.club/lourenco/webmail/internal/storage"
)

// writeConfig writes a minimal valid config file and returns its path.
func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

// TestMigrationConfigSelectsConfiguredDriver proves cmd/migrate opens the
// driver named in the config, so a SQLite deployment can run migrations through
// the same command.
func TestMigrationConfigSelectsConfiguredDriver(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	t.Setenv("WEBMAIL_SESSION_ENCRYPTION_KEY", key)
	path := writeConfig(t, `
[storage]
driver = "sqlite"

[sqlite]
path = "/var/lib/webmail/webmail.sqlite3"
`)

	cfg, err := migrationConfig(path, "")
	if err != nil {
		t.Fatalf("migrationConfig: %v", err)
	}
	if cfg.Driver != storage.DriverSQLite {
		t.Errorf("driver = %q, want %q", cfg.Driver, storage.DriverSQLite)
	}
	if cfg.SQLite.Path != "/var/lib/webmail/webmail.sqlite3" {
		t.Errorf("sqlite path = %q, want the configured path", cfg.SQLite.Path)
	}
}

// TestMigrationConfigDSNShortcutForcesPostgres proves the historical
// `webmail-migrate -dsn ...` invocation still selects Postgres without a config
// file.
func TestMigrationConfigDSNShortcutForcesPostgres(t *testing.T) {
	cfg, err := migrationConfig("", "postgres://webmail@127.0.0.1/webmail")
	if err != nil {
		t.Fatalf("migrationConfig: %v", err)
	}
	if cfg.Driver != storage.DriverPostgres {
		t.Errorf("driver = %q, want %q", cfg.Driver, storage.DriverPostgres)
	}
	if cfg.Postgres.DSN != "postgres://webmail@127.0.0.1/webmail" {
		t.Errorf("dsn = %q, want the -dsn value", cfg.Postgres.DSN)
	}
}
