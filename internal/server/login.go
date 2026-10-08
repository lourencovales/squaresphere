package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strconv"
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

// lockoutError is shown once a client has failed too many times in the current
// window. It names no account, so it cannot be used to enumerate users.
const lockoutError = "Too many failed sign-in attempts. Please wait and try again."

// maxLoginBody caps the login form body. A login form is a few hundred bytes;
// the cap stops a hostile client from streaming an unbounded body at the
// unauthenticated endpoint.
const maxLoginBody int64 = 64 << 10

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

// handleLoginPost validates CSRF, enforces the failed-login lockout,
// authenticates over IMAP, creates the session, and redirects to /mail. A
// rejected LOGIN shows one generic error and advances the rate-limit counter; a
// client past the threshold sees 429 with Retry-After instead; an unreachable
// server shows a distinct message, since that says nothing about the account.
func (s *Server) handleLoginPost(w http.ResponseWriter, r *http.Request) {
	// Cap the body before parsing: the login endpoint is unauthenticated, so an
	// unbounded body is cheap to send and expensive to buffer.
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)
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

	// Enforce the failed-login lockout before touching the mail server, so a
	// locked-out client cannot keep spending IMAP connections. The key includes
	// the submitted username (see failureKey), so an attacker inside a trusted
	// proxy network cannot weaponize the limiter by spoofing X-Forwarded-For for
	// a victim's address alone.
	if retryAfter, locked := s.loginLockedOut(r, username); locked {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
		s.loginError(w, r, http.StatusTooManyRequests, lockoutError, "")
		return
	}

	if username == "" || password == "" {
		s.loginError(w, r, http.StatusBadRequest, genericLoginError, username)
		return
	}

	if err := s.auth.Auth.Authenticate(r.Context(), username, password); err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) {
			s.recordFailure(r, username)
			s.loginError(w, r, http.StatusUnauthorized, genericLoginError, username)
			return
		}
		s.logger.ErrorContext(r.Context(), "login: cannot reach mail server",
			"request_id", RequestID(r.Context()), "error", err)
		s.loginError(w, r, http.StatusBadGateway, "Cannot reach the mail server. Please try again.", username)
		return
	}

	// A successful login clears the client's earlier failures and rotates the
	// session id: any cookie presented at login is destroyed before the new
	// session is minted, so the id that guarded the anonymous form never guards
	// the authenticated session.
	s.clearFailures(r, username)
	s.rotateSession(r)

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
	if ip := s.clientIP(r); ip != "" {
		if addr, err := netip.ParseAddr(ip); err == nil {
			sess.IP = addr
		}
	}
	sess, err = s.auth.Sessions.Create(ctx, sess)
	if err != nil {
		return session.Session{}, err
	}
	s.capUserSessions(ctx, userID)
	return sess, nil
}

// capUserSessions enforces the per-user concurrent-session cap after a new
// session is stored, evicting the least recently seen extras. A failure is
// logged but does not fail the login: the new session is already valid.
func (s *Server) capUserSessions(ctx context.Context, userID int64) {
	capper, ok := s.auth.Sessions.(SessionCapper)
	if !ok {
		return
	}
	max := s.maxSessionsPerUser()
	if max < 1 {
		return
	}
	if _, err := capper.CapSessionsPerUser(ctx, userID, max); err != nil {
		s.logger.ErrorContext(ctx, "login: cap sessions per user", "error", err)
	}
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

// recordFailure advances the fixed-window counter for the client's address and
// username. A failure to record must not turn a rejected login into a server
// error.
func (s *Server) recordFailure(r *http.Request, username string) {
	if s.auth.Failures == nil {
		return
	}
	windowStart := time.Now().Truncate(s.rateWindow())
	if _, err := s.auth.Failures.IncrementFailure(r.Context(), s.failureKey(r, username), windowStart); err != nil {
		s.logger.ErrorContext(r.Context(), "login: record failure",
			"request_id", RequestID(r.Context()), "error", err)
	}
}

// failureKey names the fixed-window counter a client's failures accumulate in.
// It combines the client address with the submitted username, so an attacker
// who can spoof X-Forwarded-For (a host inside a configured trusted-proxy
// network) cannot key the limiter on a victim's address alone: they must also
// know the username being targeted. The username is folded in lower-cased and
// trimmed so case or whitespace cannot split one client's windows.
func (s *Server) failureKey(r *http.Request, username string) string {
	return "login:ip:" + s.clientIP(r) + "|user:" + strings.ToLower(strings.TrimSpace(username))
}

// loginLockedOut reports whether the client has reached the failure threshold
// in the current fixed window, and how many seconds remain in that window. The
// count is keyed by client IP and username, so a locked-out client recovers when
// the window rolls over and a successful login from another client is
// unaffected.
func (s *Server) loginLockedOut(r *http.Request, username string) (retryAfter int, locked bool) {
	reader, ok := s.auth.Failures.(FailureReader)
	if !ok {
		return 0, false
	}
	window := s.rateWindow()
	start := time.Now().Truncate(window)
	count, err := reader.FailureCount(r.Context(), s.failureKey(r, username), start)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "login: read failure counter",
			"request_id", RequestID(r.Context()), "error", err)
		return 0, false
	}
	if count < s.lockoutThreshold() {
		return 0, false
	}
	remaining := int(time.Until(start.Add(window)).Seconds())
	if remaining < 1 {
		remaining = 1
	}
	return remaining, true
}

