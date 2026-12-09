// Package storage is the persistence seam: it selects the storage backend at
// startup and exposes the repositories the app consumes as interfaces, so the
// rest of the program never names a driver. Postgres is the default backend;
// opt-in SQLite (internal/storage/sqlite) is selected by storage.driver.
package storage

import (
	"context"
	"errors"
	"fmt"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/cache"
	"git.assilvestrar.club/lourenco/squaresphere/internal/push"
	"git.assilvestrar.club/lourenco/squaresphere/internal/session"
	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
)

// Driver names accepted by Open.
const (
	DriverPostgres = "postgres"
	DriverSQLite   = "sqlite"
)

// Config carries the values Open needs to select and open a backend. It mirrors
// the connection settings from the config file's [storage], [postgres], and
// [sqlite] sections.
type Config struct {
	// Driver is the backend to open: DriverPostgres or DriverSQLite.
	Driver string
	// AutoMigrate has the Postgres backend apply its pending migrations as part
	// of Open (ADR-0033), so a deployment is one binary. SQLite always applies
	// its schema while opening — the knob cannot decline that, because an
	// embedded database without its schema is not a database.
	AutoMigrate bool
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
// when the driver is DriverSQLite.
type SQLite struct {
	Path string
}

// UserStore resolves the user a session belongs to.
type UserStore interface {
	EnsureUser(ctx context.Context, username string) (int64, error)
	GetUser(ctx context.Context, id int64) (store.User, error)
}

// FailureStore records, reads, releases, and clears failed-login attempts in
// the rate-limit table. The server asserts the reader and resetter halves at
// runtime; the counter and release halves are required.
type FailureStore interface {
	IncrementFailure(ctx context.Context, key string, windowStart time.Time) (int, error)
	ReleaseFailure(ctx context.Context, key string, windowStart time.Time) error
	FailureCount(ctx context.Context, key string, windowStart time.Time) (int, error)
	ClearFailures(ctx context.Context, key string) error
}

// SessionStore is the server-side session table, including the activity,
// per-user cap, and expiry sweep the server drives, plus the vault-rotation
// operations the offline squaresphere-rotate-key command drives through the seam.
type SessionStore interface {
	Create(ctx context.Context, s session.Session) (session.Session, error)
	Get(ctx context.Context, id string) (session.Session, error)
	Delete(ctx context.Context, id string) error
	Touch(ctx context.Context, id string) error
	CapSessionsPerUser(ctx context.Context, userID int64, max int, keepID string) (int64, error)
	PurgeExpired(ctx context.Context) (int64, error)

	// RotationRows and RewritePassword re-encrypt the password vault without a
	// blind re-encrypt (ADR-0003); session.RotateKey drives them.
	RotationRows(ctx context.Context) ([]session.RotationRow, error)
	RewritePassword(ctx context.Context, id string, ciphertext []byte, keyID string) error
}

// SettingsStore is the per-user UI preferences table.
type SettingsStore interface {
	GetUserSettings(ctx context.Context, userID int64) (store.UserSettings, error)
	SaveUserSettings(ctx context.Context, st store.UserSettings) error
}

// CalendarPrefStore is the per-user calendar legend preferences table.
type CalendarPrefStore interface {
	GetCalendarPrefs(ctx context.Context, userID int64) ([]store.CalendarPref, error)
	SaveCalendarPref(ctx context.Context, userID int64, pref store.CalendarPref) error
}

// LatestSessionSource is the per-user most-recent-session read the background
// reminder sweep needs: reminders fire without a request, so there is no
// session in a request context to take credentials from. The rows come back
// vault-sealed; the sweep decrypts with the request path's own vault.
type LatestSessionSource interface {
	LatestSessionPerUser(ctx context.Context, userIDs []int64) (map[int64]push.SealedSession, error)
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
	// PurgeOlderThan removes at most batch rows last written before cutoff and
	// reports how many it removed. It is the maintenance sweep's backstop for a
	// render whose envelope vanished by a path the delete seams do not see, so
	// the table cannot grow without bound.
	PurgeOlderThan(ctx context.Context, cutoff time.Time, batch int) (int64, error)
}

// Backend is the selected storage backend's repositories plus its lifecycle. A
// consumer holds a *Backend and reads the seams it needs; it never names a
// driver.
type Backend struct {
	Users          UserStore
	Failures       FailureStore
	Sessions       SessionStore
	Settings       SettingsStore
	CalendarPrefs  CalendarPrefStore
	Identities     IdentityStore
	Push           push.Store
	LatestSessions LatestSessionSource
	Index          cache.IndexStore
	Envelopes      cache.EnvelopeStore
	Render         RenderStore

	maintain func(context.Context) error
	migrate  func(context.Context) error
	close    func()
	// ping reports whether the database answers. It backs the readiness probe,
	// so Open always sets it.
	ping func(context.Context) error
}

// Maintain runs one bounded maintenance sweep: expired sessions and long-stale
// failed-login windows are removed so neither table grows without bound. The
// sweep is bounded per call so it never becomes one large, lock-heavy
// statement.
//
// Like Migrate, an unset sweep is a construction error rather than a nil call.
func (b *Backend) Maintain(ctx context.Context) error {
	if b.maintain == nil {
		return errors.New("storage: backend has no maintenance sweep")
	}
	return b.maintain(ctx)
}

// Migrate applies the backend's pending migrations. SQLite applies its schema
// at Open, so this is an idempotent re-run; Postgres runs the pgx migration
// runner. cmd/migrate drives migrations through this seam for either driver.
//
// A backend with no runner is a construction error rather than a nil call: an
// unset field here used to panic, and a panic is a poor failure for the tool an
// operator runs during an upgrade.
func (b *Backend) Migrate(ctx context.Context) error {
	if b.migrate == nil {
		return errors.New("storage: backend has no migration runner")
	}
	return b.migrate(ctx)
}

// Close releases the backend's resources.
func (b *Backend) Close() {
	if b.close != nil {
		b.close()
	}
}

// Ping reports whether the backend's database answers. It is what the readiness
// probe asks of the process — a server that can render pages but cannot reach
// its store is not ready — and the caller supplies the deadline, because a
// readiness check that can hang is worse than none.
//
// A backend with no probe is a construction error, not "nothing to check": Open
// always sets one, so failing closed here surfaces the mistake instead of
// reporting a readiness the backend cannot verify.
func (b *Backend) Ping(ctx context.Context) error {
	if b.ping == nil {
		return errors.New("storage: backend has no database probe")
	}
	return b.ping(ctx)
}

// Open selects the backend named by cfg.Driver and returns its repositories. It
// verifies connectivity before returning; a backend that fails to open releases
// its own resources before returning the error.
func Open(ctx context.Context, cfg Config) (*Backend, error) {
	var (
		backend *Backend
		err     error
	)
	switch cfg.Driver {
	case DriverPostgres:
		backend, err = openPostgres(ctx, cfg.Postgres)
	case DriverSQLite:
		backend, err = openSQLite(ctx, cfg.SQLite)
	default:
		return nil, fmt.Errorf("storage driver %q is not recognised: must be %q or %q", cfg.Driver, DriverPostgres, DriverSQLite)
	}
	if err != nil {
		return nil, err
	}
	// ADR-0033: the server applies its own pending Postgres migrations, so a
	// deployment is one binary and a forgotten migrate step cannot meet the
	// running schema with a save the new columns do not exist for. The runner
	// is idempotent and takes the advisory lock inside its own transaction, so
	// an overlap between a starting server and an explicit squaresphere-migrate is
	// serialized, not raced. SQLite migrated during open; the call is skipped
	// there because there is nothing left to decline or repeat.
	if cfg.AutoMigrate && cfg.Driver == DriverPostgres {
		if err := backend.Migrate(ctx); err != nil {
			backend.Close()
			return nil, fmt.Errorf("apply pending migrations: %w", err)
		}
	}
	return backend, nil
}
