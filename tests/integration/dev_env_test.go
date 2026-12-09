// Package integration holds probes that run against the shared dev services
// (the provided IMAP/SMTP server and the local Postgres cluster) rather than
// mocks. They skip when the shared dev environment file is unavailable, so a
// plain `go test ./...` stays green on a machine without those services.
package integration

import (
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"net"
	"net/textproto"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-sasl"
	"github.com/jackc/pgx/v5"
)

// devEnvPath is the shared, uncommitted dev/test environment file (chmod 600).
// The file is referenced by path only: its credential values never enter the
// repository. WEBMAIL_DEV_ENV names it; the fallback is the path the dev VM
// uses, so an unset variable still finds the file here.
const defaultDevEnvPath = "/home/claude/webmail-dev/dev.env"

// devEnvPath resolves the credentials file: WEBMAIL_DEV_ENV when set, else the
// dev VM's default.
func devEnvPath() string {
	if path := devEnv("SQUARESPHERE_DEV_ENV"); path != "" {
		return path
	}
	return defaultDevEnvPath
}

// requiredIMAPCapabilities are the extensions the webmail design depends on and
// that the provided server must advertise after login. QUOTA is deliberately not
// here: the provided server does not support it, and the product no longer reads
// it (ADR-0029), so its absence is asserted rather than exercised.
var requiredIMAPCapabilities = []imap.Cap{
	imap.CapIdle,
	imap.CapCondStore,
	imap.CapQResync,
	imap.CapSort,
	imap.CapESearch,
	imap.CapUIDPlus,
	imap.CapMove,
	imap.CapSpecialUse,
	imap.CapNamespace,
	imap.CapNotify,
}

// devAccount is one of the provisioned test mailboxes, one per parallel lane.
type devAccount struct {
	name string
	user string
	pass string
}

// devAccounts returns the three provisioned test accounts, reading credentials
// from the loaded dev environment. Values are used, never logged.
func devAccounts(t *testing.T) []devAccount {
	t.Helper()
	accounts := make([]devAccount, 0, 3)
	for i := 1; i <= 3; i++ {
		accounts = append(accounts, devAccount{
			name: fmt.Sprintf("test%d", i),
			user: requireEnv(t, fmt.Sprintf("SQUARESPHERE_TEST%d_USER", i)),
			pass: requireEnv(t, fmt.Sprintf("SQUARESPHERE_TEST%d_PASS", i)),
		})
	}
	return accounts
}

