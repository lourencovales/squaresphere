// Command migrate applies pending database migrations and exits. It is the
// deployment counterpart to the migration runner in internal/store: startup
// wiring stays in cmd/webmail, while schema changes run as their own step.
package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"git.assilvestrar.club/lourenco/webmail/internal/store"
)

func main() {
	dsn := flag.String("dsn", os.Getenv("WEBMAIL_POSTGRES_DSN"), "Postgres DSN (defaults to $WEBMAIL_POSTGRES_DSN)")
	flag.Parse()

	if *dsn == "" {
		slog.Error("no Postgres DSN: pass -dsn or set WEBMAIL_POSTGRES_DSN")
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, *dsn)
	if err != nil {
		slog.Error("connect to postgres", "error", err)
		os.Exit(1)
	}
	defer st.Close()

	if err := st.Migrate(ctx); err != nil {
		slog.Error("apply migrations", "error", err)
		os.Exit(1)
	}
	slog.Info("migrations applied")
}
