// This file drives the batch-move endpoint (POST /mail/bulk/move, v1.5 ticket
// 07) over the real HTTP server: a signed-in session, the SQLite storage backend
// for the envelope cache and its mailbox index, and the in-process fake IMAP
// server. Nothing here is a stand-in for the code under test — the handler, the
// folder tree it validates the destination against, the CachedMessageStore, the
// imap.Mover and the connection registry all run their production paths — so the
// test proves the wiring as well as the flow: one UID MOVE for the selection, the
// moved rows gone from the source's cache, and the destination's index row
// dropped so its next open re-syncs.
package faketier

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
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
	"git.assilvestrar.club/lourenco/squaresphere/internal/cache"
	"git.assilvestrar.club/lourenco/squaresphere/internal/config"
	webimap "git.assilvestrar.club/lourenco/squaresphere/internal/imap"
	"git.assilvestrar.club/lourenco/squaresphere/internal/server"
	"git.assilvestrar.club/lourenco/squaresphere/internal/session"
	"git.assilvestrar.club/lourenco/squaresphere/internal/storage/sqlite"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// The session cookie the move test's client presents; the name is set on the
// server's AuthConfig rather than left to its default.
const bulkMoveCookieName = "__Host-squaresphere_session"

// bulkMoveStack is the running webmail the endpoint test drives: the HTTP server,
// the production store over the SQLite cache, and the user the session belongs to.
type bulkMoveStack struct {
	url       string
	client    *http.Client
	store     *server.CachedMessageStore
	envelopes cache.EnvelopeStore
	index     cache.IndexStore
	session   session.Session
	userID    int64
}

// startBulkMoveStack wires the server exactly as cmd/squaresphere does, over SQLite
// and the fake IMAP server, and creates a signed-in session for the fake account
// so a request can reach the guarded route.
func startBulkMoveStack(t *testing.T, fake *fakeIMAP) *bulkMoveStack {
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
		ID:                "bulk-move-session",
		UserID:            userID,
		EncryptedPassword: sealed,
		KeyID:             keyID,
		CSRFToken:         "csrf-1",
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
	// One folder source serves the sidebar and the attention folders' first-use
	// CREATE (ticket 08), so both borrow the same pooled connections.
	folderSource := server.NewPoolFolderSource(registry)
	srv := server.New(slog.New(slog.NewTextHandler(io.Discard, nil)), renderer, squaresphere.Static(),
		server.WithMessages(store),
		server.WithBulkActions(store),
		server.WithMoveProbe(registry),
		server.WithFolders(folderSource),
		server.WithAttentionFolders(folderSource),
		server.WithAuth(server.AuthConfig{
			Sessions:   sqlite.NewSessionRepository(db),
			Vault:      vault,
			Users:      users,
			CookieName: bulkMoveCookieName,
			TTL:        time.Hour,
		}),
	)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	return &bulkMoveStack{
		url:       ts.URL,
		client:    ts.Client(),
		store:     store,
		envelopes: envelopes,
		index:     index,
		session:   sess,
		userID:    userID,
	}
}

// query identifies a mailbox for the store, using the session account.
func (s *bulkMoveStack) query(mailbox string) server.MessageQuery {
	return server.MessageQuery{
		UserID:   s.userID,
		Username: fakeUser,
		Password: fakePass,
		Mailbox:  mailbox,
		Page:     1,
		PageSize: 50,
	}
}

// cachedUIDs returns the UIDs the source's cache holds, newest first.
func (s *bulkMoveStack) cachedUIDs(t *testing.T, mailbox string) []uint32 {
	t.Helper()
	page, err := s.store.ListMessages(t.Context(), s.query(mailbox), 50, 0)
	if err != nil {
		t.Fatalf("ListMessages(%q): %v", mailbox, err)
	}
	uids := make([]uint32, 0, len(page.Messages))
	for _, m := range page.Messages {
		uids = append(uids, m.UID)
	}
	return uids
}

// postMove posts the action bar's move form, as the browser would with the
// session cookie and the CSRF token the list rendered.
func (s *bulkMoveStack) postMove(t *testing.T, form url.Values) (*http.Response, string) {
	t.Helper()
	return s.postForm(t, "/mail/bulk/move", form)
}

// postForm posts one form to path over the stack's signed-in client, with the
// session cookie and the form-encoded body the browser would send.
func (s *bulkMoveStack) postForm(t *testing.T, path string, form url.Values) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, s.url+path,
		strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(&http.Cookie{Name: bulkMoveCookieName, Value: s.session.ID})
	resp, err := s.client.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	return resp, string(body)
}

// fakeServerCount returns how many messages the fake server reports in mailbox.
func fakeServerCount(t *testing.T, fake *fakeIMAP, mailbox string) uint32 {
	t.Helper()
	c := fake.dialClient(t)
	selected, err := c.Select(mailbox, nil).Wait()
	if err != nil {
		t.Fatalf("select %q: %v", mailbox, err)
	}
	return selected.NumMessages
}

