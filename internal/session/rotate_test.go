package session

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"

	"git.assilvestrar.club/lourenco/webmail/internal/config"
)

// fakeRotationStore is an in-memory RotationStore so the rotation algorithm can
// be tested without Postgres. RewritePassword can be made to fail on one row to
// exercise the interrupted-rotation path.
type fakeRotationStore struct {
	rows    []RotationRow
	updates int
	failOn  string
}

func (f *fakeRotationStore) RotationRows(context.Context) ([]RotationRow, error) {
	return f.rows, nil
}

func (f *fakeRotationStore) RewritePassword(_ context.Context, id string, ciphertext []byte, keyID string) error {
	if id == f.failOn {
		return errors.New("write failed")
	}
	for i := range f.rows {
		if f.rows[i].ID == id {
			f.rows[i].EncryptedPassword = ciphertext
			f.rows[i].KeyID = keyID
			f.updates++
			return nil
		}
	}
	return fmt.Errorf("unknown row %q", id)
}

// keyringFor builds a Vault with active as the encryption key and each retired
// key held decryption-only.
func keyringFor(t *testing.T, active config.Session, retired ...config.Session) *Vault {
	t.Helper()
	for _, r := range retired {
		active.RetiredKeys = append(active.RetiredKeys, config.RetiredKey{KeyID: r.KeyID, EncryptionKey: r.EncryptionKey})
	}
	v, err := NewVault(active)
	if err != nil {
		t.Fatalf("NewVault: %v", err)
	}
	return v
}

// sealRows encrypts each password under old and returns the rows as a store.
func sealRows(t *testing.T, old *Vault, passwords map[string]string) *fakeRotationStore {
	t.Helper()
	store := &fakeRotationStore{}
	for _, id := range sortedKeys(passwords) {
		ct, keyID, err := old.Encrypt(passwords[id])
		if err != nil {
			t.Fatalf("Encrypt(%q): %v", id, err)
		}
		store.rows = append(store.rows, RotationRow{ID: id, EncryptedPassword: ct, KeyID: keyID})
	}
	return store
}

