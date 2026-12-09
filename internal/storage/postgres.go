package storage

import (
	"context"
	"errors"
	"fmt"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/cache"
	"git.assilvestrar.club/lourenco/squaresphere/internal/session"
	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
)

// staleFailureRetention is how long an expired rate-limit window is kept before
// the sweeper may delete it. Retaining a full day keeps a window that has rolled
// over but could still be read by a clock-skewed node, while bounding the
// table's growth.
const staleFailureRetention = 24 * time.Hour

// openPostgres opens the Postgres backend: one pgx pool shared by the store,
// session, and cache repositories, exactly as the app wired them before the
// seam.
func openPostgres(ctx context.Context, cfg PostgresConfig) (*Backend, error) {
	st, err := store.OpenWithConfig(ctx, store.Config{
		DSN:      cfg.DSN,
		MaxConns: cfg.MaxConns,
		MinConns: cfg.MinConns,
	})
	if err != nil {
		return nil, err
	}
	sessions := session.New(st.Pool())
	return &Backend{
		Users:          st,
		Failures:       st,
		Sessions:       sessions,
		Settings:       st,
		CalendarPrefs:  st,
		Identities:     st,
		Push:           st,
		LatestSessions: st,
		Index:          cache.NewIndexRepository(st.Pool()),
		Envelopes:      cache.NewEnvelopeRepository(st.Pool()),
		Render:         cache.NewRenderRepository(st.Pool()),
		maintain: func(ctx context.Context) error {
			return maintainPostgres(ctx, st, sessions)
		},
		close:   st.Close,
		migrate: st.Migrate,
		ping: func(ctx context.Context) error {
			if err := st.Pool().Ping(ctx); err != nil {
				return err
			}
			// The readiness probe is the one place the process already asks the
			// database a question, so it is where the pool's health is sampled: a
			// debug line when the level is enabled, nothing otherwise.
			st.LogPoolStats(ctx)
			return nil
		},
	}, nil
}

// maintainPostgres sweeps expired sessions and long-stale failed-login windows
// in bounded steps. An error in either phase is joined into the returned error
// and the caller logs and continues, so a transient database failure cannot
// take the server down.
func maintainPostgres(ctx context.Context, st *store.Store, sessions *session.Repository) error {
	var errs []error
	if _, err := sessions.PurgeExpired(ctx); err != nil {
		errs = append(errs, fmt.Errorf("purge expired sessions: %w", err))
	}
	cutoff := time.Now().Add(-staleFailureRetention)
	for {
		n, err := st.PurgeStaleFailures(ctx, cutoff, store.DefaultStaleFailureBatch)
		if err != nil {
			errs = append(errs, fmt.Errorf("purge stale failure counters: %w", err))
			break
		}
		if n < store.DefaultStaleFailureBatch {
			break
		}
	}
	return errors.Join(errs...)
}
