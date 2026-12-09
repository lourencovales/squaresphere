package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/auth"
	"git.assilvestrar.club/lourenco/squaresphere/internal/session"
	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// fakeSessionStore is an in-memory SessionStore. It also implements
// SessionToucher and SessionCapper so the idle-expiry and concurrent-session
// cap paths are exercised.
type fakeSessionStore struct {
	mu      sync.Mutex
	rows    map[string]session.Session
	touched []string
	kept    string
}

func newFakeSessionStore() *fakeSessionStore {
	return &fakeSessionStore{rows: map[string]session.Session{}}
}

func (f *fakeSessionStore) Create(_ context.Context, s session.Session) (session.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s.CreatedAt.IsZero() {
		now := time.Now()
		s.CreatedAt, s.LastSeen = now, now
	}
	f.rows[s.ID] = s
	return s, nil
}

// Get mirrors the seam's contract: both real repositories filter absolute
// expiry in the query (`AND expires_at > now()`), so an expired row reads as
// ErrNotFound here too. That keeps requireAuth's removal of its own expiry
// check honest — the check cannot fire against a real store, and a fake that
// returned the row would test a store the app never has.
func (f *fakeSessionStore) Get(_ context.Context, id string) (session.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.rows[id]
	if !ok || !s.ExpiresAt.After(time.Now()) {
		return session.Session{}, session.ErrNotFound
	}
	return s, nil
}

func (f *fakeSessionStore) Delete(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.rows, id)
	return nil
}

func (f *fakeSessionStore) Touch(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.rows[id]
	if !ok {
		return session.ErrNotFound
	}
	s.LastSeen = time.Now()
	f.rows[id] = s
	f.touched = append(f.touched, id)
	return nil
}

func (f *fakeSessionStore) CapSessionsPerUser(_ context.Context, userID int64, max int, keepID string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.kept = keepID
	type row struct {
		id   string
		seen time.Time
	}
	var rows []row
	for id, s := range f.rows {
		if s.UserID == userID {
			rows = append(rows, row{id, s.LastSeen})
		}
	}
	// Same rule as the real stores: the named session takes the first slot and
	// the rest go to the most recently seen others.
	slices.SortFunc(rows, func(a, b row) int {
		if (a.id == keepID) != (b.id == keepID) {
			if a.id == keepID {
				return -1
			}
			return 1
		}
		return b.seen.Compare(a.seen)
	})
	var deleted int64
	for _, r := range rows[min(max, len(rows)):] {
		delete(f.rows, r.id)
		deleted++
	}
	return deleted, nil
}

func (f *fakeSessionStore) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.rows)
}

// keptLast returns the keepID the most recent cap call named.
func (f *fakeSessionStore) keptLast() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.kept
}

func (f *fakeSessionStore) touchCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.touched)
}

// fakeVault reversibly "encrypts" with a recognisable prefix, so tests can tell
// stored ciphertext from plaintext.
type fakeVault struct{}

func (fakeVault) Encrypt(password, _ string) ([]byte, string, error) {
	return append([]byte("enc:"), password...), "test-key", nil
}

func (fakeVault) Decrypt(ciphertext []byte, _, _ string) (string, error) {
	return strings.TrimPrefix(string(ciphertext), "enc:"), nil
}

type fakeAuthenticator struct {
	mu    sync.Mutex
	err   error
	calls int
	// delay holds each Authenticate call open, so a concurrency test can widen
	// the window a check-then-act lockout would race in.
	delay time.Duration
}

func (f *fakeAuthenticator) Authenticate(context.Context, string, string) error {
	f.mu.Lock()
	f.calls++
	err, delay := f.err, f.delay
	f.mu.Unlock()
	if delay > 0 {
		time.Sleep(delay)
	}
	return err
}

// callCount returns how many times authentication was reached. It is safe to
// call while a burst of logins is running.
func (f *fakeAuthenticator) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type fakeUserStore struct{ username string }

func (f *fakeUserStore) EnsureUser(context.Context, string) (int64, error) { return 1, nil }

func (f *fakeUserStore) GetUser(_ context.Context, id int64) (store.User, error) {
	return store.User{ID: id, Username: f.username}, nil
}

type fakeFailureCounter struct {
	mu sync.Mutex
	// errPrefix makes IncrementFailure fail for every key with this prefix, so a
	// test can break one counter (say the coarse one) and leave the other whole.
	errPrefix string
	counts    map[string]int
}

// errFailureStore is the failure a fake counter reports when errPrefix matches.
var errFailureStore = errors.New("failure store unavailable")

func (f *fakeFailureCounter) IncrementFailure(_ context.Context, key string, windowStart time.Time) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.errPrefix != "" && strings.HasPrefix(key, f.errPrefix) {
		return 0, errFailureStore
	}
	if f.counts == nil {
		f.counts = map[string]int{}
	}
	wk := failureWindowKey(key, windowStart)
	f.counts[wk]++
	return f.counts[wk], nil
}

func (f *fakeFailureCounter) ReleaseFailure(_ context.Context, key string, windowStart time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	wk := failureWindowKey(key, windowStart)
	if f.counts[wk] <= 1 {
		delete(f.counts, wk)
		return nil
	}
	f.counts[wk]--
	return nil
}

func (f *fakeFailureCounter) FailureCount(_ context.Context, key string, windowStart time.Time) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.counts[failureWindowKey(key, windowStart)], nil
}

func (f *fakeFailureCounter) ClearFailures(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k := range f.counts {
		if strings.HasPrefix(k, key+"|") {
			delete(f.counts, k)
		}
	}
	return nil
}

// failureWindowKey names a counter row the way the handler derives it: the key
// plus the window start.
func failureWindowKey(key string, windowStart time.Time) string {
	return key + "|" + windowStart.UTC().Format(time.RFC3339Nano)
}

func (f *fakeFailureCounter) countFor(key string, windowStart time.Time) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.counts[failureWindowKey(key, windowStart)]
}

// loginFixture is a Server wired to in-memory doubles plus the fakes the tests
// assert against.
type loginFixture struct {
	srv      *Server
	sessions *fakeSessionStore
	auth     *fakeAuthenticator
	failures *fakeFailureCounter
	users    *fakeUserStore
}

func newLoginFixture(t *testing.T, opts ...func(*AuthConfig)) *loginFixture {
	t.Helper()
	return newLoginFixtureOpts(t, nil, opts...)
}

// newLoginFixtureOpts builds the fixture with an optional logger and AuthConfig
// overrides, so tests can exercise the lockout, idle-expiry, session-cap and
// trusted-proxy knobs.
func newLoginFixtureOpts(t *testing.T, logger *slog.Logger, opts ...func(*AuthConfig)) *loginFixture {
	t.Helper()
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	ren, err := web.New(fstest.MapFS{
		"base.html": {Data: []byte(`{{define "base"}}<!doctype html><main id="main">{{.Pane}}</main>` +
			`<p class="who">{{.Session.User}}</p>{{end}}`)},
		"partials/login.html": {Data: []byte(
			`{{define "login"}}<h1>Sign in to Squaresphere</h1>{{if .Error}}<p id="login-error">{{.Error}}</p>{{end}}` +
				`<input type="hidden" name="csrf_token" value="{{.CSRFToken}}">` +
				`<span class="u">{{.Username}}</span>{{end}}`)},
		"partials/mail.html": {Data: []byte(
			`{{define "mail"}}<h1>Webmail</h1>{{end}}`)},
	})
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	f := &loginFixture{
		sessions: newFakeSessionStore(),
		auth:     &fakeAuthenticator{},
		failures: &fakeFailureCounter{},
		users:    &fakeUserStore{username: "alice@example.org"},
	}
	cfg := AuthConfig{
		Sessions:   f.sessions,
		Vault:      fakeVault{},
		Auth:       f.auth,
		Users:      f.users,
		Failures:   f.failures,
		CookieName: "squaresphere_session",
		TTL:        time.Hour,
		RateWindow: time.Hour,
	}
	for _, o := range opts {
		o(&cfg)
	}
	f.srv = New(logger, ren, nil, WithAuth(cfg))
	return f
}

// csrfToken fetches the login form and returns the double-submit token and the
// cookie carrying it.
func (f *loginFixture) csrfToken(t *testing.T) (string, *http.Cookie) {
	t.Helper()
	rec := httptest.NewRecorder()
	f.srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/login", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /login status = %d, want 200", rec.Code)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == csrfCookieName {
			return c.Value, c
		}
	}
	t.Fatal("GET /login did not set the CSRF cookie")
	return "", nil
}

func (f *loginFixture) post(t *testing.T, path string, form url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	f.srv.Handler().ServeHTTP(rec, req)
	return rec
}

func cookieNamed(t *testing.T, rec *httptest.ResponseRecorder, name string) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("response did not set cookie %q", name)
	return nil
}

