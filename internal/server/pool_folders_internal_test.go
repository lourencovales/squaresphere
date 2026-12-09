package server

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
	"git.assilvestrar.club/lourenco/squaresphere/internal/mailbox"
	"git.assilvestrar.club/lourenco/squaresphere/internal/session"
)

// recordingPoolCloser records the users whose pools were closed, standing in
// for the registry at the logout seam.
type recordingPoolCloser struct {
	mu     sync.Mutex
	closed []string
}

func (r *recordingPoolCloser) CloseUser(username string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = append(r.closed, username)
	return nil
}

func (r *recordingPoolCloser) users() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.closed...)
}

// TestLogoutClosesUserPool proves logout hands the departing user to the pool
// seam, so their IMAP connections are released when the session ends.
func TestLogoutClosesUserPool(t *testing.T) {
	sessions := newFakeSessionStore()
	pools := &recordingPoolCloser{}
	srv := New(slog.New(slog.NewTextHandler(io.Discard, nil)), nil, nil, WithAuth(AuthConfig{
		Sessions:   sessions,
		Vault:      fakeVault{},
		Auth:       &fakeAuthenticator{},
		Users:      &fakeUserStore{username: "alice@example.org"},
		Pools:      pools,
		CookieName: "squaresphere_session",
		TTL:        time.Hour,
	}))
	if _, err := sessions.Create(t.Context(), session.Session{
		ID:                "sid-1",
		UserID:            1,
		EncryptedPassword: []byte("enc:s3cret"),
		KeyID:             "test-key",
		CSRFToken:         "csrf-1",
		ExpiresAt:         time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatalf("seed session: %v", err)
	}

	body := strings.NewReader(url.Values{"csrf_token": {"csrf-1"}}.Encode())
	req := httptest.NewRequest(http.MethodPost, "/logout", body)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(&http.Cookie{Name: "__Host-squaresphere_session", Value: "sid-1"})
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("logout status = %d, want 303", rec.Code)
	}
	if got := pools.users(); len(got) != 1 || got[0] != "alice@example.org" {
		t.Errorf("CloseUser calls = %q, want [alice@example.org]", got)
	}
}

// TestFolderNodesConvertsTree covers the IMAP-to-render conversion the folder
// adapter relies on: names, special-use roles and nesting survive.
func TestFolderNodesConvertsTree(t *testing.T) {
	nodes := folderNodes([]*imap.Folder{{
		Name:       "INBOX",
		SpecialUse: imap.SpecialUseNone,
		Children: []*imap.Folder{
			{Name: "INBOX.Work", SpecialUse: imap.SpecialUseSent},
		},
	}, {
		Name: "Trash", SpecialUse: imap.SpecialUseTrash,
	}})

	if len(nodes) != 2 {
		t.Fatalf("top-level nodes = %d, want 2", len(nodes))
	}
	if nodes[0].Name != "INBOX" || len(nodes[0].Children) != 1 {
		t.Fatalf("INBOX node = %+v, want one child", nodes[0])
	}
	if child := nodes[0].Children[0]; child.Name != "INBOX.Work" || child.SpecialUse != mailbox.SpecialUseSent {
		t.Errorf("child = %+v, want INBOX.Work with SpecialUseSent", child)
	}
	if nodes[1].SpecialUse != mailbox.SpecialUseTrash {
		t.Errorf("Trash SpecialUse = %v, want SpecialUseTrash", nodes[1].SpecialUse)
	}
	if got := folderNodes(nil); got != nil {
		t.Errorf("folderNodes(nil) = %v, want nil", got)
	}
}

// TestFolderNodesCarriesUnseenCounts proves the LIST-STATUS counts survive the
// imap→render conversion: a folder whose STATUS response reported UNSEEN 3
// renders with Unread 3, and a folder the server never reported (no
// LIST-STATUS) renders with 0 — no badge, the degradation the contract
// promises.
func TestFolderNodesCarriesUnseenCounts(t *testing.T) {
	nodes := folderNodes([]*imap.Folder{
		{Name: "INBOX", Unseen: 3},
		{Name: "Sent", Unseen: 0},
		{Name: "Unknown", SpecialUse: imap.SpecialUseNone},
	})

	if got := nodes[0].Unread; got != 3 {
		t.Errorf("INBOX Unread = %d, want 3", got)
	}
	if got := nodes[1].Unread; got != 0 {
		t.Errorf("Sent Unread = %d, want 0", got)
	}
	if got := nodes[2].Unread; got != 0 {
		t.Errorf("unknown-count folder Unread = %d, want 0", got)
	}
	// A zero-input conversion stays nil, as before.
	if got := folderNodes(nil); got != nil {
		t.Errorf("folderNodes(nil) = %v, want nil", got)
	}
}
