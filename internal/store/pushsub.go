package store

import (
	"context"
	"fmt"

	"git.assilvestrar.club/lourenco/squaresphere/internal/push"
)

// Subscribe stores one Web Push subscription for userID, keyed by the
// endpoint: a browser re-subscribing to the same endpoint renews its keys in
// place, so a stale row cannot hold old encryption keys the push service
// would reject. The conflict update is scoped to rows the same user already
// owns: another account naming the same endpoint is refused with
// push.ErrEndpointTaken rather than taking the row over.
func (s *Store) Subscribe(ctx context.Context, userID int64, sub push.Subscription) error {
	const query = `
INSERT INTO push_subscriptions (user_id, endpoint, p256dh, auth, user_agent)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (endpoint) DO UPDATE SET
	p256dh      = EXCLUDED.p256dh,
	auth        = EXCLUDED.auth,
	user_agent  = EXCLUDED.user_agent,
	last_used   = now()
WHERE push_subscriptions.user_id = EXCLUDED.user_id`
	tag, err := s.pool.Exec(ctx, query,
		userID, sub.Endpoint, sub.P256dh, sub.Auth, sub.UserAgent,
	)
	if err != nil {
		return fmt.Errorf("subscribe push endpoint: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("subscribe push endpoint: %w", push.ErrEndpointTaken)
	}
	return nil
}

// Unsubscribe removes one endpoint for userID. A missing row is not an error:
// unsubscribing twice, or after the sweep pruned the endpoint, is idempotent.
func (s *Store) Unsubscribe(ctx context.Context, userID int64, endpoint string) error {
	if _, err := s.pool.Exec(ctx,
		`DELETE FROM push_subscriptions WHERE user_id = $1 AND endpoint = $2`,
		userID, endpoint); err != nil {
		return fmt.Errorf("unsubscribe push endpoint: %w", err)
	}
	return nil
}

// Subscriptions returns every live subscription for userID.
func (s *Store) Subscriptions(ctx context.Context, userID int64) ([]push.Subscription, error) {
	const query = `
SELECT id, user_id, endpoint, p256dh, auth, user_agent
FROM push_subscriptions WHERE user_id = $1 ORDER BY id`
	rows, err := s.pool.Query(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("list push subscriptions %d: %w", userID, err)
	}
	defer rows.Close()

	var out []push.Subscription
	for rows.Next() {
		var sub push.Subscription
		if err := rows.Scan(&sub.ID, &sub.UserID, &sub.Endpoint, &sub.P256dh, &sub.Auth, &sub.UserAgent); err != nil {
			return nil, fmt.Errorf("scan push subscription: %w", err)
		}
		out = append(out, sub)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate push subscriptions %d: %w", userID, err)
	}
	return out, nil
}

// Users returns the ids of every user with at least one subscription, which
// is the reminder sweep's work list.
func (s *Store) Users(ctx context.Context) ([]int64, error) {
	const query = `SELECT DISTINCT user_id FROM push_subscriptions ORDER BY user_id`
	rows, err := s.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list push users: %w", err)
	}
	defer rows.Close()

	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan push user: %w", err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate push users: %w", err)
	}
	return out, nil
}

// Touch stamps a subscription as last used, so the settings page can show a
// live one. A missing row is not an error: the sweep may have pruned it
// between the send and the stamp.
func (s *Store) Touch(ctx context.Context, id int64) error {
	if _, err := s.pool.Exec(ctx,
		`UPDATE push_subscriptions SET last_used = now() WHERE id = $1`, id); err != nil {
		return fmt.Errorf("touch push subscription %d: %w", id, err)
	}
	return nil
}

// Delete removes one subscription row, the sweep's prune of an endpoint the
// push service reported gone. A missing row is not an error.
func (s *Store) Delete(ctx context.Context, id int64) error {
	if _, err := s.pool.Exec(ctx,
		`DELETE FROM push_subscriptions WHERE id = $1`, id); err != nil {
		return fmt.Errorf("delete push subscription %d: %w", id, err)
	}
	return nil
}

// LatestSessionPerUser returns, for each of userIDs, the most recently seen
// session row — the credentials the background reminder sweep reaches the
// user's CalDAV with. It exists because reminders fire without a request:
// there is no session in the request context to decrypt from. A user with no
// session is absent from the result, and the sweep skips them. The passwords
// it returns are still vault-sealed; the caller decrypts with the same vault
// that sealed them.
func (s *Store) LatestSessionPerUser(ctx context.Context, userIDs []int64) (map[int64]push.SealedSession, error) {
	if len(userIDs) == 0 {
		return map[int64]push.SealedSession{}, nil
	}
	const query = `
SELECT DISTINCT ON (user_id)
	user_id, id, encrypted_password, key_id
FROM sessions
WHERE user_id = ANY($1)
ORDER BY user_id, last_seen DESC, created_at DESC`
	rows, err := s.pool.Query(ctx, query, userIDs)
	if err != nil {
		return nil, fmt.Errorf("latest sessions for push users: %w", err)
	}
	defer rows.Close()

	out := make(map[int64]push.SealedSession, len(userIDs))
	for rows.Next() {
		var (
			userID int64
			row    push.SealedSession
		)
		if err := rows.Scan(&userID, &row.ID, &row.EncryptedPassword, &row.KeyID); err != nil {
			return nil, fmt.Errorf("scan latest session: %w", err)
		}
		out[userID] = row
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate latest sessions: %w", err)
	}
	return out, nil
}

// Compile-time proof the Postgres store satisfies the push seam.
var _ push.Store = (*Store)(nil)
