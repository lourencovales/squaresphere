package server

import (
	"context"
	"net/http"
	"net/netip"
	"strconv"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/sanitize"
	"git.assilvestrar.club/lourenco/squaresphere/internal/session"
	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
)

// SessionStore is the subset of *session.Repository the server drives. It is a
// seam so handler tests can substitute an in-memory store.
type SessionStore interface {
	Create(ctx context.Context, s session.Session) (session.Session, error)
	Get(ctx context.Context, id string) (session.Session, error)
	Delete(ctx context.Context, id string) error
}

// PasswordVault seals the password stored in a session and opens it again. The
// binding is the session's user id (a stable string form); it is authenticated
// by the vault so an envelope moved to another user's row fails to open, and it
// must not be empty (the vault refuses one with session.ErrEmptyBinding).
type PasswordVault interface {
	Encrypt(password, binding string) (ciphertext []byte, keyID string, err error)
	Decrypt(ciphertext []byte, keyID, binding string) (string, error)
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

// FailureCounter records a login attempt in the rate-limit table and releases
// a reservation that turned out not to be a credential failure. Reserving an
// attempt before authenticating — IncrementFailure both advances the counter
// and returns the count it produced — is what makes the lockout atomic: a
// concurrent burst cannot all read the same pre-increment count and each reach
// the mail server.
type FailureCounter interface {
	IncrementFailure(ctx context.Context, key string, windowStart time.Time) (int, error)
	ReleaseFailure(ctx context.Context, key string, windowStart time.Time) error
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

	// LockoutThreshold is the number of failed logins from one client in a
	// rate-limit window that locks that client out for the rest of the window.
	// Zero uses defaultLockoutThreshold.
	LockoutThreshold int
	// CoarseLockoutThreshold is the number of failed logins from one client
	// address across all usernames in a rate-limit window that locks that
	// address out, so a spray spread over many usernames still hits a ceiling.
	// Zero uses defaultCoarseLockoutThreshold.
	CoarseLockoutThreshold int
	// IdleTTL expires a session that has gone unused for this long, in addition
	// to the absolute TTL. Zero uses defaultIdleTTL.
	IdleTTL time.Duration
	// MaxSessionsPerUser caps concurrent sessions per account, evicting the
	// least recently seen. Zero uses defaultMaxSessionsPerUser.
	MaxSessionsPerUser int
	// TrustedProxies are the reverse-proxy networks whose X-Forwarded-For is
	// trusted when deriving the client IP for rate limiting. Empty means the
	// transport peer address is always used.
	TrustedProxies []netip.Prefix
}

// defaultRateWindow is the fixed login rate-limit window used when
// AuthConfig.RateWindow is zero.
const defaultRateWindow = 15 * time.Minute

// defaultLockoutThreshold is the failed-login count within one rate window that
// triggers a temporary lockout. Because the window is fixed, the lockout is
// bounded: the counter resets when the window rolls over.
const defaultLockoutThreshold = 5

// defaultCoarseLockoutThreshold is the failed-login count from one client
// address, all usernames together, within one rate window that locks the
// address out. It is deliberately an order of magnitude above the keyed
// threshold: a NAT, a carrier gateway or an office egress shares one address
// between legitimate users, each of whom may mistype a password a few times, so
// a dozen users behind one address can plausibly spend a few dozen failures in
// fifteen minutes. Fifty leaves that headroom while still capping a spray, which
// the keyed limiter never sees because it gives each username one or two guesses.
const defaultCoarseLockoutThreshold = 50

// defaultIdleTTL is the inactivity span after which a session expires even
// before its absolute TTL.
const defaultIdleTTL = 12 * time.Hour

// defaultMaxSessionsPerUser is the concurrent-session cap applied after a login
// when AuthConfig.MaxSessionsPerUser is zero.
const defaultMaxSessionsPerUser = 5

// FailureReader reports how many failures have been recorded for key in the
// window beginning at windowStart. It is an optional extension of
// FailureCounter: login reads the previous window through it so a burst across
// a fixed-window boundary cannot spend the threshold twice. A counter that does
// not implement it enforces the lockout on the current window alone.
type FailureReader interface {
	FailureCount(ctx context.Context, key string, windowStart time.Time) (int, error)
}

// FailureResetter clears every failure window recorded for key. It is an
// optional extension of FailureCounter: a successful login clears the client's
// earlier failures so they cannot accumulate toward a lockout.
type FailureResetter interface {
	ClearFailures(ctx context.Context, key string) error
}

// SessionToucher records session activity so idle expiry can be enforced. It is
// an optional extension of SessionStore: a store that does not implement it
// leaves idle expiry unable to observe activity.
type SessionToucher interface {
	Touch(ctx context.Context, id string) error
}

// SessionCapper enforces a per-user concurrent-session cap. It is an optional
// extension of SessionStore: a store that does not implement it runs without a
// concurrent-session cap.
type SessionCapper interface {
	CapSessionsPerUser(ctx context.Context, userID int64, max int, keepID string) (int64, error)
}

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
	// ListDensity is the user's preferred list shape: "auto", "compact", or
	// "comfortable". The empty value means auto, so a request built without the
	// settings store still renders the viewport rule.
	ListDensity string
	// BodyPreference is "html" to force HTML rendering when a message carries a
	// renderable HTML part; anything else follows ADR-0008's plain preference.
	BodyPreference string
	// DarkMail is the reader's dark-mail setting (ticket 18): whether a light
	// message's frame is inverted when the browser reports a dark colour scheme.
	// It is a preference, not a promise — a message that ships its own dark
	// styling is skipped, and the message view's toggle overrides it per view.
	DarkMail bool
	// Theme is the user's chosen interface theme: "light", "dark", or empty to
	// follow the operating system's colour scheme. The layout renders it on the
	// document root so every response carries the choice (ADR-0032).
	Theme string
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
	// Both session stores filter expiry in SQL (session.Repository.Get and the
	// SQLite repository's Get), so an expired row never reaches this point and
	// there is no absolute-TTL check to repeat here.
	now := time.Now()
	// Idle expiry is enforced on top of the absolute TTL: a session left unused
	// for idleTTL dies even before it would otherwise expire.
	if idle := s.idleTTL(); idle > 0 && now.Sub(sess.LastSeen) > idle {
		_ = c.Sessions.Delete(ctx, cookie.Value)
		return nil, false
	}
	password, err := c.Vault.Decrypt(sess.EncryptedPassword, sess.KeyID, strconv.FormatInt(sess.UserID, 10))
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
	s.touchSession(ctx, sess, now)
	s.applyUserSettings(ctx, authUser)
	return authUser, true
}

// sessionTouchInterval is how stale a session's last-seen time is allowed to be
// before a request writes it. Every authenticated request reaches this code, so
// an idle open tab re-arming its update poll would otherwise write
// sessions.last_seen every 25 seconds; deferring the write by a minute costs
// nothing, because the idle window (defaultIdleTTL) is measured in hours and a
// skipped touch cannot extend a session's life.
const sessionTouchInterval = time.Minute

// touchSession advances the session's last-seen time so idle expiry measures
// inactivity rather than absolute age. A session seen inside
// sessionTouchInterval is left alone: its stored last_seen is recent enough for
// the idle window to measure correctly. A store without Touch is a no-op.
func (s *Server) touchSession(ctx context.Context, sess session.Session, now time.Time) {
	toucher, ok := s.auth.Sessions.(SessionToucher)
	if !ok {
		return
	}
	if now.Sub(sess.LastSeen) < sessionTouchInterval {
		return
	}
	if err := toucher.Touch(ctx, sess.ID); err != nil {
		s.logger.ErrorContext(ctx, "auth: touch session", "error", err)
	}
}
