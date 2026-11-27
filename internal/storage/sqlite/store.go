package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"git.assilvestrar.club/lourenco/webmail/internal/store"
)

// Store is the SQLite implementation of the user, rate-limit, settings, and
// identity repositories. It satisfies storage.UserStore, storage.FailureStore,
// storage.SettingsStore, storage.CalendarPrefStore, and storage.IdentityStore.
type Store struct {
	db *sql.DB
}

// NewStore returns a Store backed by db. The caller owns db.
func NewStore(db *DB) *Store { return &Store{db: db.sql()} }

// EnsureUser returns the id of the user named username, inserting the row on
// first login. The username column is UNIQUE and the single upsert settles a
// concurrent-login race, exactly as the Postgres repository does.
func (s *Store) EnsureUser(ctx context.Context, username string) (int64, error) {
	const query = `
INSERT INTO users (username) VALUES (?)
ON CONFLICT (username) DO UPDATE SET username = excluded.username
RETURNING id`
	var id int64
	if err := s.db.QueryRowContext(ctx, query, username).Scan(&id); err != nil {
		return 0, fmt.Errorf("ensure user %q: %w", username, err)
	}
	return id, nil
}

// GetUser loads the user with id. An unknown id wraps sql.ErrNoRows.
func (s *Store) GetUser(ctx context.Context, id int64) (store.User, error) {
	const query = `SELECT id, username FROM users WHERE id = ?`
	var u store.User
	if err := s.db.QueryRowContext(ctx, query, id).Scan(&u.ID, &u.Username); err != nil {
		return store.User{}, fmt.Errorf("get user %d: %w", id, err)
	}
	return u, nil
}

// IncrementFailure atomically increments the fixed-window failure counter for
// key in the window beginning at windowStart and returns the new count. The
// (key, window_start) primary key and the single upsert make concurrent
// failures accumulate without a lost update.
func (s *Store) IncrementFailure(ctx context.Context, key string, windowStart time.Time) (int, error) {
	const query = `
INSERT INTO rate_limit (key, window_start, count) VALUES (?, ?, 1)
ON CONFLICT (key, window_start) DO UPDATE SET count = count + 1
RETURNING count`
	var count int
	if err := s.db.QueryRowContext(ctx, query, key, unixSeconds(windowStart)).Scan(&count); err != nil {
		return 0, fmt.Errorf("increment failure counter %q: %w", key, err)
	}
	return count, nil
}

// ReleaseFailure undoes one reserved failure slot for key in the window
// beginning at windowStart. A reservation is released when the attempt never
// reached the mail server (an unreachable server), so an outage neither counts
// toward a lockout nor locks a client out. The whole release is a single atomic
// statement: the guarded decrement lets concurrent releases each subtract
// exactly one — a delete-then-decrement pair could read the same count twice and
// lose a release — never takes the counter below zero, and is a no-op when the
// window has no row. Releasing the last reservation leaves the row at zero,
// which FailureCount still reports as zero.
func (s *Store) ReleaseFailure(ctx context.Context, key string, windowStart time.Time) error {
	const query = `UPDATE rate_limit SET count = count - 1 WHERE key = ? AND window_start = ? AND count > 0`
	if _, err := s.db.ExecContext(ctx, query, key, unixSeconds(windowStart)); err != nil {
		return fmt.Errorf("release failure counter %q: %w", key, err)
	}
	return nil
}

// FailureCount returns the failures recorded for key in the window beginning at
// windowStart, or zero when that window has no row.
func (s *Store) FailureCount(ctx context.Context, key string, windowStart time.Time) (int, error) {
	const query = `SELECT count FROM rate_limit WHERE key = ? AND window_start = ?`
	var count int
	err := s.db.QueryRowContext(ctx, query, key, unixSeconds(windowStart)).Scan(&count)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read failure counter %q: %w", key, err)
	}
	return count, nil
}