func TestLoginGetIssuesCSRFCookie(t *testing.T) {
	f := newLoginFixture(t)
	token, cookie := f.csrfToken(t)
	if token == "" || cookie.Value != token {
		t.Fatalf("csrf token %q, cookie %q", token, cookie.Value)
	}
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("csrf cookie flags = httponly:%v secure:%v samesite:%v, want true/true/Lax",
			cookie.HttpOnly, cookie.Secure, cookie.SameSite)
	}
}

// TestLoginCSRFCookieIsHostBound pins the __Host- prefix that binds the
// double-submit cookie to the exact origin, so a cookie planted by an attacker
// controlling a sibling subdomain can never be read back as the login token.
// The prefix only matches a cookie that is Secure, Path=/, and has no Domain.
func TestLoginCSRFCookieIsHostBound(t *testing.T) {
	if !strings.HasPrefix(csrfCookieName, "__Host-") {
		t.Fatalf("csrf cookie name = %q, want a __Host- prefix", csrfCookieName)
	}
	f := newLoginFixture(t)
	_, cookie := f.csrfToken(t)
	if cookie.Name != csrfCookieName || !cookie.Secure || cookie.Path != "/" || cookie.Domain != "" {
		t.Fatalf("csrf cookie = %+v, want name %q, Secure, Path=/, no Domain", cookie, csrfCookieName)
	}
	if cookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("csrf cookie SameSite = %v, want Lax", cookie.SameSite)
	}
}

// TestLoginIgnoresLegacyCSRFCookie proves a request presenting only the old,
// unprefixed cookie name is treated as having no token, so a sibling subdomain
// that can set `squaresphere_csrf` cannot fixate the anonymous login form's CSRF.
func TestLoginIgnoresLegacyCSRFCookie(t *testing.T) {
	f := newLoginFixture(t)
	req := httptest.NewRequest(http.MethodGet, "/login", nil)
	req.AddCookie(&http.Cookie{Name: "squaresphere_csrf", Value: "legacy-fixated"})
	rec := httptest.NewRecorder()
	f.srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /login status = %d, want 200", rec.Code)
	}
	fresh := cookieNamed(t, rec, csrfCookieName)
	if fresh.Value == "" || fresh.Value == "legacy-fixated" {
		t.Fatalf("login reused the legacy cookie: issued %q", fresh.Value)
	}
}

func TestLoginPostRejectsMissingCSRF(t *testing.T) {
	f := newLoginFixture(t)
	rec := f.post(t, "/login", url.Values{"username": {"alice@example.org"}, "password": {"s3cret"}})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if f.sessions.count() != 0 {
		t.Errorf("session was created despite a missing CSRF token")
	}
}

func TestLoginPostBadCredentialsIsGenericAndCountsFailure(t *testing.T) {
	f := newLoginFixture(t)
	f.auth.err = auth.ErrInvalidCredentials
	token, cookie := f.csrfToken(t)

	rec := f.post(t, "/login", url.Values{
		"csrf_token": {token},
		"username":   {"alice@example.org"},
		"password":   {"wrong"},
	}, cookie)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	// One attempt spends two slots: the keyed counter and the address's coarse
	// counter, so a spray across usernames is bounded by the second.
	window := time.Now().Truncate(f.srv.rateWindow())
	if got := f.failures.countFor("login:ip:192.0.2.1|user:alice@example.org", window); got != 1 {
		t.Errorf("keyed failure counter = %d, want 1", got)
	}
	if got := f.failures.countFor("login:coarse:ip:192.0.2.1", window); got != 1 {
		t.Errorf("coarse failure counter = %d, want 1", got)
	}
	if f.sessions.count() != 0 {
		t.Errorf("session was created despite rejected credentials")
	}
	body := rec.Body.String()
	if !strings.Contains(body, genericLoginError) {
		t.Errorf("body = %q, want the generic error %q", body, genericLoginError)
	}
	if strings.Contains(strings.ToLower(body), "password is wrong") || strings.Contains(body, "unknown user") {
		t.Errorf("body leaks account details: %q", body)
	}
}

func TestLoginPostSuccessCreatesSessionAndRedirects(t *testing.T) {
	f := newLoginFixture(t)
	token, cookie := f.csrfToken(t)

	rec := f.post(t, "/login", url.Values{
		"csrf_token": {token},
		"username":   {"alice@example.org"},
		"password":   {"s3cret"},
	}, cookie)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/mail" {
		t.Errorf("Location = %q, want /mail", loc)
	}

	sess := cookieNamed(t, rec, "__Host-squaresphere_session")
	if !sess.HttpOnly || !sess.Secure || sess.SameSite != http.SameSiteLaxMode {
		t.Errorf("session cookie flags = httponly:%v secure:%v samesite:%v, want true/true/Lax",
			sess.HttpOnly, sess.Secure, sess.SameSite)
	}
	if sess.Value == "" || sess.Value == token {
		t.Errorf("session id = %q, want a fresh id", sess.Value)
	}

	stored, err := f.sessions.Get(t.Context(), sess.Value)
	if err != nil {
		t.Fatalf("stored session: %v", err)
	}
	if string(stored.EncryptedPassword) != "enc:s3cret" {
		t.Errorf("stored password = %q, want the sealed value", stored.EncryptedPassword)
	}
	if stored.UserID != 1 {
		t.Errorf("user id = %d, want 1", stored.UserID)
	}
	if stored.CSRFToken == "" {
		t.Error("session CSRF token is empty, want a fresh token")
	}
}

// TestLoginSessionCSRFTokenDiffersFromCookie proves the session's CSRF token is
// minted fresh at login rather than copied from the pre-login double-submit
// cookie, which an attacker could have fixated on the request.
func TestLoginSessionCSRFTokenDiffersFromCookie(t *testing.T) {
	f := newLoginFixture(t)
	token, cookie := f.csrfToken(t)

	rec := f.post(t, "/login", url.Values{
		"csrf_token": {token},
		"username":   {"alice@example.org"},
		"password":   {"s3cret"},
	}, cookie)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", rec.Code)
	}

	sess := cookieNamed(t, rec, "__Host-squaresphere_session")
	stored, err := f.sessions.Get(t.Context(), sess.Value)
	if err != nil {
		t.Fatalf("stored session: %v", err)
	}
	if stored.CSRFToken == token {
		t.Errorf("session CSRF token = the pre-login cookie value %q, want a fresh token", token)
	}
	if stored.CSRFToken == "" {
		t.Error("session CSRF token is empty, want a fresh token")
	}
}

func TestMailRedirectsWhenUnauthenticated(t *testing.T) {
	f := newLoginFixture(t)
	rec := httptest.NewRecorder()
	f.srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/mail", nil))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/login" {
		t.Errorf("Location = %q, want /login", loc)
	}
}

