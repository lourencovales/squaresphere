package store

import (
	"context"
	"fmt"
)

// Identity is one per-user send-as identity (tickets 17, 18): the display name
// and From address a message is sent as, plus an optional Reply-To. It carries
// no credentials — SMTP still authenticates with the session password — so an
// identity only selects the address a message goes out as.
type Identity struct {
	ID          int64
	UserID      int64
	DisplayName string
	Address     string
	ReplyTo     string
}

// ListIdentities returns userID's identities, oldest first so the settings page
// and the compose From list keep a stable order. A user with no identities gets
// an empty slice and no error.
func (s *Store) ListIdentities(ctx context.Context, userID int64) ([]Identity, error) {
	const query = `
SELECT id, user_id, display_name, address, reply_to
FROM identities WHERE user_id = $1 ORDER BY id`
	rows, err := s.pool.Query(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("list identities for user %d: %w", userID, err)
	}
	defer rows.Close()
	var out []Identity
	for rows.Next() {
		var id Identity
		if err := rows.Scan(&id.ID, &id.UserID, &id.DisplayName, &id.Address, &id.ReplyTo); err != nil {
			return nil, fmt.Errorf("scan identity for user %d: %w", userID, err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list identities for user %d: %w", userID, err)
	}
	return out, nil
}

// SaveIdentity inserts an identity when id.ID is zero and updates the existing
// row otherwise, returning the stored row with its id. An update is scoped to
// id.UserID, so one user cannot rewrite another's identity by guessing an id; a
// missing row wraps pgx.ErrNoRows.
func (s *Store) SaveIdentity(ctx context.Context, id Identity) (Identity, error) {
	if id.ID == 0 {
		const query = `
INSERT INTO identities (user_id, display_name, address, reply_to)
VALUES ($1, $2, $3, $4)
RETURNING id`
		if err := s.pool.QueryRow(ctx, query,
			id.UserID, id.DisplayName, id.Address, id.ReplyTo,
		).Scan(&id.ID); err != nil {
			return Identity{}, fmt.Errorf("insert identity for user %d: %w", id.UserID, err)
		}
		return id, nil
	}

	const query = `
UPDATE identities
SET display_name = $3, address = $4, reply_to = $5, updated_at = now()
WHERE id = $1 AND user_id = $2
RETURNING id`
	if err := s.pool.QueryRow(ctx, query,
		id.ID, id.UserID, id.DisplayName, id.Address, id.ReplyTo,
	).Scan(&id.ID); err != nil {
		return Identity{}, fmt.Errorf("update identity %d for user %d: %w", id.ID, id.UserID, err)
	}
	return id, nil
}

// DeleteIdentity removes userID's identity id. It is scoped to userID so a
// guessed id cannot delete another user's identity, and deleting an already
// absent row is not an error: the row is gone either way.
func (s *Store) DeleteIdentity(ctx context.Context, userID, id int64) error {
	const query = `DELETE FROM identities WHERE id = $1 AND user_id = $2`
	if _, err := s.pool.Exec(ctx, query, id, userID); err != nil {
		return fmt.Errorf("delete identity %d for user %d: %w", id, userID, err)
	}
	return nil
}
