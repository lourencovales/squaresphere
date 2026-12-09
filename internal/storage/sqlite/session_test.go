package sqlite

import (
	"errors"
	"net/netip"
	"strconv"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/config"
	"git.assilvestrar.club/lourenco/squaresphere/internal/session"
)

// newSession builds an unexpired session for userID.
func newSession(id string, userID int64) session.Session {
	return session.Session{
		ID:                id,
		UserID:            userID,
		EncryptedPassword: []byte("sealed"),
		KeyID:             "k1",
		CSRFToken:         "csrf-" + id,
		IP:                netip.MustParseAddr("192.0.2.10"),
		UserAgent:         "test-agent",
		ExpiresAt:         time.Now().Add(time.Hour),
	}
}

// TestCreateSessionLastSeenIsNonZeroAndTouchAdvances pins the ticket-03
// requirement: the SQLite repository supplies last_seen on insert (the column
// defaults to 0), and Touch advances it via unixepoch() rather than writing 0.
func TestCreateSessionLastSeenIsNonZeroAndTouchAdvances(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewSessionRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "sessions@example.org")

	created, err := repo.Create(ctx, newSession("s1", userID))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.LastSeen.IsZero() {
		t.Fatalf("Create returned a zero LastSeen")
	}
	if created.CreatedAt.IsZero() {
		t.Fatalf("Create returned a zero CreatedAt")
	}

	// A verbatim Postgres port would omit last_seen and store the column's
	// DEFAULT 0. Assert the stored column, not only the returned struct.
	var stored int64
	if err := db.sql().QueryRowContext(ctx, `SELECT last_seen FROM sessions WHERE id = ?`, "s1").Scan(&stored); err != nil {
		t.Fatalf("read stored last_seen: %v", err)
	}
	if stored == 0 {
		t.Fatalf("stored last_seen = 0, want a real unix-seconds timestamp")
	}

	// Pin last_seen to the epoch, then Touch must advance it.
	if _, err := db.sql().ExecContext(ctx, `UPDATE sessions SET last_seen = 1 WHERE id = ?`, "s1"); err != nil {
		t.Fatalf("pin last_seen: %v", err)
	}
	if err := repo.Touch(ctx, "s1"); err != nil {
		t.Fatalf("Touch: %v", err)
	}
	got, err := repo.Get(ctx, "s1")
	if err != nil {
		t.Fatalf("Get after Touch: %v", err)
	}
	if got.LastSeen.Unix() <= 1 {
		t.Errorf("touched last_seen = %d, want it advanced past 1", got.LastSeen.Unix())
	}
}

// TestGetSessionRoundTripsFields pins the column mapping, including the netip
// address that SQLite stores as TEXT.
func TestGetSessionRoundTripsFields(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewSessionRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "roundtrip@example.org")

	in := newSession("s1", userID)
	in.IP = netip.MustParseAddr("2001:db8::1")
	if _, err := repo.Create(ctx, in); err != nil {
		t.Fatalf("Create: %v", err)
	}
	got, err := repo.Get(ctx, "s1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.UserID != userID || got.KeyID != in.KeyID || got.CSRFToken != in.CSRFToken {
		t.Errorf("session = %+v, want the stored values", got)
	}
	if got.IP != in.IP {
		t.Errorf("IP = %v, want %v", got.IP, in.IP)
	}
	if string(got.EncryptedPassword) != string(in.EncryptedPassword) {
		t.Errorf("EncryptedPassword = %q, want %q", got.EncryptedPassword, in.EncryptedPassword)
	}
}

// TestGetSessionZeroIPStoresNull pins that the zero address round-trips as the
// zero address rather than a parse failure.
func TestGetSessionZeroIPStoresNull(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewSessionRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "noip@example.org")

	in := newSession("s1", userID)
	in.IP = netip.Addr{}
	if _, err := repo.Create(ctx, in); err != nil {
		t.Fatalf("Create: %v", err)
	}
	got, err := repo.Get(ctx, "s1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.IP.IsValid() {
		t.Errorf("IP = %v, want the zero address", got.IP)
	}
	var ip *string
	if err := db.sql().QueryRowContext(ctx, `SELECT ip FROM sessions WHERE id = ?`, "s1").Scan(&ip); err != nil {
		t.Fatalf("read ip: %v", err)
	}
	if ip != nil {
		t.Errorf("stored ip = %q, want NULL", *ip)
	}
}

// TestSessionExpiry pins Get's expiry filter and PurgeExpired.
func TestSessionExpiry(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewSessionRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "expiry@example.org")

	expired := newSession("expired", userID)
	expired.ExpiresAt = time.Now().Add(-time.Minute)
	if _, err := repo.Create(ctx, expired); err != nil {
		t.Fatalf("Create expired: %v", err)
	}
	if _, err := repo.Get(ctx, "expired"); !errors.Is(err, session.ErrNotFound) {
		t.Errorf("Get(expired) error = %v, want session.ErrNotFound", err)
	}
	if _, err := repo.Create(ctx, newSession("live", userID)); err != nil {
		t.Fatalf("Create live: %v", err)
	}

	n, err := repo.PurgeExpired(ctx)
	if err != nil {
		t.Fatalf("PurgeExpired: %v", err)
	}
	if n != 1 {
		t.Errorf("purged = %d, want 1", n)
	}
	if _, err := repo.Get(ctx, "live"); err != nil {
		t.Errorf("Get(live) after purge: %v", err)
	}
}

