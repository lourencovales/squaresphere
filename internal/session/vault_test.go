package session

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail/internal/config"
)

// testSessionConfig returns a session config with a fresh random AES-256 key
// and the given key id.
func testSessionConfig(t *testing.T, keyID string) config.Session {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatalf("generate key: %v", err)
	}
	return config.Session{KeyID: keyID, EncryptionKey: base64.StdEncoding.EncodeToString(key)}
}

// newTestVault returns a Vault with a fresh random key.
func newTestVault(t *testing.T, keyID string) *Vault {
	t.Helper()
	v, err := NewVault(testSessionConfig(t, keyID))
	if err != nil {
		t.Fatalf("NewVault: %v", err)
	}
	return v
}

func TestVaultEncryptDecryptRoundTrip(t *testing.T) {
	v := newTestVault(t, "dev")
	passwords := []string{
		"hunter2",
		"",
		"pässwörd-🔐",
		strings.Repeat("x", 4096),
	}
	for _, password := range passwords {
		ct, keyID, err := v.Encrypt(password)
		if err != nil {
			t.Fatalf("Encrypt(%q): %v", password, err)
		}
		if keyID != "dev" {
			t.Errorf("Encrypt(%q) keyID = %q, want %q", password, keyID, "dev")
		}
		got, err := v.Decrypt(ct, keyID)
		if err != nil {
			t.Fatalf("Decrypt(%q): %v", password, err)
		}
		if got != password {
			t.Errorf("round trip = %q, want %q", got, password)
		}
	}
}

// TestVaultCiphertextRecordsKeyID checks the ticket requirement that the stored
// ciphertext itself names the key id used to seal it, not only the session row.
func TestVaultCiphertextRecordsKeyID(t *testing.T) {
	v := newTestVault(t, "k2026-07")
	ct, keyID, err := v.Encrypt("hunter2")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if keyID != "k2026-07" {
		t.Errorf("keyID = %q, want %q", keyID, "k2026-07")
	}
	if _, embedded, _, _, err := splitEnvelope(ct); err != nil {
		t.Fatalf("splitEnvelope: %v", err)
	} else if embedded != "k2026-07" {
		t.Errorf("embedded key id = %q, want %q", embedded, "k2026-07")
	}
}

func TestVaultCiphertextDoesNotContainPlaintext(t *testing.T) {
	v := newTestVault(t, "dev")
	const password = "s3cr3t-imap-password"
	ct, _, err := v.Encrypt(password)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if bytes.Contains(ct, []byte(password)) {
		t.Errorf("ciphertext %x contains the plaintext password", ct)
	}
}

func TestVaultDecryptRejectsTamperedCiphertext(t *testing.T) {
	v := newTestVault(t, "dev")
	ct, keyID, err := v.Encrypt("hunter2")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	for _, idx := range []int{0, 1, 2, len(ct) / 2, len(ct) - 1} {
		mod := slices.Clone(ct)
		mod[idx] ^= 0x01
		got, err := v.Decrypt(mod, keyID)
		if err == nil {
			t.Fatalf("Decrypt with byte %d tampered: got %q, want an error", idx, got)
		}
		if got != "" {
			t.Errorf("Decrypt with byte %d tampered returned %q, want empty on failure", idx, got)
		}
		if !errors.Is(err, ErrDecrypt) {
			t.Errorf("Decrypt with byte %d tampered = %v, want ErrDecrypt", idx, err)
		}
	}
}

func TestVaultDecryptRejectsTooShortCiphertext(t *testing.T) {
	v := newTestVault(t, "dev")
	for _, ct := range [][]byte{nil, {}, {vaultVersion}, {vaultVersion, 3, 'd', 'e'}} {
		got, err := v.Decrypt(ct, "dev")
		if err == nil {
			t.Fatalf("Decrypt(%x) = %q, want an error", ct, got)
		}
		if !errors.Is(err, ErrDecrypt) {
			t.Errorf("Decrypt(%x) = %v, want ErrDecrypt", ct, err)
		}
	}
}

