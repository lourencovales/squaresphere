package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// UserSettings is one user's UI preferences (ticket 37). The zero-ish defaults
// mirror the application defaults so a user with no settings row behaves like
// one who has never changed anything.
type UserSettings struct {
	UserID         int64
	PageSize       int
	BodyPreference string // "plain" (ADR-0008 default) or "html"
	RemotePolicy   string // "", "ask", "allow", or "never"; "" defers to the server default
	Timezone       string // IANA location name ("Europe/Lisbon"); "" means UTC
}

// DefaultUserSettings returns the preferences a user starts with: a 50-message
// page, plain bodies (ADR-0008), the server-wide remote-image policy, and UTC.
func DefaultUserSettings(userID int64) UserSettings {
	return UserSettings{
		UserID:         userID,
		PageSize:       50,
		BodyPreference: "plain",
	}
}

// GetUserSettings loads userID's preferences. A user with no row gets
// DefaultUserSettings rather than ErrNoRows, so callers never special-case the
// first visit.
func (s *Store) GetUserSettings(ctx context.Context, userID int64) (UserSettings, error) {
	const query = `
SELECT user_id, page_size, body_preference, remote_policy, timezone
FROM user_settings WHERE user_id = $1`
	var st UserSettings
	err := s.pool.QueryRow(ctx, query, userID).Scan(
		&st.UserID, &st.PageSize, &st.BodyPreference, &st.RemotePolicy, &st.Timezone,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return DefaultUserSettings(userID), nil
	}
	if err != nil {
		return UserSettings{}, fmt.Errorf("get user settings %d: %w", userID, err)
	}
	return st, nil
}

// SaveUserSettings upserts st. The primary key is the user id, so a second save
// replaces the row instead of accumulating history.
func (s *Store) SaveUserSettings(ctx context.Context, st UserSettings) error {
	const query = `
INSERT INTO user_settings (user_id, page_size, body_preference, remote_policy, timezone, updated_at)
VALUES ($1, $2, $3, $4, $5, now())
ON CONFLICT (user_id) DO UPDATE SET
    page_size       = EXCLUDED.page_size,
    body_preference = EXCLUDED.body_preference,
    remote_policy   = EXCLUDED.remote_policy,
    timezone        = EXCLUDED.timezone,
    updated_at      = now()`
	if _, err := s.pool.Exec(ctx, query,
		st.UserID, st.PageSize, st.BodyPreference, st.RemotePolicy, st.Timezone,
	); err != nil {
		return fmt.Errorf("save user settings %d: %w", st.UserID, err)
	}
	return nil
}