// clearFailures drops the client's failure history after a successful login, so
// a legitimate user who mistyped a few times is not pushed toward a lockout.
func (s *Server) clearFailures(r *http.Request, username string) {
	resetter, ok := s.auth.Failures.(FailureResetter)
	if !ok {
		return
	}
	if err := resetter.ClearFailures(r.Context(), s.failureKey(r, username)); err != nil {
		s.logger.ErrorContext(r.Context(), "login: clear failure counter",
			"request_id", RequestID(r.Context()), "error", err)
	}
}

// rotateSession destroys any session named by the request cookie before a new
// one is minted. The session id therefore changes at every privilege change
// (anonymous to authenticated), so no pre-login cookie can be fixed on the
// authenticated session.
func (s *Server) rotateSession(r *http.Request) {
	c, err := r.Cookie(s.cookieName())
	if err != nil || c.Value == "" {
		return
	}
	if err := s.auth.Sessions.Delete(r.Context(), c.Value); err != nil {
		s.logger.ErrorContext(r.Context(), "login: rotate session",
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

// lockoutThreshold returns the configured failed-login lockout threshold.
func (s *Server) lockoutThreshold() int {
	if s.auth.LockoutThreshold > 0 {
		return s.auth.LockoutThreshold
	}
	return defaultLockoutThreshold
}

// idleTTL returns the configured idle-session lifetime.
func (s *Server) idleTTL() time.Duration {
	if s.auth.IdleTTL > 0 {
		return s.auth.IdleTTL
	}
	return defaultIdleTTL
}

// maxSessionsPerUser returns the configured concurrent-session cap.
func (s *Server) maxSessionsPerUser() int {
	if s.auth.MaxSessionsPerUser > 0 {
		return s.auth.MaxSessionsPerUser
	}
	return defaultMaxSessionsPerUser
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

// clientIP returns the address login rate limiting keys on. A direct request
// uses the transport peer address. Behind a configured trusted proxy the
// leftmost untrusted address in X-Forwarded-For is used, so per-IP windows stay
// per client instead of accumulating on the proxy. The header is honoured only
// when the immediate peer is itself a trusted proxy, so a client cannot spoof
// its address by sending the header directly.
func (s *Server) clientIP(r *http.Request) string {
	peer := clientIP(r)
	if len(s.auth.TrustedProxies) == 0 || !ipInPrefixes(peer, s.auth.TrustedProxies) {
		return peer
	}
	xff := r.Header.Get("X-Forwarded-For")
	if xff == "" {
		return peer
	}
	parts := strings.Split(xff, ",")
	// Walk right to left, skipping our own trusted hops, and return the first
	// address that is not a trusted proxy: that is the client's own address.
	for i := len(parts) - 1; i >= 0; i-- {
		addr := strings.TrimSpace(parts[i])
		if addr == "" {
			continue
		}
		if !ipInPrefixes(addr, s.auth.TrustedProxies) {
			return addr
		}
	}
	// Every element is a trusted hop; the leftmost is the original client.
	return strings.TrimSpace(parts[0])
}

// ipInPrefixes reports whether ip, a host string without a port, parses and
// falls in one of prefixes.
func ipInPrefixes(ip string, prefixes []netip.Prefix) bool {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	for _, p := range prefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// randomToken returns n random bytes as an unpadded base64url string.
func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
