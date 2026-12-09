package sqlite_test

import (
	"path/filepath"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/storage"
	"git.assilvestrar.club/lourenco/squaresphere/internal/storage/sqlite"
	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
)

// TestIdentityDuplicateAddressIsUniqueViolation pins that a duplicate identity
// address surfaces an error the seam classifies as a unique violation for
// SQLite, not only for Postgres SQLSTATE 23505. It lives in the external test
// package so it can reach storage.IsUniqueViolation without an import cycle.
func TestIdentityDuplicateAddressIsUniqueViolation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "squaresphere.sqlite3")
	db, err := sqlite.Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(t.Context()); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	st := sqlite.NewStore(db)
	userID, err := st.EnsureUser(t.Context(), "dup@example.org")
	if err != nil {
		t.Fatalf("EnsureUser: %v", err)
	}
	if _, err := st.SaveIdentity(t.Context(), store.Identity{UserID: userID, Address: "a@example.org"}); err != nil {
		t.Fatalf("first SaveIdentity: %v", err)
	}
	_, err = st.SaveIdentity(t.Context(), store.Identity{UserID: userID, Address: "a@example.org"})
	if err == nil {
		t.Fatal("second SaveIdentity: want a unique-violation error, got nil")
	}
	if !storage.IsUniqueViolation(err) {
		t.Errorf("SaveIdentity error = %v, want it recognised as a unique violation", err)
	}
}