func TestMailRendersForAuthenticatedSession(t *testing.T) {
	f := newLoginFixture(t)
	if _, err := f.sessions.Create(t.Context(), session.Session{
		ID:                "sid-1",
		UserID:            1,
		EncryptedPassword: []byte("enc:s3cret"),
		KeyID:             "test-key",
		CSRFToken:         "csrf-1",
		ExpiresAt:         time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatalf("seed session: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/mail", nil)
	req.AddCookie(&http.Cookie{Name: "__Host-squaresphere_session", Value: "sid-1"})
	rec := httptest.NewRecorder()
	f.srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, "alice@example.org") {
		t.Errorf("mail body missing the user: %q", body)
	}
}

func TestLogoutDestroysSessionAndClearsCookie(t *testing.T) {
	f := newLoginFixture(t)
	if _, err := f.sessions.Create(t.Context(), session.Session{
		ID:                "sid-2",
		UserID:            1,
		EncryptedPassword: []byte("enc:s3cret"),
		KeyID:             "test-key",
		CSRFToken:         "csrf-2",
		ExpiresAt:         time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatalf("seed session: %v", err)
	}

	rec := f.post(t, "/logout",
		url.Values{"csrf_token": {"csrf-2"}},
		&http.Cookie{Name: "__Host-squaresphere_session", Value: "sid-2"},
	)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/login" {
		t.Errorf("Location = %q, want /login", loc)
	}
	if f.sessions.count() != 0 {
		t.Errorf("session row survived logout")
	}
	if c := cookieNamed(t, rec, "__Host-squaresphere_session"); c.Value != "" || c.MaxAge >= 0 {
		t.Errorf("cleared cookie = value %q max-age %d, want empty and expired", c.Value, c.MaxAge)
	}
}

func TestLogoutRejectsMissingCSRF(t *testing.T) {
	f := newLoginFixture(t)
	if _, err := f.sessions.Create(t.Context(), session.Session{
		ID:                "sid-3",
		UserID:            1,
		EncryptedPassword: []byte("enc:s3cret"),
		KeyID:             "test-key",
		CSRFToken:         "csrf-3",
		ExpiresAt:         time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatalf("seed session: %v", err)
	}

	rec := f.post(t, "/logout", url.Values{},
		&http.Cookie{Name: "__Host-squaresphere_session", Value: "sid-3"},
	)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/login" {
		t.Errorf("Location = %q, want /login", loc)
	}
	if f.sessions.count() != 1 {
		t.Errorf("session row was destroyed despite a missing CSRF token")
	}
}

// postHeader is post with extra request headers, used to probe the
// X-Forwarded-For handling.
func (f *loginFixture) postHeader(t *testing.T, path string, form url.Values, header http.Header, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for k, vs := range header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	f.srv.Handler().ServeHTTP(rec, req)
	return rec
}

// seedSession stores a session directly, so a test can pin its expiry and
// last-seen times.
func (f *loginFixture) seedSession(t *testing.T, id string, expires, lastSeen time.Time) {
	t.Helper()
	if _, err := f.sessions.Create(t.Context(), session.Session{
		ID:                id,
		UserID:            1,
		EncryptedPassword: []byte("enc:s3cret"),
		KeyID:             "test-key",
		CSRFToken:         "csrf-" + id,
		CreatedAt:         lastSeen,
		LastSeen:          lastSeen,
		ExpiresAt:         expires,
	}); err != nil {
		t.Fatalf("seed session %q: %v", id, err)
	}
}

func (f *loginFixture) getMail(t *testing.T, id string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/mail", nil)
	if id != "" {
		req.AddCookie(&http.Cookie{Name: "__Host-squaresphere_session", Value: id})
	}
	rec := httptest.NewRecorder()
	f.srv.Handler().ServeHTTP(rec, req)
	return rec
}

// TestLoginLockoutAfterThreshold proves that once the failure count reaches the
// threshold in a window, further attempts are rejected with 429 and a
// Retry-After, without spending an authentication round-trip.
func TestLoginLockoutAfterThreshold(t *testing.T) {
	f := newLoginFixture(t, func(c *AuthConfig) { c.LockoutThreshold = 3 })
	f.auth.err = auth.ErrInvalidCredentials

	for i := range 3 {
		token, cookie := f.csrfToken(t)
		rec := f.post(t, "/login", url.Values{
			"csrf_token": {token},
			"username":   {"alice@example.org"},
			"password":   {"wrong"},
		}, cookie)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("failure %d status = %d, want 401", i+1, rec.Code)
		}
	}

	callsBefore := f.auth.callCount()
	token, cookie := f.csrfToken(t)
	rec := f.post(t, "/login", url.Values{
		"csrf_token": {token},
		"username":   {"alice@example.org"},
		"password":   {"right-password"},
	}, cookie)

	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("locked-out status = %d, want 429", rec.Code)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Error("429 response is missing Retry-After")
	}
	if got := f.auth.callCount(); got != callsBefore {
		t.Errorf("authenticator was called %d extra times while locked out", got-callsBefore)
	}
	if f.sessions.count() != 0 {
		t.Error("a session was created while locked out")
	}
	if strings.Contains(rec.Body.String(), genericLoginError) {
		t.Error("locked-out response shows the credentials error instead of the lockout error")
	}
	// The refusal must tell the person how long the wait is: without it the 429
	// read exactly like a wrong password and the form looked broken.
	body := rec.Body.String()
	if strings.Contains(body, "Please wait and try again") {
		t.Error("the lockout message does not name the wait")
	}
	for _, want := range []string{"Too many failed sign-in attempts", "Please wait", "minutes", "try again"} {
		if !strings.Contains(body, want) {
			t.Errorf("the lockout message does not say how long to wait; missing %q", want)
		}
	}
}

