package conformance

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/session"
	"git.assilvestrar.club/lourenco/squaresphere/internal/storage"
	"git.assilvestrar.club/lourenco/squaresphere/internal/storage/sqlite"
)

// newSQLiteStore opens a fresh, migrated temp-file database and wires the
// SQLite repositories into the suite's Store. A file database is used rather
// than :memory: because the repositories rely on file semantics (WAL and a pool
// of connections all seeing one database), and it needs no external service, so
// CI runs this half hermetically.
func newSQLiteStore(t *testing.T) Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "squaresphere.sqlite3")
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
		Backend:       BackendSQLite,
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

// brokenStoreEnv, when set, tells the test binary to run the whole conformance
// suite against a deliberately divergent store. It marks the re-exec'd child of
// TestConformanceSuiteCatchesDivergence.
const brokenStoreEnv = "CONFORMANCE_BROKEN_STORE"

// TestConformanceSuiteCatchesDivergence proves the suite is not tautological in
// two ways. For the two named cases below it breaks the matching contract and
// checks that case fails through findCase. It then re-execs the test binary with
// brokenStoreEnv set so the whole suite (Run) runs against a divergent store and
// must exit non-zero — at least one case fails. The named cases show the
// matching case reports the break; the whole-suite run shows the suite's
// sensitivity is not limited to those two cases. Without this guard a table of
// always-green cases would prove nothing. It uses fresh stores on each side so
// the baseline run cannot make the divergent run fail for an unrelated reason
// (such as a primary-key clash).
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

	// The targeted cases above prove only those two are sensitive. Run the whole
	// suite against a divergent store in a child process so its expected failure
	// (at least one case) does not fail this test by being observed in-process.
	t.Run("whole_suite", func(t *testing.T) {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestConformanceBrokenStoreHelper$")
		cmd.Env = append(os.Environ(), brokenStoreEnv+"=1")
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("whole conformance suite passed against a divergent store; the suite is tautological\n%s", out)
		}
	})
}

// TestConformanceBrokenStoreHelper is not a test of its own: it is the child
// process TestConformanceSuiteCatchesDivergence re-execs with brokenStoreEnv set
// to run the whole suite against a divergent store. It skips in a normal run.
func TestConformanceBrokenStoreHelper(t *testing.T) {
	if os.Getenv(brokenStoreEnv) == "" {
		t.Skip("only runs as the re-exec'd child of TestConformanceSuiteCatchesDivergence")
	}
	s := newSQLiteStore(t)
	s.Users = &divergentUsers{UserStore: s.Users}
	Run(t, s)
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
