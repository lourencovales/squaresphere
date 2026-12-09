package session

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/config"
)

// testBinding is a stable user-id string for tests that exercise the vault
// mechanics and do not care which row is bound.
const testBinding = "1"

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

// sealVersion1 writes a version-1 envelope for password under v, the way the
// vault sealed rows before the row binding existed (AAD = header only), so the
// rotation's version-1-to-version-2 migration can be exercised without the v2
// sealing path.
func sealVersion1(t *testing.T, v *Vault, password string) []byte {
	t.Helper()
	nonce := make([]byte, gcmNonceLen)
	if _, err := rand.Read(nonce); err != nil {
		t.Fatalf("generate nonce: %v", err)
	}
	header := encodeHeader(vaultVersionV1, v.KeyID())
	out := make([]byte, 0, len(header)+gcmNonceLen+len(password)+v.aead.Overhead())
	out = append(out, header...)
	out = append(out, nonce...)
	return v.aead.Seal(out, nonce, []byte(password), header)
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
		ct, keyID, err := v.Encrypt(password, testBinding)
		if err != nil {
			t.Fatalf("Encrypt(%q): %v", password, err)
		}
		if keyID != "dev" {
			t.Errorf("Encrypt(%q) keyID = %q, want %q", password, keyID, "dev")
		}
		got, err := v.Decrypt(ct, keyID, testBinding)
		if err != nil {
			t.Fatalf("Decrypt(%q): %v", password, err)
		}
		if got != password {
			t.Errorf("round trip = %q, want %q", got, password)
		}
	}
}

// TestVaultEncryptSealsVersion2BoundToBinding pins the ticket-10 hardening:
// Encrypt writes a version-2 envelope, and the binding it was given is required
// to open it.
func TestVaultEncryptSealsVersion2BoundToBinding(t *testing.T) {
	v := newTestVault(t, "dev")
	ct, keyID, err := v.Encrypt("hunter2", "42")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if ct[0] != vaultVersionV2 {
		t.Errorf("envelope version = %d, want %d", ct[0], vaultVersionV2)
	}
	got, err := v.Decrypt(ct, keyID, "42")
	if err != nil {
		t.Fatalf("Decrypt with the sealing binding: %v", err)
	}
	if got != "hunter2" {
		t.Errorf("round trip = %q, want hunter2", got)
	}
}

// TestVaultDecryptRejectsVersion2WrongBinding proves a relocated version-2
// envelope fails closed: the row identity is authenticated, so opening it under
// another user's binding returns ErrDecrypt and never garbage.
func TestVaultDecryptRejectsVersion2WrongBinding(t *testing.T) {
	v := newTestVault(t, "dev")
	ct, keyID, err := v.Encrypt("hunter2", "7")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	got, err := v.Decrypt(ct, keyID, "8")
	if !errors.Is(err, ErrDecrypt) {
		t.Fatalf("Decrypt with the wrong binding = %v, want ErrDecrypt", err)
	}
	if got != "" {
		t.Errorf("Decrypt with the wrong binding returned %q, want empty", got)
	}
}

// TestVaultRejectsEmptyBinding pins the fix for the deferred P2 finding: a
// version-2 envelope authenticates the row binding as additional data, so an
// empty binding authenticates nothing and leaves the sealed row relocatable.
// Both Encrypt and Decrypt refuse it rather than sealing or opening a vacuous
// binding.
func TestVaultRejectsEmptyBinding(t *testing.T) {
	v := newTestVault(t, "dev")
	ct, keyID, err := v.Encrypt("hunter2", "")
	if !errors.Is(err, ErrEmptyBinding) {
		t.Errorf("Encrypt with an empty binding = %v, want ErrEmptyBinding", err)
	}
	if ct != nil || keyID != "" {
		t.Errorf("Encrypt with an empty binding returned ciphertext %x key id %q, want neither", ct, keyID)
	}

	ct, keyID, err = v.Encrypt("hunter2", testBinding)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	got, err := v.Decrypt(ct, keyID, "")
	if !errors.Is(err, ErrEmptyBinding) {
		t.Errorf("Decrypt with an empty binding = %v, want ErrEmptyBinding", err)
	}
	if got != "" {
		t.Errorf("Decrypt with an empty binding returned %q, want empty", got)
	}
}

// TestVaultDecryptsVersion1EnvelopeLiteral pins backward compatibility with a
// real version-1 envelope: a fixed key id and key, and the exact sealed bytes
// the pre-v2 layout produced. The version-1 envelope authenticates only its
// header, so it still opens (binding is ignored for it).
func TestVaultDecryptsVersion1EnvelopeLiteral(t *testing.T) {
	const (
		keyID  = "dev"
		keyB64 = "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE=" // 32 bytes of 0x01
	)
	// Sealed under the fixed key with nonce 0x10..0x1b, plaintext "hunter2",
	// header authenticated as additional data (the version-1 rule).
	literal := []byte{
		0x1, 0x3, 0x64, 0x65, 0x76,
		0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b,
		0x3f, 0x6f, 0xb7, 0xff, 0x5d, 0x87, 0x5a, 0x95, 0x3e, 0x2f, 0xa1, 0xab, 0x0, 0x48,
		0x5e, 0xe1, 0xe6, 0xbc, 0x73, 0x97, 0x11, 0x58, 0xc8,
	}
	v, err := NewVault(config.Session{KeyID: keyID, EncryptionKey: keyB64})
	if err != nil {
		t.Fatalf("NewVault: %v", err)
	}
	got, err := v.Decrypt(literal, keyID, "any-binding")
	if err != nil {
		t.Fatalf("Decrypt version-1 literal: %v", err)
	}
	if got != "hunter2" {
		t.Errorf("Decrypt version-1 literal = %q, want hunter2", got)
	}
}

