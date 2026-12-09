package sqlite

import (
	"crypto/rand"
	"encoding/base64"
	"path/filepath"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/config"
)

// newTestDB opens a temp-file SQLite database and applies the schema. A file
// database (not :memory:) is used because the repositories rely on file
// semantics — WAL, foreign keys, and a pool of connections that must all see
// the same database.
func newTestDB(t *testing.T) *DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "squaresphere.sqlite3")
	db, err := Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(db.Close)
	if err := db.Migrate(t.Context()); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	return db
}

// newUser inserts a user and returns its id.
func newUser(t *testing.T, s *Store, username string) int64 {
	t.Helper()
	id, err := s.EnsureUser(t.Context(), username)
	if err != nil {
		t.Fatalf("EnsureUser(%q): %v", username, err)
	}
	return id
}

// sessionConfig returns a Session config with a fresh random 32-byte AES key.
func sessionConfig(t *testing.T, keyID string) config.Session {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatalf("generate key: %v", err)
	}
	return config.Session{KeyID: keyID, EncryptionKey: base64.StdEncoding.EncodeToString(key)}
}
