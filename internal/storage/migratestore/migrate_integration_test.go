package migratestore_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"git.assilvestrar.club/lourenco/squaresphere/internal/cache"
	"git.assilvestrar.club/lourenco/squaresphere/internal/session"
	"git.assilvestrar.club/lourenco/squaresphere/internal/storage"
	"git.assilvestrar.club/lourenco/squaresphere/internal/storage/conformance"
	"git.assilvestrar.club/lourenco/squaresphere/internal/storage/migratestore"
	sqliteStore "git.assilvestrar.club/lourenco/squaresphere/internal/storage/sqlite"
	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
)

// requireDSN returns WEBMAIL_POSTGRES_DSN or skips, matching the rest of the
// Postgres-backed suites: CI has no Postgres server, so these run on the dev
// stack.
func requireDSN(t *testing.T) string {
	t.Helper()
	dsn := devEnv("SQUARESPHERE_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("SQUARESPHERE_POSTGRES_DSN is not set; skipping migratestore Postgres tests")
	}
	return dsn
}

// privateSchema creates a schema of its own and drops it on cleanup, so the
// test cannot touch shared tables and can run alongside other worktrees.
func privateSchema(t *testing.T, dsn string) string {
	t.Helper()
	ctx := t.Context()
	schema := fmt.Sprintf("migratestore_test_%d", time.Now().UnixNano())
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect admin pool: %v", err)
	}
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		admin.Close()
		t.Fatalf("create schema %s: %v", schema, err)
	}
	t.Cleanup(func() {
		dropCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.Exec(dropCtx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Errorf("drop schema %s: %v", schema, err)
		}
		admin.Close()
	})
	return schema
}

// destPool opens a pool whose search_path is the private schema.
func destPool(t *testing.T, dsn, schema string) *pgxpool.Pool {
	t.Helper()
	ctx := t.Context()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse dsn: %v", err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("connect test pool: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("ping test pool: %v", err)
	}
	return pool
}

// destSeam exposes the destination through the same interfaces the server
// consumes, so the comparison never names a driver.
func destSeam(pool *pgxpool.Pool) conformance.Store {
	st := store.New(pool)
	return conformance.Store{
		Users:         st,
		Failures:      st,
		Sessions:      session.New(pool),
		Settings:      st,
		CalendarPrefs: st,
		Identities:    st,
		Index:         cache.NewIndexRepository(pool),
		Envelopes:     cache.NewEnvelopeRepository(pool),
		Render:        cache.NewRenderRepository(pool),
	}
}

// fixtures records the ids the comparison needs after the source is closed.
type fixtures struct {
	userID      int64
	sessionID   string
	identityID  int64
	mailbox     string
	uidValidity uint32
	rateKey     string
	windowStart time.Time
}

