package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"git.assilvestrar.club/lourenco/webmail/internal/auth"
	"git.assilvestrar.club/lourenco/webmail/internal/session"
	"git.assilvestrar.club/lourenco/webmail/internal/store"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
)

// fakeSessionStore is an in-memory SessionStore.
type fakeSessionStore struct {
	mu   sync.Mutex
	rows map[string]session.Session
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

func (f *fakeSessionStore) Get(_ context.Context, id string) (session.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.rows[id]
	if !ok {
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

func (f *fakeSessionStore) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.rows)
}

// fakeVault reversibly "encrypts" with a recognisable prefix, so tests can tell
// stored ciphertext from plaintext.
type fakeVault struct{}

func (fakeVault) Encrypt(password string) ([]byte, string, error) {
	return append([]byte("enc:"), password...), "test-key", nil
}

func (fakeVault) Decrypt(ciphertext []byte, _ string) (string, error) {
	return strings.TrimPrefix(string(ciphertext), "enc:"), nil
}

type fakeAuthenticator struct {
	err   error
	calls int
}

func (f *fakeAuthenticator) Authenticate(context.Context, string, string) error {
	f.calls++
	return f.err
}

type fakeUserStore struct{ username string }

func (f *fakeUserStore) EnsureUser(context.Context, string) (int64, error) { return 1, nil }

func (f *fakeUserStore) GetUser(_ context.Context, id int64) (store.User, error) {
	return store.User{ID: id, Username: f.username}, nil
}

type fakeFailureCounter struct {
	mu    sync.Mutex
	count int
}

func (f *fakeFailureCounter) IncrementFailure(context.Context, string, time.Time) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.count++
	return f.count, nil
}

func (f *fakeFailureCounter) value() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.count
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

func newLoginFixture(t *testing.T) *loginFixture {
	t.Helper()
	ren, err := web.New(fstest.MapFS{
		"base.html": {Data: []byte(`{{define "base"}}<!doctype html><main id="main">{{.Body}}</main>{{end}}`)},
		"partials/login.html": {Data: []byte(
			`{{define "login"}}<h1>Sign in to Webmail</h1>{{if .Error}}<p id="login-error">{{.Error}}</p>{{end}}` +
				`<input type="hidden" name="csrf_token" value="{{.CSRFToken}}">{{end}}`)},
		"partials/mail.html": {Data: []byte(
			`{{define "mail"}}<h1>Webmail</h1><span class="identity">{{.Username}}</span>{{end}}`)},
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
	f.srv = New(slog.New(slog.NewTextHandler(io.Discard, nil)), ren, nil, WithAuth(AuthConfig{
		Sessions:   f.sessions,
		Vault:      fakeVault{},
		Auth:       f.auth,
		Users:      f.users,
		Failures:   f.failures,
		CookieName: "webmail_session",
		TTL:        time.Hour,
		RateWindow: time.Hour,
	}))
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
	if got := f.failures.value(); got != 1 {
		t.Errorf("failure counter = %d, want 1", got)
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

	sess := cookieNamed(t, rec, "webmail_session")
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

	sess := cookieNamed(t, rec, "webmail_session")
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
	req.AddCookie(&http.Cookie{Name: "webmail_session", Value: "sid-1"})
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
		&http.Cookie{Name: "webmail_session", Value: "sid-2"},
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
	if c := cookieNamed(t, rec, "webmail_session"); c.Value != "" || c.MaxAge >= 0 {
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
		&http.Cookie{Name: "webmail_session", Value: "sid-3"},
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
