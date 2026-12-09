package session

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"

	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
)

// testRepo returns a Repository whose connections resolve unqualified names to
// a private schema on the dev database, freshly migrated. Tests skip when the
// dev DSN is absent so the suite stays green without Postgres.
func testRepo(t *testing.T) (*Repository, *pgxpool.Pool) {
	t.Helper()
	dsn := devEnv("SQUARESPHERE_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("SQUARESPHERE_POSTGRES_DSN is not set; skipping Postgres-backed session tests")
	}
	ctx := t.Context()
	schema := fmt.Sprintf("session_test_%d", time.Now().UnixNano())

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

	if err := store.New(pool).Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return New(pool), pool
}

// createUser inserts a user and returns its id.
func createUser(t *testing.T, pool *pgxpool.Pool, username string) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(t.Context(),
		`INSERT INTO users (username) VALUES ($1) RETURNING id`, username).Scan(&id); err != nil {
		t.Fatalf("insert user %q: %v", username, err)
	}
	return id
}

// newSession returns a valid session for userID with a distinct id.
func newSession(userID int64, id string) Session {
	return Session{
		ID:                id,
		UserID:            userID,
		EncryptedPassword: []byte{0x01, 0x02, 0x03},
		KeyID:             "vault-key-1",
		CSRFToken:         "csrf-" + id,
		IP:                netip.MustParseAddr("203.0.113.7"),
		UserAgent:         "test-agent",
		// Postgres stores timestamptz at microsecond precision; truncate so the
		// value round-trips exactly and the comparison is not a precision test.
		ExpiresAt: time.Now().Add(time.Hour).Truncate(time.Microsecond),
	}
}

func TestCreateAndGetRoundTrip(t *testing.T) {
	repo, pool := testRepo(t)
	ctx := t.Context()
	userID := createUser(t, pool, "alice")

	created, err := repo.Create(ctx, newSession(userID, "sid-1"))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.CreatedAt.IsZero() || created.LastSeen.IsZero() {
		t.Fatalf("create returned zero timestamps: created_at=%v last_seen=%v", created.CreatedAt, created.LastSeen)
	}

	got, err := repo.Get(ctx, "sid-1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.UserID != userID {
		t.Errorf("user_id = %d, want %d", got.UserID, userID)
	}
	if string(got.EncryptedPassword) != string(created.EncryptedPassword) {
		t.Errorf("encrypted_password = %x, want %x", got.EncryptedPassword, created.EncryptedPassword)
	}
	if got.KeyID != "vault-key-1" {
		t.Errorf("key_id = %q, want %q", got.KeyID, "vault-key-1")
	}
	if got.CSRFToken != "csrf-sid-1" {
		t.Errorf("csrf_token = %q, want %q", got.CSRFToken, "csrf-sid-1")
	}
	if got.IP != netip.MustParseAddr("203.0.113.7") {
		t.Errorf("ip = %v, want 203.0.113.7", got.IP)
	}
	if got.UserAgent != "test-agent" {
		t.Errorf("user_agent = %q, want %q", got.UserAgent, "test-agent")
	}
	if !got.CreatedAt.Equal(created.CreatedAt) {
		t.Errorf("created_at = %v, want %v", got.CreatedAt, created.CreatedAt)
	}
	if !got.LastSeen.Equal(created.LastSeen) {
		t.Errorf("last_seen = %v, want %v", got.LastSeen, created.LastSeen)
	}
	if !got.ExpiresAt.Equal(created.ExpiresAt) {
		t.Errorf("expires_at = %v, want %v", got.ExpiresAt, created.ExpiresAt)
	}
}

func TestCreateTruncatesLongUserAgent(t *testing.T) {
	repo, pool := testRepo(t)
	ctx := t.Context()
	userID := createUser(t, pool, "alice")

	cases := []struct {
		name string
		ua   string
	}{
		{"ascii", strings.Repeat("a", 4096)},
		// 3-byte runes: the byte cap lands mid-rune, so the cut must be pulled
		// back to keep the stored text valid UTF-8.
		{"multibyte", strings.Repeat("€", 1000)},
	}
	for i, tc := range cases {
		id := fmt.Sprintf("sid-ua-%d", i)
		s := newSession(userID, id)
		s.UserAgent = tc.ua
		created, err := repo.Create(ctx, s)
		if err != nil {
			t.Fatalf("%s: create: %v", tc.name, err)
		}
		if len(created.UserAgent) > maxUserAgentLen {
			t.Errorf("%s: created user_agent length = %d, want <= %d", tc.name, len(created.UserAgent), maxUserAgentLen)
		}
		if !utf8.ValidString(created.UserAgent) {
			t.Errorf("%s: created user_agent is not valid UTF-8", tc.name)
		}
		got, err := repo.Get(ctx, id)
		if err != nil {
			t.Fatalf("%s: get: %v", tc.name, err)
		}
		if got.UserAgent != created.UserAgent {
			t.Errorf("%s: stored user_agent = %q, want %q", tc.name, got.UserAgent, created.UserAgent)
		}
	}
}

