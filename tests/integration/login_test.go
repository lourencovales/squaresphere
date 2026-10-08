// This file drives the login/logout flow end to end against the provided mail
// server and a private Postgres schema: GET /login issues a CSRF token, POST
// /login authenticates over IMAP and creates a server-side session, GET /mail
// is guarded, and POST /logout destroys the session. It skips cleanly when the
// shared dev environment is unavailable, so `go test ./...` stays green without
// those services. It is deliberately self-contained: it does not call the
// loaders in dev_env_test.go or imap_wrapper_test.go.
package integration

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"git.assilvestrar.club/lourenco/webmail"
	"git.assilvestrar.club/lourenco/webmail/internal/auth"
	"git.assilvestrar.club/lourenco/webmail/internal/config"
	"git.assilvestrar.club/lourenco/webmail/internal/imap"
	"git.assilvestrar.club/lourenco/webmail/internal/server"
	"git.assilvestrar.club/lourenco/webmail/internal/session"
	"git.assilvestrar.club/lourenco/webmail/internal/store"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
)

// loginEnvPath is the shared, uncommitted dev environment file. Only the path
// is referenced; credential values never enter the repository.
const loginEnvPath = "/home/claude/webmail-dev/dev.env"

// loadLoginEnv loads the dev environment, setting only variables the caller has
// not already supplied. It skips the test when the file is absent.
func loadLoginEnv(t *testing.T) {
	t.Helper()
	if os.Getenv("WEBMAIL_TEST1_USER") != "" {
		return
	}
	data, err := os.ReadFile(loginEnvPath)
	if err != nil {
		t.Skipf("dev environment unavailable: %v (see docs/dev-environment.md)", err)
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		assignment, ok := strings.CutPrefix(strings.TrimSpace(line), "export ")
		if !ok {
			continue
		}
		name, value, ok := strings.Cut(assignment, "=")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		if _, exists := os.LookupEnv(name); !exists {
			t.Setenv(name, value)
		}
	}
}

// loginServer is the running webmail wired to the real mail server and a
// private, freshly migrated Postgres schema, plus an https client with a cookie
// jar so the Secure session cookie round-trips.
type loginServer struct {
	ts     *httptest.Server
	client *http.Client
	pool   *pgxpool.Pool
}

// newLoginServer builds the server against the provided mail server at
// host:port. It skips when the dev Postgres DSN is absent.
func newLoginServer(t *testing.T, host string, port int) *loginServer {
	t.Helper()
	dsn := os.Getenv("WEBMAIL_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("WEBMAIL_POSTGRES_DSN is not set; skipping login integration test")
	}
	ctx := t.Context()

	schema := fmt.Sprintf("login_it_%d", time.Now().UnixNano())
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect admin pool: %v", err)
	}
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		admin.Close()
		t.Fatalf("create schema %s: %v", schema, err)
	}
	t.Cleanup(func() {
		dropCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.Exec(dropCtx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Errorf("drop schema %s: %v", schema, err)
		}
		admin.Close()
	})

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse dsn: %v", err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("connect test pool: %v", err)
	}
	t.Cleanup(pool.Close)

	st := store.New(pool)
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatalf("generate vault key: %v", err)
	}
	vault, err := session.NewVault(config.Session{
		KeyID:         "login-itest",
		EncryptionKey: base64.StdEncoding.EncodeToString(key),
	})
	if err != nil {
		t.Fatalf("NewVault: %v", err)
	}
	renderer, err := web.New(webmail.Templates())
	if err != nil {
		t.Fatalf("parse templates: %v", err)
	}

	srv := server.New(slog.New(slog.NewTextHandler(io.Discard, nil)), renderer, webmail.Static(),
		server.WithAuth(server.AuthConfig{
			Sessions:   session.New(pool),
			Vault:      vault,
			Auth:       auth.New(imap.Config{Host: host, Port: port, Dialer: &net.Dialer{Timeout: 10 * time.Second}}),
			Users:      st,
			Failures:   st,
			CookieName: "webmail_session",
			TTL:        time.Hour,
			RateWindow: time.Hour,
		}))

	ts := httptest.NewTLSServer(srv.Handler())
	t.Cleanup(ts.Close)

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookie jar: %v", err)
	}
	client := ts.Client()
	client.Jar = jar
	// Keep the 303 so the test can assert the redirect target instead of
	// following it transparently.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	return &loginServer{ts: ts, client: client, pool: pool}
}

func (s *loginServer) get(t *testing.T, path string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, s.ts.URL+path, nil)
	if err != nil {
		t.Fatalf("build GET %s: %v", path, err)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	return resp
}

func (s *loginServer) postForm(t *testing.T, path string, form url.Values) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, s.ts.URL+path, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatalf("build POST %s: %v", path, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.client.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	return resp
}

// csrfCookie fetches the login form and returns the CSRF cookie value.
func (s *loginServer) csrfCookie(t *testing.T) string {
	t.Helper()
	resp := s.get(t, "/login")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /login status = %d, want 200", resp.StatusCode)
	}
	u, err := url.Parse(s.ts.URL)
	if err != nil {
		t.Fatalf("parse server URL: %v", err)
	}
	for _, c := range s.client.Jar.Cookies(u) {
		if c.Name == "webmail_csrf" {
			return c.Value
		}
	}
	t.Fatal("GET /login did not set the CSRF cookie")
	return ""
}

