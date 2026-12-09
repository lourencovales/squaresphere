package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/auth"
	"git.assilvestrar.club/lourenco/squaresphere/internal/session"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// CSRF uses two tokens with one shape. On the unauthenticated login form a
// double-submit cookie pairs the hidden field with a cookie the attacker cannot
// read or set; that value guards the login form only. The session CSRF token is
// freshly minted at login and stored in the session row, and is what guards
// authenticated mutations such as logout.
const (
	csrfFormField = "csrf_token"
	// csrfCookieName uses the __Host- prefix so the browser binds the cookie to
	// the exact origin: the prefix is only honoured for a Secure, Path=/,
	// Domain-less cookie, so a sibling subdomain cannot plant or overwrite it.
	csrfCookieName = "__Host-squaresphere_csrf"
	csrfCookieTTL  = time.Hour
)

// hostCookiePrefix binds a cookie to the exact origin. A browser accepts a
// cookie carrying it only when the cookie is Secure, has Path=/ and names no
// Domain, so a sibling subdomain cannot plant or shadow it: cookie tossing
// needs a Domain attribute the prefixed cookie can never carry.
const hostCookiePrefix = "__Host-"

// defaultSessionCookieName is the session cookie's name, before the __Host-
// prefix is added.
const defaultSessionCookieName = "squaresphere_session"

// genericLoginError is the only message shown for a rejected LOGIN. It is
// deliberately identical for an unknown account and a wrong password so the
// form cannot be used to enumerate users.
const genericLoginError = "Incorrect email address or password."

// unsupportedServerError is shown when the mail server answered the LOGIN but
// lacks an extension webmail requires (ADR-0030). It names both extensions so
// an operator reading over a shoulder — or the server's administrator reached
// by the user — knows exactly what to upgrade, and it never echoes server text.
const unsupportedServerError = "This mail server is missing extensions Squaresphere requires (CONDSTORE, UIDPLUS). Upgrade the mail server and try again."

// lockoutError is shown once a client has failed too many times in the current
// window. It names no account, so it cannot be used to enumerate users. The
// wait it quotes is the same number the Retry-After header carries: without it
// the refusal read exactly like a wrong password, so the person kept retrying a
// frozen form instead of waiting out the window.
func lockoutError(retryAfter int) string {
	wait := fmt.Sprintf("%d seconds", retryAfter)
	if retryAfter >= 60 {
		minutes := (retryAfter + 59) / 60
		wait = fmt.Sprintf("%d minutes", minutes)
		if minutes == 1 {
			wait = "1 minute"
		}
	}
	return "Too many failed sign-in attempts. Please wait " + wait + " and try again."
}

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

// mailPage is the mailbox view model: the CSRF token the mailbox's own forms and
// the message view it composes post, the folder tree the sidebar renders, and the
// message list for the selected folder. It carries no identity: who you are is
// the layout header's, drawn from the Shell on every surface (v2.0 ticket 08).
type mailPage struct {
	CSRFToken string
	Folders   []*FolderNode
	Messages  MessagePage
	// FolderName is the selected folder's name, the list header's title. It is
	// the folder the user is reading rather than the product name, so the header
	// answers "where am I" at a glance.
	FolderName string
	// Selected is the folder the list is showing, so the toolbar search form
	// scopes its query to the folder the user is in.
	Selected string
	// Shortcuts documents the keyboard bindings the help dialog renders, from
	// the one list in internal/web.
	Shortcuts []shortcut
	// Pane is the content of #mail-pane when it is not the message list: the
	// mailbox shell also hosts an opened message, so a whole-page message render
	// is the same composition the htmx path produced instead of a bare article.
	// It is trusted markup from this package's templates.
	Pane template.HTML
	// PaneLabel names that content for assistive tech ("Message"), because the
	// pane's own label cannot say "Message list" while it shows a message.
	PaneLabel string
}

// MoveAvailable reports whether the selected folder's server advertises MOVE, so
// the shell can hide the move control and the attention actions together (D11).
// It reads the list model, which probed the capability for this render, so the
// page and its list can never disagree.
func (p mailPage) MoveAvailable() bool { return p.Messages.MoveAvailable }