// TestLoginConcurrentBurstRespectsLockoutThreshold proves the lockout is no
// longer check-then-act: a burst of simultaneous logins for one (ip, username)
// key cannot all read the pre-increment count and reach the mail server. The
// reservation is made and counted atomically before Authenticate, so exactly
// the threshold's worth of requests authenticate and every other one is refused
// with 429 first.
func TestLoginConcurrentBurstRespectsLockoutThreshold(t *testing.T) {
	const threshold = 3
	f := newLoginFixture(t, func(c *AuthConfig) { c.LockoutThreshold = threshold })
	f.auth.err = auth.ErrInvalidCredentials
	// Hold each authentication open a moment, so a check-then-act lockout would
	// let the whole burst through before the first failure is recorded.
	f.auth.delay = 5 * time.Millisecond
	token, cookie := f.csrfToken(t)

	const burst = 32
	var (
		wg         sync.WaitGroup
		mu         sync.Mutex
		unauth     int
		lockedOut  int
		unexpected int
	)
	start := make(chan struct{})
	for range burst {
		wg.Go(func() {
			<-start
			req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(url.Values{
				"csrf_token": {token},
				"username":   {"alice@example.org"},
				"password":   {"wrong"},
			}.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.AddCookie(cookie)
			rec := httptest.NewRecorder()
			f.srv.Handler().ServeHTTP(rec, req)
			mu.Lock()
			defer mu.Unlock()
			switch rec.Code {
			case http.StatusUnauthorized:
				unauth++
			case http.StatusTooManyRequests:
				lockedOut++
			default:
				unexpected++
			}
		})
	}
	close(start)
	wg.Wait()

	if got := f.auth.callCount(); got > threshold {
		t.Errorf("IMAP authentication was reached %d times in one burst, want at most the lockout threshold %d", got, threshold)
	}
	if unauth != threshold {
		t.Errorf("credential-rejection responses = %d, want the threshold %d", unauth, threshold)
	}
	if lockedOut != burst-threshold {
		t.Errorf("lockout responses = %d, want %d", lockedOut, burst-threshold)
	}
	if unexpected != 0 {
		t.Errorf("unexpected status codes = %d, want 0", unexpected)
	}
}

// postFrom submits one login attempt as the client at remoteAddr, so a test can
// act from more than one address.
func (f *loginFixture) postFrom(t *testing.T, remoteAddr, username, password string) int {
	t.Helper()
	token, cookie := f.csrfToken(t)
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(url.Values{
		"csrf_token": {token},
		"username":   {username},
		"password":   {password},
	}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.RemoteAddr = remoteAddr
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	f.srv.Handler().ServeHTTP(rec, req)
	return rec.Code
}

// TestLoginCoarseLockoutSpansUsernames is the falsifier for the audit finding
// that the limiter had no ceiling over a spray: the keyed limiter is per
// (client address, username), so guesses spread across many usernames never
// trip any single counter. The coarse counter is keyed on the address alone, so
// a spray from one address is refused after coarseLockoutThreshold attempts even
// though no single username ever reaches the keyed threshold.
func TestLoginCoarseLockoutSpansUsernames(t *testing.T) {
	const coarse = 3
	f := newLoginFixture(t, func(c *AuthConfig) { c.CoarseLockoutThreshold = coarse })
	f.auth.err = auth.ErrInvalidCredentials

	for i := range coarse {
		if code := f.postFrom(t, "192.0.2.1:1234", fmt.Sprintf("spray%d@example.org", i), "wrong"); code != http.StatusUnauthorized {
			t.Fatalf("spray attempt %d status = %d, want 401: no single username is over the keyed threshold yet", i+1, code)
		}
	}
	if got := f.failures.countFor("login:ip:192.0.2.1|user:spray0@example.org", time.Now().Truncate(f.srv.rateWindow())); got != 1 {
		t.Fatalf("keyed count for one sprayed username = %d, want 1", got)
	}
	if code := f.postFrom(t, "192.0.2.1:1234", "spray-late@example.org", "wrong"); code != http.StatusTooManyRequests {
		t.Fatalf("spray attempt after the coarse cap = %d, want 429: the address's spread of guesses has no ceiling", code)
	}
}

// TestLoginCoarseLockoutNotSpentBySuccessfulLogins is the falsifier for the
// defect that answered a correct password with 429: the coarse slot is reserved
// before the credentials are checked, so a successful login has to give it back.
// Without the refund, the fifty-first correct sign-in from one address in one
// window is refused before the password is read — a lockout an attacker caused
// and the account holder cannot tell from a wrong password. A shared egress or a
// browser harness spends that budget in minutes.
func TestLoginCoarseLockoutNotSpentBySuccessfulLogins(t *testing.T) {
	f := newLoginFixture(t)
	const attempts = defaultCoarseLockoutThreshold + 10
	for i := range attempts {
		if code := f.postFrom(t, "192.0.2.1:1234", "alice@example.org", "s3cret"); code != http.StatusSeeOther {
			t.Fatalf("correct login %d from one address = %d, want 303: a successful sign-in must not spend the address's coarse budget", i+1, code)
		}
	}
	if got := f.failures.countFor("login:coarse:ip:192.0.2.1", time.Now().Truncate(f.srv.rateWindow())); got != 0 {
		t.Errorf("coarse count after %d successful logins = %d, want 0", attempts, got)
	}
}

// TestLoginCoarseLockoutStillCountsFailedAttempts proves the refund did not
// defuse the cap it exists to enforce: failures are still what spends the
// address's budget, so a spray across usernames still hits the ceiling.
func TestLoginCoarseLockoutStillCountsFailedAttempts(t *testing.T) {
	f := newLoginFixture(t)
	f.auth.err = auth.ErrInvalidCredentials

	for i := range defaultCoarseLockoutThreshold {
		if code := f.postFrom(t, "192.0.2.1:1234", fmt.Sprintf("spray%d@example.org", i), "wrong"); code != http.StatusUnauthorized {
			t.Fatalf("spray attempt %d status = %d, want 401", i+1, code)
		}
	}
	if code := f.postFrom(t, "192.0.2.1:1234", "spray-late@example.org", "wrong"); code != http.StatusTooManyRequests {
		t.Errorf("failed attempt %d from one address = %d, want 429", defaultCoarseLockoutThreshold+1, code)
	}
}

// TestLoginCoarseRefundPaysBackOneSlot proves the refund is one slot per
// success rather than a reset: an attacker holding one valid account buys a
// single guess back per authenticated request, so the cap still bounds the
// spray and each reset costs them a real login.
func TestLoginCoarseRefundPaysBackOneSlot(t *testing.T) {
	const coarse = 3
	f := newLoginFixture(t, func(c *AuthConfig) { c.CoarseLockoutThreshold = coarse })
	f.auth.err = auth.ErrInvalidCredentials
	for i := range coarse - 1 {
		if code := f.postFrom(t, "192.0.2.1:1234", fmt.Sprintf("spray%d@example.org", i), "wrong"); code != http.StatusUnauthorized {
			t.Fatalf("spray attempt %d status = %d, want 401", i+1, code)
		}
	}

	// The success is the attempt that fills the budget, so it is allowed and then
	// pays its own slot back.
	f.auth.err = nil
	if code := f.postFrom(t, "192.0.2.1:1234", "alice@example.org", "s3cret"); code != http.StatusSeeOther {
		t.Fatalf("login after the spray = %d, want 303", code)
	}
	window := time.Now().Truncate(f.srv.rateWindow())
	if got := f.failures.countFor("login:coarse:ip:192.0.2.1", window); got != coarse-1 {
		t.Errorf("coarse count after %d failures and one success = %d, want %d", coarse-1, got, coarse-1)
	}

	f.auth.err = auth.ErrInvalidCredentials
	if code := f.postFrom(t, "192.0.2.1:1234", "spray-late@example.org", "wrong"); code != http.StatusUnauthorized {
		t.Fatalf("post-refund attempt status = %d, want 401: the paid-back slot is spendable again", code)
	}
	if code := f.postFrom(t, "192.0.2.1:1234", "spray-later@example.org", "wrong"); code != http.StatusTooManyRequests {
		t.Errorf("attempt past the cap after one refund = %d, want 429", code)
	}
}

// TestLoginCoarseLockoutNotSpentByOneAccountsFailures proves the two limiters do
// not double-charge a single account: once the keyed limiter has locked an
// address out for one username, its refusals are refused before the address's
// coarse budget is touched, so one account's hammering cannot spend the budget
// a whole NAT shares.
func TestLoginCoarseLockoutNotSpentByOneAccountsFailures(t *testing.T) {
	f := newLoginFixture(t)
	f.auth.err = auth.ErrInvalidCredentials

	for range 20 {
		if code := f.postFrom(t, "192.0.2.1:1234", "alice@example.org", "wrong"); code != http.StatusUnauthorized && code != http.StatusTooManyRequests {
			t.Fatalf("status = %d, want 401 or the keyed 429", code)
		}
	}
	window := time.Now().Truncate(f.srv.rateWindow())
	coarseCount := f.failures.countFor("login:coarse:ip:192.0.2.1", window)
	if coarseCount > f.srv.lockoutThreshold() {
		t.Errorf("coarse count after 20 failures for one username = %d, want at most the keyed threshold %d", coarseCount, f.srv.lockoutThreshold())
	}

	// A different account from the same address is untouched by that hammering.
	f.auth.err = nil
	if code := f.postFrom(t, "192.0.2.1:1234", "bob@example.org", "s3cret"); code != http.StatusSeeOther {
		t.Errorf("a second account from the same address after one account's hammering = %d, want 303", code)
	}
}

// TestLoginCoarseLockoutScopedToAddress proves the coarse cap is per address: an
// address that has spent its budget does not lock out a client somewhere else.
func TestLoginCoarseLockoutScopedToAddress(t *testing.T) {
	f := newLoginFixture(t, func(c *AuthConfig) { c.CoarseLockoutThreshold = 2 })
	f.auth.err = auth.ErrInvalidCredentials

	for i := range 2 {
		if code := f.postFrom(t, "192.0.2.1:1234", fmt.Sprintf("spray%d@example.org", i), "wrong"); code != http.StatusUnauthorized {
			t.Fatalf("spray attempt %d status = %d, want 401", i+1, code)
		}
	}
	if code := f.postFrom(t, "192.0.2.1:1234", "spray-late@example.org", "wrong"); code != http.StatusTooManyRequests {
		t.Fatalf("sprayed address status = %d, want 429", code)
	}
	if code := f.postFrom(t, "198.51.100.7:4321", "elsewhere@example.org", "wrong"); code != http.StatusUnauthorized {
		t.Errorf("an unrelated address status = %d, want 401: the coarse cap leaked across addresses", code)
	}
}

// TestLoginCoarseLockoutDegradesToInProcessFallback proves a coarse counter that
// cannot be written still bounds a spray: instead of failing open, the coarse
// failures are counted in the in-process fallback, so the address's budget is
// spent and the spray is refused. The keyed limiter keeps working throughout, on
// the store for its own keys.
func TestLoginCoarseLockoutDegradesToInProcessFallback(t *testing.T) {
	f := newLoginFixture(t, func(c *AuthConfig) { c.CoarseLockoutThreshold = 2 })
	f.failures.errPrefix = "login:coarse:"
	f.auth.err = auth.ErrInvalidCredentials

	for i := range 2 {
		if code := f.postFrom(t, "192.0.2.1:1234", fmt.Sprintf("spray%d@example.org", i), "wrong"); code != http.StatusUnauthorized {
			t.Fatalf("spray attempt %d status = %d, want 401", i+1, code)
		}
	}
	if code := f.postFrom(t, "192.0.2.1:1234", "spray-late@example.org", "wrong"); code != http.StatusTooManyRequests {
		t.Errorf("sprayed address during the coarse counter's outage = %d, want 429 (the fallback must enforce the coarse cap)", code)
	}
	// The keyed counter is unaffected by the coarse counter's outage: it is still
	// written in the store, on its own key.
	window := time.Now().Truncate(f.srv.rateWindow())
	if got := f.failures.countFor("login:ip:192.0.2.1|user:spray0@example.org", window); got != 1 {
		t.Errorf("store keyed count for one spray username = %d, want 1: the keyed limiter must keep writing", got)
	}
}

// TestLoginUnreachableServerDoesNotAccrueFailuresOrLockOut proves a mail server
// that cannot be reached neither counts toward the client's failures nor
// consumes the threshold: each attempt releases its reservation, so a later
// attempt with the server back can still sign in.
//
// It is a regression guard for the release path, not a falsifier of it: the
// release here is serial, so the test also passes against the pre-fix
// delete-then-decrement release. The release revert-falsifier is the store
// conformance case rate_limit_release_is_atomic (SQLite in the default
// `go test ./...`; its Postgres half needs a DSN), which fails the
// delete-then-decrement shape.
func TestLoginUnreachableServerDoesNotAccrueFailuresOrLockOut(t *testing.T) {
	f := newLoginFixture(t, func(c *AuthConfig) { c.LockoutThreshold = 2 })
	f.auth.err = errors.New("dial tcp: connection refused")
	key := "login:ip:192.0.2.1|user:alice@example.org"

	for i := range 4 {
		token, cookie := f.csrfToken(t)
		rec := f.post(t, "/login", url.Values{
			"csrf_token": {token},
			"username":   {"alice@example.org"},
			"password":   {"s3cret"},
		}, cookie)
		if rec.Code != http.StatusBadGateway {
			t.Fatalf("unreachable attempt %d status = %d, want 502", i+1, rec.Code)
		}
	}
	if got := f.failures.countFor(key, time.Now().Truncate(f.srv.rateWindow())); got != 0 {
		t.Errorf("failure count after unreachable attempts = %d, want 0", got)
	}

	f.auth.err = nil
	token, cookie := f.csrfToken(t)
	rec := f.post(t, "/login", url.Values{
		"csrf_token": {token},
		"username":   {"alice@example.org"},
		"password":   {"s3cret"},
	}, cookie)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("login after the outage status = %d, want 303 (the outage must not have locked the client out)", rec.Code)
	}
}

// TestLoginUnsupportedServerRefusesWithDistinctMessage proves a mail server that
// answers LOGIN but lacks a required IMAP extension gets its own refusal rather
// than the unreachable message: 502 with a message naming the extension, a
// released lockout reservation (the server's capability set says nothing about
// the credentials), and an audit outcome that names the case. The refusal is
// the 2.0 requirement (ADR-0030): CONDSTORE is what the sync ladder patches
// through and UIDPLUS what the triage paths' UID EXPUNGE relies on.
func TestLoginUnsupportedServerRefusesWithDistinctMessage(t *testing.T) {
	var logs bytes.Buffer
	f := newLoginFixtureOpts(t, slog.New(slog.NewTextHandler(&logs, nil)), func(c *AuthConfig) { c.LockoutThreshold = 2 })
	f.auth.err = fmt.Errorf("%w: missing CONDSTORE", auth.ErrUnsupportedServer)
	key := "login:ip:192.0.2.1|user:alice@example.org"

	token, cookie := f.csrfToken(t)
	rec := f.post(t, "/login", url.Values{
		"csrf_token": {token},
		"username":   {"alice@example.org"},
		"password":   {"s3cret"},
	}, cookie)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("unsupported server status = %d, want 502", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "CONDSTORE") || !strings.Contains(body, "UIDPLUS") {
		t.Errorf("refusal body does not name both required extensions: %q", body)
	}
	if strings.Contains(body, "Cannot reach the mail server") {
		t.Errorf("refusal body reuses the unreachable message: %q", body)
	}
	if got := f.failures.countFor(key, time.Now().Truncate(f.srv.rateWindow())); got != 0 {
		t.Errorf("failure count after a capability refusal = %d, want 0", got)
	}
	if !strings.Contains(logs.String(), "unsupported_server") {
		t.Errorf("the audit line does not name the unsupported_server outcome:\n%s", logs.String())
	}
}

// TestLoginCountsPreviousWindowAcrossBoundary proves the fixed-window lockout
// counts the previous window as well as the current one, so a burst straddling
// a window boundary cannot spend the threshold twice (the ~2x gap). Two failures
// late in the previous window plus one in the new window reach the threshold of
// three, and the next attempt is refused without authenticating.
func TestLoginCountsPreviousWindowAcrossBoundary(t *testing.T) {
	f := newLoginFixture(t, func(c *AuthConfig) { c.LockoutThreshold = 3 })
	f.auth.err = auth.ErrInvalidCredentials
	window := f.srv.rateWindow()
	key := "login:ip:192.0.2.1|user:alice@example.org"
	prevStart := time.Now().Truncate(window).Add(-window)
	for range 2 {
		if _, err := f.failures.IncrementFailure(t.Context(), key, prevStart); err != nil {
			t.Fatalf("seed the previous window: %v", err)
		}
	}

	post := func() int {
		token, cookie := f.csrfToken(t)
		return f.post(t, "/login", url.Values{
			"csrf_token": {token},
			"username":   {"alice@example.org"},
			"password":   {"wrong"},
		}, cookie).Code
	}
	if code := post(); code != http.StatusUnauthorized {
		t.Fatalf("first attempt across the boundary = %d, want 401 (2 previous + 1 now = the threshold)", code)
	}
	if code := post(); code != http.StatusTooManyRequests {
		t.Errorf("second attempt across the boundary = %d, want 429", code)
	}
	if got := f.auth.callCount(); got != 1 {
		t.Errorf("IMAP authentication was reached %d times, want 1: the previous window must count", got)
	}
}

// lockoutClockFixture builds a login fixture whose rate-limit clock is the given
// instant, so a test can drive the fixed window forward instead of sleeping
// through it, and returns a function that moves the clock.
func lockoutClockFixture(t *testing.T, at time.Time, opts ...func(*AuthConfig)) (*loginFixture, func(time.Time)) {
	t.Helper()
	f := newLoginFixture(t, opts...)
	now := at
	f.srv.nowFunc = func() time.Time { return now }
	return f, func(to time.Time) { now = to }
}

// lockoutPost submits one sign-in for the fixture's client key and returns the
// response.
func lockoutPost(t *testing.T, f *loginFixture, password string) *httptest.ResponseRecorder {
	t.Helper()
	token, cookie := f.csrfToken(t)
	return f.post(t, "/login", url.Values{
		"csrf_token": {token},
		"username":   {"alice@example.org"},
		"password":   {password},
	}, cookie)
}

// TestLockoutWaitLastsUntilARetrySucceeds proves the refusal quotes the moment a
// correct password is actually accepted rather than the length of the window.
// The lockout counts the previous window's failures as well as the current
// one's, so the count this window holds is carried into the next window: a retry
// at the window's end is refused again, and only after that second window does
// the correct password go through. The clock is driven, never slept on.
func TestLockoutWaitLastsUntilARetrySucceeds(t *testing.T) {
	window := time.Hour
	start := time.Date(2025, time.January, 2, 3, 40, 0, 0, time.UTC)
	f, setNow := lockoutClockFixture(t, start, func(c *AuthConfig) {
		c.LockoutThreshold = 5
		c.RateWindow = window
	})
	key := "login:ip:192.0.2.1|user:alice@example.org"
	// One failure in the previous window: the five this window accumulates put the
	// carried count over the threshold, so the next window refuses a retry too.
	if _, err := f.failures.IncrementFailure(t.Context(), key, start.Truncate(window).Add(-window)); err != nil {
		t.Fatalf("seed the previous window: %v", err)
	}

	f.auth.err = auth.ErrInvalidCredentials
	for i := range 4 {
		if rec := lockoutPost(t, f, "wrong"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("failure %d status = %d, want 401", i+1, rec.Code)
		}
	}

	// The fifth attempt is the one that tips the count over, so even the correct
	// password is refused, without reaching the mail server.
	f.auth.err = nil
	callsBefore := f.auth.callCount()
	rec := lockoutPost(t, f, "right-password")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("locked-out status = %d, want 429", rec.Code)
	}
	if got := f.auth.callCount(); got != callsBefore {
		t.Errorf("authenticator was called %d extra times while locked out", got-callsBefore)
	}

	// 20 minutes remain in the window, and the count carries a further window:
	// the advertised wait is the window's end plus one window, not the 20 minutes
	// the old message quoted.
	const wantWait = 80 * 60
	if got := rec.Header().Get("Retry-After"); got != strconv.Itoa(wantWait) {
		t.Errorf("Retry-After = %q, want %d", got, wantWait)
	}
	if body := rec.Body.String(); !strings.Contains(body, "Please wait 80 minutes") {
		t.Errorf("the lockout message does not quote the advertised %d seconds: %s", wantWait, body)
	}

	// The wait the old message quoted — the end of the current window — is still
	// refused, which is the form looking broken.
	setNow(start.Add(window - 20*time.Minute))
	if rec := lockoutPost(t, f, "right-password"); rec.Code != http.StatusTooManyRequests {
		t.Errorf("retry at the end of the current window = %d, want 429 (the count it carries still refuses)", rec.Code)
	}

	// At the advertised moment the correct password is accepted.
	setNow(start.Add(wantWait * time.Second))
	if rec := lockoutPost(t, f, "right-password"); rec.Code != http.StatusSeeOther {
		t.Fatalf("retry after the advertised wait = %d, want 303 (the advertised wait must be the moment a correct password is accepted)", rec.Code)
	}
}

