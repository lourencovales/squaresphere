package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"net/netip"

	"git.assilvestrar.club/lourenco/squaresphere/internal/session"
)

// SessionRepository is the SQLite implementation of the sessions table,
// including the rotation operations the squaresphere-rotate-key command drives. It
// satisfies storage.SessionStore and session.RotationStore.
//
// Unlike the Postgres repository it inserts last_seen explicitly: SQLite's
// ALTER TABLE cannot give the column a unixepoch() default, so it is DEFAULT 0
// and the application supplies the timestamp (see the ticket-03 note). Touch
// uses unixepoch() where Postgres uses now().
type SessionRepository struct {
	db *sql.DB
}

// NewSessionRepository returns a SessionRepository backed by db. The caller owns
// db.
func NewSessionRepository(db *DB) *SessionRepository { return &SessionRepository{db: db.sql()} }

// Create inserts s. CreatedAt and LastSeen are assigned by the database, so the
// returned Session carries the stored values; the other fields are echoed from
// s.
func (r *SessionRepository) Create(ctx context.Context, s session.Session) (session.Session, error) {
	const query = `
INSERT INTO sessions (id, user_id, encrypted_password, key_id, csrf_token, ip, user_agent, created_at, last_seen, expires_at)
VALUES (?, ?, ?, ?, ?, ?, ?, unixepoch(), unixepoch(), ?)
RETURNING created_at, last_seen`
	s.UserAgent = session.TruncateUserAgent(s.UserAgent)
	var created, seen int64
	if err := r.db.QueryRowContext(ctx, query,
		s.ID, s.UserID, s.EncryptedPassword, s.KeyID, s.CSRFToken, addrValue(s.IP), s.UserAgent, unixSeconds(s.ExpiresAt),
	).Scan(&created, &seen); err != nil {
		return session.Session{}, fmt.Errorf("create session %q: %w", s.ID, err)
	}
	s.CreatedAt = timeFromUnix(created)
	s.LastSeen = timeFromUnix(seen)
	return s, nil
}

// Get loads the unexpired session with the given id. An unknown id, or one
// whose expires_at has passed, returns session.ErrNotFound.
func (r *SessionRepository) Get(ctx context.Context, id string) (session.Session, error) {
	const query = `
SELECT id, user_id, encrypted_password, key_id, csrf_token, ip, user_agent, created_at, last_seen, expires_at
FROM sessions WHERE id = ? AND expires_at > unixepoch()`
	var s session.Session
	var ip sql.NullString
	var created, seen, expires int64
	err := r.db.QueryRowContext(ctx, query, id).Scan(
		&s.ID, &s.UserID, &s.EncryptedPassword, &s.KeyID, &s.CSRFToken,
		&ip, &s.UserAgent, &created, &seen, &expires,
	)
	if err == sql.ErrNoRows {
		return session.Session{}, session.ErrNotFound
	}
	if err != nil {
		return session.Session{}, fmt.Errorf("get session %q: %w", id, err)
	}
	s.IP, err = parseAddr(ip)
	if err != nil {
		return session.Session{}, fmt.Errorf("get session %q: %w", id, err)
	}
	s.CreatedAt = timeFromUnix(created)
	s.LastSeen = timeFromUnix(seen)
	s.ExpiresAt = timeFromUnix(expires)
	return s, nil
}

// Touch marks the session as just seen. An unknown id returns
// session.ErrNotFound.
func (r *SessionRepository) Touch(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, `UPDATE sessions SET last_seen = unixepoch() WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("touch session %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("touch session %q: %w", id, err)
	}
	if n == 0 {
		return session.ErrNotFound
	}
	return nil
}

// Delete removes the session with the given id. It is idempotent.
func (r *SessionRepository) Delete(ctx context.Context, id string) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM sessions WHERE id = ?`, id); err != nil {
		return fmt.Errorf("delete session %q: %w", id, err)
	}
	return nil
}

// PurgeExpired removes every session that has reached its expiry and returns
// the number deleted.
func (r *SessionRepository) PurgeExpired(ctx context.Context) (int64, error) {
	res, err := r.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= unixepoch()`)
	if err != nil {
		return 0, fmt.Errorf("purge expired sessions: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("purge expired sessions: %w", err)
	}
	return n, nil
}

// CapSessionsPerUser keeps at most max sessions for userID, deleting the least
// recently seen first, and returns the number deleted. max must be at least 1.
//
// keepID names the session that must survive the cap — the caller just created
// it — and an empty or unknown id keeps nothing in particular. The ordering
// sorts the named row ahead of every other one, so it takes the first slot and
// the remaining max-1 go to the most recently seen others; when it names no row
// the cap still keeps max sessions. last_seen is whole seconds here, so two
// logins in the same second tie and only this named id keeps the cap from
// evicting the session the login is holding.
func (r *SessionRepository) CapSessionsPerUser(ctx context.Context, userID int64, max int, keepID string) (int64, error) {
	if max < 1 {
		return 0, fmt.Errorf("cap sessions per user %d: max must be at least 1", userID)
	}
	const query = `
DELETE FROM sessions
WHERE user_id = ? AND id NOT IN (
	SELECT id FROM sessions
	WHERE user_id = ?
	ORDER BY (id = ?) DESC, last_seen DESC, created_at DESC, id DESC
	LIMIT ?
)`
	res, err := r.db.ExecContext(ctx, query, userID, userID, keepID, max)
	if err != nil {
		return 0, fmt.Errorf("cap sessions for user %d: %w", userID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("cap sessions for user %d: %w", userID, err)
	}
	return n, nil
}

// RotationRows returns every session vault row, ordered by id for a stable
// rotation pass.
func (r *SessionRepository) RotationRows(ctx context.Context) ([]session.RotationRow, error) {
	const query = `SELECT id, user_id, encrypted_password, key_id FROM sessions ORDER BY id`
	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list session vault rows: %w", err)
	}
	defer rows.Close()

	var out []session.RotationRow
	for rows.Next() {
		var row session.RotationRow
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
func (r *SessionRepository) RewritePassword(ctx context.Context, id string, ciphertext []byte, keyID string) error {
	res, err := r.db.ExecContext(ctx,
		`UPDATE sessions SET encrypted_password = ?, key_id = ? WHERE id = ?`,
		ciphertext, keyID, id)
	if err != nil {
		return fmt.Errorf("rewrite session %q password: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("rewrite session %q password: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("rewrite session %q password: row not found", id)
	}
	return nil
}

// addrValue encodes a session IP as TEXT, or SQL NULL when the zero address is
// stored. SQLite has no inet type, so the text form is what round-trips.
func addrValue(a netip.Addr) any {
	if !a.IsValid() {
		return nil
	}
	return a.String()
}

// parseAddr converts a stored ip column back to a netip.Addr. A NULL column is
// the zero address.
func parseAddr(s sql.NullString) (netip.Addr, error) {
	if !s.Valid || s.String == "" {
		return netip.Addr{}, nil
	}
	addr, err := netip.ParseAddr(s.String)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("parse session ip %q: %w", s.String, err)
	}
	return addr, nil
}

// Compile-time proof the SQLite session repository satisfies the rotation seam.
var _ session.RotationStore = (*SessionRepository)(nil)