func TestCreateStoresNullIPForZeroAddress(t *testing.T) {
	repo, pool := testRepo(t)
	ctx := t.Context()
	userID := createUser(t, pool, "alice")

	s := newSession(userID, "sid-noip")
	s.IP = netip.Addr{}
	if _, err := repo.Create(ctx, s); err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := repo.Get(ctx, "sid-noip")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.IP.IsValid() {
		t.Errorf("ip = %v, want an invalid (NULL) address", got.IP)
	}
}

func TestGetUnknownSessionIsNotFound(t *testing.T) {
	repo, _ := testRepo(t)
	_, err := repo.Get(t.Context(), "does-not-exist")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("get unknown = %v, want ErrNotFound", err)
	}
}

func TestGetExpiredSessionIsNotFound(t *testing.T) {
	repo, pool := testRepo(t)
	ctx := t.Context()
	userID := createUser(t, pool, "alice")

	expired := newSession(userID, "sid-expired-get")
	expired.ExpiresAt = time.Now().Add(-time.Minute)
	if _, err := repo.Create(ctx, expired); err != nil {
		t.Fatalf("create expired: %v", err)
	}

	// The row still exists; only Get's expiry gate must hide it, so a request
	// racing PurgeExpired cannot use a dead session.
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM sessions WHERE id = $1`, "sid-expired-get").Scan(&count); err != nil {
		t.Fatalf("count expired row: %v", err)
	}
	if count != 1 {
		t.Fatalf("expired session row count = %d, want 1 (purge has not run)", count)
	}

	if _, err := repo.Get(ctx, "sid-expired-get"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get expired = %v, want ErrNotFound", err)
	}
}

func TestTouchUpdatesLastSeen(t *testing.T) {
	repo, pool := testRepo(t)
	ctx := t.Context()
	userID := createUser(t, pool, "alice")

	if _, err := repo.Create(ctx, newSession(userID, "sid-touch")); err != nil {
		t.Fatalf("create: %v", err)
	}
	old := time.Now().Add(-time.Hour)
	if _, err := pool.Exec(ctx, `UPDATE sessions SET last_seen = $2 WHERE id = $1`, "sid-touch", old); err != nil {
		t.Fatalf("age session: %v", err)
	}

	if err := repo.Touch(ctx, "sid-touch"); err != nil {
		t.Fatalf("touch: %v", err)
	}
	got, err := repo.Get(ctx, "sid-touch")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if !got.LastSeen.After(old) {
		t.Errorf("last_seen = %v, want it to move past %v", got.LastSeen, old)
	}
	if time.Since(got.LastSeen) > time.Minute {
		t.Errorf("last_seen = %v, want it within the last minute", got.LastSeen)
	}
}

func TestTouchUnknownSessionIsNotFound(t *testing.T) {
	repo, _ := testRepo(t)
	if err := repo.Touch(t.Context(), "does-not-exist"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("touch unknown = %v, want ErrNotFound", err)
	}
}

func TestDeleteRemovesSessionAndIsIdempotent(t *testing.T) {
	repo, pool := testRepo(t)
	ctx := t.Context()
	userID := createUser(t, pool, "alice")

	if _, err := repo.Create(ctx, newSession(userID, "sid-del")); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := repo.Delete(ctx, "sid-del"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := repo.Get(ctx, "sid-del"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get after delete = %v, want ErrNotFound", err)
	}
	if err := repo.Delete(ctx, "sid-del"); err != nil {
		t.Fatalf("second delete = %v, want nil (idempotent)", err)
	}
}

func TestPurgeExpiredRemovesOnlyExpired(t *testing.T) {
	repo, pool := testRepo(t)
	ctx := t.Context()
	userID := createUser(t, pool, "alice")

	expired := newSession(userID, "sid-expired")
	expired.ExpiresAt = time.Now().Add(-time.Minute)
	if _, err := repo.Create(ctx, expired); err != nil {
		t.Fatalf("create expired: %v", err)
	}
	if _, err := repo.Create(ctx, newSession(userID, "sid-active")); err != nil {
		t.Fatalf("create active: %v", err)
	}

	n, err := repo.PurgeExpired(ctx)
	if err != nil {
		t.Fatalf("purge: %v", err)
	}
	if n != 1 {
		t.Errorf("purged %d sessions, want 1", n)
	}
	if _, err := repo.Get(ctx, "sid-expired"); !errors.Is(err, ErrNotFound) {
		t.Errorf("get expired = %v, want ErrNotFound", err)
	}
	if _, err := repo.Get(ctx, "sid-active"); err != nil {
		t.Errorf("get active = %v, want nil", err)
	}
}

func TestCapSessionsPerUserKeepsMostRecent(t *testing.T) {
	repo, pool := testRepo(t)
	ctx := t.Context()
	alice := createUser(t, pool, "alice")
	bob := createUser(t, pool, "bob")

	// Three sessions for alice, oldest to newest by last_seen.
	for i, id := range []string{"sid-oldest", "sid-middle", "sid-newest"} {
		if _, err := repo.Create(ctx, newSession(alice, id)); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
		if _, err := pool.Exec(ctx,
			`UPDATE sessions SET last_seen = $2 WHERE id = $1`, id, time.Now().Add(time.Duration(i-3)*time.Hour)); err != nil {
			t.Fatalf("age %s: %v", id, err)
		}
	}
	if _, err := repo.Create(ctx, newSession(bob, "sid-bob")); err != nil {
		t.Fatalf("create bob: %v", err)
	}

	n, err := repo.CapSessionsPerUser(ctx, alice, 2, "")
	if err != nil {
		t.Fatalf("cap: %v", err)
	}
	if n != 1 {
		t.Errorf("capped %d sessions, want 1", n)
	}
	if _, err := repo.Get(ctx, "sid-oldest"); !errors.Is(err, ErrNotFound) {
		t.Errorf("get oldest = %v, want ErrNotFound (it was evicted)", err)
	}
	for _, id := range []string{"sid-middle", "sid-newest"} {
		if _, err := repo.Get(ctx, id); err != nil {
			t.Errorf("get %s = %v, want nil (kept)", id, err)
		}
	}
	if _, err := repo.Get(ctx, "sid-bob"); err != nil {
		t.Errorf("get bob = %v, want nil (other user untouched)", err)
	}
}

func TestCapSessionsPerUserRejectsNonPositiveMax(t *testing.T) {
	repo := New(nil)
	if _, err := repo.CapSessionsPerUser(t.Context(), 1, 0, ""); err == nil {
		t.Fatal("cap with max=0: want an error, got nil")
	}
}

func TestCapSessionsPerUserDeletesAllAboveCap(t *testing.T) {
	repo, pool := testRepo(t)
	ctx := t.Context()
	alice := createUser(t, pool, "alice")

	// Four sessions, oldest to newest by last_seen.
	ids := []string{"sid-1", "sid-2", "sid-3", "sid-4"}
	for i, id := range ids {
		if _, err := repo.Create(ctx, newSession(alice, id)); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
		if _, err := pool.Exec(ctx,
			`UPDATE sessions SET last_seen = $2 WHERE id = $1`, id, time.Now().Add(time.Duration(i-4)*time.Hour)); err != nil {
			t.Fatalf("age %s: %v", id, err)
		}
	}

	n, err := repo.CapSessionsPerUser(ctx, alice, 2, "")
	if err != nil {
		t.Fatalf("cap: %v", err)
	}
	if n != 2 {
		t.Errorf("capped %d sessions, want 2", n)
	}
	for _, id := range []string{"sid-1", "sid-2"} {
		if _, err := repo.Get(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("get %s = %v, want ErrNotFound (evicted)", id, err)
		}
	}
	for _, id := range []string{"sid-3", "sid-4"} {
		if _, err := repo.Get(ctx, id); err != nil {
			t.Errorf("get %s = %v, want nil (kept)", id, err)
		}
	}
}

func TestCapSessionsPerUserBreaksTiesByID(t *testing.T) {
	repo, pool := testRepo(t)
	ctx := t.Context()
	alice := createUser(t, pool, "alice")

	// Equal last_seen and created_at leave the id as the only tiebreaker;
	// ORDER BY ... id DESC keeps the greatest ids, so sid-a is the evictee.
	sameSeen := time.Now().Add(-time.Hour).Truncate(time.Microsecond)
	sameCreated := time.Now().Add(-2 * time.Hour).Truncate(time.Microsecond)
	for _, id := range []string{"sid-a", "sid-b", "sid-c"} {
		if _, err := repo.Create(ctx, newSession(alice, id)); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
		if _, err := pool.Exec(ctx,
			`UPDATE sessions SET last_seen = $2, created_at = $3 WHERE id = $1`, id, sameSeen, sameCreated); err != nil {
			t.Fatalf("tie %s: %v", id, err)
		}
	}

	// No keepID is named here, so the tie-break stays in charge: a keepID that
	// names no row must not cost the user a session slot.
	n, err := repo.CapSessionsPerUser(ctx, alice, 2, "sid-absent")
	if err != nil {
		t.Fatalf("cap: %v", err)
	}
	if n != 1 {
		t.Errorf("capped %d sessions, want 1", n)
	}
	if _, err := repo.Get(ctx, "sid-a"); !errors.Is(err, ErrNotFound) {
		t.Errorf("get sid-a = %v, want ErrNotFound (lowest id evicted)", err)
	}
	for _, id := range []string{"sid-b", "sid-c"} {
		if _, err := repo.Get(ctx, id); err != nil {
			t.Errorf("get %s = %v, want nil (kept)", id, err)
		}
	}
}

// TestCapSessionsPerUserKeepsTheNewSessionOnATie pins the login path: the cap
// runs immediately after a session is created, and two logins in the same
// second tie on both timestamps, so the id alone would decide the survivor and
// a random token could evict the session the caller is holding.
func TestCapSessionsPerUserKeepsTheNewSessionOnATie(t *testing.T) {
	repo, pool := testRepo(t)
	ctx := t.Context()
	alice := createUser(t, pool, "alice")

	// sid-a sorts lowest, so ORDER BY ... id DESC alone would evict it; it is
	// created second, i.e. it is the session the caller just logged in with.
	sameSeen := time.Now().Add(-time.Hour).Truncate(time.Microsecond)
	sameCreated := time.Now().Add(-2 * time.Hour).Truncate(time.Microsecond)
	for _, id := range []string{"sid-b", "sid-a"} {
		if _, err := repo.Create(ctx, newSession(alice, id)); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
		if _, err := pool.Exec(ctx,
			`UPDATE sessions SET last_seen = $2, created_at = $3 WHERE id = $1`, id, sameSeen, sameCreated); err != nil {
			t.Fatalf("tie %s: %v", id, err)
		}
	}

	n, err := repo.CapSessionsPerUser(ctx, alice, 1, "sid-a")
	if err != nil {
		t.Fatalf("cap: %v", err)
	}
	if n != 1 {
		t.Errorf("capped %d sessions, want 1", n)
	}
	if _, err := repo.Get(ctx, "sid-a"); err != nil {
		t.Errorf("get sid-a = %v, want nil (the session just created must survive the tie)", err)
	}
	if _, err := repo.Get(ctx, "sid-b"); !errors.Is(err, ErrNotFound) {
		t.Errorf("get sid-b = %v, want ErrNotFound (it lost the slot to the named session)", err)
	}
}

// TestCapSessionsPerUserKeepsTheNewSessionAndTheMostRecentOther pins the cap
// above 1: the named session survives even as the least recently seen, and the
// remaining slots still go to the most recently seen others.
func TestCapSessionsPerUserKeepsTheNewSessionAndTheMostRecentOther(t *testing.T) {
	repo, pool := testRepo(t)
	ctx := t.Context()
	alice := createUser(t, pool, "alice")

	seen := map[string]time.Duration{
		"sid-newest": -time.Hour,
		"sid-oldest": -3 * time.Hour,
		"sid-new":    -4 * time.Hour,
	}
	for _, id := range []string{"sid-newest", "sid-oldest", "sid-new"} {
		if _, err := repo.Create(ctx, newSession(alice, id)); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
		if _, err := pool.Exec(ctx,
			`UPDATE sessions SET last_seen = $2 WHERE id = $1`, id, time.Now().Add(seen[id])); err != nil {
			t.Fatalf("age %s: %v", id, err)
		}
	}

	n, err := repo.CapSessionsPerUser(ctx, alice, 2, "sid-new")
	if err != nil {
		t.Fatalf("cap: %v", err)
	}
	if n != 1 {
		t.Errorf("capped %d sessions, want 1", n)
	}
	for _, id := range []string{"sid-new", "sid-newest"} {
		if _, err := repo.Get(ctx, id); err != nil {
			t.Errorf("get %s = %v, want nil (kept)", id, err)
		}
	}
	if _, err := repo.Get(ctx, "sid-oldest"); !errors.Is(err, ErrNotFound) {
		t.Errorf("get sid-oldest = %v, want ErrNotFound (the least recently seen other drops first)", err)
	}
}

func TestCapSessionsPerUserAtCapIsNoOp(t *testing.T) {
	repo, pool := testRepo(t)
	ctx := t.Context()
	alice := createUser(t, pool, "alice")

	for _, id := range []string{"sid-x", "sid-y"} {
		if _, err := repo.Create(ctx, newSession(alice, id)); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
	}

	n, err := repo.CapSessionsPerUser(ctx, alice, 2, "")
	if err != nil {
		t.Fatalf("cap: %v", err)
	}
	if n != 0 {
		t.Errorf("capped %d sessions, want 0 (already at cap)", n)
	}
	for _, id := range []string{"sid-x", "sid-y"} {
		if _, err := repo.Get(ctx, id); err != nil {
			t.Errorf("get %s = %v, want nil (kept)", id, err)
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