// sortedKeys returns the map keys in a stable order so rows are deterministic.
func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	for i := range keys {
		for j := i + 1; j < len(keys); j++ {
			if keys[j] < keys[i] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	return keys
}

func TestRotateKeyReencryptsAllRows(t *testing.T) {
	oldCfg := testSessionConfig(t, "old")
	old, err := NewVault(oldCfg)
	if err != nil {
		t.Fatalf("NewVault(old): %v", err)
	}
	passwords := map[string]string{"a": "pw-a", "b": "pw-b", "c": "pw-c"}
	store := sealRows(t, old, passwords)

	keyring := keyringFor(t, testSessionConfig(t, "new"), oldCfg)
	n, err := RotateKey(t.Context(), store, keyring)
	if err != nil {
		t.Fatalf("RotateKey: %v", err)
	}
	if n != len(passwords) {
		t.Errorf("rotated = %d, want %d", n, len(passwords))
	}
	if store.updates != len(passwords) {
		t.Errorf("updates = %d, want %d", store.updates, len(passwords))
	}
	for _, row := range store.rows {
		if row.KeyID != "new" {
			t.Errorf("row %q key_id = %q, want new", row.ID, row.KeyID)
		}
		got, err := keyring.Decrypt(row.EncryptedPassword, row.KeyID)
		if err != nil {
			t.Fatalf("Decrypt row %q: %v", row.ID, err)
		}
		if got != passwords[row.ID] {
			t.Errorf("row %q password = %q, want %q", row.ID, got, passwords[row.ID])
		}
	}
}

// TestRotateKeyLeavesVaultReadableAfterPartialFailure interrupts rotation after
// the first row and asserts every row stays readable: the rewritten row under
// the active key, the untouched rows under the retired key.
func TestRotateKeyLeavesVaultReadableAfterPartialFailure(t *testing.T) {
	oldCfg := testSessionConfig(t, "old")
	old, err := NewVault(oldCfg)
	if err != nil {
		t.Fatalf("NewVault(old): %v", err)
	}
	passwords := map[string]string{"a": "pw-a", "b": "pw-b", "c": "pw-c"}
	store := sealRows(t, old, passwords)
	store.failOn = "b"

	keyring := keyringFor(t, testSessionConfig(t, "new"), oldCfg)
	n, err := RotateKey(t.Context(), store, keyring)
	if err == nil {
		t.Fatal("RotateKey: want an error for the failed write, got nil")
	}
	if n != 1 {
		t.Errorf("rotated = %d, want 1 before the failure", n)
	}

	byID := make(map[string]RotationRow, len(store.rows))
	for _, row := range store.rows {
		byID[row.ID] = row
	}
	if byID["a"].KeyID != "new" {
		t.Errorf("row a key_id = %q, want new", byID["a"].KeyID)
	}
	if byID["b"].KeyID != "old" || byID["c"].KeyID != "old" {
		t.Errorf("interrupted rows key ids = %q, %q, want old, old", byID["b"].KeyID, byID["c"].KeyID)
	}

	for id, row := range byID {
		got, err := keyring.Decrypt(row.EncryptedPassword, row.KeyID)
		if err != nil {
			t.Fatalf("row %q unreadable after partial rotation: %v", id, err)
		}
		if got != passwords[id] {
			t.Errorf("row %q password = %q, want %q", id, got, passwords[id])
		}
	}

	// A keyring without the retired key cannot read the un-rotated rows, which
	// is exactly what carrying the retired key prevents.
	activeOnly := keyringFor(t, testSessionConfig(t, "new"))
	for _, id := range []string{"b", "c"} {
		_, err := activeOnly.Decrypt(byID[id].EncryptedPassword, byID[id].KeyID)
		if !errors.Is(err, ErrUnknownKeyID) {
			t.Errorf("active-only vault decoding row %q = %v, want ErrUnknownKeyID", id, err)
		}
	}
}

// TestRotateKeySkipsRowsAlreadyUnderActiveKey proves the run is idempotent: a
// row sealed under the active key is left byte-for-byte untouched.
func TestRotateKeySkipsRowsAlreadyUnderActiveKey(t *testing.T) {
	activeCfg := testSessionConfig(t, "new")
	active, err := NewVault(activeCfg)
	if err != nil {
		t.Fatalf("NewVault(active): %v", err)
	}
	oldCfg := testSessionConfig(t, "old")
	old, err := NewVault(oldCfg)
	if err != nil {
		t.Fatalf("NewVault(old): %v", err)
	}

	ctNew, idNew, err := active.Encrypt("pw-new")
	if err != nil {
		t.Fatalf("Encrypt(active): %v", err)
	}
	ctOld, idOld, err := old.Encrypt("pw-old")
	if err != nil {
		t.Fatalf("Encrypt(old): %v", err)
	}
	store := &fakeRotationStore{rows: []RotationRow{
		{ID: "new-row", EncryptedPassword: ctNew, KeyID: idNew},
		{ID: "old-row", EncryptedPassword: ctOld, KeyID: idOld},
	}}

	keyring := keyringFor(t, activeCfg, oldCfg)
	n, err := RotateKey(t.Context(), store, keyring)
	if err != nil {
		t.Fatalf("RotateKey: %v", err)
	}
	if n != 1 {
		t.Errorf("rotated = %d, want 1", n)
	}
	if !bytes.Equal(store.rows[0].EncryptedPassword, ctNew) {
		t.Error("row already under the active key was re-encrypted")
	}
	if store.rows[1].KeyID != "new" {
		t.Errorf("old row key_id = %q, want new", store.rows[1].KeyID)
	}
}

// TestRotateKeyFailsOnUnknownKeyID proves a row whose key is not in the keyring
// stops rotation rather than being silently skipped or lost.
func TestRotateKeyFailsOnUnknownKeyID(t *testing.T) {
	orphan, err := NewVault(testSessionConfig(t, "gone"))
	if err != nil {
		t.Fatalf("NewVault(gone): %v", err)
	}
	ct, keyID, err := orphan.Encrypt("pw")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	store := &fakeRotationStore{rows: []RotationRow{{ID: "orphan", EncryptedPassword: ct, KeyID: keyID}}}

	keyring := keyringFor(t, testSessionConfig(t, "new"))
	n, err := RotateKey(t.Context(), store, keyring)
	if !errors.Is(err, ErrUnknownKeyID) {
		t.Fatalf("RotateKey = %v, want ErrUnknownKeyID", err)
	}
	if n != 0 {
		t.Errorf("rotated = %d, want 0", n)
	}
}

// TestRepositoryRotateKeyReencryptsRows exercises the real SQL path against
// Postgres, skipping when the dev DSN is absent.
func TestRepositoryRotateKeyReencryptsRows(t *testing.T) {
	repo, pool := testRepo(t)
	ctx := t.Context()
	userID := createUser(t, pool, "rotate-alice")

	oldCfg := testSessionConfig(t, "old")
	old, err := NewVault(oldCfg)
	if err != nil {
		t.Fatalf("NewVault(old): %v", err)
	}
	keyring := keyringFor(t, testSessionConfig(t, "new"), oldCfg)

	want := map[string]string{}
	for i := range 3 {
		id := fmt.Sprintf("rotate-%d", i)
		password := fmt.Sprintf("pw-%d", i)
		ct, keyID, err := old.Encrypt(password)
		if err != nil {
			t.Fatalf("Encrypt(%q): %v", id, err)
		}
		s := newSession(userID, id)
		s.EncryptedPassword = ct
		s.KeyID = keyID
		if _, err := repo.Create(ctx, s); err != nil {
			t.Fatalf("Create(%q): %v", id, err)
		}
		want[id] = password
	}

	n, err := repo.RotateKey(ctx, keyring)
	if err != nil {
		t.Fatalf("RotateKey: %v", err)
	}
	if n != len(want) {
		t.Errorf("rotated = %d, want %d", n, len(want))
	}

	rows, err := repo.RotationRows(ctx)
	if err != nil {
		t.Fatalf("RotationRows: %v", err)
	}
	for _, row := range rows {
		if row.KeyID != "new" {
			t.Errorf("row %q key_id = %q, want new", row.ID, row.KeyID)
		}
		got, err := keyring.Decrypt(row.EncryptedPassword, row.KeyID)
		if err != nil {
			t.Fatalf("Decrypt row %q: %v", row.ID, err)
		}
		if got != want[row.ID] {
			t.Errorf("row %q password = %q, want %q", row.ID, got, want[row.ID])
		}
	}
}
