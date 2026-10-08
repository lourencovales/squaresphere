package server

import (
	"context"
	"net/http"
	"time"

	"git.assilvestrar.club/lourenco/webmail/internal/sanitize"
	"git.assilvestrar.club/lourenco/webmail/internal/session"
	"git.assilvestrar.club/lourenco/webmail/internal/store"
)

// SessionStore is the subset of *session.Repository the server drives. It is a
// seam so handler tests can substitute an in-memory store.
type SessionStore interface {
	Create(ctx context.Context, s session.Session) (session.Session, error)
	Get(ctx context.Context, id string) (session.Session, error)
	Delete(ctx context.Context, id string) error
}

// PasswordVault seals the password stored in a session and opens it again.
type PasswordVault interface {
	Encrypt(password string) (ciphertext []byte, keyID string, err error)
	Decrypt(ciphertext []byte, keyID string) (string, error)
}

// Authenticator verifies a username/password pair against the mail server.
type Authenticator interface {
	Authenticate(ctx context.Context, username, password string) error
}

// UserStore resolves the user a session belongs to.
type UserStore interface {
	EnsureUser(ctx context.Context, username string) (int64, error)
	GetUser(ctx context.Context, id int64) (store.User, error)
}

// FailureCounter records a failed login attempt in the rate-limit table.
type FailureCounter interface {
	IncrementFailure(ctx context.Context, key string, windowStart time.Time) (int, error)
}

// PoolCloser releases a user's per-connection resources when their session
// ends. It is a seam so handler tests need no IMAP server, and so production
// logout can drop the user's connection pool without the server package
// depending on the registry's concrete type.
type PoolCloser interface {
	CloseUser(username string) error
}

// AuthConfig wires the login/logout dependencies into the Server. A zero
// Sessions/Vault/Auth/Users leaves the authentication routes inert.
type AuthConfig struct {
	Sessions   SessionStore
	Vault      PasswordVault
	Auth       Authenticator
	Users      UserStore
	Failures   FailureCounter
	Pools      PoolCloser
	CookieName string
	TTL        time.Duration
	RateWindow time.Duration
}

// defaultRateWindow is the fixed login rate-limit window used when
// AuthConfig.RateWindow is zero.
const defaultRateWindow = 15 * time.Minute

// AuthUser is the authenticated identity the guard loaded from the session:
// the user, the decrypted IMAP/SMTP password, and the session's CSRF token.
// Password is held in memory only and must never be logged.
type AuthUser struct {
	ID        int64
	Username  string
	Password  string
	SessionID string
	CSRFToken string

	// RemotePolicy is the user's remote-image preference. The empty value
	// defers to the server default (ask).
	RemotePolicy sanitize.RemotePolicy

	// PageSize is the user's preferred message-list page size; zero uses the
	// server default.
	PageSize int
	// BodyPreference is "html" to force HTML rendering when a message carries a
	// renderable HTML part; anything else follows ADR-0008's plain preference.
	BodyPreference string
	// Location is the user's timezone for rendering dates; nil means UTC.
	Location *time.Location
}

type authUserKey struct{}

// UserFromContext returns the authenticated user requireAuth attached, if any.
func UserFromContext(ctx context.Context) (*AuthUser, bool) {
	u, ok := ctx.Value(authUserKey{}).(*AuthUser)
	return u, ok
}

// requireAuth loads the session named by the cookie, decrypts the password, and
// continues with the user in the request context. Any failure — no cookie, an
// unknown or expired session, an undecryptable password, or a missing user —
// clears the cookie and redirects to /login, so the browser cannot tell the
// cases apart.
func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, ok := s.loadUser(r)
		if !ok {
			s.clearSessionCookie(w)
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), authUserKey{}, user)))
	})
}

// loadUser resolves the authenticated user from the session cookie, or reports
// false when the request is not authenticated.
func (s *Server) loadUser(r *http.Request) (*AuthUser, bool) {
	c := s.auth
	if c.Sessions == nil || c.Vault == nil || c.Users == nil {
		return nil, false
	}
	cookie, err := r.Cookie(s.cookieName())
	if err != nil || cookie.Value == "" {
		return nil, false
	}
	ctx := r.Context()
	sess, err := c.Sessions.Get(ctx, cookie.Value)
	if err != nil {
		return nil, false
	}
	if !sess.ExpiresAt.After(time.Now()) {
		_ = c.Sessions.Delete(ctx, cookie.Value)
		return nil, false
	}
	password, err := c.Vault.Decrypt(sess.EncryptedPassword, sess.KeyID)
	if err != nil {
		// An unreadable vault record cannot be used; drop it rather than
		// retrying on every request.
		_ = c.Sessions.Delete(ctx, cookie.Value)
		return nil, false
	}
	u, err := c.Users.GetUser(ctx, sess.UserID)
	if err != nil {
		return nil, false
	}
	authUser := &AuthUser{
		ID:        u.ID,
		Username:  u.Username,
		Password:  password,
		SessionID: sess.ID,
		CSRFToken: sess.CSRFToken,
	}
	s.applyUserSettings(ctx, authUser)
	return authUser, true
}
