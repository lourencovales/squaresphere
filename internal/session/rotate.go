// Offline session vault key rotation (ADR-0003, ticket 12).
//
// The password vault records the key id under which each session row was
// sealed, so a key can be rotated without a blind re-encrypt. RotateKey reads
// every row, opens it with the keyring (the active key or a retired one),
// re-seals the plaintext under the active key, and writes the row back. It is
// meant to run offline, against a stopped or quiesced server, and it is
// idempotent: a row already sealed under the active key is skipped, so an
// interrupted run can simply be repeated.
//
// The plaintext never leaves the process: it exists only as the local returned
// by Decrypt and is handed straight back to Encrypt.
package session

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
)

// envelopeVersion reports the envelope version of a sealed value, or 0 when it
// is too short to carry one. Rotation uses it to tell a version-2 row (already
// bound to its user id) from a version-1 row that still needs re-sealing.
func envelopeVersion(ciphertext []byte) byte {
	if len(ciphertext) == 0 {
		return 0
	}
	return ciphertext[0]
}

// RotationStore is the sessions-table persistence rotation needs. The Postgres
// Repository implements it; tests substitute an in-memory fake.
type RotationStore interface {
	// RotationRows returns every session vault row.
	RotationRows(ctx context.Context) ([]RotationRow, error)
	// RewritePassword replaces one row's sealed password and key id.
	RewritePassword(ctx context.Context, id string, ciphertext []byte, keyID string) error
}

// RotationRow is one session vault row as rotation sees it. UserID is the
// binding a re-sealed version-2 envelope authenticates.
type RotationRow struct {
	ID                string
	UserID            int64
	EncryptedPassword []byte
	KeyID             string
}

// RotateKey re-encrypts every session row under keyring's active key id and
// returns the number of rows re-encrypted. Rows already sealed under the active
// key with a version-2 envelope are left untouched; a version-1 row is re-sealed
// as version 2 wherever it lives, so a run migrates old rows as well as moving
// them to the active key. A row that cannot be opened is an error that stops
// the run; rows are rewritten one at a time, so a stopped or failed rotation
// leaves every row readable under either the active key or a retired one.
func RotateKey(ctx context.Context, store RotationStore, keyring *Vault) (int, error) {
	rows, err := store.RotationRows(ctx)
	if err != nil {
		return 0, fmt.Errorf("session: list vault rows: %w", err)
	}
	rotated := 0
	for _, row := range rows {
		if row.KeyID == keyring.KeyID() && envelopeVersion(row.EncryptedPassword) == vaultVersionV2 {
			continue
		}
		binding := strconv.FormatInt(row.UserID, 10)
		password, err := keyring.Decrypt(row.EncryptedPassword, row.KeyID, binding)
		if err != nil {
			return rotated, fmt.Errorf("session: rotate row %q: %w", row.ID, err)
		}
		ciphertext, keyID, err := keyring.Encrypt(password, binding)
		if err != nil {
			return rotated, fmt.Errorf("session: rotate row %q: %w", row.ID, err)
		}
		if err := store.RewritePassword(ctx, row.ID, ciphertext, keyID); err != nil {
			return rotated, fmt.Errorf("session: rotate row %q: %w", row.ID, err)
		}
		rotated++
	}
	return rotated, nil
}

// RotationPlan is what a dry run reports before anything is written: how many
// rows are sealed under each key id, how many a rotation would rewrite, and any
// row the keyring cannot open. The last is the point of the dry run — a real
// rotation stops at the first unreadable row, so an operator should learn that
// beforehand rather than part-way through.
type RotationPlan struct {
	// ActiveKeyID is the key a rotation would seal rows under.
	ActiveKeyID string
	// Rows is every vault row the store holds.
	Rows int
	// PerKey counts rows by the key id that sealed them.
	PerKey map[string]int
	// Bound counts rows already sealed as a version-2 envelope under the active
	// key: exactly the rows a rotation leaves untouched. A version-1 row is not
	// bound yet even under the active key, so it counts as planned.
	Bound int
	// Unreadable lists row ids the configured keyring cannot open (an unknown
	// key id, or a row that failed authentication).
	Unreadable []string
}

// Planned reports how many rows a real rotation would rewrite: everything not
// already a version-2 envelope under the active key.
func (p RotationPlan) Planned() int {
	return p.Rows - p.Bound
}

// KeyIDs returns the key ids in the plan, sorted, so reporting is stable.
func (p RotationPlan) KeyIDs() []string {
	return slices.Sorted(maps.Keys(p.PerKey))
}

// PlanRotation inspects the vault and writes nothing: it performs the same read
// RotateKey begins with, then stops short of every write. It never decrypts a
// password into a caller-visible value; the plaintext exists only as the local
// returned by Decrypt while checking that the row is openable.
func PlanRotation(ctx context.Context, store RotationStore, keyring *Vault) (RotationPlan, error) {
	rows, err := store.RotationRows(ctx)
	if err != nil {
		return RotationPlan{}, fmt.Errorf("session: list vault rows: %w", err)
	}
	plan := RotationPlan{
		ActiveKeyID: keyring.KeyID(),
		Rows:        len(rows),
		PerKey:      make(map[string]int),
	}
	for _, row := range rows {
		plan.PerKey[row.KeyID]++
		if row.KeyID == keyring.KeyID() && envelopeVersion(row.EncryptedPassword) == vaultVersionV2 {
			plan.Bound++
			continue
		}
		binding := strconv.FormatInt(row.UserID, 10)
		if _, err := keyring.Decrypt(row.EncryptedPassword, row.KeyID, binding); err != nil {
			plan.Unreadable = append(plan.Unreadable, row.ID)
		}
	}
	return plan, nil
}

// RotationRows returns every session vault row, ordered by id for a stable
// rotation pass.
func (r *Repository) RotationRows(ctx context.Context) ([]RotationRow, error) {
	const query = `SELECT id, user_id, encrypted_password, key_id FROM sessions ORDER BY id`
	rows, err := r.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list session vault rows: %w", err)
	}
	defer rows.Close()

	var out []RotationRow
	for rows.Next() {
		var row RotationRow
		if err := rows.Scan(&row.ID, &row.UserID, &row.EncryptedPassword, &row.KeyID); err != nil {
			return nil, fmt.Errorf("scan session vault row: %w", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate session vault rows: %w", err)
	}
	return out, nil
}

// RewritePassword replaces one row's sealed password and key id.
func (r *Repository) RewritePassword(ctx context.Context, id string, ciphertext []byte, keyID string) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE sessions SET encrypted_password = $2, key_id = $3 WHERE id = $1`,
		id, ciphertext, keyID)
	if err != nil {
		return fmt.Errorf("rewrite session %q password: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("rewrite session %q password: row not found", id)
	}
	return nil
}

// RotateKey re-encrypts every session row under keyring's active key. It is the
// Repository entry point for the offline squaresphere-rotate-key command.
func (r *Repository) RotateKey(ctx context.Context, keyring *Vault) (int, error) {
	return RotateKey(ctx, r, keyring)
}