// TestBulkMoveEndpointMovesTheSetAndRefreshesBothCaches proves the whole batch
// move path: the endpoint moves the selected messages in one UID MOVE, reports
// the count and the destination, drops the moved rows from the source's cache and
// invalidates the destination's index so its next open cold-syncs the messages
// the server renumbered.
func TestBulkMoveEndpointMovesTheSetAndRefreshesBothCaches(t *testing.T) {
	fake := startFakeIMAP(t)
	source, dest := "BulkMoveSource", "BulkMoveDest"
	seed := fake.dialClient(t)
	fake.createMailbox(t, seed, source)
	fake.createMailbox(t, seed, dest)
	base := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	uids := make([]uint32, 0, 3)
	for i := range 3 {
		uids = append(uids, uint32(fake.appendMessage(t, seed, source, base.Add(time.Duration(i)*time.Minute), syncMessage(i, base))))
	}

	stack := startBulkMoveStack(t, fake)
	// The destination has a cached index row before the move, so the move has
	// something to invalidate and the test can see it go.
	if _, err := stack.store.SyncFolder(t.Context(), stack.query(dest)); err != nil {
		t.Fatalf("sync destination: %v", err)
	}
	if _, err := stack.index.Get(t.Context(), stack.userID, dest); err != nil {
		t.Fatalf("destination index before the move: %v", err)
	}

	form := url.Values{
		"csrf_token": {"csrf-1"},
		"folder":     {source},
		"page":       {"1"},
		"dest":       {dest},
	}
	for _, uid := range uids[:2] {
		form.Add("uid", strconv.FormatUint(uint64(uid), 10))
	}
	resp, body := stack.postMove(t, form)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /mail/bulk/move status = %d, want 200 (body: %s)", resp.StatusCode, body)
	}
	if !strings.Contains(body, "Moved 2 messages to "+dest+".") {
		t.Errorf("the response does not name the count and destination:\n%s", body)
	}
	if !strings.Contains(body, `class="message-list"`) {
		t.Errorf("the move did not re-render the list:\n%s", body)
	}

	// The source's cache holds only the message that was not selected.
	if got := stack.cachedUIDs(t, source); len(got) != 1 || got[0] != uids[2] {
		t.Errorf("source cache holds %v after the move, want the unselected uid %d", got, uids[2])
	}

	// The destination's index row is gone, so its next open cold-syncs.
	if _, err := stack.index.Get(t.Context(), stack.userID, dest); err == nil {
		t.Error("destination index row survived the move; want it invalidated")
	} else if !errors.Is(err, cache.ErrNotFound) {
		t.Fatalf("destination index after the move: %v, want cache.ErrNotFound", err)
	}
	if _, err := stack.store.SyncFolder(t.Context(), stack.query(dest)); err != nil {
		t.Fatalf("re-sync destination: %v", err)
	}
	if got := stack.cachedUIDs(t, dest); len(got) != 2 {
		t.Errorf("destination cache holds %d rows after its re-sync, want the 2 moved messages", len(got))
	}
}

// TestBulkMoveEndpointRefusesAFolderOutsideTheTree proves the endpoint validates
// the destination against the account's real folder tree: a hand-made request
// naming a folder that does not exist is refused and nothing moves.
func TestBulkMoveEndpointRefusesAFolderOutsideTheTree(t *testing.T) {
	fake := startFakeIMAP(t)
	source := "BulkMoveRefuseSource"
	seed := fake.dialClient(t)
	fake.createMailbox(t, seed, source)
	base := time.Date(2026, 3, 3, 9, 0, 0, 0, time.UTC)
	uid := fake.appendMessage(t, seed, source, base, syncMessage(0, base))

	stack := startBulkMoveStack(t, fake)
	if _, err := stack.store.SyncFolder(t.Context(), stack.query(source)); err != nil {
		t.Fatalf("sync source: %v", err)
	}
	if got := stack.cachedUIDs(t, source); len(got) != 1 || got[0] != uint32(uid) {
		t.Fatalf("source cache holds %v before the move, want [%d]", got, uid)
	}

	_, body := stack.postMove(t, url.Values{
		"csrf_token": {"csrf-1"},
		"folder":     {source},
		"page":       {"1"},
		"dest":       {"NoSuchFolder"},
		"uid":        {strconv.FormatUint(uint64(uid), 10)},
	})

	if !strings.Contains(body, "not in the folder list") {
		t.Errorf("the endpoint does not explain the refusal:\n%s", body)
	}
	if got := stack.cachedUIDs(t, source); len(got) != 1 || got[0] != uint32(uid) {
		t.Errorf("source cache holds %v after the refusal, want the message untouched", got)
	}
	if got := fakeServerCount(t, fake, source); got != 1 {
		t.Errorf("server reports %d messages in the source after the refusal, want 1", got)
	}
}