func TestVaultDecryptRejectsUnknownKeyID(t *testing.T) {
	old := newTestVault(t, "old")
	ct, keyID, err := old.Encrypt("hunter2")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	current := newTestVault(t, "new")
	got, err := current.Decrypt(ct, keyID)
	if !errors.Is(err, ErrUnknownKeyID) {
		t.Fatalf("Decrypt with key id %q = %v, want ErrUnknownKeyID", keyID, err)
	}
	if got != "" {
		t.Errorf("Decrypt with unknown key id returned %q, want empty", got)
	}
}

// TestVaultDecryptRejectsMismatchedKeyIDKeepsKeyMaterialIdentity isolates the
// key-id check from the key material: the same key under a different id must
// still refuse to decrypt.
func TestVaultDecryptRejectsMismatchedKeyIDKeepsKeyMaterialIdentity(t *testing.T) {
	cfg := testSessionConfig(t, "old")
	old, err := NewVault(cfg)
	if err != nil {
		t.Fatalf("NewVault(old): %v", err)
	}
	ct, keyID, err := old.Encrypt("hunter2")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	cfg.KeyID = "new"
	relabeled, err := NewVault(cfg)
	if err != nil {
		t.Fatalf("NewVault(new): %v", err)
	}
	if _, err := relabeled.Decrypt(ct, keyID); !errors.Is(err, ErrUnknownKeyID) {
		t.Fatalf("Decrypt = %v, want ErrUnknownKeyID", err)
	}
}

// TestVaultDecryptRejectsRewrittenEnvelopeKeyID rewrites the key id embedded in
// the ciphertext envelope in place to a different id of the same length, and
// presents that same id as the session row's key id, so the row still matches
// both the vault and the rewritten envelope. The version/key-id header is
// authenticated as GCM additional data, so Decrypt must fail closed rather than
// open the seal under the relabeled header.
func TestVaultDecryptRejectsRewrittenEnvelopeKeyID(t *testing.T) {
	cfg := testSessionConfig(t, "old0")
	sealer, err := NewVault(cfg)
	if err != nil {
		t.Fatalf("NewVault: %v", err)
	}
	ct, _, err := sealer.Encrypt("hunter2")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	mod := slices.Clone(ct)
	copy(mod[2:6], "new0") // same length as "old0", different id

	cfg.KeyID = "new0" // same key material, row id now matches the rewrite
	opener, err := NewVault(cfg)
	if err != nil {
		t.Fatalf("NewVault(relabeled): %v", err)
	}
	got, err := opener.Decrypt(mod, "new0")
	if !errors.Is(err, ErrDecrypt) {
		t.Fatalf("Decrypt with rewritten embedded key id = %v, want ErrDecrypt", err)
	}
	if got != "" {
		t.Errorf("Decrypt with rewritten embedded key id returned %q, want empty", got)
	}
}

func TestVaultDecryptRejectsWrongKeyMaterial(t *testing.T) {
	a := newTestVault(t, "dev")
	b := newTestVault(t, "dev") // same key id, different random key
	ct, keyID, err := a.Encrypt("hunter2")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	got, err := b.Decrypt(ct, keyID)
	if !errors.Is(err, ErrDecrypt) {
		t.Fatalf("Decrypt with wrong key = %v, want ErrDecrypt", err)
	}
	if got != "" {
		t.Errorf("Decrypt with wrong key returned %q, want empty", got)
	}
}

func TestVaultEncryptUsesFreshNoncePerRecord(t *testing.T) {
	v := newTestVault(t, "dev")
	const n = 1000
	nonces := make(map[string]struct{}, n)
	ciphertexts := make(map[string]struct{}, n)
	for i := range n {
		ct, _, err := v.Encrypt("same-password")
		if err != nil {
			t.Fatalf("Encrypt #%d: %v", i, err)
		}
		_, _, nonce, _, err := splitEnvelope(ct)
		if err != nil {
			t.Fatalf("splitEnvelope #%d: %v", i, err)
		}
		if _, dup := nonces[string(nonce)]; dup {
			t.Fatalf("duplicate nonce %x at record #%d", nonce, i)
		}
		nonces[string(nonce)] = struct{}{}
		if _, dup := ciphertexts[string(ct)]; dup {
			t.Fatalf("duplicate ciphertext at record #%d", i)
		}
		ciphertexts[string(ct)] = struct{}{}
	}
}