// handleLogin renders the login form.
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	token, err := ensureCSRFCookie(w, r)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "login: issue csrf token",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
		return
	}
	if err := s.render.Render(w, r, "login", loginPage{CSRFToken: token}); err != nil {
		s.logger.ErrorContext(r.Context(), "render login page",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}

// handleLoginPost validates CSRF, enforces the failed-login lockout,
// authenticates over IMAP, and redirects to /mail. A rejected LOGIN shows one
// generic error and advances the rate-limit counter; a client past the
// threshold sees 429 with Retry-After instead; an unreachable server shows a
// distinct message, since that says nothing about the account; and a server
// that answers but lacks a required IMAP extension (ADR-0030) shows a message
// naming the extensions, with its own audited outcome.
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
	if username == "" || password == "" {
		s.loginError(w, r, http.StatusBadRequest, genericLoginError, username)
		return
	}

	// Reserve a failure slot atomically before touching the mail server. The
	// reservation both advances the counter and yields the count it produced, so a
	// concurrent burst cannot all read the same pre-increment count and each
	// reach the mail server: only the lockout threshold's worth of requests get a
	// count at or below the threshold, and every later one is refused before it
	// authenticates. The previous window is counted too, so a burst straddling a
	// fixed-window boundary cannot spend the threshold twice. The key includes the
	// submitted username (see failureKey), so an attacker inside a trusted proxy
	// network cannot weaponize the limiter by spoofing X-Forwarded-For for a
	// victim's address alone.
	reservation, locked := s.reserveAttempt(r, username)
	if locked {
		wait := s.lockoutWait(reservation)
		s.loginAudit(r, username, "locked_out", "retry_after_seconds", wait)
		w.Header().Set("Retry-After", strconv.Itoa(wait))
		s.loginError(w, r, http.StatusTooManyRequests, lockoutError(wait), "")
		return
	}

	if err := s.auth.Auth.Authenticate(r.Context(), username, password); err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) {
			// The attempt was reserved above, so this failure is already counted.
			s.loginAudit(r, username, "invalid_credentials")
			s.loginError(w, r, http.StatusUnauthorized, genericLoginError, username)
			return
		}
		if errors.Is(err, auth.ErrUnsupportedServer) {
			// The server answered but lacks an IMAP extension the sync ladder and
			// the triage paths are built on (ADR-0030). That says nothing about the
			// credentials, so the reservation is released exactly like the
			// unreachable case — but the message names the requirement instead of
			// pretending the server is down, because an upgrade is the fix.
			s.releaseAttempt(r.Context(), reservation)
			s.loginAudit(r, username, "unsupported_server")
			s.logger.ErrorContext(r.Context(), "login: mail server lacks required IMAP extensions",
				"request_id", RequestID(r.Context()), "error", err)
			s.loginError(w, r, http.StatusBadGateway, unsupportedServerError, username)
			return
		}
		// An unreachable mail server says nothing about the credentials, so the
		// reserved slot is released: an outage neither counts toward a lockout nor
		// locks a user out.
		s.releaseAttempt(r.Context(), reservation)
		s.logger.ErrorContext(r.Context(), "login: cannot reach mail server",
			"request_id", RequestID(r.Context()), "error", err)
		s.loginError(w, r, http.StatusBadGateway, "Cannot reach the mail server. Please try again.", username)
		return
	}

	// A successful login pays back the coarse slot it reserved, clears the client's
	// earlier failures and rotates the session id: any cookie presented at login
	// is destroyed before the new session is minted, so the id that guarded the
	// anonymous form never guards the authenticated session.
	s.refundCoarseAttempt(r.Context(), reservation)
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
	s.loginAudit(r, username, "success")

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
	ciphertext, keyID, err := s.auth.Vault.Encrypt(password, strconv.FormatInt(userID, 10))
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
	s.capUserSessions(ctx, userID, sess.ID)
	return sess, nil
}