// TestLockoutWaitStopsAtTheWindowWhenTheCarriedCountClears proves the wait is
// not padded: when the current window's own count stays below the threshold,
// the carried count plus the retry's own slot still fits, so the end of the
// current window really is the moment a correct password is accepted.
func TestLockoutWaitStopsAtTheWindowWhenTheCarriedCountClears(t *testing.T) {
	window := time.Hour
	start := time.Date(2025, time.January, 2, 3, 40, 0, 0, time.UTC)
	f, setNow := lockoutClockFixture(t, start, func(c *AuthConfig) {
		c.LockoutThreshold = 5
		c.RateWindow = window
	})
	key := "login:ip:192.0.2.1|user:alice@example.org"
	for range 2 {
		if _, err := f.failures.IncrementFailure(t.Context(), key, start.Truncate(window).Add(-window)); err != nil {
			t.Fatalf("seed the previous window: %v", err)
		}
	}

	f.auth.err = auth.ErrInvalidCredentials
	for i := range 3 {
		if rec := lockoutPost(t, f, "wrong"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("failure %d status = %d, want 401", i+1, rec.Code)
		}
	}
	f.auth.err = nil
	rec := lockoutPost(t, f, "right-password")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("locked-out status = %d, want 429", rec.Code)
	}

	// Four in this window stay under the threshold, so the carried count clears at
	// the window's end: the honest wait is those 20 minutes, not 20 more minutes.
	const wantWait = 20 * 60
	if got := rec.Header().Get("Retry-After"); got != strconv.Itoa(wantWait) {
		t.Errorf("Retry-After = %q, want %d", got, wantWait)
	}
	if body := rec.Body.String(); !strings.Contains(body, "Please wait 20 minutes") {
		t.Errorf("the lockout message does not quote the advertised %d seconds: %s", wantWait, body)
	}

	setNow(start.Add(wantWait * time.Second))
	if rec := lockoutPost(t, f, "right-password"); rec.Code != http.StatusSeeOther {
		t.Fatalf("retry after the advertised wait = %d, want 303", rec.Code)
	}
}

