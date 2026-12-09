// This file drives the sent-copy path end to end against the provided mail
// server and a private Postgres schema: it logs in over the webmail, saves a
// draft, sends the same compose form, and asserts the message is filed in the
// account's \Sent special-use folder with the \Seen flag and that the saved
// draft is gone. It skips cleanly when the shared dev environment is
// unavailable, so `go test ./...` stays green without those services.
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
	"git.assilvestrar.club/lourenco/squaresphere/internal/smtp"
	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// sentCopyServer is the webmail wired to the real mail server and a private,
// freshly migrated Postgres schema, with both the SMTP transport and the
// sent-copy filer enabled.
type sentCopyServer struct {
	ts     *httptest.Server
	client *http.Client
	pool   *pgxpool.Pool
}

// newSentCopyServer builds the fully wired server. It skips when the dev
// Postgres DSN is absent.
func newSentCopyServer(t *testing.T, host string, port int, smtpHost string, smtpPort int) *sentCopyServer {
	t.Helper()
	dsn := devEnv("SQUARESPHERE_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("SQUARESPHERE_POSTGRES_DSN is not set; skipping sent-copy integration test")
	}
	ctx := t.Context()

	schema := fmt.Sprintf("sentcopy_it_%d", time.Now().UnixNano())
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
		KeyID:         "sentcopy-itest",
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
		server.WithDraftStore(server.NewPoolDraftSaver(registry, nil)),
		server.WithSentFiler(server.NewPoolSentFiler(registry, nil)),
		server.WithSender(smtp.NewClient(smtp.Config{
			Host:        smtpHost,
			Port:        smtpPort,
			TLSMode:     "starttls",
			DialTimeout: 10 * time.Second,
			Timeout:     30 * time.Second,
		})),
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

	return &sentCopyServer{ts: ts, client: client, pool: pool}
}

