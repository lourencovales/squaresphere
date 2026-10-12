package conformance

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/webmail/internal/session"
	"git.assilvestrar.club/lourenco/webmail/internal/storage"
	"git.assilvestrar.club/lourenco/webmail/internal/storage/sqlite"
)

// newSQLiteStore opens a fresh, migrated temp-file database and wires the
// SQLite repositories into the suite's Store. A file database is used rather
// than :memory: because the repositories rely on file semantics (WAL and a pool
// of connections all seeing one database), and it needs no external service, so
// CI runs this half hermetically.
func newSQLiteStore(t *testing.T) Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "webmail.sqlite3")
	db, err := sqlite.Open(t.Context(), path)
	if err != nil {
		t.Fatalf("open sqlite database: %v", err)
	}
	t.Cleanup(db.Close)
	if err := db.Migrate(t.Context()); err != nil {
		t.Fatalf("migrate sqlite database: %v", err)
	}
	st := sqlite.NewStore(db)
	return Store{
		Users:         st,
		Failures:      st,
		Sessions:      sqlite.NewSessionRepository(db),
		Settings:      st,
		CalendarPrefs: st,
		Identities:    st,
		Index:         sqlite.NewIndexRepository(db),
		Envelopes:     sqlite.NewEnvelopeRepository(db),
		Render:        sqlite.NewRenderRepository(db),
	}
}

// TestConformanceSQLite runs the shared contract against the SQLite driver. It
// is the half CI can run: no external service is touched.
func TestConformanceSQLite(t *testing.T) {
	Run(t, newSQLiteStore(t))
}

// divergentUsers breaks the user-upsert contract: every call mints a new
// account instead of reusing the row for an existing username.
type divergentUsers struct {
	storage.UserStore
	calls int
}

func (d *divergentUsers) EnsureUser(ctx context.Context, username string) (int64, error) {
	d.calls++
	return d.UserStore.EnsureUser(ctx, fmt.Sprintf("%s-%d", username, d.calls))
}

// divergentSessions breaks the last_seen contract: Create reports a zero
// LastSeen even though the row was stored.
type divergentSessions struct{ storage.SessionStore }

func (d divergentSessions) Create(ctx context.Context, s session.Session) (session.Session, error) {
	out, err := d.SessionStore.Create(ctx, s)
	if err != nil {
		return out, err
	}
	out.LastSeen = time.Time{}
	return out, nil
}

// TestConformanceSuiteCatchesDivergence proves the suite is not tautological: a
// store that violates a contract must make the matching case fail. Without this
// guard a table of always-green cases would prove nothing. It uses fresh stores
// on each side so the baseline run cannot make the divergent run fail for an
// unrelated reason (such as a primary-key clash).
func TestConformanceSuiteCatchesDivergence(t *testing.T) {
	for _, tc := range []struct {
		name    string
		divergd func(Store) Store
	}{
		{"user_upsert_and_lookup", func(s Store) Store {
			s.Users = &divergentUsers{UserStore: s.Users}
			return s
		}},
		{"session_create_and_get", func(s Store) Store {
			s.Sessions = divergentSessions{s.Sessions}
			return s
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			check := findCase(t, tc.name)
			if err := check.Check(t.Context(), newSQLiteStore(t)); err != nil {
				t.Fatalf("baseline: case %q failed against conformant SQLite: %v", tc.name, err)
			}
			if err := check.Check(t.Context(), tc.divergd(newSQLiteStore(t))); err == nil {
				t.Errorf("case %q passed against a deliberately divergent store; the suite is tautological", tc.name)
			}
		})
	}
}

// findCase returns the named case, failing the test when the name is unknown so
// a renamed case cannot silently drop the divergence guard.
func findCase(t *testing.T, name string) Case {
	t.Helper()
	for _, c := range Cases() {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("no conformance case named %q", name)
	return Case{}
}
