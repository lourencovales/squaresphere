// Command squaresphere-migrate-store copies a SQLite deployment's data into
// Postgres, the one supported migration direction. Run it offline against a
// stopped server, as docs/deployment.md (§12) describes: take a VACUUM INTO
// backup of the SQLite file, run the tool, point the config at Postgres, start.
//
// The tool is idempotent and resumable, so an interrupted run can simply be
// repeated, and it exits non-zero when a table's source and destination row
// counts disagree rather than reporting a false success.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"text/tabwriter"

	"git.assilvestrar.club/lourenco/squaresphere/internal/config"
	"git.assilvestrar.club/lourenco/squaresphere/internal/storage/migratestore"
)

// configEnv names the environment variable that points at the TOML config file,
// matching the webmail server.
const configEnv = "SQUARESPHERE_CONFIG"

func main() {
	configPath := flag.String("config", configPathDefault(), "path to the TOML config file (defaults to $SQUARESPHERE_CONFIG)")
	sqlitePath := flag.String("sqlite", "", "source SQLite database file (defaults to sqlite.path in the config)")
	dsn := flag.String("postgres-dsn", "", "destination Postgres DSN (defaults to postgres.dsn / SQUARESPHERE_POSTGRES_DSN)")
	schema := flag.String("postgres-schema", "", "destination Postgres schema (search_path); the migration creates its tables there")
	includeRenderCache := flag.Bool("include-render-cache", false, "also copy message_render, the persisted render cache (skipped by default: the app rebuilds it on first open)")
	includeRateLimit := flag.Bool("include-rate-limit", false, "also copy rate_limit, the transient login counters (skipped by default: they expire on their own)")
	flag.Usage = usage
	flag.Parse()

	cfg, err := migrationConfig(*configPath, *sqlitePath, *dsn, *schema, *includeRenderCache, *includeRateLimit)
	if err != nil {
		slog.Error("failed to resolve migration configuration", "error", err)
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	report, err := migratestore.Migrate(ctx, cfg)
	if err != nil {
		slog.Error("store migration failed; fix the problem and re-run to resume", "error", err)
		os.Exit(1)
	}
	if err := writeReport(os.Stdout, report); err != nil {
		slog.Error("write report", "error", err)
		os.Exit(1)
	}
}

// usage documents the direction and the default table selection.
func usage() {
	fmt.Fprintf(flag.CommandLine.Output(), `squaresphere-migrate-store copies a SQLite database into Postgres.

The migration direction is one-way (SQLite -> Postgres). It copies users,
sessions, mailbox_index, envelope_cache, user_settings, identities, and
calendar_prefs. The persisted render cache (message_render) and the transient
login counters (rate_limit) are skipped by default; pass -include-render-cache
or -include-rate-limit to copy them too.

Run it against a stopped server. Every table upserts on its primary key, so a
re-run is safe and resumes an interrupted run. A per-table row-count mismatch
fails the command.

Usage:
`)
	flag.PrintDefaults()
}

// migrationConfig resolves the source path and destination DSN. Flags win; a
// missing value falls back to the config file so the tool needs no flags on a
// configured host, exactly like cmd/migrate.
func migrationConfig(configPath, sqlitePath, dsn, schema string, includeRenderCache, includeRateLimit bool) (migratestore.Config, error) {
	cfg := migratestore.Config{
		SQLitePath:         sqlitePath,
		PostgresDSN:        dsn,
		PostgresSearchPath: schema,
		IncludeRenderCache: includeRenderCache,
		IncludeRateLimit:   includeRateLimit,
	}
	if cfg.SQLitePath != "" && cfg.PostgresDSN != "" {
		return cfg, nil
	}

	app, err := config.Load(configPath)
	if err != nil {
		return migratestore.Config{}, fmt.Errorf("load configuration: %w; pass -sqlite and -postgres-dsn to skip loading the server config", err)
	}
	if cfg.SQLitePath == "" {
		cfg.SQLitePath = app.SQLite.Path
	}
	if cfg.PostgresDSN == "" {
		cfg.PostgresDSN = app.Postgres.DSN
		cfg.MaxConns = app.Postgres.MaxConns
		cfg.MinConns = app.Postgres.MinConns
	}
	if cfg.SQLitePath == "" {
		return migratestore.Config{}, fmt.Errorf("no SQLite source: set -sqlite or sqlite.path in the config")
	}
	if cfg.PostgresDSN == "" {
		return migratestore.Config{}, fmt.Errorf("no Postgres destination: set -postgres-dsn or postgres.dsn in the config")
	}
	return cfg, nil
}

// writeReport prints one line per table. Skipped tables show as skipped so the
// operator can see what was not copied.
func writeReport(w io.Writer, report migratestore.Report) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "TABLE\tSOURCE\tDESTINATION\tSTATUS")
	for _, tr := range report.Tables {
		if !tr.Copied {
			fmt.Fprintf(tw, "%s\t-\t-\tskipped\n", tr.Name)
			continue
		}
		fmt.Fprintf(tw, "%s\t%d\t%d\tcopied\n", tr.Name, tr.SourceRows, tr.DestRows)
	}
	return tw.Flush()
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
