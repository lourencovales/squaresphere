// Package faketier is the hermetic, in-process fake tier that `go test ./...`
// runs with no external services. It stands up an in-process IMAP server
// (go-imap's imapserver + imapmemserver) and an in-process SMTP submission
// server (go-smtp), both over loopback TLS, and drives the webmail's real
// client code paths against them: internal/imap's wrapper, pool, watcher, sync,
// delete, search, drafts/Sent append and part download, plus internal/smtp's
// submission client.
//
// The tier is deliberately separate from tests/integration: it never reads
// /home/claude/webmail-dev/dev.env, so it always runs in hosted CI where no dev
// stack exists. tests/integration stays the pre-release gate for the paths the
// fakes cannot cover — CONDSTORE CHANGEDSINCE, QUOTA and true LIST (SPECIAL-USE)
// discovery. See README.md for the covered/uncovered split.
//
// This file holds the IMAP half of the harness; fakesmtp_test.go holds the SMTP
// half and fakeenv_test.go the shared TLS/seed helpers.
package faketier

import (
	"crypto/tls"
	"net"
	"strconv"
	"testing"
	"time"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"

	webimap "git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// fakeUser and fakePass are the single provisioned account every fake-tier test
// authenticates as. They are not secrets: the fake runs on loopback only.
const (
	fakeUser = "fake-user@example.test"
	fakePass = "fake-pass"
)

// fakeIMAP is a running in-process IMAP server over implicit TLS. It exposes
// the loopback address and a client TLS config that trusts its self-signed
// certificate, so a test can point internal/imap's Config at it exactly as it
// would a real server. The TLS material lives in fakeenv_test.go.
type fakeIMAP struct {
	host string
	port int
	tls  *tls.Config
}

// fakeIMAPCaps is what the fake-tier IMAP server advertises: IMAP4rev1 plus the
// extensions the fakes can honour and the client needs a capability probe for —
// UIDPLUS (UID EXPUNGE), IDLE, and MOVE (RFC 6851, UID MOVE). CONDSTORE, QUOTA
// and SPECIAL-USE are deliberately absent: the fake cannot serve them, so the
// client takes its non-CONDSTORE and name-heuristic paths, and the real-stack
// suite covers the rest (ticket 23).
var fakeIMAPCaps = goimap.CapSet{
	goimap.CapIMAP4rev1: {},
	goimap.CapUIDPlus:   {},
	goimap.CapIdle:      {},
	goimap.CapMove:      {},
}

// startFakeIMAP starts an imapmemserver-backed IMAP server advertising
// fakeIMAPCaps, seeds the standard mailboxes (INBOX plus the conventionally-named
// Drafts/Sent/Trash the client discovers by name), and returns it. The server is
// closed when the test ends.
func startFakeIMAP(t *testing.T) *fakeIMAP {
	t.Helper()
	return startFakeIMAPWithCaps(t, fakeIMAPCaps)
}

// startFakeIMAPWithCaps starts the fake server advertising exactly caps, so a
// test can drop an extension and prove the client refuses rather than falls back.
func startFakeIMAPWithCaps(t *testing.T, caps goimap.CapSet) *fakeIMAP {
	t.Helper()

	serverTLS, clientTLS := selfSignedTLS(t)

	mem := imapmemserver.New()
	user := imapmemserver.NewUser(fakeUser, fakePass)
	for _, name := range []string{"INBOX", "Drafts", "Sent", "Trash"} {
		if err := user.Create(name, nil); err != nil {
			t.Fatalf("create fake mailbox %q: %v", name, err)
		}
	}
	mem.AddUser(user)

	// Advertise exactly what the fakes can honour. imapmemserver implements
	// MOVE, so UID MOVE runs its real path.
	srv := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return mem.NewSession(), nil, nil
		},
		Caps: caps,
	})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	tlsLn := tls.NewListener(ln, serverTLS)
	go func() { _ = srv.Serve(tlsLn) }()
	t.Cleanup(func() { _ = srv.Close() })

	host, portStr, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatalf("split addr: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("parse port: %v", err)
	}
	return &fakeIMAP{host: host, port: port, tls: clientTLS}
}

// addr is the loopback host:port the server listens on.
func (f *fakeIMAP) addr() string { return net.JoinHostPort(f.host, strconv.Itoa(f.port)) }

// config is the internal/imap configuration pointing at the fake, with a TLS
// config that trusts its self-signed certificate.
func (f *fakeIMAP) config() webimap.Config {
	return webimap.Config{Host: f.host, Port: f.port, TLSConfig: f.tls}
}

// dialClient opens a raw authenticated go-imap client against the fake. Tests
// use it to seed mailbox state (CREATE/APPEND) independently of the client
// under test. It is closed at cleanup.
func (f *fakeIMAP) dialClient(t *testing.T) *imapclient.Client {
	t.Helper()
	c, err := imapclient.DialTLS(f.addr(), &imapclient.Options{
		TLSConfig: f.tls,
		Dialer:    &net.Dialer{Timeout: 10 * time.Second},
	})
	if err != nil {
		t.Fatalf("dial fake IMAP %s: %v", f.addr(), err)
	}
	t.Cleanup(func() { _ = c.Logout() })
	if err := c.Login(fakeUser, fakePass).Wait(); err != nil {
		t.Fatalf("login fake user: %v", err)
	}
	return c
}

// createMailbox creates the named mailbox, ignoring an already-exists error, so
// a test can seed a scratch mailbox idempotently.
func (f *fakeIMAP) createMailbox(t *testing.T, c *imapclient.Client, name string) {
	t.Helper()
	if err := c.Create(name, nil).Wait(); err != nil {
		_ = c.Delete(name).Wait()
		if err := c.Create(name, nil).Wait(); err != nil {
			t.Fatalf("create mailbox %q: %v", name, err)
		}
	}
}

// appendMessage APPENDs one raw message to mailbox through the given client and
// returns the UID the server assigned. It carries an explicit internal date so
// tests can control newest-first ordering.
func (f *fakeIMAP) appendMessage(t *testing.T, c *imapclient.Client, mailbox string, when time.Time, raw []byte) goimap.UID {
	t.Helper()
	cmd := c.Append(mailbox, int64(len(raw)), &goimap.AppendOptions{Time: when})
	if _, err := cmd.Write(raw); err != nil {
		t.Fatalf("append to %q: %v", mailbox, err)
	}
	if err := cmd.Close(); err != nil {
		t.Fatalf("append close: %v", err)
	}
	data, err := cmd.Wait()
	if err != nil {
		t.Fatalf("append wait: %v", err)
	}
	return data.UID
}