// TestLoginBelowThresholdAllowsLegitimateLogin proves the lockout does not bite
// a user who has made a few mistakes: the correct password below the threshold
// still signs in, and the failure history is cleared.
func TestLoginBelowThresholdAllowsLegitimateLogin(t *testing.T) {
	f := newLoginFixture(t, func(c *AuthConfig) { c.LockoutThreshold = 5 })
	f.auth.err = auth.ErrInvalidCredentials
	for range 4 {
		token, cookie := f.csrfToken(t)
		if rec := f.post(t, "/login", url.Values{
			"csrf_token": {token},
			"username":   {"alice@example.org"},
			"password":   {"wrong"},
		}, cookie); rec.Code != http.StatusUnauthorized {
			t.Fatalf("failure status = %d, want 401", rec.Code)
		}
	}

	f.auth.err = nil
	token, cookie := f.csrfToken(t)
	rec := f.post(t, "/login", url.Values{
		"csrf_token": {token},
		"username":   {"alice@example.org"},
		"password":   {"s3cret"},
	}, cookie)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("legitimate login status = %d, want 303", rec.Code)
	}
	if got := f.failures.countFor("login:ip:192.0.2.1|user:alice@example.org", time.Now().Truncate(time.Hour)); got != 0 {
		t.Errorf("failure count after a successful login = %d, want 0", got)
	}
}

// TestLoginLockoutNotBypassedByForwardedFor proves that without a trusted proxy
// configured, a spoofed X-Forwarded-For cannot move the rate-limit key and the
// lockout still applies.
func TestLoginLockoutNotBypassedByForwardedFor(t *testing.T) {
	f := newLoginFixture(t, func(c *AuthConfig) { c.LockoutThreshold = 2 })
	f.auth.err = auth.ErrInvalidCredentials

	for i := range 2 {
		token, cookie := f.csrfToken(t)
		rec := f.postHeader(t, "/login", url.Values{
			"csrf_token": {token},
			"username":   {"alice@example.org"},
			"password":   {"wrong"},
		}, http.Header{"X-Forwarded-For": {"203.0.113." + fmt.Sprint(i)}}, cookie)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("failure %d status = %d, want 401", i+1, rec.Code)
		}
	}

	token, cookie := f.csrfToken(t)
	rec := f.postHeader(t, "/login", url.Values{
		"csrf_token": {token},
		"username":   {"alice@example.org"},
		"password":   {"s3cret"},
	}, http.Header{"X-Forwarded-For": {"198.51.100.200"}}, cookie)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status after spoofed X-Forwarded-For = %d, want 429", rec.Code)
	}
}

// TestClientIPUsesForwardedForFromTrustedProxy proves the client IP comes from
// the leftmost untrusted X-Forwarded-For hop when the peer is a trusted proxy.
// TestLoginLockoutScopedToUsername proves the failure key folds in the
// submitted username: an attacker who can spoof X-Forwarded-For from inside a
// trusted-proxy network cannot lock out a victim's address for an unrelated
// username, and a different username from the same address stays unaffected.
func TestLoginLockoutScopedToUsername(t *testing.T) {
	f := newLoginFixture(t, func(c *AuthConfig) {
		c.LockoutThreshold = 2
		c.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	})
	f.auth.err = auth.ErrInvalidCredentials

	post := func(username string) int {
		token, cookie := f.csrfToken(t)
		req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(url.Values{
			"csrf_token": {token},
			"username":   {username},
			"password":   {"wrong"},
		}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.RemoteAddr = "10.0.0.9:5555"
		req.Header.Set("X-Forwarded-For", "203.0.113.50")
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		f.srv.Handler().ServeHTTP(rec, req)
		return rec.Code
	}

	for range 2 {
		if code := post("victim@example.org"); code != http.StatusUnauthorized {
			t.Fatalf("victim failure status = %d, want 401", code)
		}
	}
	if code := post("other@example.org"); code == http.StatusTooManyRequests {
		t.Error("a different username from the same address was locked out")
	}
	if code := post("victim@example.org"); code != http.StatusTooManyRequests {
		t.Errorf("victim status after threshold = %d, want 429", code)
	}
}

func TestClientIPUsesForwardedForFromTrustedProxy(t *testing.T) {
	f := newLoginFixture(t, func(c *AuthConfig) {
		c.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "10.0.0.5:5000"
	req.Header.Set("X-Forwarded-For", "203.0.113.7, 10.0.0.5")

	if got := f.srv.clientIP(req); got != "203.0.113.7" {
		t.Errorf("clientIP = %q, want 203.0.113.7", got)
	}
}

// TestClientIPIgnoresForwardedForFromUntrustedPeer proves a direct client
// cannot spoof its address by sending X-Forwarded-For.
func TestClientIPIgnoresForwardedForFromUntrustedPeer(t *testing.T) {
	f := newLoginFixture(t, func(c *AuthConfig) {
		c.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "198.51.100.9:5000"
	req.Header.Set("X-Forwarded-For", "203.0.113.7")

	if got := f.srv.clientIP(req); got != "198.51.100.9" {
		t.Errorf("clientIP = %q, want the peer 198.51.100.9", got)
	}
}

// TestMailRejectsExpiredAbsoluteSession proves an absolute-expiry session is
// refused. The store reports it as not found because both repositories filter
// expiry in SQL; deleting the row is PurgeExpired's job, not the request's.
func TestMailRejectsExpiredAbsoluteSession(t *testing.T) {
	f := newLoginFixture(t)
	f.seedSession(t, "sid-expired", time.Now().Add(-time.Minute), time.Now())

	rec := f.getMail(t, "sid-expired")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
		t.Fatalf("status = %d location = %q, want 303 /login", rec.Code, rec.Header().Get("Location"))
	}
	if _, err := f.sessions.Get(t.Context(), "sid-expired"); !errors.Is(err, session.ErrNotFound) {
		t.Error("expired session row was not deleted")
	}
}

// TestMailRejectsIdleSession proves a session untouched for longer than the
// idle TTL is refused and dropped even before its absolute expiry.
func TestMailRejectsIdleSession(t *testing.T) {
	f := newLoginFixture(t, func(c *AuthConfig) { c.IdleTTL = time.Hour })
	f.seedSession(t, "sid-idle", time.Now().Add(24*time.Hour), time.Now().Add(-2*time.Hour))

	rec := f.getMail(t, "sid-idle")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
		t.Fatalf("status = %d location = %q, want 303 /login", rec.Code, rec.Header().Get("Location"))
	}
	if _, err := f.sessions.Get(t.Context(), "sid-idle"); !errors.Is(err, session.ErrNotFound) {
		t.Error("idle session row was not deleted")
	}
}

// TestMailRefreshesIdleSessionOnActivity proves a used session is untouched by
// idle expiry and has its last-seen time advanced.
func TestMailRefreshesIdleSessionOnActivity(t *testing.T) {
	f := newLoginFixture(t, func(c *AuthConfig) { c.IdleTTL = time.Hour })
	f.seedSession(t, "sid-active", time.Now().Add(24*time.Hour), time.Now().Add(-30*time.Minute))

	if rec := f.getMail(t, "sid-active"); rec.Code != http.StatusOK {
		t.Fatalf("active session status = %d, want 200", rec.Code)
	}
	if got := f.sessions.touchCount(); got != 1 {
		t.Errorf("touch count = %d, want 1", got)
	}
}

// TestLoginRotatesPresentedSession proves that logging in destroys any session
// named by the request cookie, so the id changes at the privilege change.
func TestLoginRotatesPresentedSession(t *testing.T) {
	f := newLoginFixture(t)
	f.seedSession(t, "sid-old", time.Now().Add(time.Hour), time.Now())

	token, csrfCookie := f.csrfToken(t)
	rec := f.post(t, "/login", url.Values{
		"csrf_token": {token},
		"username":   {"alice@example.org"},
		"password":   {"s3cret"},
	}, csrfCookie, &http.Cookie{Name: "__Host-squaresphere_session", Value: "sid-old"})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", rec.Code)
	}
	if _, err := f.sessions.Get(t.Context(), "sid-old"); !errors.Is(err, session.ErrNotFound) {
		t.Error("the pre-login session survived login")
	}
	if got := cookieNamed(t, rec, "__Host-squaresphere_session").Value; got == "sid-old" || got == "" {
		t.Errorf("session id after rotation = %q, want a fresh id", got)
	}
}

// TestLoginEnforcesConcurrentSessionCap proves a login evicts the least
// recently seen sessions so at most the configured number survive.
func TestLoginEnforcesConcurrentSessionCap(t *testing.T) {
	f := newLoginFixture(t, func(c *AuthConfig) { c.MaxSessionsPerUser = 3 })
	base := time.Now().Add(-time.Hour)
	for i := range 5 {
		f.seedSession(t, fmt.Sprintf("sid-%d", i), time.Now().Add(time.Hour), base.Add(time.Duration(i)*time.Minute))
	}

	token, cookie := f.csrfToken(t)
	rec := f.post(t, "/login", url.Values{
		"csrf_token": {token},
		"username":   {"alice@example.org"},
		"password":   {"s3cret"},
	}, cookie)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", rec.Code)
	}
	if got := f.sessions.count(); got != 3 {
		t.Errorf("session count = %d, want the cap of 3", got)
	}
	newID := cookieNamed(t, rec, "__Host-squaresphere_session").Value
	if _, err := f.sessions.Get(t.Context(), newID); err != nil {
		t.Errorf("the new session was evicted by the cap: %v", err)
	}
}

// TestLoginCapKeepsTheSessionItJustCreated pins the caller's half of the cap:
// the cap is told which session it may not evict. Every stored session is more
// recently seen than the new one, so a cap ranking purely by last_seen would
// evict the session the login just set a cookie for.
func TestLoginCapKeepsTheSessionItJustCreated(t *testing.T) {
	f := newLoginFixture(t, func(c *AuthConfig) { c.MaxSessionsPerUser = 3 })
	future := time.Now().Add(time.Hour)
	for i := range 3 {
		f.seedSession(t, fmt.Sprintf("sid-%d", i), future.Add(time.Hour), future)
	}

	token, cookie := f.csrfToken(t)
	rec := f.post(t, "/login", url.Values{
		"csrf_token": {token},
		"username":   {"alice@example.org"},
		"password":   {"s3cret"},
	}, cookie)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", rec.Code)
	}
	newID := cookieNamed(t, rec, "__Host-squaresphere_session").Value
	if _, err := f.sessions.Get(t.Context(), newID); err != nil {
		t.Errorf("the cap evicted the session the login just created: %v", err)
	}
	if got := f.sessions.keptLast(); got != newID {
		t.Errorf("cap keepID = %q, want the new session id %q", got, newID)
	}
}

