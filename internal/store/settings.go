package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// List densities (ticket 02). Auto keeps the viewport rule the app has always
// had — a compact table above 48rem, two-line cards below it; the explicit
// values fix the shape at every width. These are the only accepted values, and
// the migration's column default is auto.
const (
	ListDensityAuto        = "auto"
	ListDensityCompact     = "compact"
	ListDensityComfortable = "comfortable"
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
	ListDensity    string // "auto", "compact", or "comfortable"
	DarkMail       bool   // invert a light HTML body's frame in a dark colour scheme
}

// DefaultUserSettings returns the preferences a user starts with: a 50-message
// page, plain bodies (ADR-0008), the server-wide remote-image policy, UTC, the
// automatic list density, and dark mail content on (ticket 18) — a dark-mode
// reader who opens a white email is the complaint that feature answers, and the
// message view's per-message toggle is the way out of it.
func DefaultUserSettings(userID int64) UserSettings {
	return UserSettings{
		UserID:         userID,
		PageSize:       50,
		BodyPreference: "plain",
		ListDensity:    ListDensityAuto,
		DarkMail:       true,
	}
}

// GetUserSettings loads userID's preferences. A user with no row gets
// DefaultUserSettings rather than ErrNoRows, so callers never special-case the
// first visit.
func (s *Store) GetUserSettings(ctx context.Context, userID int64) (UserSettings, error) {
	const query = `
SELECT user_id, page_size, body_preference, remote_policy, timezone, list_density, dark_mail
FROM user_settings WHERE user_id = $1`
	var st UserSettings
	err := s.pool.QueryRow(ctx, query, userID).Scan(
		&st.UserID, &st.PageSize, &st.BodyPreference, &st.RemotePolicy, &st.Timezone, &st.ListDensity, &st.DarkMail,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return DefaultUserSettings(userID), nil
	}
	if err != nil {
		return UserSettings{}, fmt.Errorf("get user settings %d: %w", userID, err)
	}
	return st, nil
}

// CalendarPref is one calendar's per-user display preference: the colour the
// agenda draws it in and whether its events show at all. CalendarPath is the
// CalDAV collection path, a calendar's stable identity.
type CalendarPref struct {
	CalendarPath string
	Color        string
	Visible      bool
}

// GetCalendarPrefs returns userID's calendar display preferences. A user with
// no rows gets an empty slice (every calendar visible, palette colour).
func (s *Store) GetCalendarPrefs(ctx context.Context, userID int64) ([]CalendarPref, error) {
	const query = `
SELECT calendar_path, color, visible
FROM calendar_prefs WHERE user_id = $1 ORDER BY calendar_path`
	rows, err := s.pool.Query(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("get calendar prefs %d: %w", userID, err)
	}
	defer rows.Close()
	var prefs []CalendarPref
	for rows.Next() {
		var p CalendarPref
		if err := rows.Scan(&p.CalendarPath, &p.Color, &p.Visible); err != nil {
			return nil, fmt.Errorf("get calendar prefs %d: %w", userID, err)
		}
		prefs = append(prefs, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("get calendar prefs %d: %w", userID, err)
	}
	return prefs, nil
}

// SaveCalendarPrefs replaces every preference row for userID with prefs, so a
// calendar removed from the list leaves no row behind. An empty slice clears
// the user's preferences.
func (s *Store) SaveCalendarPrefs(ctx context.Context, userID int64, prefs []CalendarPref) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("save calendar prefs %d: %w", userID, err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rollback after commit is a no-op
	if _, err := tx.Exec(ctx, `DELETE FROM calendar_prefs WHERE user_id = $1`, userID); err != nil {
		return fmt.Errorf("save calendar prefs %d: %w", userID, err)
	}
	const insert = `
INSERT INTO calendar_prefs (user_id, calendar_path, color, visible, updated_at)
VALUES ($1, $2, $3, $4, now())`
	for _, p := range prefs {
		if _, err := tx.Exec(ctx, insert, userID, p.CalendarPath, p.Color, p.Visible); err != nil {
			return fmt.Errorf("save calendar prefs %d: %w", userID, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("save calendar prefs %d: %w", userID, err)
	}
	return nil
}

// SaveUserSettings upserts st. The primary key is the user id, so a second save
// replaces the row instead of accumulating history.
func (s *Store) SaveUserSettings(ctx context.Context, st UserSettings) error {
	const query = `
INSERT INTO user_settings (user_id, page_size, body_preference, remote_policy, timezone, list_density, dark_mail, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, now())
ON CONFLICT (user_id) DO UPDATE SET
    page_size       = EXCLUDED.page_size,
    body_preference = EXCLUDED.body_preference,
    remote_policy   = EXCLUDED.remote_policy,
    timezone        = EXCLUDED.timezone,
    list_density    = EXCLUDED.list_density,
    dark_mail       = EXCLUDED.dark_mail,
    updated_at      = now()`
	if _, err := s.pool.Exec(ctx, query,
		st.UserID, st.PageSize, st.BodyPreference, st.RemotePolicy, st.Timezone, st.ListDensity, st.DarkMail,
	); err != nil {
		return fmt.Errorf("save user settings %d: %w", st.UserID, err)
	}
	return nil
}