// populateSource writes one representative row per table through the SQLite
// seam.
func populateSource(t *testing.T, ctx context.Context, backend *storage.Backend) fixtures {
	t.Helper()
	fx := fixtures{sessionID: "sess-1", mailbox: "INBOX", uidValidity: 1, rateKey: "login:ip:203.0.113.7"}

	id, err := backend.Users.EnsureUser(ctx, "alice@example.org")
	if err != nil {
		t.Fatalf("EnsureUser: %v", err)
	}
	fx.userID = id

	if err := backend.Settings.SaveUserSettings(ctx, store.UserSettings{
		UserID: id, PageSize: 100, BodyPreference: "html", RemotePolicy: "never", Timezone: "Europe/Lisbon",
		ListDensity: store.ListDensityCompact,
	}); err != nil {
		t.Fatalf("SaveUserSettings: %v", err)
	}
	if err := backend.CalendarPrefs.SaveCalendarPref(ctx, id, store.CalendarPref{
		CalendarPath: "/cal/work", Color: "#ff0000", Visible: false,
	}); err != nil {
		t.Fatalf("SaveCalendarPref: %v", err)
	}
	identity, err := backend.Identities.SaveIdentity(ctx, store.Identity{
		UserID: id, DisplayName: "Alice", Address: "alice@example.org", ReplyTo: "reply@example.org",
	})
	if err != nil {
		t.Fatalf("SaveIdentity: %v", err)
	}
	fx.identityID = identity.ID

	if _, err := backend.Sessions.Create(ctx, session.Session{
		ID: "sess-1", UserID: id, EncryptedPassword: []byte{0xde, 0xad, 0xbe, 0xef},
		KeyID: "k1", CSRFToken: "csrf-1", IP: netip.MustParseAddr("203.0.113.7"),
		UserAgent: "migrate-test", ExpiresAt: time.Now().Add(time.Hour).Truncate(time.Second),
	}); err != nil {
		t.Fatalf("Create session: %v", err)
	}
	if err := backend.Index.Update(ctx, cache.MailboxState{
		UserID: id, Mailbox: "INBOX", UIDValidity: 1, UIDNext: 5, HighestModSeq: 3, Exists: 2, Syncing: true,
	}); err != nil {
		t.Fatalf("Index.Update: %v", err)
	}
	envelopes := []cache.Envelope{
		{
			UserID: id, Mailbox: "INBOX", UIDValidity: 1, UID: 1, Flags: 1,
			Envelope: []byte(`{"subject":"hello"}`), ModSeq: 3, Size: 100,
			InternalDate: time.Unix(1700000000, 0).UTC(),
		},
		{
			UserID: id, Mailbox: "INBOX", UIDValidity: 1, UID: 2, Flags: 0,
			Envelope: []byte(`{"subject":"no date"}`), ModSeq: 0, Size: 50,
		},
	}
	for _, e := range envelopes {
		if err := backend.Envelopes.Upsert(ctx, e); err != nil {
			t.Fatalf("Upsert envelope %d: %v", e.UID, err)
		}
	}
	if err := backend.Render.Put(ctx,
		cache.RenderKey{UserID: id, Mailbox: "INBOX", UID: 1, SanitizeVersion: 1, ImagesAllowed: false},
		cache.RenderEntry{Body: "<p>hi</p>", Blocked: true},
	); err != nil {
		t.Fatalf("Render.Put: %v", err)
	}
	fx.windowStart = time.Now().Truncate(time.Second)
	if _, err := backend.Failures.IncrementFailure(ctx, fx.rateKey, fx.windowStart); err != nil {
		t.Fatalf("IncrementFailure: %v", err)
	}
	return fx
}

// openSQLiteSource opens the source backend for reading through the seam.
func openSQLiteSource(t *testing.T, path string) *storage.Backend {
	t.Helper()
	backend, err := storage.Open(t.Context(), storage.Config{
		Driver: storage.DriverSQLite,
		SQLite: storage.SQLite{Path: path},
	})
	if err != nil {
		t.Fatalf("open sqlite source: %v", err)
	}
	t.Cleanup(backend.Close)
	return backend
}

// TestMigrateCopiesEveryTable is the end-to-end proof: a populated SQLite
// database is copied into a schema-isolated Postgres, the two agree through the
// seam, a re-run is a no-op, and the identity sequences are left so the next
// created row does not collide.
func TestMigrateCopiesEveryTable(t *testing.T) {
	dsn := requireDSN(t)
	ctx := t.Context()
	schema := privateSchema(t, dsn)

	srcPath := filepath.Join(t.TempDir(), "squaresphere.sqlite3")
	srcBackend := openSQLiteSource(t, srcPath)
	fx := populateSource(t, ctx, srcBackend)
	srcBackend.Close()

	cfg := migratestore.Config{
		SQLitePath:         srcPath,
		PostgresDSN:        dsn,
		PostgresSearchPath: schema,
		IncludeRateLimit:   true,
		IncludeRenderCache: true,
	}
	report, err := migratestore.Migrate(ctx, cfg)
	if err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if len(report.Tables) != 9 {
		t.Fatalf("report has %d tables, want 9", len(report.Tables))
	}
	for _, tr := range report.Tables {
		if !tr.Copied {
			t.Errorf("table %s was skipped, want it copied", tr.Name)
		}
		if tr.SourceRows != tr.DestRows {
			t.Errorf("table %s: source %d rows, destination %d", tr.Name, tr.SourceRows, tr.DestRows)
		}
		if tr.SourceRows == 0 {
			t.Errorf("table %s copied 0 rows, want the populated fixture", tr.Name)
		}
	}

	src := openSQLiteSource(t, srcPath)
	dst := destSeam(destPool(t, dsn, schema))
	assertMigrated(t, ctx, src, dst, fx)

	// Idempotent re-run: the same data upserts and the counts stay equal.
	again, err := migratestore.Migrate(ctx, cfg)
	if err != nil {
		t.Fatalf("second Migrate (idempotent re-run): %v", err)
	}
	assertSameCounts(t, report, again)

	// The identity sequence is past every migrated id: a new user and identity
	// get fresh, non-colliding ids.
	newUserID, err := dst.Users.EnsureUser(ctx, "bob@example.org")
	if err != nil {
		t.Fatalf("EnsureUser after migration: %v", err)
	}
	if newUserID <= fx.userID {
		t.Errorf("new user id = %d, want it greater than the migrated max %d", newUserID, fx.userID)
	}
	newIdentity, err := dst.Identities.SaveIdentity(ctx, store.Identity{
		UserID: newUserID, DisplayName: "Bob", Address: "bob@example.org",
	})
	if err != nil {
		t.Fatalf("SaveIdentity after migration: %v", err)
	}
	if newIdentity.ID <= fx.identityID {
		t.Errorf("new identity id = %d, want it greater than the migrated max %d", newIdentity.ID, fx.identityID)
	}

	// The migrated state must also satisfy the cross-driver behavioural
	// contract, not just field equality. Run it last: the suite mutates the
	// store (it upserts its own fixtures, purges expired sessions, and deletes
	// rows), so it would break the equality/count/identity assertions above.
	conformance.Run(t, dst)
}