// TestLoginErrorEscapesUsername proves a hostile username cannot break out of
// the login error response.
func TestLoginErrorEscapesUsername(t *testing.T) {
	f := newLoginFixture(t)
	f.auth.err = auth.ErrInvalidCredentials
	token, cookie := f.csrfToken(t)

	const probe = `<script>alert(1)</script>`
	rec := f.post(t, "/login", url.Values{
		"csrf_token": {token},
		"username":   {probe},
		"password":   {"x"},
	}, cookie)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if body := rec.Body.String(); strings.Contains(body, probe) {
		t.Errorf("username reflected unescaped:\n%s", body)
	}
}

// TestLoginRejectsOversizedBody proves the unauthenticated login endpoint caps
// the request body and creates no session for an oversized submission.
func TestLoginRejectsOversizedBody(t *testing.T) {
	f := newLoginFixture(t)
	token, cookie := f.csrfToken(t)

	huge := strings.Repeat("a", int(maxLoginBody)+1024)
	rec := f.post(t, "/login", url.Values{
		"csrf_token": {token},
		"username":   {"alice@example.org"},
		"password":   {huge},
	}, cookie)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("oversized body status = %d, want 400", rec.Code)
	}
	if f.sessions.count() != 0 {
		t.Error("a session was created for an oversized login body")
	}
}

// TestLoginFailureDoesNotLogPassword proves the password never reaches the
// logs, on either a failed or a successful login.
func TestLoginFailureDoesNotLogPassword(t *testing.T) {
	var logs bytes.Buffer
	f := newLoginFixtureOpts(t, slog.New(slog.NewTextHandler(&logs, nil)))
	f.auth.err = auth.ErrInvalidCredentials

	// Assembled at runtime so secret scanners do not flag a test fixture.
	password := "pw-" + "probe-value"
	token, cookie := f.csrfToken(t)
	f.post(t, "/login", url.Values{
		"csrf_token": {token},
		"username":   {"alice@example.org"},
		"password":   {password},
	}, cookie)

	if strings.Contains(logs.String(), password) {
		t.Errorf("password leaked into the logs:\n%s", logs.String())
	}
}

// renderShippedLogin renders the login template the binary ships: as the htmx
// fragment a swap receives when fragment is true, and inside the base layout
// otherwise. The login fixture above renders a stand-in template, so the panel
// markup these tests pin is checked against the real one.
func renderShippedLogin(t *testing.T, page loginPage, fragment bool) string {
	t.Helper()
	ren, err := web.New(squaresphere.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/login", nil)
	if fragment {
		req.Header.Set("HX-Request", "true")
	}
	rec := httptest.NewRecorder()
	if err := ren.Render(rec, req, "login", page); err != nil {
		t.Fatalf("render login: %v", err)
	}
	return rec.Body.String()
}

// TestLoginRendersOnePanelWithLabelsAndPrimaryAction proves the login surface is
// a single panel: the section the htmx target replaces is the bounded panel
// itself, so a swap can never nest a second one, every label sits above its
// field, and one primary action submits.
func TestLoginRendersOnePanelWithLabelsAndPrimaryAction(t *testing.T) {
	frag := renderShippedLogin(t, loginPage{CSRFToken: "csrf-1"}, true)

	if got := strings.Count(frag, `id="login"`); got != 1 {
		t.Fatalf("login fragment has %d elements with id=\"login\", want 1:\n%s", got, frag)
	}
	if got := strings.Count(frag, `class="login"`); got != 1 {
		t.Errorf("login fragment has %d panels, want 1:\n%s", got, frag)
	}
	for _, want := range []string{
		`aria-labelledby="login-title"`,
		`hx-target="#login"`,
		`hx-swap="outerHTML"`,
		`<button type="submit" class="btn-primary">Sign in</button>`,
	} {
		if !strings.Contains(frag, want) {
			t.Errorf("login fragment missing %q:\n%s", want, frag)
		}
	}
	if strings.Contains(frag, `role="alert"`) {
		t.Errorf("a login fragment with no error still carries an alert node:\n%s", frag)
	}
	// Each label is read before the field it names, so the field is not an
	// unlabelled control in the reading order.
	for _, field := range []string{"username", "password"} {
		label := strings.Index(frag, `<label for="`+field+`">`)
		input := strings.Index(frag, `id="`+field+`"`)
		if label < 0 || input < 0 {
			t.Fatalf("login fragment missing the %s label (%d) or field (%d):\n%s", field, label, input, frag)
		}
		if label > input {
			t.Errorf("the %s label comes after its field, want it above:\n%s", field, frag)
		}
	}
}

// TestLoginErrorSwapsOnePanelAndKeepsTheGenericAlert proves a rejected sign-in
// swaps the same single panel and announces through the one persistent alert
// node. The node names no field on purpose: an error that pointed at the
// password box would say the account exists, which is the enumeration the
// generic message exists to prevent.
func TestLoginErrorSwapsOnePanelAndKeepsTheGenericAlert(t *testing.T) {
	page := loginPage{CSRFToken: "csrf-1", Username: "alice@example.org", Error: genericLoginError}
	frag := renderShippedLogin(t, page, true)

	if got := strings.Count(frag, `class="login"`); got != 1 {
		t.Errorf("login error fragment has %d panels, want 1:\n%s", got, frag)
	}
	if got := strings.Count(frag, `role="alert"`); got != 1 {
		t.Errorf("login error fragment has %d alert nodes, want 1:\n%s", got, frag)
	}
	if want := `<p id="login-error" class="error" role="alert">` + genericLoginError + `</p>`; !strings.Contains(frag, want) {
		t.Errorf("login error fragment missing %q:\n%s", want, frag)
	}
	if strings.Contains(frag, "aria-invalid") {
		t.Errorf("a rejected login marks a field invalid, which names the field that was wrong:\n%s", frag)
	}
	// The no-JS path renders the same panel inside the layout, once.
	if full := renderShippedLogin(t, page, false); strings.Count(full, `class="login"`) != 1 {
		t.Errorf("login page has %d panels, want 1:\n%s", strings.Count(full, `class="login"`), full)
	}
}

// TestMailRejectsUnknownSessionCookie proves a forged or stale session cookie
// is an auth bypass attempt that lands back on the login page.
func TestMailRejectsUnknownSessionCookie(t *testing.T) {
	f := newLoginFixture(t)

	rec := f.getMail(t, "forged-session-id")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
		t.Fatalf("status = %d location = %q, want 303 /login", rec.Code, rec.Header().Get("Location"))
	}
	if f.sessions.count() != 0 {
		t.Error("a forged cookie created a session")
	}
}