func (s *sentCopyServer) postForm(t *testing.T, path string, form url.Values) *http.Response {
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

// postCompose encodes the compose form as multipart and posts it to path.
func (s *sentCopyServer) postCompose(t *testing.T, path string, fields map[string]string) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for _, name := range []string{"csrf_token", "to", "cc", "bcc", "subject", "body", "body_format"} {
		if value, ok := fields[name]; ok {
			if err := mw.WriteField(name, value); err != nil {
				t.Fatalf("write field %s: %v", name, err)
			}
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, s.ts.URL+path, &buf)
	if err != nil {
		t.Fatalf("build POST %s: %v", path, err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("HX-Request", "true")
	resp, err := s.client.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	return resp
}

// loginCSRFToken fetches the login form and returns the double-submit cookie.
func (s *sentCopyServer) loginCSRFToken(t *testing.T) string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, s.ts.URL+"/login", nil)
	if err != nil {
		t.Fatalf("build GET /login: %v", err)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		t.Fatalf("GET /login: %v", err)
	}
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

// TestComposeSendCopiesToSentFolder saves a draft, sends the compose form, and
// asserts the message is filed in \Sent with \Seen while the draft is cleared.
func TestComposeSendCopiesToSentFolder(t *testing.T) {
	loadDevEnv(t)
	host := requireEnv(t, "SQUARESPHERE_IMAP_HOST")
	port, err := strconv.Atoi(requireEnv(t, "SQUARESPHERE_IMAP_PORT"))
	if err != nil {
		t.Fatalf("SQUARESPHERE_IMAP_PORT: %v", err)
	}
	smtpPort, err := strconv.Atoi(requireEnv(t, "SQUARESPHERE_SMTP_PORT"))
	if err != nil {
		t.Fatalf("SQUARESPHERE_SMTP_PORT: %v", err)
	}
	user := requireEnv(t, "SQUARESPHERE_TEST3_USER")
	pass := requireEnv(t, "SQUARESPHERE_TEST3_PASS")

	srv := newSentCopyServer(t, host, port, requireEnv(t, "SQUARESPHERE_SMTP_HOST"), smtpPort)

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

	subject := fmt.Sprintf("webmail-sentcopy-itest-%d", time.Now().UnixNano())
	body := "sent copy body " + subject
	fields := map[string]string{
		"csrf_token":  csrf,
		"to":          user,
		"subject":     subject,
		"body":        body,
		"body_format": "text",
	}

	// The subject is unique to this run; resolve the Sent mailbox through
	// discovery and clear any copy left in Sent or INBOX by a failed earlier
	// attempt before and after the assertions.
	sentFolder := resolveSentFolder(t, host, port, user, pass)
	cleanupSubject(t, host, port, user, pass, sentFolder, subject)
	t.Cleanup(func() { cleanupSubject(t, host, port, user, pass, sentFolder, subject) })
	t.Cleanup(func() { cleanupSubject(t, host, port, user, pass, "INBOX", subject) })

	// Save a draft first so the send path has a saved draft to clear.
	draft := srv.postCompose(t, "/compose/draft", fields)
	draftBody, _ := io.ReadAll(draft.Body)
	draft.Body.Close()
	if draft.StatusCode != http.StatusOK || !strings.Contains(string(draftBody), "Draft saved") {
		t.Fatalf("POST /compose/draft status = %d body %q, want a saved draft", draft.StatusCode, draftBody)
	}

	send := srv.postCompose(t, "/compose/send", fields)
	sendBody, _ := io.ReadAll(send.Body)
	send.Body.Close()
	if send.StatusCode != http.StatusOK || !strings.Contains(string(sendBody), "Message sent") {
		t.Fatalf("POST /compose/send status = %d body %q, want a sent confirmation", send.StatusCode, sendBody)
	}

	c := dialComposeIMAP(t, host, port, user, pass)

	if _, err := c.Select(sentFolder, nil).Wait(); err != nil {
		t.Fatalf("SELECT %q: %v", sentFolder, err)
	}
	uids := searchSubject(t, c, subject)
	if len(uids) != 1 {
		t.Fatalf("\\Sent holds %d copies of %q, want 1", len(uids), subject)
	}
	flags := fetchFlags(t, c, uids[0])
	if !hasFlag(flags, imapv2.FlagSeen) {
		t.Errorf("Sent copy flags = %v, want \\Seen", flags)
	}
	if got := fetchBody(t, c, uids[0]); !strings.Contains(got, body) {
		t.Errorf("Sent copy does not contain the body:\n%s", got)
	}
	expungeSubjects(t, c, subject)

	// The saved draft must be gone once the send succeeded.
	drafts := resolveDraftsFolder(t, host, port, user, pass)
	if remaining := markedDrafts(t, c, drafts, user); len(remaining) != 0 {
		t.Errorf("marked drafts after send = %d, want 0", len(remaining))
	}
}

// resolveSentFolder lists the account's mailboxes and returns the \Sent
// special-use folder name.
func resolveSentFolder(t *testing.T, host string, port int, user, pass string) string {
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
	if name, ok := sentFolderName(roots); ok {
		return name
	}
	t.Fatal("no \\Sent folder discovered")
	return ""
}

// sentFolderName walks the folder tree for the \Sent role.
func sentFolderName(folders []*imap.Folder) (string, bool) {
	for _, f := range folders {
		if f.SpecialUse == imap.SpecialUseSent {
			return f.Name, true
		}
		if name, ok := sentFolderName(f.Children); ok {
			return name, true
		}
	}
	return "", false
}

// searchSubject returns the UIDs in the selected mailbox whose Subject matches.
func searchSubject(t *testing.T, c *imapclient.Client, subject string) []imapv2.UID {
	t.Helper()
	data, err := c.UIDSearch(&imapv2.SearchCriteria{
		Header: []imapv2.SearchCriteriaHeaderField{{Key: "Subject", Value: subject}},
	}, nil).Wait()
	if err != nil {
		t.Fatalf("UID SEARCH Subject %q: %v", subject, err)
	}
	return data.AllUIDs()
}

// fetchFlags returns one message's flags.
func fetchFlags(t *testing.T, c *imapclient.Client, uid imapv2.UID) []imapv2.Flag {
	t.Helper()
	msgs, err := c.Fetch(imapv2.UIDSetNum(uid), &imapv2.FetchOptions{UID: true, Flags: true}).Collect()
	if err != nil {
		t.Fatalf("FETCH flags %d: %v", uid, err)
	}
	if len(msgs) != 1 {
		t.Fatalf("FETCH flags %d returned %d messages, want 1", uid, len(msgs))
	}
	return msgs[0].Flags
}

// hasFlag reports whether flags contains want.
func hasFlag(flags []imapv2.Flag, want imapv2.Flag) bool {
	for _, f := range flags {
		if f == want {
			return true
		}
	}
	return false
}

// fetchBody returns one message's full body.
func fetchBody(t *testing.T, c *imapclient.Client, uid imapv2.UID) string {
	t.Helper()
	section := &imapv2.FetchItemBodySection{Peek: true}
	msgs, err := c.Fetch(imapv2.UIDSetNum(uid), &imapv2.FetchOptions{
		UID:         true,
		BodySection: []*imapv2.FetchItemBodySection{section},
	}).Collect()
	if err != nil {
		t.Fatalf("FETCH body %d: %v", uid, err)
	}
	if len(msgs) != 1 {
		t.Fatalf("FETCH body %d returned %d messages, want 1", len(msgs), len(msgs))
	}
	return string(msgs[0].FindBodySection(section))
}

// expungeSubjects removes every message in the selected mailbox whose Subject
// matches, leaving other mail alone.
func expungeSubjects(t *testing.T, c *imapclient.Client, subject string) {
	t.Helper()
	uids := searchSubject(t, c, subject)
	if len(uids) == 0 {
		return
	}
	set := imapv2.UIDSetNum(uids...)
	if err := c.Store(set, &imapv2.StoreFlags{
		Op:     imapv2.StoreFlagsAdd,
		Flags:  []imapv2.Flag{imapv2.FlagDeleted},
		Silent: true,
	}, nil).Close(); err != nil {
		t.Errorf("mark %q deleted: %v", subject, err)
	}
	if err := c.UIDExpunge(set).Close(); err != nil {
		t.Errorf("expunge %q: %v", subject, err)
	}
}

// cleanupSubject removes any leftover copy of subject from folder on a fresh
// connection. It is best-effort: a cleanup failure is logged, not fatal, so it
// never masks the real assertion result.
func cleanupSubject(t *testing.T, host string, port int, user, pass, folder, subject string) {
	t.Helper()
	c, err := imapclient.DialTLS(net.JoinHostPort(host, strconv.Itoa(port)), &imapclient.Options{
		TLSConfig: &tls.Config{ServerName: host},
		Dialer:    &net.Dialer{Timeout: 10 * time.Second},
	})
	if err != nil {
		t.Logf("cleanup dial: %v", err)
		return
	}
	defer func() { _ = c.Logout().Wait() }()
	if err := c.Login(user, pass).Wait(); err != nil {
		t.Logf("cleanup login: %v", err)
		return
	}
	if _, err := c.Select(folder, nil).Wait(); err != nil {
		t.Logf("cleanup select %q: %v", folder, err)
		return
	}
	expungeSubjects(t, c, subject)
}
