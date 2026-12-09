package main

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/storage/migratestore"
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

// TestMigrationConfigPrefersFlags proves an explicit source path and DSN need
// no config file at all.
func TestMigrationConfigPrefersFlags(t *testing.T) {
	cfg, err := migrationConfig("", "/tmp/squaresphere.sqlite3", "postgres://webmail@127.0.0.1/webmail", "webmail", true, false)
	if err != nil {
		t.Fatalf("migrationConfig: %v", err)
	}
	if cfg.SQLitePath != "/tmp/squaresphere.sqlite3" {
		t.Errorf("sqlite path = %q, want the flag value", cfg.SQLitePath)
	}
	if cfg.PostgresDSN != "postgres://webmail@127.0.0.1/webmail" {
		t.Errorf("dsn = %q, want the flag value", cfg.PostgresDSN)
	}
	if cfg.PostgresSearchPath != "webmail" {
		t.Errorf("schema = %q, want the flag value", cfg.PostgresSearchPath)
	}
	if !cfg.IncludeRenderCache || cfg.IncludeRateLimit {
		t.Errorf("include flags = render:%v rate:%v, want the flag values", cfg.IncludeRenderCache, cfg.IncludeRateLimit)
	}
}

// TestMigrationConfigFallsBackToTheConfig proves a SQLite deployment's config
// supplies the source path and pool limits, so the tool needs the destination
// DSN only. SQUARESPHERE_POSTGRES_DSN is pinned so an ambient value cannot vary the
// result.
func TestMigrationConfigFallsBackToTheConfig(t *testing.T) {
	t.Setenv("SQUARESPHERE_SESSION_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("SQUARESPHERE_POSTGRES_DSN", "postgres://pinned@127.0.0.1/webmail")
	path := writeConfig(t, `
[storage]
driver = "sqlite"

[sqlite]
path = "/var/lib/squaresphere/squaresphere.sqlite3"

[postgres]
max_conns = 4
`)

	cfg, err := migrationConfig(path, "", "", "", false, false)
	if err != nil {
		t.Fatalf("migrationConfig: %v", err)
	}
	if cfg.SQLitePath != "/var/lib/squaresphere/squaresphere.sqlite3" {
		t.Errorf("sqlite path = %q, want the configured path", cfg.SQLitePath)
	}
	if cfg.PostgresDSN != "postgres://pinned@127.0.0.1/webmail" {
		t.Errorf("dsn = %q, want the env-supplied dsn", cfg.PostgresDSN)
	}
	if cfg.MaxConns != 4 {
		t.Errorf("max conns = %d, want the configured 4", cfg.MaxConns)
	}
}

// TestMigrationConfigRejectsMissingDestination proves the tool fails with a
// pointer to the setting instead of attempting a migration with an empty DSN.
func TestMigrationConfigRejectsMissingDestination(t *testing.T) {
	t.Setenv("SQUARESPHERE_SESSION_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("SQUARESPHERE_POSTGRES_DSN", "")
	path := writeConfig(t, `
[sqlite]
path = "/var/lib/squaresphere/squaresphere.sqlite3"
`)

	_, err := migrationConfig(path, "", "", "", false, false)
	if err == nil {
		t.Fatal("migrationConfig = nil error, want a missing-destination error")
	}
	if !strings.Contains(err.Error(), "postgres.dsn") {
		t.Errorf("error = %v, want it to name postgres.dsn", err)
	}
}

// TestMigrationConfigFlagsTheWayOutOfAConfigFailure proves that when the config
// fallback cannot load — the common case being a missing
// SQUARESPHERE_SESSION_ENCRYPTION_KEY, which the copy never needs — the error points
// the operator at -sqlite and -postgres-dsn, which skip loading the server
// config entirely.
func TestMigrationConfigFlagsTheWayOutOfAConfigFailure(t *testing.T) {
	t.Setenv("SQUARESPHERE_SESSION_ENCRYPTION_KEY", "")
	path := writeConfig(t, `
[sqlite]
path = "/var/lib/squaresphere/squaresphere.sqlite3"

[postgres]
dsn = "postgres://webmail@127.0.0.1/webmail"
`)

	_, err := migrationConfig(path, "", "", "", false, false)
	if err == nil {
		t.Fatal("migrationConfig = nil error, want a config-load failure")
	}
	if !strings.Contains(err.Error(), "-sqlite and -postgres-dsn") {
		t.Errorf("error = %v, want it to point at -sqlite and -postgres-dsn", err)
	}
}

// reportFixture is a two-table report: one copied, one skipped.
func reportFixture() migratestore.Report {
	return migratestore.Report{Tables: []migratestore.TableReport{
		{Name: "users", SourceRows: 2, DestRows: 2, Copied: true},
		{Name: "message_render"},
	}}
}

// TestWriteReportMarksSkippedTables proves the report distinguishes copied rows
// from tables the run left out.
func TestWriteReportMarksSkippedTables(t *testing.T) {
	var sb strings.Builder
	err := writeReport(&sb, reportFixture())
	if err != nil {
		t.Fatalf("writeReport: %v", err)
	}
	out := sb.String()
	if !strings.Contains(out, "users") || !strings.Contains(out, "copied") {
		t.Errorf("report = %q, want the copied users table", out)
	}
	if !strings.Contains(out, "message_render") || !strings.Contains(out, "skipped") {
		t.Errorf("report = %q, want the skipped message_render table", out)
	}
}
