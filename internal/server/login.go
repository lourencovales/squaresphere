package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"git.assilvestrar.club/lourenco/webmail/internal/auth"
	"git.assilvestrar.club/lourenco/webmail/internal/session"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
)

// CSRF uses two tokens with one shape. On the unauthenticated login form a
// double-submit cookie pairs the hidden field with a cookie the attacker cannot
// read or set; that value guards the login form only. The session CSRF token is
// freshly minted at login and stored in the session row, and is what guards
// authenticated mutations such as logout.
const (
	csrfFormField  = "csrf_token"
	csrfCookieName = "webmail_csrf"
	csrfCookieTTL  = time.Hour
)

// genericLoginError is the only message shown for a rejected LOGIN. It is
// deliberately identical for an unknown account and a wrong password so the
// form cannot be used to enumerate users.
const genericLoginError = "Incorrect email address or password."

// loginPage is the login template's view model.
type loginPage struct {
	CSRFToken string
	Username  string
	Error     string
}

// mailPage is the mailbox view model: the authenticated identity, the CSRF
// token the logout form posts, the folder tree the sidebar renders, and the
// message list for the selected folder.
type mailPage struct {
	Username  string
	CSRFToken string
	Folders   []*FolderNode
	Messages  MessagePage
	// Selected is the folder the list is showing, so the toolbar search form
	// scopes its query to the folder the user is in.
	Selected string
	// Quota is the account's storage quota shown in the folder pane, or the
	// unavailable state when the server does not report one.
	Quota QuotaView
	// Shortcuts documents the keyboard bindings the mail page also exposes
	// inline (ticket 37).
	Shortcuts []shortcut
}

// handleLogin renders the login form.
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	token, err := ensureCSRFCookie(w, r)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "login: issue csrf token",
			"request_id", RequestID(r.Context()), "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if err := s.render.Render(w, r, "login", loginPage{CSRFToken: token}); err != nil {
		s.logger.ErrorContext(r.Context(), "render login page",
			"request_id", RequestID(r.Context()), "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
	}
}

// handleLoginPost validates CSRF, authenticates over IMAP, creates the session,
// and redirects to /mail. A rejected LOGIN shows one generic error and advances
// the rate-limit counter; an unreachable server shows a distinct message, since
// that says nothing about the account.
func (s *Server) handleLoginPost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.loginError(w, r, http.StatusBadRequest, "Invalid request.", "")
		return
	}
	if !s.csrfReady() {
		s.logger.ErrorContext(r.Context(), "login: auth is not configured",
			"request_id", RequestID(r.Context()))
		s.loginError(w, r, http.StatusInternalServerError, "Sign-in is unavailable.", "")
		return
	}
	if !validCSRF(r, csrfCookieValue(r)) {
		s.loginError(w, r, http.StatusForbidden, "Your session expired. Please try again.", "")
		return
	}

	username := strings.TrimSpace(r.PostFormValue("username"))
	password := r.PostFormValue("password")
	if username == "" || password == "" {
		s.loginError(w, r, http.StatusBadRequest, genericLoginError, username)
		return
	}

	if err := s.auth.Auth.Authenticate(r.Context(), username, password); err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) {
			s.recordFailure(r)
			s.loginError(w, r, http.StatusUnauthorized, genericLoginError, username)
			return
		}
		s.logger.ErrorContext(r.Context(), "login: cannot reach mail server",
			"request_id", RequestID(r.Context()), "error", err)
		s.loginError(w, r, http.StatusBadGateway, "Cannot reach the mail server. Please try again.", username)
		return
	}

	sess, err := s.createSession(r, username, password)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "login: create session",
			"request_id", RequestID(r.Context()), "error", err)
		s.loginError(w, r, http.StatusInternalServerError, "Sign-in failed. Please try again.", username)
		return
	}
	s.setSessionCookie(w, sess.ID, sess.ExpiresAt)

	if web.IsHTMX(r) {
		w.Header().Set("HX-Redirect", "/mail")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, "/mail", http.StatusSeeOther)
}

// createSession resolves the user, seals the password, and stores the session
// row. The session id and CSRF token are freshly random per login.
func (s *Server) createSession(r *http.Request, username, password string) (session.Session, error) {
	ctx := r.Context()
	userID, err := s.auth.Users.EnsureUser(ctx, username)
	if err != nil {
		return session.Session{}, err
	}
	ciphertext, keyID, err := s.auth.Vault.Encrypt(password)
	if err != nil {
		return session.Session{}, err
	}
	id, err := randomToken(32)
	if err != nil {
		return session.Session{}, err
	}
	// The session CSRF token is freshly random, not the pre-login double-submit
	// cookie value: a cookie an attacker could fixate on the login request must
	// not become the token that later guards authenticated mutations.
	csrfToken, err := randomToken(32)
	if err != nil {
		return session.Session{}, err
	}
	sess := session.Session{
		ID:                id,
		UserID:            userID,
		EncryptedPassword: ciphertext,
		KeyID:             keyID,
		CSRFToken:         csrfToken,
		UserAgent:         r.UserAgent(),
		ExpiresAt:         time.Now().Add(s.sessionTTL()),
	}
	if ip := clientIP(r); ip != "" {
		if addr, err := netip.ParseAddr(ip); err == nil {
			sess.IP = addr
		}
	}
	return s.auth.Sessions.Create(ctx, sess)
}