// capUserSessions enforces the per-user concurrent-session cap after a new
// session is stored, evicting the least recently seen extras but never the
// session just created. A failure is logged but does not fail the login: the
// new session is already valid.
func (s *Server) capUserSessions(ctx context.Context, userID int64, keepID string) {
	capper, ok := s.auth.Sessions.(SessionCapper)
	if !ok {
		return
	}
	max := s.maxSessionsPerUser()
	if max < 1 {
		return
	}
	if _, err := capper.CapSessionsPerUser(ctx, userID, max, keepID); err != nil {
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
	// The tree and the MOVE capability are each asked for more
	// than once in this render — the shell asks, and the list asks again for the
	// move destinations — so one memo covers the invocation. It is created here
	// and dropped when the handler returns; it is never stored on Server.
	ctx := withRequestMemo(r.Context(), newRequestMemo(user))
	// folderTree returns the folder actually selected (it falls back to INBOX
	// for an unknown name), so the list and the highlighted tree agree.
	shell := s.mailShell(ctx, user, current)
	shell.Messages = s.messagePage(ctx, user, shell.Selected, pageNumber(r), listFilterFromQuery(r.URL.Query()))
	if err := s.render.Render(w, r, "mail", shell); err != nil {
		s.logger.ErrorContext(r.Context(), "render mail page",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}

// mailShell builds what every mailbox page carries inside the layout: the CSRF
// token the mailbox's forms post, the folder tree with folder selected and the
// shortcut list. The list, the search results and an opened message
// differ only in what sits inside #mail-pane, so they share this shell rather
// than each rendering a page of its own.
func (s *Server) mailShell(ctx context.Context, user *AuthUser, folder string) mailPage {
	folders, selected := s.memoFolderTree(ctx, user, folder)
	return mailPage{
		CSRFToken:  user.CSRFToken,
		Folders:    folders,
		FolderName: selected,
		Selected:   selected,
		Shortcuts:  keyboardShortcuts,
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

// loginAudit writes one line per login decision at info, the level this repo
// reserves for a decision or an outcome. It names the submitted username and
// the client address resolved through the trusted-proxy middleware, and nothing
// else about the attempt: no password, no password-derived value, and no
// session id — an audit line that carried a credential or a live token would be
// worse than the silence it replaced.
//
// A rejected login for an account that does not exist logs exactly what a wrong
// password logs ("invalid_credentials"): the mail server rejects both the same
// way, and a distinguishable line would make this log a user-enumeration oracle
// for anyone who can read it. Only the submitted username differs, because it
// is what the client typed.
func (s *Server) loginAudit(r *http.Request, username, outcome string, extra ...any) {
	attrs := []any{
		"outcome", outcome,
		"username", username,
		"client_ip", s.clientIP(r),
		"request_id", RequestID(r.Context()),
	}
	s.logger.InfoContext(r.Context(), "login outcome", append(attrs, extra...)...)
}

// loginError re-renders the login form with an error message and status. It
// re-issues the CSRF cookie so the resubmission is protected too.
func (s *Server) loginError(w http.ResponseWriter, r *http.Request, status int, msg, username string) {
	token, err := ensureCSRFCookie(w, r)
	if err != nil {
		s.renderError(w, r, http.StatusInternalServerError, "")
		return
	}
	if err := s.render.RenderStatus(w, r, status, "login", loginPage{
		CSRFToken: token,
		Username:  username,
		Error:     msg,
	}); err != nil {
		s.logger.ErrorContext(r.Context(), "render login error",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}

// newFailureCounter returns the counter the login limiter runs on: the durable
// store, with the in-process fallback of fallbackFailureCounter behind it. A
// nil store stays nil, which reserveAttempt already reads as "no limiter".
func newFailureCounter(logger *slog.Logger, store FailureCounter) FailureCounter {
	if store == nil {
		return nil
	}
	if _, ok := store.(*fallbackFailureCounter); ok {
		return store
	}
	return &fallbackFailureCounter{store: store, logger: logger, counts: map[string]int{}, degraded: map[string]struct{}{}}
}

// fallbackMaxEntries bounds the in-process fallback's map. It is a memory guard,
// not a limiter: reaching it clears the map, which loses the fallback's counts
// and therefore lets a client start over — the same fail-open this path had
// before the fallback existed. Only a login flood spread over distinct usernames
// during a store outage can reach it; the coarse counter alone is bounded by the
// number of client addresses.
const fallbackMaxEntries = 10_000

// fallbackFailureCounter is the login limiter's counter, and the one piece of
// state a store outage does not take away.
//
// The durable store is the authority: every attempt tries it first, and while it
// answers, the in-process map is empty and unused. When a write fails, the
// attempt is counted here instead of being let through unguarded, so a store
// outage degrades the lockout rather than suspending it — the client that keeps
// failing is still refused after the same number of failures in the same window,
// keyed by the same (folded address, username) and coarse keys.
//
// What the fallback is worth is bounded and stated here rather than implied:
//
//   - It is per process. This deployment is one process (a single systemd unit,
//     `systemd/squaresphere.service`; no replica configuration exists), so during an
//     outage the fallback enforces exactly the budget the durable counter does.
//     Should the app ever run as N replicas, an outage would give N times the
//     budget, because each process counts only the attempts it served.
//   - It resets on restart: nothing about it survives the process.
//   - It cannot refuse a correct password any more than the primary path can.
//     Same keys, same thresholds, same fixed window, same carried previous
//     window (reserveFailureSlot reads the previous window through FailureCount),
//     same release for an unreachable mail server, same success clear. A store
//     error on its own never refuses the first attempt, and a locked-out client
//     is quoted the same wait.
//   - Its counts are never promoted into the store. When the store answers again
//     the map is dropped, not written back: adopting fallback failures would
//     extend a lockout the client cannot see in the authority, and the store's
//     own counters are what the lockout is documented to be. So a client that
//     was locked out during an outage gets a clean slate on recovery — the
//     fallback is a discount on an outage, not a durable sentence.
//
// The transitions are logged once each, not once per request: warn when the
// counter moves to the fallback, info when it comes back. Only IncrementFailure
// probes the store while degraded — one failed round trip per login attempt
// instead of three — and a successful increment is also what marks the store
// recovered. A store that flaps therefore logs one line per flap; that is the
// honest count of transitions, not noise to suppress.
type fallbackFailureCounter struct {
	store  FailureCounter
	logger *slog.Logger

	mu sync.Mutex
	// counts holds the in-process rows, named by fallbackWindowKey.
	counts map[string]int
	// degraded names the counter keys the store last failed for. Degradation is
	// per key, not one flag for the type: a store can fail one row and answer
	// for the next, and a single flag would let another key's successful write
	// throw away the counts this one had already accrued.
	degraded map[string]struct{}
}

// fallbackWindowKey names one in-process counter row: the same key the durable
// store uses, plus the window it was counted in, so the previous-window read and
// a release target exactly what they targeted in the store.
func fallbackWindowKey(key string, windowStart time.Time) string {
	return key + "|" + windowStart.UTC().Format(time.RFC3339Nano)
}

// IncrementFailure counts one attempt in the store, and falls back to the
// in-process counter when the store cannot be written. It never returns an
// error: a failure counter that cannot count is the case this type exists for.
func (f *fallbackFailureCounter) IncrementFailure(ctx context.Context, key string, windowStart time.Time) (int, error) {
	count, err := f.store.IncrementFailure(ctx, key, windowStart)
	if err == nil {
		f.recovered(ctx, key)
		return count, nil
	}
	f.degradedKey(ctx, key, err)
	f.mu.Lock()
	defer f.mu.Unlock()
	wk := fallbackWindowKey(key, windowStart)
	f.counts[wk]++
	count = f.counts[wk]
	if len(f.counts)+len(f.degraded) > fallbackMaxEntries {
		f.counts, f.degraded = map[string]int{}, map[string]struct{}{}
	}
	return count, nil
}

// ReleaseFailure gives back one reserved slot, in the store while it answers and
// in the in-process counter while it does not, so an attempt that never reached
// the mail server neither counts toward a lockout nor locks a client out during
// an outage. A key already in the fallback is not probed: it would pay a failed
// round trip to decrement a count the outage put here, and IncrementFailure —
// one per login attempt — is the probe.
func (f *fallbackFailureCounter) ReleaseFailure(ctx context.Context, key string, windowStart time.Time) error {
	if !f.isDegraded(key) {
		err := f.store.ReleaseFailure(ctx, key, windowStart)
		if err == nil {
			return nil
		}
		f.degradedKey(ctx, key, err)
	}
	f.releaseLocal(key, windowStart)
	return nil
}

// FailureCount reads one counter row, from the store while it answers and from
// the in-process counter while it does not, so the carried previous window is
// not silently dropped during an outage. A store that does not implement
// FailureReader keeps its old behaviour: no previous window.
func (f *fallbackFailureCounter) FailureCount(ctx context.Context, key string, windowStart time.Time) (int, error) {
	if !f.isDegraded(key) {
		if reader, ok := f.store.(FailureReader); ok {
			count, err := reader.FailureCount(ctx, key, windowStart)
			if err == nil {
				return count, nil
			}
			f.degradedKey(ctx, key, err)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.counts[fallbackWindowKey(key, windowStart)], nil
}

// ClearFailures drops a client's history in both counters, so a successful login
// clears whatever it accumulated in either, and takes the key out of the
// fallback, discarding its in-process counts rather than writing them anywhere.
func (f *fallbackFailureCounter) ClearFailures(ctx context.Context, key string) error {
	f.recovered(ctx, key)
	resetter, ok := f.store.(FailureResetter)
	if !ok {
		return nil
	}
	if err := resetter.ClearFailures(ctx, key); err != nil {
		f.degradedKey(ctx, key, err)
	}
	return nil
}

// releaseLocal gives back one in-process reservation, never taking a count below
// zero and leaving nothing behind at zero, the way the store's guarded decrement
// does.
func (f *fallbackFailureCounter) releaseLocal(key string, windowStart time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	wk := fallbackWindowKey(key, windowStart)
	if f.counts[wk] <= 1 {
		delete(f.counts, wk)
		return
	}
	f.counts[wk]--
}

// isDegraded reports whether key is currently counted in the fallback.
func (f *fallbackFailureCounter) isDegraded(key string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.degraded[key]
	return ok
}

// degradedKey records that the store could not serve key and logs the move to
// the fallback once, when the first key lands there.
func (f *fallbackFailureCounter) degradedKey(ctx context.Context, key string, err error) {
	f.mu.Lock()
	first := len(f.degraded) == 0
	f.degraded[key] = struct{}{}
	f.mu.Unlock()
	if first {
		f.logger.WarnContext(ctx, "rate-limit store unavailable, using in-process fallback", "error", err)
	}
}

// recovered records that the store answered for key: the key's in-process counts
// are discarded rather than promoted into the durable store, which would extend
// a lockout nobody can see in the authority. When the last degraded key comes
// back the remaining rows go too, and the recovery is logged once.
func (f *fallbackFailureCounter) recovered(ctx context.Context, key string) {
	f.mu.Lock()
	_, was := f.degraded[key]
	delete(f.degraded, key)
	discarded := f.dropLocked(key)
	allClear := len(f.degraded) == 0
	if allClear && len(f.counts) > 0 {
		discarded += len(f.counts)
		f.counts = map[string]int{}
	}
	f.mu.Unlock()
	if was && allClear {
		f.logger.InfoContext(ctx, "rate-limit store recovered, in-process fallback counts discarded",
			"discarded_windows", discarded)
	}
}

// dropLocked deletes every in-process row belonging to key and reports how many
// there were. The caller holds f.mu.
func (f *fallbackFailureCounter) dropLocked(key string) int {
	prefix := key + "|"
	dropped := 0
	for wk := range f.counts {
		if strings.HasPrefix(wk, prefix) {
			delete(f.counts, wk)
			dropped++
		}
	}
	return dropped
}

// failureReservation is one authentication attempt's reserved slots in the
// failure counters, and the window they were reserved in. An attempt holds up to
// two: the keyed slot (address and username) and the coarse slot (address
// alone). The zero value is "nothing reserved": it is what a server with no
// failure counter yields, and releaseAttempt is a no-op for it.
type failureReservation struct {
	key            string
	coarseKey      string
	windowStart    time.Time
	reserved       bool
	coarseReserved bool
	// refused is the counter whose verdict locked the client, and the threshold
	// it was measured against, so the refusal can quote the wait that clears it.
	refused          failureCounts
	refusedThreshold int
}

// failureCounts is one failure counter's state when an attempt was reserved: the
// failures recorded in the window the reservation landed in, and the failures
// still recorded in the window before it, which the lockout counts too.
type failureCounts struct {
	current  int
	previous int
}

// total is the count the lockout threshold is compared against.
func (c failureCounts) total() int { return c.current + c.previous }

// reserveAttempt atomically reserves one failure slot for the client's address
// and username before the mail server is touched, and reports whether the
// client is now past a lockout threshold. Reserving before authenticating is
// what closes the check-then-act race: IncrementFailure advances the counter and
// returns the count in one statement, so of a concurrent burst only the
// threshold's worth of requests get a count at or below it, and every later one
// is refused without authenticating. The previous window is added in too, so a
// burst straddling the fixed-window boundary cannot spend the threshold twice.
// A reservation for a client that is over a threshold is deliberately left in
// place: it keeps the lock engaged while the client keeps knocking.
//
// Two counters guard the attempt. The keyed one (failureKey) bounds the guesses
// at one address for one username, and is what turns a victim's username into a
// lockout only for the address that is guessing it. The coarse one is keyed on
// the address alone, and is what a spray cannot walk around: guessing one
// password at a time across a hundred usernames never reaches the keyed
// threshold for any of them, so without it the only ceiling on an address's
// guesses would be the spray's patience. An attempt the keyed counter has
// already refused does not spend the coarse budget, so one account's hammering
// cannot exhaust the budget a shared egress needs.
//
// A counter that cannot be written cannot enforce its lockout, so each fails
// open on its own: a store outage does not take the login page down with it, and
// a coarse-counter failure leaves the keyed verdict standing.
func (s *Server) reserveAttempt(r *http.Request, username string) (res failureReservation, locked bool) {
	if s.auth.Failures == nil {
		return failureReservation{}, false
	}
	start := s.now().Truncate(s.rateWindow())
	key := s.failureKey(r, username)
	threshold := s.lockoutThreshold()
	counts, err := s.reserveFailureSlot(r, key, start)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "login: reserve failure slot",
			"request_id", RequestID(r.Context()), "error", err)
		return failureReservation{}, false
	}
	res.key, res.windowStart, res.reserved = key, start, true
	if counts.total() > threshold {
		res.refused, res.refusedThreshold = counts, threshold
		return res, true
	}

	coarseKey := s.coarseFailureKey(r)
	coarseThreshold := s.coarseLockoutThreshold()
	coarse, err := s.reserveFailureSlot(r, coarseKey, start)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "login: reserve coarse failure slot",
			"request_id", RequestID(r.Context()), "error", err)
		return res, false
	}
	res.coarseKey, res.coarseReserved = coarseKey, true
	if coarse.total() > coarseThreshold {
		res.refused, res.refusedThreshold = coarse, coarseThreshold
		return res, true
	}
	return res, false
}

// reserveFailureSlot advances key's counter for the window beginning at start
// and reads the previous window, so a burst across the window boundary cannot
// spend a threshold twice. Both counts are returned separately because the
// lockout's remaining wait depends on which window holds them. An unreadable
// previous window is logged and left out: the current window alone still bounds
// the client.
func (s *Server) reserveFailureSlot(r *http.Request, key string, start time.Time) (failureCounts, error) {
	current, err := s.auth.Failures.IncrementFailure(r.Context(), key, start)
	if err != nil {
		return failureCounts{}, err
	}
	counts := failureCounts{current: current}
	if reader, ok := s.auth.Failures.(FailureReader); ok {
		prev, err := reader.FailureCount(r.Context(), key, start.Add(-s.rateWindow()))
		if err != nil {
			s.logger.ErrorContext(r.Context(), "login: read previous-window failures",
				"request_id", RequestID(r.Context()), "error", err)
		} else {
			counts.previous = prev
		}
	}
	return counts, nil
}

// releaseAttempt undoes the reservations for an attempt that never reached the
// mail server, so an outage neither counts toward a lockout nor locks a client
// out. A release failure is logged and not surfaced: the request has already
// failed for its own reason.
func (s *Server) releaseAttempt(ctx context.Context, res failureReservation) {
	if res.reserved {
		if err := s.auth.Failures.ReleaseFailure(ctx, res.key, res.windowStart); err != nil {
			s.logger.ErrorContext(ctx, "login: release failure slot", "error", err)
		}
	}
	if res.coarseReserved {
		if err := s.auth.Failures.ReleaseFailure(ctx, res.coarseKey, res.windowStart); err != nil {
			s.logger.ErrorContext(ctx, "login: release coarse failure slot", "error", err)
		}
	}
}

// lockoutWait returns the whole seconds after which a retry of the refused key
// can be accepted, at least one, for the lockout response's message and its
// Retry-After header. It is deliberately not the remaining window: the lockout
// adds the previous window's failures to the current one's, so a rollover does
// not always clear it. A retry landing in the next window pays its own slot and
// carries this window's count as the previous one, so it is accepted only while
// that carried count stays below the threshold. Above it the next window refuses
// too and the wait covers one more window; below it the end of the current window
// is the moment the retry succeeds. The count that refused is what decides it, so
// a client whose current window is light is not quoted a wait it does not owe.
func (s *Server) lockoutWait(res failureReservation) int {
	remaining := int(math.Ceil(res.windowStart.Add(s.rateWindow()).Sub(s.now()).Seconds()))
	if res.refused.current >= res.refusedThreshold {
		remaining += int(s.rateWindow() / time.Second)
	}
	return max(remaining, 1)
}

// refundCoarseAttempt gives back the coarse slot a successful login reserved.
// The reservation is spent before the credentials are checked, so without the
// refund every success draws down the budget its whole address shares: the
// fifty-first correct sign-in from one address in a window was refused with 429
// before the password was read, which a shared egress or an automated client
// reaches in minutes. One slot is paid back per success rather than the whole
// budget, so an attacker who owns one valid account still pays an authenticated
// request for every guess the refund frees, and the keyed limiter still caps
// attempts per (address, username). The keyed counter needs no refund: the
// success clears it. A refund that cannot be written is logged and not surfaced —
// the client is signed in either way.
func (s *Server) refundCoarseAttempt(ctx context.Context, res failureReservation) {
	if !res.coarseReserved {
		return
	}
	if err := s.auth.Failures.ReleaseFailure(ctx, res.coarseKey, res.windowStart); err != nil {
		s.logger.ErrorContext(ctx, "login: refund coarse failure slot", "error", err)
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

// coarseFailureKey names the counter an address's failures accumulate in across
// every username it tries. The prefix keeps it out of clearFailures' reach: a
// successful login clears the client's own keyed history but not its address's
// coarse budget, or an attacker holding one valid account could reset the budget
// after every threshold's worth of guesses at other accounts.
func (s *Server) coarseFailureKey(r *http.Request) string {
	return "login:coarse:ip:" + s.clientIP(r)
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

// coarseLockoutThreshold returns the configured per-address lockout threshold.
func (s *Server) coarseLockoutThreshold() int {
	if s.auth.CoarseLockoutThreshold > 0 {
		return s.auth.CoarseLockoutThreshold
	}
	return defaultCoarseLockoutThreshold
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

// cookieName returns the session cookie's name, always origin-bound. The
// __Host- prefix is applied here rather than left to the operator: a configured
// session.cookie_name names the cookie but cannot strip the binding that stops
// a sibling subdomain planting (session donation) or shadowing it.
//
// The prefix is legal only for a Secure, Path=/, Domain-less cookie, which is
// exactly what setSessionCookie writes. It therefore also requires the browser
// to see HTTPS — which the login form already requires, since the CSRF cookie
// carries the same prefix: on plain HTTP the browser drops either cookie and no
// POST /login can pass validCSRF. A deployment behind a terminating proxy is
// unaffected (HTTPS to the browser, plain HTTP to the app).
func (s *Server) cookieName() string {
	name := s.auth.CookieName
	if name == "" {
		name = defaultSessionCookieName
	}
	return hostCookiePrefix + strings.TrimPrefix(name, hostCookiePrefix)
}

// setSessionCookie stores the session id. The cookie is HttpOnly (no script
// access), Secure (TLS only), SameSite=Lax (top-level navigation only), and
// carries the __Host- prefix from cookieName, so it is neither readable by
// script nor settable by another origin.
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
	if !s.peerIsTrustedProxy(r) {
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

// peerIsTrustedProxy reports whether the request's transport peer is inside a
// configured trusted-proxy network, which is what lets a forwarded header be
// honored. With no configured prefixes the answer is always false, so the peer
// address and the request's own TLS state are the only sources.
func (s *Server) peerIsTrustedProxy(r *http.Request) bool {
	if len(s.auth.TrustedProxies) == 0 {
		return false
	}
	return ipInPrefixes(clientIP(r), s.auth.TrustedProxies)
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