// storedSessionCSRF reads the CSRF token persisted for a session id.
func (s *loginServer) storedSessionCSRF(t *testing.T, id string) string {
	t.Helper()
	var token string
	if err := s.pool.QueryRow(t.Context(), `SELECT csrf_token FROM sessions WHERE id = $1`, id).Scan(&token); err != nil {
		t.Fatalf("read session %q: %v", id, err)
	}
	return token
}

// sessionExists reports whether a session row is present.
func (s *loginServer) sessionExists(t *testing.T, id string) bool {
	t.Helper()
	var exists bool
	if err := s.pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM sessions WHERE id = $1)`, id).Scan(&exists); err != nil {
		t.Fatalf("check session %q: %v", id, err)
	}
	return exists
}

// devLoginCredentials returns the first test account and the mail server port.
func devLoginCredentials(t *testing.T) (host string, port int, user, pass string) {
	t.Helper()
	loadLoginEnv(t)
	host = os.Getenv("WEBMAIL_IMAP_HOST")
	user = os.Getenv("WEBMAIL_TEST1_USER")
	pass = os.Getenv("WEBMAIL_TEST1_PASS")
	port, err := strconv.Atoi(os.Getenv("WEBMAIL_IMAP_PORT"))
	if err != nil || host == "" || user == "" || pass == "" {
		t.Skip("dev mail environment is incomplete; skipping login integration test")
	}
	return host, port, user, pass
}

// TestLoginLogoutFlow logs a real account in over the webmail, lands on /mail,
// and logs out, asserting the session row and cookie lifecycle on the way.
func TestLoginLogoutFlow(t *testing.T) {
	host, port, user, pass := devLoginCredentials(t)
	srv := newLoginServer(t, host, port)

	token := srv.csrfCookie(t)

	login := srv.postForm(t, "/login", url.Values{
		"csrf_token": {token},
		"username":   {user},
		"password":   {pass},
	})
	login.Body.Close()
	if login.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /login status = %d, want 303", login.StatusCode)
	}
	if loc := login.Header.Get("Location"); loc != "/mail" {
		t.Errorf("POST /login Location = %q, want /mail", loc)
	}

	sess := sessionCookie(t, login)
	if !sess.HttpOnly || !sess.Secure || sess.SameSite != http.SameSiteLaxMode {
		t.Errorf("session cookie flags = httponly:%v secure:%v samesite:%v, want true/true/Lax",
			sess.HttpOnly, sess.Secure, sess.SameSite)
	}
	if !srv.sessionExists(t, sess.Value) {
		t.Fatalf("login did not create a session row for %q", sess.Value)
	}

	mail := srv.get(t, "/mail")
	body, _ := io.ReadAll(mail.Body)
	mail.Body.Close()
	if mail.StatusCode != http.StatusOK {
		t.Fatalf("GET /mail status = %d, want 200 (body %q)", mail.StatusCode, body)
	}
	if !strings.Contains(string(body), user) {
		t.Errorf("GET /mail body does not identify the user %q", user)
	}

	logout := srv.postForm(t, "/logout", url.Values{
		"csrf_token": {srv.storedSessionCSRF(t, sess.Value)},
	})
	logout.Body.Close()
	if logout.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /logout status = %d, want 303", logout.StatusCode)
	}
	if loc := logout.Header.Get("Location"); loc != "/login" {
		t.Errorf("POST /logout Location = %q, want /login", loc)
	}
	if srv.sessionExists(t, sess.Value) {
		t.Errorf("session row %q survived logout", sess.Value)
	}

	after := srv.get(t, "/mail")
	after.Body.Close()
	if after.StatusCode != http.StatusSeeOther {
		t.Errorf("GET /mail after logout status = %d, want 303", after.StatusCode)
	}
	if loc := after.Header.Get("Location"); loc != "/login" {
		t.Errorf("GET /mail after logout Location = %q, want /login", loc)
	}
}

// TestLoginWrongPasswordIsGenericAndCountsFailure drives a rejected LOGIN and
// asserts the generic message plus the Postgres rate-limit increment.
func TestLoginWrongPasswordIsGenericAndCountsFailure(t *testing.T) {
	host, port, user, _ := devLoginCredentials(t)
	srv := newLoginServer(t, host, port)

	token := srv.csrfCookie(t)
	resp := srv.postForm(t, "/login", url.Values{
		"csrf_token": {token},
		"username":   {user},
		"password":   {"definitely-not-the-password"},
	})
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("POST /login status = %d, want 401 (body %q)", resp.StatusCode, body)
	}
	if !strings.Contains(string(body), "Incorrect email address or password.") {
		t.Errorf("body = %q, want the generic credential error", body)
	}

	var count int
	err := srv.pool.QueryRow(t.Context(),
		`SELECT count FROM rate_limit WHERE key = $1 ORDER BY window_start DESC LIMIT 1`,
		"login:ip:127.0.0.1").Scan(&count)
	if err != nil {
		t.Fatalf("read rate_limit counter: %v", err)
	}
	if count < 1 {
		t.Errorf("rate_limit count = %d, want at least 1", count)
	}
}

// sessionCookie returns the session cookie set by a response, failing when it
// is missing.
func sessionCookie(t *testing.T, resp *http.Response) *http.Cookie {
	t.Helper()
	for _, c := range resp.Cookies() {
		if c.Name == "webmail_session" {
			return c
		}
	}
	t.Fatal("response did not set the session cookie")
	return nil
}
