// This file measures the IMAP fan-out one webmail request causes (review
// finding 5). It drives the real HTTP handlers over a signed-in session, with
// the envelope cache in SQLite and internal/imap's registry, pool and client
// talking to the in-process go-imap server — so the pooled command count is the
// count a Dovecot round trip would pay for, not a faked socket's.
//
// The numbers are asserted only as a floor (a list cannot be zero commands) and
// reported with t.Logf: they are a measurement, and a brittle upper bound here
// would fail on an unrelated extra SELECT rather than on a regression. The
// per-route figures are recorded in the instrumentation commit's message.
package faketier

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere"

	"git.assilvestrar.club/lourenco/squaresphere/internal/config"
	webimap "git.assilvestrar.club/lourenco/squaresphere/internal/imap"
	"git.assilvestrar.club/lourenco/squaresphere/internal/server"
	"git.assilvestrar.club/lourenco/squaresphere/internal/session"
	"git.assilvestrar.club/lourenco/squaresphere/internal/storage/sqlite"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// trafficCookieName is the session cookie the traffic stack's client presents,
// including the __Host- prefix the server always applies (the configured name
// is the suffix).
const trafficCookieName = "__Host-squaresphere_session"

// trafficCSRF is the CSRF token the stack's session carries, posted by the
// writes it drives.
const trafficCSRF = "csrf-traffic"

// trafficStack is the running webmail the traffic test drives: its router, the
// session cookie a request needs, and the cached message rows the list renders.
type trafficStack struct {
	handler http.Handler
	cookie  *http.Cookie
}

// trafficCounts is what one request cost in IMAP terms.
type trafficCounts struct {
	status   int
	commands int64
	acquires int64
}

// String renders a count the way the test reports it: commands and acquires,
// which is what a pessimistic round-trip estimate multiplies by RTT.
func (c trafficCounts) String() string {
	return fmt.Sprintf("status=%d commands=%d acquires=%d", c.status, c.commands, c.acquires)
}

