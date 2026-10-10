// AES-256-GCM password vault for the sessions table (ADR-0003).
//
// Encrypt seals the user's IMAP/SMTP password into sessions.encrypted_password
// and returns the key id to store alongside it in sessions.key_id. Each record
// gets a fresh random nonce, and the ciphertext envelope itself carries the key
// id used to seal it, so a future key rotation can identify and lazily
// re-encrypt old rows without a blind re-encrypt.
//
// The vault never writes the plaintext anywhere: Encrypt returns only the
// sealed bytes, and no error or log path includes the password.
package session

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"

	"git.assilvestrar.club/lourenco/webmail/internal/config"
)

// Envelope layout of an encrypted_password value:
//
//	[0]           version
//	[1]           key id length n (1..keyIDMaxLen)
//	[2:2+n]       key id
//	[2+n:2+n+12]  GCM nonce
//	[2+n+12:]     GCM sealed ciphertext (plaintext + 16-byte tag)
//
// The version/key-id header is authenticated as additional data, so tampering
// with it makes Open fail rather than silently selecting the wrong key.
const (
	vaultVersion byte = 1
	gcmNonceLen       = 12 // AES-GCM standard nonce length
	gcmTagLen         = 16 // AES-GCM authentication tag length
	keyIDMaxLen       = 255
	aes256KeyLen      = 32 // AES-256 key length
)

// ErrUnknownKeyID reports that a ciphertext was sealed under a key id other
// than the vault's configured one, so the configured key cannot open it. It is
// the rotation signal: an old row names a key this process does not hold.
var ErrUnknownKeyID = errors.New("session: ciphertext uses an unknown vault key id")

// ErrDecrypt reports that a ciphertext failed authentication: it was tampered
// with, truncated, or sealed with a different key. Decrypt never returns
// partial or garbage plaintext with this error.
var ErrDecrypt = errors.New("session: password vault decryption failed")

// Vault encrypts and decrypts session passwords with the configured active
// key. Retired keys are held decryption-only, so a rotation that has not yet
// re-encrypted every row still leaves that row readable.
type Vault struct {
	keyID   string
	aead    cipher.AEAD
	retired map[string]cipher.AEAD
}

// NewVault builds a Vault from the session key id and base64 AES-256 key, plus
// any retired decryption-only keys. It rejects an empty or over-long key id, a
// key that is not 32 bytes, and a retired key that duplicates the active or
// another retired key id.
func NewVault(cfg config.Session) (*Vault, error) {
	if err := validateKeyID(cfg.KeyID); err != nil {
		return nil, err
	}
	key, err := cfg.Key()
	if err != nil {
		return nil, err
	}
	aead, err := newAEAD(cfg.KeyID, key)
	if err != nil {
		return nil, err
	}

	retired := make(map[string]cipher.AEAD, len(cfg.RetiredKeys))
	for _, rk := range cfg.RetiredKeys {
		if err := validateKeyID(rk.KeyID); err != nil {
			return nil, fmt.Errorf("session: retired key: %w", err)
		}
		if rk.KeyID == cfg.KeyID {
			return nil, fmt.Errorf("session: retired key id %q duplicates the active key id", rk.KeyID)
		}
		if _, dup := retired[rk.KeyID]; dup {
			return nil, fmt.Errorf("session: retired key id %q is duplicated", rk.KeyID)
		}
		key, err := rk.Key()
		if err != nil {
			return nil, err
		}
		aead, err := newAEAD(rk.KeyID, key)
		if err != nil {
			return nil, err
		}
		retired[rk.KeyID] = aead
	}
	return &Vault{keyID: cfg.KeyID, aead: aead, retired: retired}, nil
}

// validateKeyID rejects an empty or over-long vault key id.
func validateKeyID(keyID string) error {
	if keyID == "" {
		return errors.New("session: vault key id must not be empty")
	}
	if len(keyID) > keyIDMaxLen {
		return fmt.Errorf("session: vault key id is %d bytes, want at most %d", len(keyID), keyIDMaxLen)
	}
	return nil
}

