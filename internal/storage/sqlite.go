package storage

import (
	"context"
	"errors"
	"fmt"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/cache"
	"git.assilvestrar.club/lourenco/squaresphere/internal/session"
	sqliteStore "git.assilvestrar.club/lourenco/squaresphere/internal/storage/sqlite"
	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
)

// Compile-time proof the backends' repositories satisfy the seam interfaces.
var (
	_ UserStore             = (*store.Store)(nil)
	_ UserStore             = (*sqliteStore.Store)(nil)
	_ SettingsStore         = (*store.Store)(nil)
	_ SettingsStore         = (*sqliteStore.Store)(nil)
	_ CalendarPrefStore     = (*store.Store)(nil)
	_ CalendarPrefStore     = (*sqliteStore.Store)(nil)
	_ IdentityStore         = (*store.Store)(nil)
	_ IdentityStore         = (*sqliteStore.Store)(nil)
	_ cache.IndexStore      = (*cache.IndexRepository)(nil)
	_ cache.IndexStore      = (*sqliteStore.IndexRepository)(nil)
	_ cache.EnvelopeStore   = (*cache.EnvelopeRepository)(nil)
	_ cache.EnvelopeStore   = (*sqliteStore.EnvelopeRepository)(nil)
	_ RenderStore           = (*cache.RenderRepository)(nil)
	_ RenderStore           = (*sqliteStore.RenderRepository)(nil)
	_ SessionStore          = (*session.Repository)(nil)
	_ SessionStore          = (*sqliteStore.SessionRepository)(nil)
	_ session.RotationStore = (*session.Repository)(nil)
	_ session.RotationStore = (*sqliteStore.SessionRepository)(nil)
)

// openSQLite opens the embedded backend: one *sql.DB shared by the store,
// session, and cache repositories. The schema is applied here with
// store.MigrateSQLite, so a SQLite deployment needs no separate migration step;
// the runner is idempotent, so Backend.Migrate is a safe re-run.
func openSQLite(ctx context.Context, cfg SQLite) (*Backend, error) {
	db, err := sqliteStore.Open(ctx, cfg.Path)
	if err != nil {
		return nil, err
	}
	if err := db.Migrate(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate sqlite database %q: %w", cfg.Path, err)
	}
	st := sqliteStore.NewStore(db)
	sessions := sqliteStore.NewSessionRepository(db)
	return &Backend{
		Users:          st,
		Failures:       st,
		Sessions:       sessions,
		Settings:       st,
		CalendarPrefs:  st,
		Identities:     st,
		Push:           st,
		LatestSessions: st,
		Index:          sqliteStore.NewIndexRepository(db),
		Envelopes:      sqliteStore.NewEnvelopeRepository(db),
		Render:         sqliteStore.NewRenderRepository(db),
		maintain: func(ctx context.Context) error {
			return maintainSQLite(ctx, st, sessions)
		},
		close:   db.Close,
		migrate: db.Migrate,
		ping:    db.Ping,
	}, nil
}

// maintainSQLite sweeps expired sessions and long-stale failed-login windows in
// bounded steps, mirroring maintainPostgres.
func maintainSQLite(ctx context.Context, st *sqliteStore.Store, sessions *sqliteStore.SessionRepository) error {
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