// TestSessionCookieIsHostBound pins the __Host- prefix on the session cookie
// together with the three attributes that make the prefix legal: Secure,
// Path=/ and no Domain. Without it a sibling subdomain can plant a session
// cookie of its own (session donation, which writes the reader's drafts and
// settings into the attacker's account) or shadow the real one and leave the
// reader in a login loop they cannot clear.
func TestSessionCookieIsHostBound(t *testing.T) {
	f := newLoginFixture(t)
	token, csrfCookie := f.csrfToken(t)
	rec := f.post(t, "/login", url.Values{
		"csrf_token": {token},
		"username":   {"alice@example.org"},
		"password":   {"s3cret"},
	}, csrfCookie)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", rec.Code)
	}

	sess := cookieNamed(t, rec, "__Host-squaresphere_session")
	if !strings.HasPrefix(sess.Name, hostCookiePrefix) || sess.Name == hostCookiePrefix {
		t.Errorf("session cookie name = %q, want a __Host- prefixed name", sess.Name)
	}
	if !sess.Secure {
		t.Error("session cookie is not Secure; a __Host- cookie without Secure is rejected by the browser")
	}
	if sess.Path != "/" {
		t.Errorf("session cookie Path = %q, want /", sess.Path)
	}
	if sess.Domain != "" {
		t.Errorf("session cookie Domain = %q, want none", sess.Domain)
	}
	if !sess.HttpOnly {
		t.Error("session cookie is not HttpOnly")
	}

	// The header text a browser parses: the prefix is honoured only if the
	// attribute list carries Secure and Path=/ and no Domain=.
	var header string
	for _, h := range rec.Result().Header.Values("Set-Cookie") {
		if strings.HasPrefix(h, "__Host-squaresphere_session=") {
			header = h
		}
	}
	if header == "" {
		t.Fatalf("no __Host- session cookie in %q", rec.Result().Header.Values("Set-Cookie"))
	}
	for _, want := range []string{"Secure", "Path=/", "HttpOnly", "SameSite=Lax"} {
		if !strings.Contains(header, want) {
			t.Errorf("Set-Cookie %q lacks %q", header, want)
		}
	}
	if strings.Contains(header, "Domain=") {
		t.Errorf("Set-Cookie %q carries a Domain attribute, which voids the __Host- prefix", header)
	}
}

// TestSessionCookieNameCannotLoseTheHostPrefix proves session.cookie_name names
// the cookie but cannot strip the origin binding: an operator-configured bare
// name is prefixed rather than honoured as written.
func TestSessionCookieNameCannotLoseTheHostPrefix(t *testing.T) {
	f := newLoginFixture(t, func(c *AuthConfig) { c.CookieName = "custom_session" })
	token, csrfCookie := f.csrfToken(t)
	rec := f.post(t, "/login", url.Values{
		"csrf_token": {token},
		"username":   {"alice@example.org"},
		"password":   {"s3cret"},
	}, csrfCookie)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", rec.Code)
	}

	for _, c := range rec.Result().Cookies() {
		if c.Name == "custom_session" {
			t.Fatalf("an unprefixed session cookie %q was set", c.Name)
		}
	}
	cookieNamed(t, rec, "__Host-custom_session")
}

// TestLoginIgnoresUnprefixedSessionCookie proves the shadowing attack fails:
// a session id planted under the old, unprefixed name (the only name a sibling
// subdomain can set with Domain=) does not authenticate.
func TestLoginIgnoresUnprefixedSessionCookie(t *testing.T) {
	f := newLoginFixture(t)
	f.seedSession(t, "sid-planted", time.Now().Add(time.Hour), time.Now())

	req := httptest.NewRequest(http.MethodGet, "/mail", nil)
	req.AddCookie(&http.Cookie{Name: "squaresphere_session", Value: "sid-planted"})
	rec := httptest.NewRecorder()
	f.srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d with only an unprefixed cookie, want a 303 to the login page", rec.Code)
	}
	if loc := rec.Header().Get("Location"); !strings.HasPrefix(loc, "/login") {
		t.Errorf("Location = %q, want the login page", loc)
	}
}

// auditFixture builds a login fixture whose logger writes into a buffer, so a
// test can assert what an operator would actually see.
func auditFixture(t *testing.T, opts ...func(*AuthConfig)) (*loginFixture, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	f := newLoginFixtureOpts(t, slog.New(slog.NewTextHandler(&buf, nil)), opts...)
	return f, &buf
}

// TestLoginAuditsEveryOutcome proves the four login decisions are
// distinguishable in the log — the brute-force signal the review found missing.
// The unreachable case is error-logged rather than audited, and the
// unsupported-server refusal below carries its own outcome so a capability
// refusal cannot hide inside the unreachable one.
func TestLoginAuditsEveryOutcome(t *testing.T) {
	f, logs := auditFixture(t, func(c *AuthConfig) { c.LockoutThreshold = 1 })

	token, csrfCookie := f.csrfToken(t)
	if rec := f.post(t, "/login", url.Values{
		"csrf_token": {token},
		"username":   {"alice@example.org"},
		"password":   {"s3cret"},
	}, csrfCookie); rec.Code != http.StatusSeeOther {
		t.Fatalf("successful login status = %d, want 303", rec.Code)
	}
	if out := logs.String(); !strings.Contains(out, "outcome=success") || !strings.Contains(out, "username=alice@example.org") {
		t.Errorf("success was not audited:\n%s", out)
	}

	f.auth.err = auth.ErrInvalidCredentials
	logs.Reset()
	token, csrfCookie = f.csrfToken(t)
	if rec := f.post(t, "/login", url.Values{
		"csrf_token": {token},
		"username":   {"bob@example.org"},
		"password":   {"wrong"},
	}, csrfCookie); rec.Code != http.StatusUnauthorized {
		t.Fatalf("rejected login status = %d, want 401", rec.Code)
	}
	if out := logs.String(); !strings.Contains(out, "outcome=invalid_credentials") || !strings.Contains(out, "username=bob@example.org") {
		t.Errorf("rejected login was not audited:\n%s", out)
	}

	logs.Reset()
	token, csrfCookie = f.csrfToken(t)
	if rec := f.post(t, "/login", url.Values{
		"csrf_token": {token},
		"username":   {"bob@example.org"},
		"password":   {"wrong"},
	}, csrfCookie); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("locked-out status = %d, want 429", rec.Code)
	}
	if out := logs.String(); !strings.Contains(out, "outcome=locked_out") || !strings.Contains(out, "retry_after_seconds=") {
		t.Errorf("lockout was not audited:\n%s", out)
	}

	f.auth.err = fmt.Errorf("%w: missing CONDSTORE", auth.ErrUnsupportedServer)
	logs.Reset()
	token, csrfCookie = f.csrfToken(t)
	// A fresh username, so the case is not refused by the lockout the previous
	// one armed: the capability refusal must be reached and audited on its own.
	if rec := f.post(t, "/login", url.Values{
		"csrf_token": {token},
		"username":   {"carol@example.org"},
		"password":   {"wrong"},
	}, csrfCookie); rec.Code != http.StatusBadGateway {
		t.Fatalf("unsupported server status = %d, want 502", rec.Code)
	}
	if out := logs.String(); !strings.Contains(out, "outcome=unsupported_server") || !strings.Contains(out, "username=carol@example.org") {
		t.Errorf("the capability refusal was not audited:\n%s", out)
	}
}

// TestLoginAuditNeverCarriesACredential proves the audit line cannot be replayed
// or used to guess offline: no password, no session id, no password-derived
// value.
func TestLoginAuditNeverCarriesACredential(t *testing.T) {
	f, logs := auditFixture(t)
	token, csrfCookie := f.csrfToken(t)
	rec := f.post(t, "/login", url.Values{
		"csrf_token": {token},
		"username":   {"alice@example.org"},
		"password":   {"s3cret-password"},
	}, csrfCookie)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", rec.Code)
	}
	sessionID := cookieNamed(t, rec, "__Host-squaresphere_session").Value

	out := logs.String()
	for _, secret := range []string{"s3cret-password", sessionID, "enc:s3cret", token} {
		if strings.Contains(out, secret) {
			t.Errorf("audit log carries %q:\n%s", secret, out)
		}
	}
}

// TestLoginAuditDoesNotEnumerateUsers proves a failed login for an account that
// does not exist is logged exactly like a wrong password: an observable
// difference would turn the log into a user-enumeration oracle.
func TestLoginAuditDoesNotEnumerateUsers(t *testing.T) {
	f, logs := auditFixture(t)
	f.auth.err = auth.ErrInvalidCredentials

	outcomes := make([]string, 0, 2)
	for _, username := range []string{"nobody@example.org", "alice@example.org"} {
		logs.Reset()
		token, csrfCookie := f.csrfToken(t)
		if rec := f.post(t, "/login", url.Values{
			"csrf_token": {token},
			"username":   {username},
			"password":   {"wrong"},
		}, csrfCookie); rec.Code != http.StatusUnauthorized {
			t.Fatalf("status for %s = %d, want 401", username, rec.Code)
		}
		// Drop the two attributes that legitimately differ (the typed username
		// and the per-request id and duration) before comparing the rest of the line.
		var kept []string
		for field := range strings.FieldsSeq(logs.String()) {
			if strings.HasPrefix(field, "username=") || strings.HasPrefix(field, "request_id=") ||
				strings.HasPrefix(field, "time=") || strings.HasPrefix(field, "duration=") {
				continue
			}
			kept = append(kept, field)
		}
		outcomes = append(outcomes, strings.Join(kept, " "))
	}
	if outcomes[0] != outcomes[1] {
		t.Errorf("an unknown account and a wrong password log differently:\nunknown: %s\nwrong:   %s", outcomes[0], outcomes[1])
	}
}