// startTrafficStack wires the server as cmd/squaresphere does — registry, cached
// message store, search store, folder source, message opener, actions — over
// SQLite and the fake IMAP server, creates a signed-in session, and seeds INBOX
// with enough messages for a second page.
func startTrafficStack(t *testing.T, fake *fakeIMAP) *trafficStack {
	t.Helper()
	ctx := t.Context()

	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "squaresphere.sqlite3"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(db.Close)
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate sqlite: %v", err)
	}

	users := sqlite.NewStore(db)
	userID, err := users.EnsureUser(ctx, fakeUser)
	if err != nil {
		t.Fatalf("EnsureUser: %v", err)
	}

	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatalf("generate vault key: %v", err)
	}
	vault, err := session.NewVault(config.Session{
		KeyID:         "fake-tier",
		EncryptionKey: base64.StdEncoding.EncodeToString(key),
	})
	if err != nil {
		t.Fatalf("NewVault: %v", err)
	}
	sealed, keyID, err := vault.Encrypt(fakePass, strconv.FormatInt(userID, 10))
	if err != nil {
		t.Fatalf("seal password: %v", err)
	}
	sess, err := sqlite.NewSessionRepository(db).Create(ctx, session.Session{
		ID:                "traffic-session",
		UserID:            userID,
		EncryptedPassword: sealed,
		KeyID:             keyID,
		CSRFToken:         trafficCSRF,
		UserAgent:         "fake-tier",
		ExpiresAt:         time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	registry, err := webimap.NewRegistry(fake.config(), webimap.RegistryOptions{
		Pool: webimap.PoolOptions{MaxConns: 2},
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	t.Cleanup(func() { _ = registry.Close() })

	envelopes := sqlite.NewEnvelopeRepository(db)
	index := sqlite.NewIndexRepository(db)
	store := server.NewCachedMessageStore(registry, index, envelopes)

	renderer, err := web.New(squaresphere.Templates())
	if err != nil {
		t.Fatalf("parse templates: %v", err)
	}
	srv := server.New(slog.New(slog.NewTextHandler(io.Discard, nil)), renderer, squaresphere.Static(),
		server.WithMessages(store),
		server.WithBulkActions(store),
		server.WithMessageActions(store),
		server.WithMoveProbe(registry),
		server.WithFolders(server.NewPoolFolderSource(registry)),
		server.WithMessageSource(server.NewPoolMessageSource(registry)),
		server.WithSearch(server.NewCachedSearchStore(registry, index, envelopes)),
		server.WithAuth(server.AuthConfig{
			Sessions:   sqlite.NewSessionRepository(db),
			Vault:      vault,
			Users:      users,
			CookieName: trafficCookieName,
			TTL:        time.Hour,
		}),
	)

	return &trafficStack{
		handler: srv.Handler(),
		cookie:  &http.Cookie{Name: trafficCookieName, Value: sess.ID},
	}
}

// seedTrafficINBOX appends count small messages to INBOX, oldest first, so the
// list's newest-first page 1 and page 2 are both full.
func seedTrafficINBOX(t *testing.T, fake *fakeIMAP, count int) []uint32 {
	t.Helper()
	client := fake.dialClient(t)
	uids := make([]uint32, 0, count)
	base := time.Now().Add(-time.Duration(count) * time.Minute)
	for i := range count {
		raw := fmt.Sprintf("From: sender%d@example.test\r\nTo: %s\r\nSubject: message %d\r\n"+
			"Date: %s\r\nMessage-ID: <msg%d@example.test>\r\nContent-Type: text/plain\r\n\r\nbody %d\r\n",
			i, fakeUser, i, base.Add(time.Duration(i)*time.Minute).Format(time.RFC1123Z), i, i)
		uids = append(uids, uint32(fake.appendMessage(t, client, "INBOX", base.Add(time.Duration(i)*time.Minute), []byte(raw))))
	}
	return uids
}

// do runs one request through the real router with a fresh traffic counter in
// its context and returns what it cost. The counter is installed here rather
// than by the server because the router is the one seam every route shares.
func (s *trafficStack) do(t *testing.T, method, target string, form url.Values) trafficCounts {
	t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req := httptest.NewRequest(method, target, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.AddCookie(s.cookie)
	req.Header.Set("HX-Request", "true")

	counter := webimap.NewTrafficCounter()
	req = req.WithContext(webimap.WithTrafficCounter(req.Context(), counter))

	rec := httptest.NewRecorder()
	s.handler.ServeHTTP(rec, req)
	return trafficCounts{status: rec.Code, commands: counter.Commands(), acquires: counter.Acquires()}
}

// TestRequestTrafficPerRoute measures the pooled IMAP commands and pool acquires
// each mail route costs once its folder is warm. It is the instrument review
// finding 5 asked for: the cache-miss path is excluded by a warm-up request, so
// the numbers are the steady-state cost a user's second visit pays.
func TestRequestTrafficPerRoute(t *testing.T) {
	fake := startFakeIMAP(t)
	uids := seedTrafficINBOX(t, fake, 60)
	stack := startTrafficStack(t, fake)

	// Warm-up: dials, logs in, cold-syncs INBOX into the envelope cache. Its cost
	// is deliberately not reported — it is the first-visit path, not the fan-out
	// this test is about.
	warm := stack.do(t, http.MethodGet, "/mail", nil)
	if warm.status != http.StatusOK {
		t.Fatalf("warm-up GET /mail: %s", warm)
	}
	t.Logf("warm-up GET /mail (cold sync): %s", warm)

	openUID := int(uids[len(uids)-1])
	cases := []struct {
		name   string
		method string
		target string
		form   url.Values
	}{
		{name: "list page 1", method: http.MethodGet, target: "/mail"},
		{name: "list page 2", method: http.MethodGet, target: "/mail?page=2"},
		{name: "open message", method: http.MethodGet, target: fmt.Sprintf("/mail/message?folder=INBOX&uid=%d", openUID)},
		{name: "search", method: http.MethodGet, target: "/mail/search?q=message"},
		{
			name:   "flag toggle",
			method: http.MethodPost,
			target: fmt.Sprintf("/mail/message/flag?folder=INBOX&uid=%d", openUID),
			form:   url.Values{"csrf_token": {trafficCSRF}, "flagged": {"1"}},
		},
	}
	for _, tc := range cases {
		got := stack.do(t, tc.method, tc.target, tc.form)
		if got.status != http.StatusOK {
			t.Errorf("%s: %s", tc.name, got)
			continue
		}
		if got.commands == 0 {
			t.Errorf("%s: measured 0 commands, so the counter is not reaching the pool", tc.name)
		}
		t.Logf("%s: %s", tc.name, got)
	}
}

// TestTrafficCounterAttributesPerRequest proves the counter is a per-request
// measurement and not a process-wide tally: two requests over the same warm pool
// each report their own commands, and an idle request that touches no connection
// reports none.
func TestTrafficCounterAttributesPerRequest(t *testing.T) {
	fake := startFakeIMAP(t)
	seedTrafficINBOX(t, fake, 3)
	stack := startTrafficStack(t, fake)

	if warm := stack.do(t, http.MethodGet, "/mail", nil); warm.status != http.StatusOK {
		t.Fatalf("warm-up GET /mail: %s", warm)
	}

	first := stack.do(t, http.MethodGet, "/mail?page=1", nil)
	second := stack.do(t, http.MethodGet, "/mail?page=1", nil)
	if first.commands == 0 || second.commands == 0 {
		t.Fatalf("a warm list reported no IMAP work: first %s, second %s", first, second)
	}
	// The pool is warm after the first list, so the second must not re-dial: a
	// per-request counter would otherwise report the first request's commands.
	if second.commands > first.commands*2 {
		t.Fatalf("second warm list cost more than twice the first: first %s, second %s", first, second)
	}

	// A route that touches no IMAP at all — the settings page reads SQLite only —
	// must report zero, which is what proves nothing is leaking across requests.
	idle := stack.do(t, http.MethodGet, "/settings", nil)
	if idle.status != http.StatusOK {
		t.Fatalf("GET /settings: %s", idle)
	}
	if idle.commands != 0 || idle.acquires != 0 {
		t.Fatalf("settings request reported IMAP work: %s", idle)
	}

	ctx, counter := webimap.StartTraffic(context.Background())
	if got := webimap.StartTraffic; got == nil {
		t.Fatal("StartTraffic is nil")
	}
	if _, again := webimap.StartTraffic(ctx); again != counter {
		t.Fatal("StartTraffic attached a second counter to a context that already carries one")
	}
}
