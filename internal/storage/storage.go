// Package storage is the persistence seam: it selects the storage backend at
// startup and exposes the repositories the app consumes as interfaces, so the
// rest of the program never names a driver. Postgres is the only implemented
// backend and the default; the CGO-free SQLite driver lands in v0.7 tickets
// 03/04.
package storage

import (
	"context"
	"errors"
	"fmt"
	"time"

	"git.assilvestrar.club/lourenco/webmail/internal/cache"
	"git.assilvestrar.club/lourenco/webmail/internal/session"
	"git.assilvestrar.club/lourenco/webmail/internal/store"
)

// Driver names accepted by Open.
const (
	DriverPostgres = "postgres"
	DriverSQLite   = "sqlite"
)

// ErrSQLiteNotImplemented reports that storage.driver is "sqlite": the choice is
// understood, but the driver has not landed yet. Open wraps it so a caller can
// detect the case with errors.Is.
var ErrSQLiteNotImplemented = errors.New("sqlite storage backend is not implemented yet")

// Config carries the values Open needs to select and open a backend. It mirrors
// the connection settings from the config file's [storage], [postgres], and
// [sqlite] sections.
type Config struct {
	// Driver is the backend to open: DriverPostgres or DriverSQLite.
	Driver string
	// Postgres holds the connection settings for the Postgres driver.
	Postgres PostgresConfig
	// SQLite holds the settings for the SQLite driver.
	SQLite SQLite
}

// PostgresConfig holds the Postgres connection settings the driver opens with.
type PostgresConfig struct {
	DSN      string
	MaxConns int32
	MinConns int32
}

// SQLite holds the embedded SQLite settings. Path is the database file, required
// when the driver is DriverSQLite. The driver itself lands in v0.7 tickets
// 03/04.
type SQLite struct {
	Path string
}

// UserStore resolves the user a session belongs to.
type UserStore interface {
	EnsureUser(ctx context.Context, username string) (int64, error)
	GetUser(ctx context.Context, id int64) (store.User, error)
}

// FailureStore records and clears failed-login attempts in the rate-limit
// table. The server asserts the reader and resetter halves at runtime.
type FailureStore interface {
	IncrementFailure(ctx context.Context, key string, windowStart time.Time) (int, error)
	FailureCount(ctx context.Context, key string, windowStart time.Time) (int, error)
	ClearFailures(ctx context.Context, key string) error
}

// SessionStore is the server-side session table, including the activity,
// per-user cap, and expiry sweep the server drives.
type SessionStore interface {
	Create(ctx context.Context, s session.Session) (session.Session, error)
	Get(ctx context.Context, id string) (session.Session, error)
	Delete(ctx context.Context, id string) error
	Touch(ctx context.Context, id string) error
	CapSessionsPerUser(ctx context.Context, userID int64, max int) (int64, error)
	PurgeExpired(ctx context.Context) (int64, error)
}

// SettingsStore is the per-user UI preferences table.
type SettingsStore interface {
	GetUserSettings(ctx context.Context, userID int64) (store.UserSettings, error)
	SaveUserSettings(ctx context.Context, st store.UserSettings) error
}

// CalendarPrefStore is the per-user calendar legend preferences table.
type CalendarPrefStore interface {
	GetCalendarPrefs(ctx context.Context, userID int64) ([]store.CalendarPref, error)
	SaveCalendarPrefs(ctx context.Context, userID int64, prefs []store.CalendarPref) error
}

// IdentityStore is the per-user send-as identities table.
type IdentityStore interface {
	ListIdentities(ctx context.Context, userID int64) ([]store.Identity, error)
	SaveIdentity(ctx context.Context, id store.Identity) (store.Identity, error)
	DeleteIdentity(ctx context.Context, userID, id int64) error
}

// RenderStore is the persisted render-cache table.
type RenderStore interface {
	Get(ctx context.Context, key cache.RenderKey) (cache.RenderEntry, bool, error)
	Put(ctx context.Context, key cache.RenderKey, e cache.RenderEntry) error
}

// Backend is the selected storage backend's repositories plus its lifecycle. A
// consumer holds a *Backend and reads the seams it needs; it never names a
// driver.
type Backend struct {
	Users         UserStore
	Failures      FailureStore
	Sessions      SessionStore
	Settings      SettingsStore
	CalendarPrefs CalendarPrefStore
	Identities    IdentityStore
	Index         cache.IndexStore
	Envelopes     cache.EnvelopeStore
	Render        RenderStore

	maintain func(context.Context) error
	close    func()
}

// Maintain runs one bounded maintenance sweep: expired sessions and long-stale
// failed-login windows are removed so neither table grows without bound. The
// sweep is bounded per call so it never becomes one large, lock-heavy
// statement.
func (b *Backend) Maintain(ctx context.Context) error {
	return b.maintain(ctx)
}

// Close releases the backend's resources.
func (b *Backend) Close() {
	if b.close != nil {
		b.close()
	}
}

// Open selects the backend named by cfg.Driver and returns its repositories. It
// verifies connectivity before returning; a backend that fails to open releases
// its own resources before returning the error.
func Open(ctx context.Context, cfg Config) (*Backend, error) {
	switch cfg.Driver {
	case DriverPostgres:
		return openPostgres(ctx, cfg.Postgres)
	case DriverSQLite:
		return nil, fmt.Errorf("storage driver %q: %w; run with storage.driver = %q until v0.7 tickets 03/04 add it",
			cfg.Driver, ErrSQLiteNotImplemented, DriverPostgres)
	default:
		return nil, fmt.Errorf("storage driver %q is not recognised: must be %q or %q", cfg.Driver, DriverPostgres, DriverSQLite)
	}
}
