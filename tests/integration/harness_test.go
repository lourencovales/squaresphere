// This file is the shared harness every integration file uses: one
// dev-environment loader (loadDevEnv in dev_env_test.go), one per-lane account
// resolver, one authenticated IMAP dialer and one scratch-mailbox helper whose
// cleanup opens its own connection so it still runs when a test has lost its
// client. Keeping the lane and cleanup logic in one place is what lets the
// suite run as one command without a test's IDLE/EXPUNGE traffic disturbing a
// sibling on another lane.
package integration

import (
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

// runToken identifies this test process. It is folded into every scratch
// mailbox name so a second `go test` process sharing the same dev accounts
// cannot create, delete or append to the mailbox this process is using.
var runToken = func() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.Itoa(os.Getpid())
	}
	return hex.EncodeToString(b[:])
}()

// scratchName returns a per-process unique name for a scratch mailbox, so tests
// can keep a stable base name while their mailboxes stay isolated from any
// parallel run against the same accounts.
func scratchName(base string) string { return base + "-" + runToken }

// lane is one of the three provisioned test mailboxes. A test picks the lane it
// owns so APPEND/DELETE/IDLE traffic stays inside one account.
type lane int

const (
	lane1 lane = 1
	lane2 lane = 2
	lane3 lane = 3
)

// account is one provisioned test mailbox: its IMAP coordinates and the
// credentials loaded from the shared dev environment.
type account struct {
	lane lane
	host string
	port int
	user string
	pass string
}

// addr is the host:port the account's IMAP server listens on.
func (a account) addr() string { return net.JoinHostPort(a.host, strconv.Itoa(a.port)) }

// accountFor loads the shared dev environment and returns the IMAP coordinates
// and credentials for the given lane, skipping the test when the environment
// file is absent (see loadDevEnv).
func accountFor(t *testing.T, l lane) account {
	t.Helper()
	loadDevEnv(t)
	acct := account{
		lane: l,
		host: devEnv("SQUARESPHERE_IMAP_HOST"),
		user: devEnv(fmt.Sprintf("SQUARESPHERE_TEST%d_USER", l)),
		pass: devEnv(fmt.Sprintf("SQUARESPHERE_TEST%d_PASS", l)),
	}
	if acct.host == "" {
		t.Fatal("SQUARESPHERE_IMAP_HOST is not set")
	}
	port, err := strconv.Atoi(devEnv("SQUARESPHERE_IMAP_PORT"))
	if err != nil {
		t.Fatalf("SQUARESPHERE_IMAP_PORT: %v", err)
	}
	acct.port = port
	if acct.user == "" || acct.pass == "" {
		t.Fatalf("dev environment is missing credentials for lane test%d", l)
	}
	return acct
}

// dialAccount opens an authenticated implicit-TLS IMAP connection as the
// account and logs it out at test cleanup.
func dialAccount(t *testing.T, acct account) *imapclient.Client {
	t.Helper()
	c, err := imapclient.DialTLS(acct.addr(), &imapclient.Options{
		TLSConfig: &tls.Config{ServerName: acct.host},
		Dialer:    &net.Dialer{Timeout: 10 * time.Second},
	})
	if err != nil {
		t.Fatalf("dial IMAP %s: %v", acct.addr(), err)
	}
	t.Cleanup(func() {
		if err := c.Logout().Wait(); err != nil {
			t.Logf("logout %s: %v", acct.user, err)
		}
	})
	if err := c.Login(acct.user, acct.pass).Wait(); err != nil {
		t.Fatalf("login %s: %v", acct.user, err)
	}
	return c
}

// scratchMailbox recreates the named mailbox on the account and registers
// cleanup that expunges and deletes it through a separate connection, so the
// mailbox is removed even if the test has dropped its own client. The name is
// returned for SELECT/APPEND.
func scratchMailbox(t *testing.T, acct account, name string) string {
	t.Helper()
	c := dialAccount(t, acct)
	if err := c.Delete(name).Wait(); err != nil {
		t.Logf("delete pre-existing %q: %v", name, err)
	}
	if err := c.Create(name, nil).Wait(); err != nil {
		t.Fatalf("create scratch mailbox %q: %v", name, err)
	}
	t.Cleanup(func() { removeMailbox(t, acct.host, acct.port, acct.user, acct.pass, name) })
	return name
}

// removeMailbox expunges every message in the named mailbox and deletes it,
// opening its own connection so cleanup still runs when the test connection is
// gone. A failure to dial, log in or select is logged and treated as "already
// cleaned up": a half-torn-down scratch mailbox must not fail the test.
func removeMailbox(t *testing.T, host string, port int, user, pass, mailbox string) {
	t.Helper()
	c, err := imapclient.DialTLS(net.JoinHostPort(host, strconv.Itoa(port)), &imapclient.Options{
		TLSConfig: &tls.Config{ServerName: host},
		Dialer:    &net.Dialer{Timeout: 10 * time.Second},
	})
	if err != nil {
		t.Logf("cleanup dial %s: %v", mailbox, err)
		return
	}
	defer func() { _ = c.Close() }()
	if err := c.Login(user, pass).Wait(); err != nil {
		t.Logf("cleanup login for %s: %v", mailbox, err)
		return
	}
	if _, err := c.Select(mailbox, nil).Wait(); err != nil {
		// The mailbox is already gone; that is a successful cleanup.
		t.Logf("cleanup select %q (already gone?): %v", mailbox, err)
		return
	}
	var all imap.UIDSet
	all.AddRange(1, 0) // 1:* — every message
	if _, err := c.Store(all, &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagDeleted}}, nil).Collect(); err != nil {
		t.Logf("cleanup store deleted %s: %v", mailbox, err)
	}
	if _, err := c.UIDExpunge(all).Collect(); err != nil {
		t.Logf("cleanup expunge %s: %v", mailbox, err)
	}
	if err := c.Unselect().Wait(); err != nil {
		t.Logf("cleanup unselect %s: %v", mailbox, err)
	}
	if err := c.Delete(mailbox).Wait(); err != nil {
		t.Logf("cleanup delete %q: %v", mailbox, err)
	}
}

// devEnv reads a dev-environment variable under its SQUARESPHERE_ name and
// falls back to the WEBMAIL_ spelling the outside-the-repo dev environment
// still carries (ADR-0034). The fallback ends at v2.1, when the dev
// environment itself is renamed; until then tests pass on either prefix.
func devEnv(name string) string {
	if v, ok := os.LookupEnv(name); ok {
		return v
	}
	const cur = "SQUARESPHERE_"
	if len(name) > len(cur) && name[:len(cur)] == cur {
		return os.Getenv("WEBMAIL_" + name[len(cur):])
	}
	return ""
}
