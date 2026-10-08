package store

import (
	"context"
	"fmt"
)

// User is one row of the users table: the owner that sessions and cached mail
// belong to.
type User struct {
	ID       int64
	Username string
}

// EnsureUser returns the id of the user named username, inserting the row on
// first login. It is safe under concurrent logins for the same account: the
// username column is UNIQUE, and the single upsert settles the race so every
// caller observes one row and a stable id.
func (s *Store) EnsureUser(ctx context.Context, username string) (int64, error) {
	const query = `
INSERT INTO users (username) VALUES ($1)
ON CONFLICT (username) DO UPDATE SET username = EXCLUDED.username
RETURNING id`
	var id int64
	if err := s.pool.QueryRow(ctx, query, username).Scan(&id); err != nil {
		return 0, fmt.Errorf("ensure user %q: %w", username, err)
	}
	return id, nil
}

// GetUser loads the user with id. An unknown id wraps pgx.ErrNoRows.
func (s *Store) GetUser(ctx context.Context, id int64) (User, error) {
	const query = `SELECT id, username FROM users WHERE id = $1`
	var u User
	if err := s.pool.QueryRow(ctx, query, id).Scan(&u.ID, &u.Username); err != nil {
		return User{}, fmt.Errorf("get user %d: %w", id, err)
	}
	return u, nil
}