// TestTouchUnknownReturnsErrNotFound pins the not-found contract.
func TestTouchUnknownReturnsErrNotFound(t *testing.T) {
	db := newTestDB(t)
	repo := NewSessionRepository(db)
	if err := repo.Touch(t.Context(), "missing"); !errors.Is(err, session.ErrNotFound) {
		t.Errorf("Touch(unknown) error = %v, want session.ErrNotFound", err)
	}
}

// TestCapSessionsPerUserDeletesLeastRecentlySeen pins the eviction order.
func TestCapSessionsPerUserDeletesLeastRecentlySeen(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewSessionRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "cap@example.org")

	for _, id := range []string{"s1", "s2", "s3"} {
		if _, err := repo.Create(ctx, newSession(id, userID)); err != nil {
			t.Fatalf("Create %s: %v", id, err)
		}
	}
	// s1 is most recent, s3 least recent.
	for id, seen := range map[string]int64{"s1": 300, "s2": 200, "s3": 100} {
		if _, err := db.sql().ExecContext(ctx, `UPDATE sessions SET last_seen = ? WHERE id = ?`, seen, id); err != nil {
			t.Fatalf("set last_seen %s: %v", id, err)
		}
	}

	n, err := repo.CapSessionsPerUser(ctx, userID, 1, "")
	if err != nil {
		t.Fatalf("CapSessionsPerUser: %v", err)
	}
	if n != 2 {
		t.Errorf("deleted = %d, want 2", n)
	}
	if _, err := repo.Get(ctx, "s1"); err != nil {
		t.Errorf("Get(s1, most recent) = %v, want it kept", err)
	}
	for _, id := range []string{"s2", "s3"} {
		if _, err := repo.Get(ctx, id); !errors.Is(err, session.ErrNotFound) {
			t.Errorf("Get(%s) = %v, want it evicted", id, err)
		}
	}
}

// TestCapSessionsPerUserKeepsTheNewSession pins the tie the server lives with:
// last_seen is whole unix seconds on SQLite, so two logins in the same second
// tie on both timestamps and the id alone would pick the survivor. The caller
// names the session it just created, and that session survives even when its id
// sorts lowest.
func TestCapSessionsPerUserKeepsTheNewSession(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewSessionRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "cap-keep@example.org")

	// s9 sorts above s1, so the id tie-break alone would keep s9.
	for _, id := range []string{"s9", "s1"} {
		if _, err := repo.Create(ctx, newSession(id, userID)); err != nil {
			t.Fatalf("Create %s: %v", id, err)
		}
		if _, err := db.sql().ExecContext(ctx, `UPDATE sessions SET last_seen = 100, created_at = 50 WHERE id = ?`, id); err != nil {
			t.Fatalf("tie %s: %v", id, err)
		}
	}

	n, err := repo.CapSessionsPerUser(ctx, userID, 1, "s1")
	if err != nil {
		t.Fatalf("CapSessionsPerUser: %v", err)
	}
	if n != 1 {
		t.Errorf("deleted = %d, want 1", n)
	}
	if _, err := repo.Get(ctx, "s1"); err != nil {
		t.Errorf("Get(s1, the named session) = %v, want it kept", err)
	}
	if _, err := repo.Get(ctx, "s9"); !errors.Is(err, session.ErrNotFound) {
		t.Errorf("Get(s9) = %v, want it evicted", err)
	}
}

// TestRotationRoundTripAgainstSQLite seals a session under key A, rotates
// through the seam, and proves the password is readable under key B.
func TestRotationRoundTripAgainstSQLite(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewSessionRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "rotate@example.org")

	oldCfg := sessionConfig(t, "old")
	oldVault, err := session.NewVault(oldCfg)
	if err != nil {
		t.Fatalf("NewVault(old): %v", err)
	}
	newCfg := sessionConfig(t, "new")
	newCfg.RetiredKeys = append(newCfg.RetiredKeys, config.RetiredKey{
		KeyID: oldCfg.KeyID, EncryptionKey: oldCfg.EncryptionKey,
	})
	keyring, err := session.NewVault(newCfg)
	if err != nil {
		t.Fatalf("NewVault(new): %v", err)
	}

	ciphertext, keyID, err := oldVault.Encrypt("hunter2", strconv.FormatInt(userID, 10))
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	in := newSession("s1", userID)
	in.EncryptedPassword = ciphertext
	in.KeyID = keyID
	if _, err := repo.Create(ctx, in); err != nil {
		t.Fatalf("Create: %v", err)
	}

	rotated, err := session.RotateKey(ctx, repo, keyring)
	if err != nil {
		t.Fatalf("RotateKey: %v", err)
	}
	if rotated != 1 {
		t.Fatalf("rotated = %d, want 1", rotated)
	}

	rows, err := repo.RotationRows(ctx)
	if err != nil {
		t.Fatalf("RotationRows: %v", err)
	}
	if len(rows) != 1 || rows[0].KeyID != "new" {
		t.Fatalf("rows = %+v, want one row sealed under the new key", rows)
	}

	got, err := repo.Get(ctx, "s1")
	if err != nil {
		t.Fatalf("Get after rotation: %v", err)
	}
	password, err := keyring.Decrypt(got.EncryptedPassword, got.KeyID, strconv.FormatInt(got.UserID, 10))
	if err != nil {
		t.Fatalf("Decrypt under key B: %v", err)
	}
	if password != "hunter2" {
		t.Errorf("password = %q, want %q", password, "hunter2")
	}
}
