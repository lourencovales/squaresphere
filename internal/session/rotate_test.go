package session

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/config"
)

// testUserBinding is the string form of a user id the vault binds, matching the
// production call sites (strconv.FormatInt).
func testUserBinding(userID int64) string {
	return strconv.FormatInt(userID, 10)
}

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
// Each row gets a distinct synthetic user id, which is what its envelope binds.
func sealRows(t *testing.T, old *Vault, passwords map[string]string) *fakeRotationStore {
	t.Helper()
	store := &fakeRotationStore{}
	for i, id := range sortedKeys(passwords) {
		userID := int64(i + 1)
		ct, keyID, err := old.Encrypt(passwords[id], testUserBinding(userID))
		if err != nil {
			t.Fatalf("Encrypt(%q): %v", id, err)
		}
		store.rows = append(store.rows, RotationRow{ID: id, UserID: userID, EncryptedPassword: ct, KeyID: keyID})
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
		if got := envelopeVersion(row.EncryptedPassword); got != vaultVersionV2 {
			t.Errorf("row %q envelope version = %d, want %d", row.ID, got, vaultVersionV2)
		}
		got, err := keyring.Decrypt(row.EncryptedPassword, row.KeyID, testUserBinding(row.UserID))
		if err != nil {
			t.Fatalf("Decrypt row %q: %v", row.ID, err)
		}
		if got != passwords[row.ID] {
			t.Errorf("row %q password = %q, want %q", row.ID, got, passwords[row.ID])
		}
	}
}

// TestRotateKeyReencryptsVersion2RowUnderRetiredKey pins that a version-2 row
// sealed under a retired key is re-sealed under the active key by a rotation
// and stays readable throughout: it was already bound to its user id, and the
// rotation preserves that binding.
func TestRotateKeyReencryptsVersion2RowUnderRetiredKey(t *testing.T) {
	oldCfg := testSessionConfig(t, "old")
	old, err := NewVault(oldCfg)
	if err != nil {
		t.Fatalf("NewVault(old): %v", err)
	}
	const userID = 99
	ct, keyID, err := old.Encrypt("pw", testUserBinding(userID))
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if got := envelopeVersion(ct); got != vaultVersionV2 {
		t.Fatalf("sealed envelope version = %d, want %d", got, vaultVersionV2)
	}
	store := &fakeRotationStore{rows: []RotationRow{{ID: "s", UserID: userID, EncryptedPassword: ct, KeyID: keyID}}}

	keyring := keyringFor(t, testSessionConfig(t, "new"), oldCfg)
	if _, err := RotateKey(t.Context(), store, keyring); err != nil {
		t.Fatalf("RotateKey: %v", err)
	}
	row := store.rows[0]
	if row.KeyID != "new" {
		t.Errorf("key_id = %q, want new", row.KeyID)
	}
	got, err := keyring.Decrypt(row.EncryptedPassword, row.KeyID, testUserBinding(row.UserID))
	if err != nil {
		t.Fatalf("Decrypt after rotation: %v", err)
	}
	if got != "pw" {
		t.Errorf("password = %q, want pw", got)
	}
}

// TestRotateKeyConvertsVersion1RowToVersion2 proves the migration half of the
// rotation: a version-1 row is re-sealed with a version-2, binding-authenticated
// envelope even when it already sits under the active key, and a version-1 row
// under a retired key migrates too. Both stay readable throughout.
func TestRotateKeyConvertsVersion1RowToVersion2(t *testing.T) {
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

	const (
		activeUser = 1
		oldUser    = 2
	)
	store := &fakeRotationStore{rows: []RotationRow{
		// Version 1 under the active key: the pre-v2 rotation skipped it, but it
		// still needs re-sealing to gain the row binding.
		{ID: "v1-active", UserID: activeUser, EncryptedPassword: sealVersion1(t, active, "pw-active"), KeyID: "new"},
		{ID: "v1-old", UserID: oldUser, EncryptedPassword: sealVersion1(t, old, "pw-old"), KeyID: "old"},
	}}
	want := map[string]string{"v1-active": "pw-active", "v1-old": "pw-old"}

	keyring := keyringFor(t, activeCfg, oldCfg)
	n, err := RotateKey(t.Context(), store, keyring)
	if err != nil {
		t.Fatalf("RotateKey: %v", err)
	}
	if n != len(store.rows) {
		t.Errorf("rotated = %d, want %d", n, len(store.rows))
	}
	for _, row := range store.rows {
		if row.KeyID != "new" {
			t.Errorf("row %q key_id = %q, want new", row.ID, row.KeyID)
		}
		if got := envelopeVersion(row.EncryptedPassword); got != vaultVersionV2 {
			t.Errorf("row %q envelope version = %d, want %d", row.ID, got, vaultVersionV2)
		}
		got, err := keyring.Decrypt(row.EncryptedPassword, row.KeyID, testUserBinding(row.UserID))
		if err != nil {
			t.Fatalf("Decrypt row %q: %v", row.ID, err)
		}
		if got != want[row.ID] {
			t.Errorf("row %q password = %q, want %q", row.ID, got, want[row.ID])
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
		got, err := keyring.Decrypt(row.EncryptedPassword, row.KeyID, testUserBinding(row.UserID))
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
		_, err := activeOnly.Decrypt(byID[id].EncryptedPassword, byID[id].KeyID, testUserBinding(byID[id].UserID))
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

	ctNew, idNew, err := active.Encrypt("pw-new", testUserBinding(1))
	if err != nil {
		t.Fatalf("Encrypt(active): %v", err)
	}
	ctOld, idOld, err := old.Encrypt("pw-old", testUserBinding(2))
	if err != nil {
		t.Fatalf("Encrypt(old): %v", err)
	}
	store := &fakeRotationStore{rows: []RotationRow{
		{ID: "new-row", UserID: 1, EncryptedPassword: ctNew, KeyID: idNew},
		{ID: "old-row", UserID: 2, EncryptedPassword: ctOld, KeyID: idOld},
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
	ct, keyID, err := orphan.Encrypt("pw", testUserBinding(1))
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	store := &fakeRotationStore{rows: []RotationRow{{ID: "orphan", UserID: 1, EncryptedPassword: ct, KeyID: keyID}}}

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
		ct, keyID, err := old.Encrypt(password, testUserBinding(userID))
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
		if row.UserID != userID {
			t.Errorf("row %q user_id = %d, want %d", row.ID, row.UserID, userID)
		}
		if row.KeyID != "new" {
			t.Errorf("row %q key_id = %q, want new", row.ID, row.KeyID)
		}
		got, err := keyring.Decrypt(row.EncryptedPassword, row.KeyID, testUserBinding(row.UserID))
		if err != nil {
			t.Fatalf("Decrypt row %q: %v", row.ID, err)
		}
		if got != want[row.ID] {
			t.Errorf("row %q password = %q, want %q", row.ID, got, want[row.ID])
		}
	}
}