func TestNewVaultRejectsInvalidConfig(t *testing.T) {
	validKey := base64.StdEncoding.EncodeToString(make([]byte, 32))
	tests := []struct {
		name string
		cfg  config.Session
	}{
		{"empty key id", config.Session{KeyID: "", EncryptionKey: validKey}},
		{"key id too long", config.Session{KeyID: strings.Repeat("k", keyIDMaxLen+1), EncryptionKey: validKey}},
		{"key not base64", config.Session{KeyID: "dev", EncryptionKey: "not base64!!"}},
		{"key wrong length", config.Session{KeyID: "dev", EncryptionKey: base64.StdEncoding.EncodeToString(make([]byte, 16))}},
		{"key empty", config.Session{KeyID: "dev", EncryptionKey: ""}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewVault(tc.cfg); err == nil {
				t.Fatal("NewVault: want an error, got nil")
			}
		})
	}
}

func TestNewVaultKeepsConfiguredKeyID(t *testing.T) {
	v := newTestVault(t, "k1")
	if got := v.KeyID(); got != "k1" {
		t.Errorf("KeyID() = %q, want %q", got, "k1")
	}
}

// TestVaultDecryptsRowsSealedUnderRetiredKey covers the rotation read path: a
// vault carrying the new active key plus a retired key opens a row sealed
// under the retired key, while Encrypt still seals under the active key.
func TestVaultDecryptsRowsSealedUnderRetiredKey(t *testing.T) {
	oldCfg := testSessionConfig(t, "old")
	old, err := NewVault(oldCfg)
	if err != nil {
		t.Fatalf("NewVault(old): %v", err)
	}
	ct, keyID, err := old.Encrypt("hunter2")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	newCfg := testSessionConfig(t, "new")
	newCfg.RetiredKeys = []config.RetiredKey{{KeyID: "old", EncryptionKey: oldCfg.EncryptionKey}}
	keyring, err := NewVault(newCfg)
	if err != nil {
		t.Fatalf("NewVault(keyring): %v", err)
	}

	got, err := keyring.Decrypt(ct, keyID)
	if err != nil {
		t.Fatalf("Decrypt retired: %v", err)
	}
	if got != "hunter2" {
		t.Errorf("Decrypt retired = %q, want hunter2", got)
	}

	sealed, sealedID, err := keyring.Encrypt("hunter2")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if sealedID != "new" {
		t.Errorf("Encrypt key id = %q, want new (retired keys are decrypt-only)", sealedID)
	}
	if _, err := keyring.Decrypt(sealed, "old"); !errors.Is(err, ErrDecrypt) {
		t.Errorf("Decrypt under a retired id = %v, want ErrDecrypt", err)
	}
}

// TestNewVaultRejectsRetiredKeyConflicts proves a keyring cannot be built with
// an ambiguous key id, which would make decryption pick the wrong key.
func TestNewVaultRejectsRetiredKeyConflicts(t *testing.T) {
	duplicatesActive := testSessionConfig(t, "new")
	duplicatesActive.RetiredKeys = []config.RetiredKey{{KeyID: "new", EncryptionKey: duplicatesActive.EncryptionKey}}
	if _, err := NewVault(duplicatesActive); err == nil {
		t.Error("retired key id equal to the active key id: want an error, got nil")
	}

	duplicatesRetired := testSessionConfig(t, "new")
	duplicatesRetired.RetiredKeys = []config.RetiredKey{
		{KeyID: "old", EncryptionKey: duplicatesRetired.EncryptionKey},
		{KeyID: "old", EncryptionKey: duplicatesRetired.EncryptionKey},
	}
	if _, err := NewVault(duplicatesRetired); err == nil {
		t.Error("duplicated retired key id: want an error, got nil")
	}
}