// handleMail renders the mailbox page for an authenticated user, with the
// folder tree and the folder named by ?folder= highlighted (INBOX by default).
// Selecting a folder is just another GET /mail, so it rides the same
// auth-guarded route and htmx's HX-Request decides fragment versus full page.
func (s *Server) handleMail(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	current := strings.TrimSpace(r.URL.Query().Get("folder"))
	if current == "" {
		current = defaultFolder
	}
	// folderTree returns the folder actually selected (it falls back to INBOX
	// for an unknown name), so the list and the highlighted tree agree.
	folders, selected := s.folderTree(r.Context(), user, current)
	if err := s.render.Render(w, r, "mail", mailPage{
		Username:  user.Username,
		CSRFToken: user.CSRFToken,
		Folders:   folders,
		Messages:  s.messagePage(r.Context(), user, selected, pageNumber(r)),
		Selected:  selected,
		Quota:     s.quotaView(r.Context(), user),
		Shortcuts: keyboardShortcuts,
	}); err != nil {
		s.logger.ErrorContext(r.Context(), "render mail page",
			"request_id", RequestID(r.Context()), "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
	}
}

// handleLogout validates the session's CSRF token, destroys the session row,
// and clears the cookie. The row is the authority, so a replay of a stolen
// cookie after logout finds nothing.
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if err := r.ParseForm(); err != nil || !validCSRF(r, user.CSRFToken) {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if err := s.auth.Sessions.Delete(r.Context(), user.SessionID); err != nil {
		s.logger.ErrorContext(r.Context(), "logout: delete session",
			"request_id", RequestID(r.Context()), "error", err)
	}
	s.closeUserPool(r, user.Username)
	s.stopUserWatcher(user.Username)
	s.clearSessionCookie(w)

	if web.IsHTMX(r) {
		w.Header().Set("HX-Redirect", "/login")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// closeUserPool releases the departing user's connection pool. A failure is
// logged but does not block the logout: the session row is already gone.
func (s *Server) closeUserPool(r *http.Request, username string) {
	if s.auth.Pools == nil {
		return
	}
	if err := s.auth.Pools.CloseUser(username); err != nil {
		s.logger.ErrorContext(r.Context(), "logout: close user pool",
			"request_id", RequestID(r.Context()), "error", err)
	}
}

// stopUserWatcher stops the departing user's IDLE watcher, ending their update
// bus and releasing the watcher's connection. It is a no-op when no watcher
// lifecycle is wired.
func (s *Server) stopUserWatcher(username string) {
	if s.realtime != nil {
		s.realtime.StopUser(username)
	}
}

// loginError re-renders the login form with an error message and status. It
// re-issues the CSRF cookie so the resubmission is protected too.
func (s *Server) loginError(w http.ResponseWriter, r *http.Request, status int, msg, username string) {
	token, err := ensureCSRFCookie(w, r)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if err := s.render.RenderStatus(w, r, status, "login", loginPage{
		CSRFToken: token,
		Username:  username,
		Error:     msg,
	}); err != nil {
		s.logger.ErrorContext(r.Context(), "render login error",
			"request_id", RequestID(r.Context()), "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
	}
}

// recordFailure advances the fixed-window counter for the client's address. A
// failure to record must not turn a rejected login into a server error.
func (s *Server) recordFailure(r *http.Request) {
	if s.auth.Failures == nil {
		return
	}
	key := "login:ip:" + clientIP(r)
	windowStart := time.Now().Truncate(s.rateWindow())
	if _, err := s.auth.Failures.IncrementFailure(r.Context(), key, windowStart); err != nil {
		s.logger.ErrorContext(r.Context(), "login: record failure",
			"request_id", RequestID(r.Context()), "error", err)
	}
}

// csrfReady reports whether the dependencies a login needs are configured.
func (s *Server) csrfReady() bool {
	c := s.auth
	return c.Sessions != nil && c.Vault != nil && c.Auth != nil && c.Users != nil
}

// sessionTTL returns the configured session lifetime.
func (s *Server) sessionTTL() time.Duration {
	if s.auth.TTL > 0 {
		return s.auth.TTL
	}
	return 24 * time.Hour
}

// rateWindow returns the configured rate-limit window.
func (s *Server) rateWindow() time.Duration {
	if s.auth.RateWindow > 0 {
		return s.auth.RateWindow
	}
	return defaultRateWindow
}

// cookieName returns the session cookie's configured name.
func (s *Server) cookieName() string {
	if s.auth.CookieName != "" {
		return s.auth.CookieName
	}
	return "webmail_session"
}

// setSessionCookie stores the session id. The cookie is HttpOnly (no script
// access), Secure (TLS only), and SameSite=Lax (top-level navigation only), so
// it is not sent on cross-site subrequests.
func (s *Server) setSessionCookie(w http.ResponseWriter, id string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     s.cookieName(),
		Value:    id,
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
		Expires:  expires,
		MaxAge:   int(time.Until(expires).Seconds()),
	})
}

// clearSessionCookie expires the session cookie.
func (s *Server) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     s.cookieName(),
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
		Expires:  time.Unix(1, 0),
	})
}

// ensureCSRFCookie returns the double-submit token, issuing a fresh cookie on
// first sight.
func ensureCSRFCookie(w http.ResponseWriter, r *http.Request) (string, error) {
	if c, err := r.Cookie(csrfCookieName); err == nil && c.Value != "" {
		return c.Value, nil
	}
	token, err := randomToken(32)
	if err != nil {
		return "", err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     csrfCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(csrfCookieTTL.Seconds()),
	})
	return token, nil
}

// csrfCookieValue returns the double-submit cookie's value, or "".
func csrfCookieValue(r *http.Request) string {
	if c, err := r.Cookie(csrfCookieName); err == nil {
		return c.Value
	}
	return ""
}

// validCSRF reports whether the submitted form token matches want in constant
// time. An empty token on either side never validates.
func validCSRF(r *http.Request, want string) bool {
	got := r.PostFormValue(csrfFormField)
	if got == "" || want == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// clientIP returns the request's peer address without its port.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// randomToken returns n random bytes as an unpadded base64url string.
func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
