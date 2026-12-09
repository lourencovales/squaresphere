// This file drives compose draft save end to end against the provided mail
// server and a private Postgres schema: it logs in over the webmail, POSTs the
// compose draft form, and reads the stored draft back out of \Drafts over IMAP.
// A second save must replace the first, not accumulate a copy. It skips cleanly
// when the shared dev environment is unavailable, so `go test ./...` stays green
// without those services. It is deliberately self-contained: it does not call
// the helpers in login_test.go.
package integration

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	imapv2 "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/jackc/pgx/v5/pgxpool"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/auth"
	"git.assilvestrar.club/lourenco/squaresphere/internal/config"
	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
	"git.assilvestrar.club/lourenco/squaresphere/internal/server"
	"git.assilvestrar.club/lourenco/squaresphere/internal/session"
	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// composeTestServer is the webmail wired to the real mail server and a private,
// freshly migrated Postgres schema, plus an https client with a cookie jar so
// the Secure session cookie round-trips.
type composeTestServer struct {
	ts     *httptest.Server
	client *http.Client
	pool   *pgxpool.Pool
}

// newComposeTestServer builds the compose-wired server against host:port. It
// skips when the dev Postgres DSN is absent.
func newComposeTestServer(t *testing.T, host string, port int) *composeTestServer {
	t.Helper()
	dsn := devEnv("SQUARESPHERE_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("SQUARESPHERE_POSTGRES_DSN is not set; skipping compose integration test")
	}
	ctx := t.Context()

	schema := fmt.Sprintf("compose_it_%d", time.Now().UnixNano())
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
		KeyID:         "compose-itest",
		EncryptionKey: base64.StdEncoding.EncodeToString(key),
	})
	if err != nil {
		t.Fatalf("NewVault: %v", err)
	}
	renderer, err := web.New(squaresphere.Templates())
	if err != nil {
		t.Fatalf("parse templates: %v", err)
	}

	registry, err := imap.NewRegistry(
		imap.Config{Host: host, Port: port},
		imap.RegistryOptions{Pool: imap.PoolOptions{MaxConns: 2}},
	)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	t.Cleanup(func() { _ = registry.Close() })

	srv := server.New(slog.New(slog.NewTextHandler(io.Discard, nil)), renderer, squaresphere.Static(),
		server.WithFolders(server.NewPoolFolderSource(registry)),
		server.WithDraftStore(server.NewPoolDraftSaver(registry, nil)),
		server.WithMessageSource(server.NewPoolMessageSource(registry)),
		server.WithAuth(server.AuthConfig{
			Sessions:   session.New(pool),
			Vault:      vault,
			Auth:       auth.New(imap.Config{Host: host, Port: port, Dialer: &net.Dialer{Timeout: 10 * time.Second}}),
			Users:      st,
			Failures:   st,
			Pools:      registry,
			CookieName: "squaresphere_session",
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
	// Keep the 303 so the test can read the redirect target.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	return &composeTestServer{ts: ts, client: client, pool: pool}
}

func (s *composeTestServer) get(t *testing.T, path string) *http.Response {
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

func (s *composeTestServer) postForm(t *testing.T, path string, form url.Values) *http.Response {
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

// postDraft encodes the compose draft form as multipart and posts it.
func (s *composeTestServer) postDraft(t *testing.T, fields map[string]string) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	// Deterministic field order keeps the request reproducible.
	for _, name := range []string{"csrf_token", "to", "cc", "bcc", "subject", "body", "body_format", "in_reply_to", "references"} {
		if value, ok := fields[name]; ok {
			if err := mw.WriteField(name, value); err != nil {
				t.Fatalf("write field %s: %v", name, err)
			}
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, s.ts.URL+"/compose/draft", &buf)
	if err != nil {
		t.Fatalf("build draft POST: %v", err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("HX-Request", "true")
	resp, err := s.client.Do(req)
	if err != nil {
		t.Fatalf("POST /compose/draft: %v", err)
	}
	return resp
}

// loginCSRFToken fetches the login form and returns the double-submit cookie.
func (s *composeTestServer) loginCSRFToken(t *testing.T) string {
	t.Helper()
	resp := s.get(t, "/login")
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /login status = %d, want 200", resp.StatusCode)
	}
	u, err := url.Parse(s.ts.URL)
	if err != nil {
		t.Fatalf("parse server URL: %v", err)
	}
	for _, c := range s.client.Jar.Cookies(u) {
		if c.Name == "__Host-squaresphere_csrf" {
			return c.Value
		}
	}
	t.Fatal("GET /login did not set the CSRF cookie")
	return ""
}

// TestComposeDraftRoundTrip saves a draft through the compose UI, reads it back
// out of \Drafts over IMAP, saves again, and proves the second save replaced the
// first rather than accumulating a copy.
func TestComposeDraftRoundTrip(t *testing.T) {
	loadDevEnv(t)
	host := requireEnv(t, "SQUARESPHERE_IMAP_HOST")
	port, err := strconv.Atoi(requireEnv(t, "SQUARESPHERE_IMAP_PORT"))
	if err != nil {
		t.Fatalf("SQUARESPHERE_IMAP_PORT: %v", err)
	}
	user := requireEnv(t, "SQUARESPHERE_TEST3_USER")
	pass := requireEnv(t, "SQUARESPHERE_TEST3_PASS")

	srv := newComposeTestServer(t, host, port)

	token := srv.loginCSRFToken(t)
	login := srv.postForm(t, "/login", url.Values{
		"csrf_token": {token},
		"username":   {user},
		"password":   {pass},
	})
	login.Body.Close()
	if login.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /login status = %d, want 303", login.StatusCode)
	}
	sess := sessionCookie(t, login)

	var csrf string
	if err := srv.pool.QueryRow(t.Context(),
		`SELECT csrf_token FROM sessions WHERE id = $1`, sess.Value).Scan(&csrf); err != nil {
		t.Fatalf("read session CSRF token: %v", err)
	}

	save := func(subject, body string) {
		t.Helper()
		resp := srv.postDraft(t, map[string]string{
			"csrf_token":  csrf,
			"to":          user,
			"subject":     subject,
			"body":        body,
			"body_format": "text",
		})
		defer resp.Body.Close()
		got, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("POST /compose/draft status = %d, want 200 (body %q)", resp.StatusCode, got)
		}
		if !strings.Contains(string(got), "Draft saved") {
			t.Fatalf("draft save did not confirm: %q", got)
		}
	}

	save("Compose round-trip one", "first draft body")

	drafts := resolveDraftsFolder(t, host, port, user, pass)
	c := dialComposeIMAP(t, host, port, user, pass)

	uids := markedDrafts(t, c, drafts, user)
	if len(uids) != 1 {
		t.Fatalf("marked drafts after first save = %d, want 1", len(uids))
	}
	first := draftBody(t, c, uids[0])
	if !strings.Contains(first, "first draft body") {
		t.Errorf("stored draft does not contain the saved body:\n%s", first)
	}
	if !strings.Contains(first, "Compose round-trip one") {
		t.Errorf("stored draft does not contain the saved subject:\n%s", first)
	}

	save("Compose round-trip two", "second draft body")

	uids = markedDrafts(t, c, drafts, user)
	if len(uids) != 1 {
		t.Fatalf("marked drafts after second save = %d, want 1 (replace, not accumulate)", len(uids))
	}
	second := draftBody(t, c, uids[0])
	if !strings.Contains(second, "second draft body") {
		t.Errorf("replaced draft does not contain the new body:\n%s", second)
	}
	if strings.Contains(second, "first draft body") {
		t.Errorf("replaced draft still contains the old body:\n%s", second)
	}

	// Leave the account clean.
	set := imapv2.UIDSetNum(uids...)
	if err := c.Store(set, &imapv2.StoreFlags{
		Op:     imapv2.StoreFlagsAdd,
		Flags:  []imapv2.Flag{imapv2.FlagDeleted},
		Silent: true,
	}, nil).Close(); err != nil {
		t.Errorf("mark test draft deleted: %v", err)
	}
	if err := c.UIDExpunge(set).Close(); err != nil {
		t.Errorf("expunge test draft: %v", err)
	}
}

// resolveDraftsFolder lists the account's mailboxes and returns the \Drafts
// special-use folder name.
func resolveDraftsFolder(t *testing.T, host string, port int, user, pass string) string {
	t.Helper()
	c, err := imap.Dial(imap.Config{Host: host, Port: port, Dialer: &net.Dialer{Timeout: 10 * time.Second}})
	if err != nil {
		t.Fatalf("dial IMAP: %v", err)
	}
	defer c.Close()
	if err := c.Login(user, pass); err != nil {
		t.Fatalf("login %s: %v", user, err)
	}
	roots, err := c.ListFolders()
	if err != nil {
		t.Fatalf("ListFolders: %v", err)
	}
	if name, ok := draftsFolderName(roots); ok {
		return name
	}
	t.Fatal("no \\Drafts folder discovered")
	return ""
}

// draftsFolderName walks the folder tree for the \Drafts role.
func draftsFolderName(folders []*imap.Folder) (string, bool) {
	for _, f := range folders {
		if f.SpecialUse == imap.SpecialUseDrafts {
			return f.Name, true
		}
		if name, ok := draftsFolderName(f.Children); ok {
			return name, true
		}
	}
	return "", false
}

// dialComposeIMAP opens an authenticated connection for the verification reads.
func dialComposeIMAP(t *testing.T, host string, port int, user, pass string) *imapclient.Client {
	t.Helper()
	c, err := imapclient.DialTLS(net.JoinHostPort(host, strconv.Itoa(port)), &imapclient.Options{
		TLSConfig: &tls.Config{ServerName: host},
		Dialer:    &net.Dialer{Timeout: 10 * time.Second},
	})
	if err != nil {
		t.Fatalf("dial IMAP: %v", err)
	}
	t.Cleanup(func() {
		if err := c.Logout().Wait(); err != nil {
			t.Logf("logout: %v", err)
		}
	})
	if err := c.Login(user, pass).Wait(); err != nil {
		t.Fatalf("login %s: %v", user, err)
	}
	return c
}

// markedDrafts selects folder and returns the UIDs of messages carrying the
// webmail draft marker, which is what ReplaceDraft searches for to overwrite.
func markedDrafts(t *testing.T, c *imapclient.Client, folder, marker string) []imapv2.UID {
	t.Helper()
	if _, err := c.Select(folder, nil).Wait(); err != nil {
		t.Fatalf("SELECT %q: %v", folder, err)
	}
	data, err := c.UIDSearch(&imapv2.SearchCriteria{
		Header: []imapv2.SearchCriteriaHeaderField{{Key: imap.DraftMarkerHeader, Value: marker}},
	}, nil).Wait()
	if err != nil {
		t.Fatalf("UID SEARCH draft marker: %v", err)
	}
	return data.AllUIDs()
}

// draftBody fetches the full body of one draft for content assertions.
func draftBody(t *testing.T, c *imapclient.Client, uid imapv2.UID) string {
	t.Helper()
	section := &imapv2.FetchItemBodySection{Peek: true}
	msgs, err := c.Fetch(imapv2.UIDSetNum(uid), &imapv2.FetchOptions{
		UID:         true,
		BodySection: []*imapv2.FetchItemBodySection{section},
	}).Collect()
	if err != nil {
		t.Fatalf("FETCH draft %d: %v", uid, err)
	}
	if len(msgs) != 1 {
		t.Fatalf("FETCH draft %d returned %d messages, want 1", uid, len(msgs))
	}
	return string(msgs[0].FindBodySection(section))
}