// newAEAD builds the AES-256-GCM cipher for a key id and its 32-byte key.
func newAEAD(keyID string, key []byte) (cipher.AEAD, error) {
	if len(key) != aes256KeyLen {
		return nil, fmt.Errorf("session: vault key for %q is %d bytes, want %d (AES-256)", keyID, len(key), aes256KeyLen)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("session: vault key for %q: %w", keyID, err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("session: vault cipher for %q: %w", keyID, err)
	}
	return aead, nil
}

// KeyID returns the key id the vault seals with, for storing in
// sessions.key_id.
func (v *Vault) KeyID() string { return v.keyID }

// Encrypt seals password under the vault key with a fresh random nonce. The
// returned ciphertext and key id are what belong in the session row's
// encrypted_password and key_id columns; the plaintext is not persisted or
// logged.
func (v *Vault) Encrypt(password string) (ciphertext []byte, keyID string, err error) {
	nonce := make([]byte, gcmNonceLen)
	if _, err := rand.Read(nonce); err != nil {
		return nil, "", fmt.Errorf("session: vault nonce: %w", err)
	}
	header := encodeHeader(v.keyID)
	out := make([]byte, 0, len(header)+gcmNonceLen+len(password)+v.aead.Overhead())
	out = append(out, header...)
	out = append(out, nonce...)
	out = v.aead.Seal(out, nonce, []byte(password), header)
	return out, v.keyID, nil
}

// Decrypt opens a ciphertext produced by Encrypt, given the key id recorded in
// the session row. It opens with the active key or, for a row written before a
// rotation, with the retired key of that id. It fails with ErrUnknownKeyID when
// the key id is neither active nor retired, and with ErrDecrypt when the
// ciphertext is malformed or fails authentication. On any error the returned
// password is empty.
func (v *Vault) Decrypt(ciphertext []byte, keyID string) (string, error) {
	aead, ok := v.cipherFor(keyID)
	if !ok {
		return "", fmt.Errorf("%w: got %q, active %q with %d retired", ErrUnknownKeyID, keyID, v.keyID, len(v.retired))
	}
	header, embedded, nonce, sealed, err := splitEnvelope(ciphertext)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrDecrypt, err)
	}
	if embedded != keyID {
		return "", fmt.Errorf("%w: envelope names key id %q, row has %q", ErrDecrypt, embedded, keyID)
	}
	plain, err := aead.Open(nil, nonce, sealed, header)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrDecrypt, err)
	}
	return string(plain), nil
}

// cipherFor returns the AEAD for keyID: the active key, a retired key, or
// false when the id is unknown.
func (v *Vault) cipherFor(keyID string) (cipher.AEAD, bool) {
	if keyID == v.keyID {
		return v.aead, true
	}
	aead, ok := v.retired[keyID]
	return aead, ok
}

// encodeHeader builds the version + length-prefixed key id used as the envelope
// header and as GCM additional data.
func encodeHeader(keyID string) []byte {
	header := make([]byte, 2+len(keyID))
	header[0] = vaultVersion
	header[1] = byte(len(keyID))
	copy(header[2:], keyID)
	return header
}

// splitEnvelope parses a ciphertext produced by Encrypt into its header, key
// id, nonce, and sealed bytes. It reports a malformed envelope as an error so
// Decrypt fails cleanly instead of slicing out of range.
func splitEnvelope(ciphertext []byte) (header []byte, keyID string, nonce, sealed []byte, err error) {
	if len(ciphertext) < 2 {
		return nil, "", nil, nil, fmt.Errorf("ciphertext of %d bytes is too short", len(ciphertext))
	}
	if ciphertext[0] != vaultVersion {
		return nil, "", nil, nil, fmt.Errorf("unsupported vault version %d", ciphertext[0])
	}
	n := int(ciphertext[1])
	if n == 0 {
		return nil, "", nil, nil, errors.New("ciphertext has an empty key id")
	}
	if len(ciphertext) < 2+n+gcmNonceLen+gcmTagLen {
		return nil, "", nil, nil, fmt.Errorf("ciphertext of %d bytes is too short", len(ciphertext))
	}
	header = ciphertext[:2+n]
	return header, string(ciphertext[2 : 2+n]), ciphertext[2+n : 2+n+gcmNonceLen], ciphertext[2+n+gcmNonceLen:], nil
}
