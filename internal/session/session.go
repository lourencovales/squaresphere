// Package session is the Postgres-backed repository for server-side sessions:
// the authenticated user plus the AES-GCM-encrypted password vault described
// in ADR-0003.
//
// Queries are unqualified so they resolve through the connection's
// search_path, which lets tests run against a private schema. The repository
// borrows a pool owned by internal/store; it never closes it.
package session

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// maxUserAgentLen caps the untrusted User-Agent header stored on a session.
// Browsers send at most a few hundred bytes; the cap keeps a hostile client
// from bloating the sessions table.
const maxUserAgentLen = 512

// ErrNotFound reports that a session row does not exist. Get and Touch return
// it; Delete does not, so logging out is idempotent.
var ErrNotFound = errors.New("session not found")

// Session is one server-side session row. The zero IP is stored as SQL NULL.
type Session struct {
	ID                string
	UserID            int64
	EncryptedPassword []byte
	KeyID             string
	CSRFToken         string
	IP                netip.Addr
	UserAgent         string
	CreatedAt         time.Time
	LastSeen          time.Time
	ExpiresAt         time.Time
}

// Repository reads and writes the sessions table.
type Repository struct {
	pool *pgxpool.Pool
}

// New returns a Repository backed by pool.
func New(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

// Create inserts s. CreatedAt and LastSeen are assigned by the database, so
// the returned Session carries the stored values; the other fields are echoed
// from s.
func (r *Repository) Create(ctx context.Context, s Session) (Session, error) {
	const query = `
INSERT INTO sessions (id, user_id, encrypted_password, key_id, csrf_token, ip, user_agent, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING created_at, last_seen`
	s.UserAgent = TruncateUserAgent(s.UserAgent)
	if err := r.pool.QueryRow(ctx, query,
		s.ID, s.UserID, s.EncryptedPassword, s.KeyID, s.CSRFToken, s.IP, s.UserAgent, s.ExpiresAt,
	).Scan(&s.CreatedAt, &s.LastSeen); err != nil {
		return Session{}, fmt.Errorf("create session %q: %w", s.ID, err)
	}
	return s, nil
}

// TruncateUserAgent returns ua shortened to at most maxUserAgentLen bytes. A
// cut is pulled back to a rune boundary so a multi-byte character is not split
// into invalid UTF-8 that Postgres would reject. It is exported so both the
// Postgres and SQLite session repositories cap the untrusted User-Agent header
// identically.
func TruncateUserAgent(ua string) string {
	if len(ua) <= maxUserAgentLen {
		return ua
	}
	ua = ua[:maxUserAgentLen]
	for len(ua) > 0 && !utf8.ValidString(ua) {
		ua = ua[:len(ua)-1]
	}
	return ua
}

// Get loads the unexpired session with the given id. An unknown id, or one
// whose expires_at has passed, returns ErrNotFound. The expiry check is part
// of the query so a request racing PurgeExpired cannot use a dead session.
func (r *Repository) Get(ctx context.Context, id string) (Session, error) {
	const query = `
SELECT id, user_id, encrypted_password, key_id, csrf_token, ip, user_agent, created_at, last_seen, expires_at
FROM sessions WHERE id = $1 AND expires_at > now()`
	var s Session
	err := r.pool.QueryRow(ctx, query, id).Scan(
		&s.ID, &s.UserID, &s.EncryptedPassword, &s.KeyID, &s.CSRFToken,
		&s.IP, &s.UserAgent, &s.CreatedAt, &s.LastSeen, &s.ExpiresAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrNotFound
	}
	if err != nil {
		return Session{}, fmt.Errorf("get session %q: %w", id, err)
	}
	return s, nil
}

// Touch marks the session as just seen. An unknown id returns ErrNotFound.
func (r *Repository) Touch(ctx context.Context, id string) error {
	tag, err := r.pool.Exec(ctx, `UPDATE sessions SET last_seen = now() WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("touch session %q: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// Delete removes the session with the given id. It is idempotent: a missing
// row is not an error, so logout can run twice safely.
func (r *Repository) Delete(ctx context.Context, id string) error {
	if _, err := r.pool.Exec(ctx, `DELETE FROM sessions WHERE id = $1`, id); err != nil {
		return fmt.Errorf("delete session %q: %w", id, err)
	}
	return nil
}

// PurgeExpired removes every session that has reached its expiry and returns
// the number deleted.
func (r *Repository) PurgeExpired(ctx context.Context) (int64, error) {
	tag, err := r.pool.Exec(ctx, `DELETE FROM sessions WHERE expires_at <= now()`)
	if err != nil {
		return 0, fmt.Errorf("purge expired sessions: %w", err)
	}
	return tag.RowsAffected(), nil
}

// CapSessionsPerUser keeps at most max sessions for userID, deleting the least
// recently seen first, and returns the number deleted. max must be at least 1:
// a smaller cap would delete the session the caller is holding.
//
// keepID names the session that must survive the cap — the caller just created
// it — and an empty or unknown id keeps nothing in particular. The ordering
// sorts the named row ahead of every other one, so it takes the first slot and
// the remaining max-1 go to the most recently seen others; when it names no row
// the cap still keeps max sessions.
func (r *Repository) CapSessionsPerUser(ctx context.Context, userID int64, max int, keepID string) (int64, error) {
	if max < 1 {
		return 0, fmt.Errorf("cap sessions per user %d: max must be at least 1", userID)
	}
	const query = `
DELETE FROM sessions
WHERE user_id = $1 AND id NOT IN (
	SELECT id FROM sessions
	WHERE user_id = $1
	ORDER BY (id = $2) DESC, last_seen DESC, created_at DESC, id DESC
	LIMIT $3
)`
	tag, err := r.pool.Exec(ctx, query, userID, keepID, max)
	if err != nil {
		return 0, fmt.Errorf("cap sessions for user %d: %w", userID, err)
	}
	return tag.RowsAffected(), nil
}