// TestMigrateUpgradesAPreV15Source proves the tool is self-sufficient against a
// backup taken by an older release: the copy migrates the source in place
// before reading it, so a file without the v1.5 list_density column copies
// instead of failing with "no such column: list_density".
func TestMigrateUpgradesAPreV15Source(t *testing.T) {
	dsn := requireDSN(t)
	ctx := t.Context()
	schema := privateSchema(t, dsn)

	srcPath := filepath.Join(t.TempDir(), "squaresphere.sqlite3")
	srcBackend := openSQLiteSource(t, srcPath)
	fx := populateSource(t, ctx, srcBackend)
	srcBackend.Close()

	// Rewind the source to its pre-v1.5 shape: the column is gone, and so is the
	// migration record that would otherwise make the runner skip it — exactly
	// what a v1.4 backup holds.
	db := openRawSource(t, srcPath)
	if _, err := db.ExecContext(ctx, `ALTER TABLE user_settings DROP COLUMN list_density`); err != nil {
		t.Fatalf("drop list_density from the source (SQLite 3.35+ is required): %v", err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM schema_migrations WHERE name = 'user_density'`); err != nil {
		t.Fatalf("forget the density migration: %v", err)
	}
	db.Close()

	if _, err := migratestore.Migrate(ctx, migratestore.Config{
		SQLitePath:         srcPath,
		PostgresDSN:        dsn,
		PostgresSearchPath: schema,
	}); err != nil {
		t.Fatalf("Migrate a pre-v1.5 source: %v", err)
	}

	// The source copy carries the column again, reading back as the default for
	// the row that predates it, and the destination holds that same value.
	db = openRawSource(t, srcPath)
	defer db.Close()
	var srcDensity string
	if err := db.QueryRowContext(ctx,
		`SELECT list_density FROM user_settings WHERE user_id = ?`, fx.userID,
	).Scan(&srcDensity); err != nil {
		t.Fatalf("read list_density from the migrated source: %v", err)
	}
	dstSettings, err := destSeam(destPool(t, dsn, schema)).Settings.GetUserSettings(ctx, fx.userID)
	if err != nil {
		t.Fatalf("destination GetUserSettings: %v", err)
	}
	if srcDensity != store.ListDensityAuto || dstSettings.ListDensity != store.ListDensityAuto {
		t.Errorf("list_density after the source upgrade: source %q, destination %q, want %q",
			srcDensity, dstSettings.ListDensity, store.ListDensityAuto)
	}
}

// openRawSource opens the SQLite source file directly, bypassing storage.Open:
// that path applies the migrations itself and would hide whether the copy did.
func openRawSource(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", sqliteStore.DSN(path))
	if err != nil {
		t.Fatalf("open sqlite source %q: %v", path, err)
	}
	return db
}

// TestMigrateRejectsRowCountMismatch proves a destination that already holds
// unrelated rows fails the run instead of reporting success.
func TestMigrateRejectsRowCountMismatch(t *testing.T) {
	dsn := requireDSN(t)
	ctx := t.Context()
	schema := privateSchema(t, dsn)
	pool := destPool(t, dsn, schema)
	if err := store.New(pool).Migrate(ctx); err != nil {
		t.Fatalf("migrate destination schema: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO users (id, username) OVERRIDING SYSTEM VALUE VALUES (1000, 'extra@example.org')`,
	); err != nil {
		t.Fatalf("insert extra destination user: %v", err)
	}

	srcPath := filepath.Join(t.TempDir(), "squaresphere.sqlite3")
	srcBackend := openSQLiteSource(t, srcPath)
	if _, err := srcBackend.Users.EnsureUser(ctx, "alice@example.org"); err != nil {
		t.Fatalf("EnsureUser: %v", err)
	}
	srcBackend.Close()

	_, err := migratestore.Migrate(ctx, migratestore.Config{
		SQLitePath:         srcPath,
		PostgresDSN:        dsn,
		PostgresSearchPath: schema,
	})
	if err == nil {
		t.Fatal("Migrate = nil, want a row-count mismatch error")
	}
	if !strings.Contains(err.Error(), "row count mismatch for users") {
		t.Errorf("Migrate error = %v, want it to name the users mismatch", err)
	}
}

// TestMigrateResumesAPartialCopy proves an interrupted run resumes: a
// destination row already present is upserted rather than duplicated, and the
// final counts match the source.
func TestMigrateResumesAPartialCopy(t *testing.T) {
	dsn := requireDSN(t)
	ctx := t.Context()
	schema := privateSchema(t, dsn)
	pool := destPool(t, dsn, schema)
	if err := store.New(pool).Migrate(ctx); err != nil {
		t.Fatalf("migrate destination schema: %v", err)
	}

	srcPath := filepath.Join(t.TempDir(), "squaresphere.sqlite3")
	srcBackend := openSQLiteSource(t, srcPath)
	id, err := srcBackend.Users.EnsureUser(ctx, "alice@example.org")
	if err != nil {
		t.Fatalf("EnsureUser: %v", err)
	}
	srcBackend.Close()

	// Simulate a run that stopped after inserting the user: the row is already
	// at the destination with the same id.
	if _, err := pool.Exec(ctx,
		`INSERT INTO users (id, username) OVERRIDING SYSTEM VALUE VALUES ($1, 'alice@example.org')`, id,
	); err != nil {
		t.Fatalf("insert partial destination row: %v", err)
	}

	report, err := migratestore.Migrate(ctx, migratestore.Config{
		SQLitePath:         srcPath,
		PostgresDSN:        dsn,
		PostgresSearchPath: schema,
	})
	if err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	for _, tr := range report.Tables {
		if tr.Copied && tr.SourceRows != tr.DestRows {
			t.Errorf("table %s: source %d rows, destination %d", tr.Name, tr.SourceRows, tr.DestRows)
		}
	}

	// The next created user still gets a fresh id past the resumed one.
	newID, err := destSeam(pool).Users.EnsureUser(ctx, "bob@example.org")
	if err != nil {
		t.Fatalf("EnsureUser after resume: %v", err)
	}
	if newID <= id {
		t.Errorf("new user id = %d, want it greater than %d", newID, id)
	}
}

// assertMigrated compares the source and destination through the seam.
func assertMigrated(t *testing.T, ctx context.Context, src *storage.Backend, dst conformance.Store, fx fixtures) {
	t.Helper()

	srcUser, err := src.Users.GetUser(ctx, fx.userID)
	if err != nil {
		t.Fatalf("source GetUser: %v", err)
	}
	dstUser, err := dst.Users.GetUser(ctx, fx.userID)
	if err != nil {
		t.Fatalf("destination GetUser: %v", err)
	}
	if !reflect.DeepEqual(srcUser, dstUser) {
		t.Errorf("user: source %+v, destination %+v", srcUser, dstUser)
	}

	srcSession, err := src.Sessions.Get(ctx, fx.sessionID)
	if err != nil {
		t.Fatalf("source Sessions.Get: %v", err)
	}
	dstSession, err := dst.Sessions.Get(ctx, fx.sessionID)
	if err != nil {
		t.Fatalf("destination Sessions.Get: %v", err)
	}
	assertSessionEqual(t, srcSession, dstSession)

	srcSettings, err := src.Settings.GetUserSettings(ctx, fx.userID)
	if err != nil {
		t.Fatalf("source GetUserSettings: %v", err)
	}
	dstSettings, err := dst.Settings.GetUserSettings(ctx, fx.userID)
	if err != nil {
		t.Fatalf("destination GetUserSettings: %v", err)
	}
	if !reflect.DeepEqual(srcSettings, dstSettings) {
		t.Errorf("settings: source %+v, destination %+v", srcSettings, dstSettings)
	}

	srcPrefs, err := src.CalendarPrefs.GetCalendarPrefs(ctx, fx.userID)
	if err != nil {
		t.Fatalf("source GetCalendarPrefs: %v", err)
	}
	dstPrefs, err := dst.CalendarPrefs.GetCalendarPrefs(ctx, fx.userID)
	if err != nil {
		t.Fatalf("destination GetCalendarPrefs: %v", err)
	}
	if !reflect.DeepEqual(srcPrefs, dstPrefs) {
		t.Errorf("calendar prefs: source %+v, destination %+v", srcPrefs, dstPrefs)
	}

	srcIdentities, err := src.Identities.ListIdentities(ctx, fx.userID)
	if err != nil {
		t.Fatalf("source ListIdentities: %v", err)
	}
	dstIdentities, err := dst.Identities.ListIdentities(ctx, fx.userID)
	if err != nil {
		t.Fatalf("destination ListIdentities: %v", err)
	}
	if !reflect.DeepEqual(srcIdentities, dstIdentities) {
		t.Errorf("identities: source %+v, destination %+v", srcIdentities, dstIdentities)
	}

	srcIndex, err := src.Index.Get(ctx, fx.userID, fx.mailbox)
	if err != nil {
		t.Fatalf("source Index.Get: %v", err)
	}
	dstIndex, err := dst.Index.Get(ctx, fx.userID, fx.mailbox)
	if err != nil {
		t.Fatalf("destination Index.Get: %v", err)
	}
	if srcIndex != dstIndex {
		t.Errorf("mailbox index: source %+v, destination %+v", srcIndex, dstIndex)
	}

	srcEnvelopes, err := src.Envelopes.List(ctx, fx.userID, fx.mailbox, fx.uidValidity, 10, 0)
	if err != nil {
		t.Fatalf("source Envelopes.List: %v", err)
	}
	dstEnvelopes, err := dst.Envelopes.List(ctx, fx.userID, fx.mailbox, fx.uidValidity, 10, 0)
	if err != nil {
		t.Fatalf("destination Envelopes.List: %v", err)
	}
	assertEnvelopesEqual(t, srcEnvelopes, dstEnvelopes)

	srcRender, ok, err := src.Render.Get(ctx, cache.RenderKey{
		UserID: fx.userID, Mailbox: fx.mailbox, UID: 1, SanitizeVersion: 1,
	})
	if err != nil || !ok {
		t.Fatalf("source Render.Get: ok=%v err=%v", ok, err)
	}
	dstRender, ok, err := dst.Render.Get(ctx, cache.RenderKey{
		UserID: fx.userID, Mailbox: fx.mailbox, UID: 1, SanitizeVersion: 1,
	})
	if err != nil || !ok {
		t.Fatalf("destination Render.Get: ok=%v err=%v", ok, err)
	}
	if !reflect.DeepEqual(srcRender, dstRender) {
		t.Errorf("render: source %+v, destination %+v", srcRender, dstRender)
	}

	srcFailures, err := src.Failures.FailureCount(ctx, fx.rateKey, fx.windowStart)
	if err != nil {
		t.Fatalf("source FailureCount: %v", err)
	}
	dstFailures, err := dst.Failures.FailureCount(ctx, fx.rateKey, fx.windowStart)
	if err != nil {
		t.Fatalf("destination FailureCount: %v", err)
	}
	if srcFailures != dstFailures {
		t.Errorf("rate limit count: source %d, destination %d", srcFailures, dstFailures)
	}
}

// assertSessionEqual compares a session field by field, using time.Equal so a
// different Location on the same instant is not a divergence.
func assertSessionEqual(t *testing.T, src, dst session.Session) {
	t.Helper()
	if src.ID != dst.ID || src.UserID != dst.UserID || src.KeyID != dst.KeyID ||
		src.CSRFToken != dst.CSRFToken || src.IP != dst.IP || src.UserAgent != dst.UserAgent ||
		!reflect.DeepEqual(src.EncryptedPassword, dst.EncryptedPassword) {
		t.Errorf("session fields: source %+v, destination %+v", src, dst)
	}
	if !src.CreatedAt.Equal(dst.CreatedAt) || !src.LastSeen.Equal(dst.LastSeen) || !src.ExpiresAt.Equal(dst.ExpiresAt) {
		t.Errorf("session times: source %v/%v/%v, destination %v/%v/%v",
			src.CreatedAt, src.LastSeen, src.ExpiresAt, dst.CreatedAt, dst.LastSeen, dst.ExpiresAt)
	}
}

// assertEnvelopesEqual compares envelopes, canonicalizing the JSONB document
// because Postgres stores it key-sorted and whitespace-normalized.
func assertEnvelopesEqual(t *testing.T, src, dst []cache.Envelope) {
	t.Helper()
	if len(src) != len(dst) {
		t.Fatalf("envelope count: source %d, destination %d", len(src), len(dst))
	}
	for i := range src {
		a, b := src[i], dst[i]
		if a.UserID != b.UserID || a.Mailbox != b.Mailbox || a.UIDValidity != b.UIDValidity ||
			a.UID != b.UID || a.Flags != b.Flags || a.ModSeq != b.ModSeq || a.Size != b.Size {
			t.Errorf("envelope %d fields: source %+v, destination %+v", i, a, b)
		}
		if !a.InternalDate.Equal(b.InternalDate) {
			t.Errorf("envelope %d internaldate: source %v, destination %v", i, a.InternalDate, b.InternalDate)
		}
		if !jsonEqual(t, a.Envelope, b.Envelope) {
			t.Errorf("envelope %d body: source %s, destination %s", i, a.Envelope, b.Envelope)
		}
	}
}

// jsonEqual reports whether two JSON documents are semantically equal.
func jsonEqual(t *testing.T, a, b []byte) bool {
	t.Helper()
	var av, bv any
	if err := json.Unmarshal(a, &av); err != nil {
		t.Fatalf("unmarshal source JSON %s: %v", a, err)
	}
	if err := json.Unmarshal(b, &bv); err != nil {
		t.Fatalf("unmarshal destination JSON %s: %v", b, err)
	}
	return reflect.DeepEqual(av, bv)
}

// assertSameCounts verifies a re-run left every copied table's counts alone.
func assertSameCounts(t *testing.T, want, got migratestore.Report) {
	t.Helper()
	byName := make(map[string]migratestore.TableReport, len(got.Tables))
	for _, tr := range got.Tables {
		byName[tr.Name] = tr
	}
	for _, w := range want.Tables {
		g, ok := byName[w.Name]
		if !ok {
			t.Errorf("re-run report is missing table %s", w.Name)
			continue
		}
		if g.SourceRows != w.SourceRows || g.DestRows != w.DestRows {
			t.Errorf("table %s: first run %d/%d, re-run %d/%d", w.Name, w.SourceRows, w.DestRows, g.SourceRows, g.DestRows)
		}
	}
}

// devEnv reads a dev-environment variable under its SQUARESPHERE_ name and
// falls back to the WEBMAIL_ spelling the outside-the-repo dev environment
// still carries (ADR-0034). The fallback ends at v2.1, when the dev
// environment itself is renamed; until then tests pass on either prefix.
func devEnv(name string) string {
	if v, ok := os.LookupEnv(name); ok {
		return v
	}
	const cur = "SQUARESPHERE_"
	if len(name) > len(cur) && name[:len(cur)] == cur {
		return os.Getenv("WEBMAIL_" + name[len(cur):])
	}
	return ""
}