// ClearFailures removes every failure window recorded for key.
func (s *Store) ClearFailures(ctx context.Context, key string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM rate_limit WHERE key = ?`, key); err != nil {
		return fmt.Errorf("clear failure counter %q: %w", key, err)
	}
	return nil
}

// PurgeStaleFailures deletes up to limit rate_limit rows whose window began
// before cutoff and returns the number deleted. It walks the window_start index
// under a LIMIT, so each call touches at most limit rows.
func (s *Store) PurgeStaleFailures(ctx context.Context, cutoff time.Time, limit int) (int64, error) {
	if limit <= 0 {
		limit = store.DefaultStaleFailureBatch
	}
	const query = `
DELETE FROM rate_limit
WHERE rowid IN (
	SELECT rowid FROM rate_limit
	WHERE window_start < ?
	ORDER BY window_start
	LIMIT ?
)`
	res, err := s.db.ExecContext(ctx, query, unixSeconds(cutoff), limit)
	if err != nil {
		return 0, fmt.Errorf("purge stale failure counters before %s: %w", cutoff.UTC().Format(time.RFC3339), err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("purge stale failure counters before %s: %w", cutoff.UTC().Format(time.RFC3339), err)
	}
	return n, nil
}

// GetUserSettings loads userID's preferences. A user with no row gets
// store.DefaultUserSettings rather than sql.ErrNoRows.
func (s *Store) GetUserSettings(ctx context.Context, userID int64) (store.UserSettings, error) {
	const query = `
SELECT user_id, page_size, body_preference, remote_policy, timezone, list_density, dark_mail
FROM user_settings WHERE user_id = ?`
	var st store.UserSettings
	err := s.db.QueryRowContext(ctx, query, userID).Scan(
		&st.UserID, &st.PageSize, &st.BodyPreference, &st.RemotePolicy, &st.Timezone, &st.ListDensity, &st.DarkMail,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return store.DefaultUserSettings(userID), nil
	}
	if err != nil {
		return store.UserSettings{}, fmt.Errorf("get user settings %d: %w", userID, err)
	}
	return st, nil
}

// SaveUserSettings upserts st. The user id is the primary key, so a second save
// replaces the row.
func (s *Store) SaveUserSettings(ctx context.Context, st store.UserSettings) error {
	const query = `
INSERT INTO user_settings (user_id, page_size, body_preference, remote_policy, timezone, list_density, dark_mail, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, unixepoch())
ON CONFLICT (user_id) DO UPDATE SET
    page_size       = excluded.page_size,
    body_preference = excluded.body_preference,
    remote_policy   = excluded.remote_policy,
    timezone        = excluded.timezone,
    list_density    = excluded.list_density,
    dark_mail       = excluded.dark_mail,
    updated_at      = unixepoch()`
	if _, err := s.db.ExecContext(ctx, query,
		st.UserID, st.PageSize, st.BodyPreference, st.RemotePolicy, st.Timezone, st.ListDensity, st.DarkMail,
	); err != nil {
		return fmt.Errorf("save user settings %d: %w", st.UserID, err)
	}
	return nil
}

// GetCalendarPrefs returns userID's calendar display preferences. A user with
// no rows gets an empty slice.
func (s *Store) GetCalendarPrefs(ctx context.Context, userID int64) ([]store.CalendarPref, error) {
	const query = `
SELECT calendar_path, color, visible
FROM calendar_prefs WHERE user_id = ? ORDER BY calendar_path`
	rows, err := s.db.QueryContext(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("get calendar prefs %d: %w", userID, err)
	}
	defer rows.Close()
	var prefs []store.CalendarPref
	for rows.Next() {
		var p store.CalendarPref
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
// removed calendar leaves no row behind. An empty slice clears the preferences.
func (s *Store) SaveCalendarPrefs(ctx context.Context, userID int64, prefs []store.CalendarPref) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("save calendar prefs %d: %w", userID, err)
	}
	defer tx.Rollback() //nolint:errcheck // rollback after commit is a no-op
	if _, err := tx.ExecContext(ctx, `DELETE FROM calendar_prefs WHERE user_id = ?`, userID); err != nil {
		return fmt.Errorf("save calendar prefs %d: %w", userID, err)
	}
	const insert = `
INSERT INTO calendar_prefs (user_id, calendar_path, color, visible, updated_at)
VALUES (?, ?, ?, ?, unixepoch())`
	for _, p := range prefs {
		if _, err := tx.ExecContext(ctx, insert, userID, p.CalendarPath, p.Color, p.Visible); err != nil {
			return fmt.Errorf("save calendar prefs %d: %w", userID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("save calendar prefs %d: %w", userID, err)
	}
	return nil
}

// ListIdentities returns userID's identities, oldest first.
func (s *Store) ListIdentities(ctx context.Context, userID int64) ([]store.Identity, error) {
	const query = `
SELECT id, user_id, display_name, address, reply_to
FROM identities WHERE user_id = ? ORDER BY id`
	rows, err := s.db.QueryContext(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("list identities for user %d: %w", userID, err)
	}
	defer rows.Close()
	var out []store.Identity
	for rows.Next() {
		var id store.Identity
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
// row otherwise, returning the stored row. An update is scoped to id.UserID; a
// missing row wraps sql.ErrNoRows. A duplicate (user_id, address) surfaces the
// SQLite unique-constraint error, which storage.IsUniqueViolation maps.
func (s *Store) SaveIdentity(ctx context.Context, id store.Identity) (store.Identity, error) {
	if id.ID == 0 {
		const query = `
INSERT INTO identities (user_id, display_name, address, reply_to)
VALUES (?, ?, ?, ?)
RETURNING id`
		if err := s.db.QueryRowContext(ctx, query,
			id.UserID, id.DisplayName, id.Address, id.ReplyTo,
		).Scan(&id.ID); err != nil {
			return store.Identity{}, fmt.Errorf("insert identity for user %d: %w", id.UserID, err)
		}
		return id, nil
	}

	const query = `
UPDATE identities
SET display_name = ?, address = ?, reply_to = ?, updated_at = unixepoch()
WHERE id = ? AND user_id = ?
RETURNING id`
	if err := s.db.QueryRowContext(ctx, query,
		id.DisplayName, id.Address, id.ReplyTo, id.ID, id.UserID,
	).Scan(&id.ID); err != nil {
		return store.Identity{}, fmt.Errorf("update identity %d for user %d: %w", id.ID, id.UserID, err)
	}
	return id, nil
}

// DeleteIdentity removes userID's identity id. Deleting an absent row is not an
// error.
func (s *Store) DeleteIdentity(ctx context.Context, userID, id int64) error {
	const query = `DELETE FROM identities WHERE id = ? AND user_id = ?`
	if _, err := s.db.ExecContext(ctx, query, id, userID); err != nil {
		return fmt.Errorf("delete identity %d for user %d: %w", id, userID, err)
	}
	return nil
}
