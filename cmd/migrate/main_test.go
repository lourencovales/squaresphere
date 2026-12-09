package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/storage"
	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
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
	t.Setenv("SQUARESPHERE_SESSION_ENCRYPTION_KEY", key)
	path := writeConfig(t, `
[storage]
driver = "sqlite"

[sqlite]
path = "/var/lib/squaresphere/squaresphere.sqlite3"
`)

	cfg, err := migrationConfig(path, "")
	if err != nil {
		t.Fatalf("migrationConfig: %v", err)
	}
	if cfg.Driver != storage.DriverSQLite {
		t.Errorf("driver = %q, want %q", cfg.Driver, storage.DriverSQLite)
	}
	if cfg.SQLite.Path != "/var/lib/squaresphere/squaresphere.sqlite3" {
		t.Errorf("sqlite path = %q, want the configured path", cfg.SQLite.Path)
	}
}

// TestMigrationConfigDSNShortcutForcesPostgres proves the historical
// `squaresphere-migrate -dsn ...` invocation still selects Postgres without a config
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

// logLine decodes the single JSON record written to out, which is what
// logSchemaTooNew's logger is configured to produce in these tests.
func logLine(t *testing.T, out []byte) map[string]any {
	t.Helper()
	var record map[string]any
	if err := json.Unmarshal(out, &record); err != nil {
		t.Fatalf("decode log line %q: %v", out, err)
	}
	return record
}

// TestLogSchemaTooNewNamesBothVersions proves a rollback refuses with an
// instruction rather than a stack trace: the database's version and this
// build's version are fields, and the message carries the remedy.
func TestLogSchemaTooNewNamesBothVersions(t *testing.T) {
	var out bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&out, nil))
	err := fmt.Errorf("apply migrations: %w", store.ErrSchemaTooNew{DBVersion: 12, BuildVersion: 9})

	if !logSchemaTooNew(logger, err) {
		t.Fatal("logSchemaTooNew on a schema-too-new error = false, want true")
	}
	record := logLine(t, out.Bytes())
	if record["level"] != "ERROR" {
		t.Errorf("level = %v, want ERROR", record["level"])
	}
	if record["db_version"] != float64(12) || record["build_version"] != float64(9) {
		t.Errorf("db_version/build_version = %v/%v, want 12/9",
			record["db_version"], record["build_version"])
	}
	msg, _ := record["msg"].(string)
	if !strings.Contains(msg, "newer than this build") {
		t.Errorf("msg = %q, want it to say the schema is newer than the build", msg)
	}
	errText, _ := record["error"].(string)
	if !strings.Contains(errText, "restore the pre-migration backup") {
		t.Errorf("error = %q, want the rollback remedy in it", errText)
	}
}

// TestLogSchemaTooNewLeavesOtherErrorsAlone keeps the branch narrow: an ordinary
// migration failure is logged by the caller, in its own words.
func TestLogSchemaTooNewLeavesOtherErrorsAlone(t *testing.T) {
	var out bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&out, nil))
	if logSchemaTooNew(logger, errors.New("connection refused")) {
		t.Error("logSchemaTooNew on an ordinary error = true, want false")
	}
	if out.Len() != 0 {
		t.Errorf("logged %q for an ordinary error, want nothing", out.String())
	}
}