// loadDevEnv loads the shared dev environment file, setting only variables the
// caller has not already supplied. It skips the test when the file is absent.
func loadDevEnv(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("integration suite skipped in -short mode")
	}
	if devEnv("SQUARESPHERE_TEST1_USER") != "" {
		return
	}
	data, err := os.ReadFile(devEnvPath())
	if err != nil {
		t.Skipf("dev environment unavailable: %v (set WEBMAIL_DEV_ENV to the credentials file outside the repo)", err)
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

// requireEnv returns the named variable, failing the test when it is empty.
// The read goes through devEnv, so the dev environment's legacy WEBMAIL_
// spelling still satisfies the contract during the rename window (ADR-0034).
func requireEnv(t *testing.T, name string) string {
	t.Helper()
	v := devEnv(name)
	if v == "" {
		t.Fatalf("dev environment is missing %s (check %s)", name, devEnvPath())
	}
	return v
}

// TestDevEnvironmentIMAP logs each test account in over implicit TLS (993) and
// asserts the recorded capability set: the design's required extensions present
// and QUOTA absent.
func TestDevEnvironmentIMAP(t *testing.T) {
	loadDevEnv(t)
	host := requireEnv(t, "SQUARESPHERE_IMAP_HOST")
	port := requireEnv(t, "SQUARESPHERE_IMAP_PORT")
	addr := net.JoinHostPort(host, port)

	for _, acct := range devAccounts(t) {
		t.Run(acct.name, func(t *testing.T) {
			c, err := imapclient.DialTLS(addr, &imapclient.Options{
				TLSConfig: &tls.Config{ServerName: host},
				Dialer:    &net.Dialer{Timeout: 10 * time.Second},
			})
			if err != nil {
				t.Fatalf("dial IMAP %s: %v", addr, err)
			}
			defer c.Close()

			if err := c.Login(acct.user, acct.pass).Wait(); err != nil {
				t.Fatalf("IMAP login %s: %v", acct.user, err)
			}

			caps, err := c.Capability().Wait()
			if err != nil {
				t.Fatalf("IMAP CAPABILITY: %v", err)
			}

			names := make([]string, 0, len(caps))
			for cap := range caps {
				names = append(names, string(cap))
			}
			slices.Sort(names)
			advertised := strings.Join(names, " ")
			t.Logf("IMAP capabilities (post-login, %s): %s", acct.name, advertised)

			for _, want := range requiredIMAPCapabilities {
				if !caps.Has(want) {
					t.Errorf("IMAP capability %s missing; server advertised: %s", want, advertised)
				}
			}
			if _, ok := caps[imap.CapQuota]; ok {
				t.Errorf("IMAP QUOTA unexpectedly present; ticket 36 expects the graceful-unavailable path")
			}

			if err := c.Logout().Wait(); err != nil {
				t.Errorf("IMAP LOGOUT: %v", err)
			}
		})
	}
}

// TestDevEnvironmentSMTP connects to submission (587), upgrades with STARTTLS,
// prints the ESMTP features, and authenticates each test account.
func TestDevEnvironmentSMTP(t *testing.T) {
	loadDevEnv(t)
	host := requireEnv(t, "SQUARESPHERE_SMTP_HOST")
	port := requireEnv(t, "SQUARESPHERE_SMTP_PORT")
	addr := net.JoinHostPort(host, port)

	for _, acct := range devAccounts(t) {
		t.Run(acct.name, func(t *testing.T) {
			probeSMTP(t, addr, host, acct)
		})
	}
}

// probeSMTP opens one submission connection, prints the ESMTP features before
// and after STARTTLS, and authenticates as acct.
func probeSMTP(t *testing.T, addr, host string, acct devAccount) {
	t.Helper()
	conn, err := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatalf("dial SMTP %s: %v", addr, err)
	}
	defer conn.Close()

	tp := textproto.NewConn(conn)
	if _, _, err := tp.ReadResponse(220); err != nil {
		t.Fatalf("SMTP greeting: %v", err)
	}

	pre := ehlo(t, tp, "localhost")
	t.Logf("SMTP EHLO features before STARTTLS (%s): %s", acct.name, strings.Join(pre, " | "))
	if !hasFeature(pre, "STARTTLS") {
		t.Fatalf("SMTP STARTTLS not advertised: %s", strings.Join(pre, " | "))
	}

	id, err := tp.Cmd("STARTTLS")
	if err != nil {
		t.Fatalf("SMTP STARTTLS: %v", err)
	}
	tp.StartResponse(id)
	_, _, err = tp.ReadResponse(220)
	tp.EndResponse(id)
	if err != nil {
		t.Fatalf("SMTP STARTTLS response: %v", err)
	}

	tlsConn := tls.Client(conn, &tls.Config{ServerName: host})
	if err := tlsConn.HandshakeContext(t.Context()); err != nil {
		t.Fatalf("SMTP STARTTLS handshake: %v", err)
	}
	tp = textproto.NewConn(tlsConn)

	post := ehlo(t, tp, "localhost")
	t.Logf("SMTP ESMTP features after STARTTLS (%s): %s", acct.name, strings.Join(post, " | "))
	if !hasFeature(post, "AUTH") {
		t.Fatalf("SMTP AUTH not advertised after STARTTLS: %s", strings.Join(post, " | "))
	}

	saslClient := sasl.NewPlainClient("", acct.user, acct.pass)
	mech, ir, err := saslClient.Start()
	if err != nil {
		t.Fatalf("SASL start: %v", err)
	}
	id, err = tp.Cmd("AUTH %s %s", mech, base64.StdEncoding.EncodeToString(ir))
	if err != nil {
		t.Fatalf("SMTP AUTH: %v", err)
	}
	tp.StartResponse(id)
	code, msg, err := tp.ReadResponse(235)
	tp.EndResponse(id)
	if err != nil {
		t.Fatalf("SMTP AUTH rejected: %v", err)
	}
	t.Logf("SMTP authenticated as %s: %d %s", acct.user, code, msg)

	if id, err := tp.Cmd("QUIT"); err == nil {
		tp.StartResponse(id)
		_, _, _ = tp.ReadResponse(221)
		tp.EndResponse(id)
	}
}

// TestDevEnvironmentPostgres connects to the local cluster using the shared DSN
// and confirms the webmail database is reachable.
func TestDevEnvironmentPostgres(t *testing.T) {
	loadDevEnv(t)
	dsn := requireEnv(t, "SQUARESPHERE_POSTGRES_DSN")

	ctx := t.Context()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect Postgres: %v", err)
	}
	defer conn.Close(ctx)

	if err := conn.Ping(ctx); err != nil {
		t.Fatalf("ping Postgres: %v", err)
	}

	if u, err := url.Parse(dsn); err == nil {
		t.Logf("Postgres reachable at %s:%s, database %q", u.Hostname(), u.Port(), strings.TrimPrefix(u.Path, "/"))
	}

	var db string
	if err := conn.QueryRow(ctx, "select current_database()").Scan(&db); err != nil {
		t.Fatalf("current_database: %v", err)
	}
	if db != "webmail" {
		t.Errorf("connected database = %q, want webmail", db)
	}
}

// ehlo sends EHLO and returns the server's advertised feature lines.
func ehlo(t *testing.T, tp *textproto.Conn, localName string) []string {
	t.Helper()
	id, err := tp.Cmd("EHLO %s", localName)
	if err != nil {
		t.Fatalf("SMTP EHLO: %v", err)
	}
	tp.StartResponse(id)
	_, msg, err := tp.ReadResponse(250)
	tp.EndResponse(id)
	if err != nil {
		t.Fatalf("SMTP EHLO response: %v", err)
	}
	return strings.Split(msg, "\n")
}

// hasFeature reports whether a feature line names the given ESMTP extension.
func hasFeature(features []string, name string) bool {
	for _, f := range features {
		ext, _, _ := strings.Cut(f, " ")
		if strings.EqualFold(ext, name) {
			return true
		}
	}
	return false
}