// TestVaultDecryptRejectsTamperedVersion2Header flips each header byte of a
// version-2 envelope — version, key-id length, key id — and proves each fails
// closed, because the header (and, through the version, the binding rule) is
// authenticated as additional data.
func TestVaultDecryptRejectsTamperedVersion2Header(t *testing.T) {
	v := newTestVault(t, "dev")
	ct, keyID, err := v.Encrypt("hunter2", testBinding)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	for _, idx := range []int{0, 1, 2, 4} {
		mod := slices.Clone(ct)
		mod[idx] ^= 0x01
		got, err := v.Decrypt(mod, keyID, testBinding)
		if !errors.Is(err, ErrDecrypt) {
			t.Errorf("Decrypt with header byte %d tampered = %v, want ErrDecrypt", idx, err)
		}
		if got != "" {
			t.Errorf("Decrypt with header byte %d tampered returned %q, want empty", idx, got)
		}
	}
}

// TestVaultCiphertextRecordsKeyID checks the ticket requirement that the stored
// ciphertext itself names the key id used to seal it, not only the session row.
func TestVaultCiphertextRecordsKeyID(t *testing.T) {
	v := newTestVault(t, "k2026-07")
	ct, keyID, err := v.Encrypt("hunter2", testBinding)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if keyID != "k2026-07" {
		t.Errorf("keyID = %q, want %q", keyID, "k2026-07")
	}
	if _, _, embedded, _, _, err := splitEnvelope(ct); err != nil {
		t.Fatalf("splitEnvelope: %v", err)
	} else if embedded != "k2026-07" {
		t.Errorf("embedded key id = %q, want %q", embedded, "k2026-07")
	}
}

func TestVaultCiphertextDoesNotContainPlaintext(t *testing.T) {
	v := newTestVault(t, "dev")
	const password = "s3cr3t-imap-password"
	ct, _, err := v.Encrypt(password, testBinding)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if bytes.Contains(ct, []byte(password)) {
		t.Errorf("ciphertext %x contains the plaintext password", ct)
	}
}

func TestVaultDecryptRejectsTamperedCiphertext(t *testing.T) {
	v := newTestVault(t, "dev")
	ct, keyID, err := v.Encrypt("hunter2", testBinding)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	for _, idx := range []int{0, 1, 2, len(ct) / 2, len(ct) - 1} {
		mod := slices.Clone(ct)
		mod[idx] ^= 0x01
		got, err := v.Decrypt(mod, keyID, testBinding)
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
	for _, ct := range [][]byte{nil, {}, {vaultVersionV1}, {vaultVersionV2, 3, 'd', 'e'}} {
		got, err := v.Decrypt(ct, "dev", testBinding)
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
	ct, keyID, err := old.Encrypt("hunter2", testBinding)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	current := newTestVault(t, "new")
	got, err := current.Decrypt(ct, keyID, testBinding)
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
	ct, keyID, err := old.Encrypt("hunter2", testBinding)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	cfg.KeyID = "new"
	relabeled, err := NewVault(cfg)
	if err != nil {
		t.Fatalf("NewVault(new): %v", err)
	}
	if _, err := relabeled.Decrypt(ct, keyID, testBinding); !errors.Is(err, ErrUnknownKeyID) {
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
	ct, _, err := sealer.Encrypt("hunter2", testBinding)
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
	got, err := opener.Decrypt(mod, "new0", testBinding)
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
	ct, keyID, err := a.Encrypt("hunter2", testBinding)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	got, err := b.Decrypt(ct, keyID, testBinding)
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
		ct, _, err := v.Encrypt("same-password", testBinding)
		if err != nil {
			t.Fatalf("Encrypt #%d: %v", i, err)
		}
		_, _, _, nonce, _, err := splitEnvelope(ct)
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
	ct, keyID, err := old.Encrypt("hunter2", testBinding)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	newCfg := testSessionConfig(t, "new")
	newCfg.RetiredKeys = []config.RetiredKey{{KeyID: "old", EncryptionKey: oldCfg.EncryptionKey}}
	keyring, err := NewVault(newCfg)
	if err != nil {
		t.Fatalf("NewVault(keyring): %v", err)
	}

	got, err := keyring.Decrypt(ct, keyID, testBinding)
	if err != nil {
		t.Fatalf("Decrypt retired: %v", err)
	}
	if got != "hunter2" {
		t.Errorf("Decrypt retired = %q, want hunter2", got)
	}

	sealed, sealedID, err := keyring.Encrypt("hunter2", testBinding)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if sealedID != "new" {
		t.Errorf("Encrypt key id = %q, want new (retired keys are decrypt-only)", sealedID)
	}
	if _, err := keyring.Decrypt(sealed, "old", testBinding); !errors.Is(err, ErrDecrypt) {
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
