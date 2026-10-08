package imap_test

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
)

func TestQuotaRootParsesStorageUsageAndLimit(t *testing.T) {
	srv := newQuotaServer(t, quotaConfig{
		advertiseQuota: true,
		quotaLine:      `* QUOTA "" (STORAGE 1024 2048)`,
	})

	q, err := dialQuota(t, srv).QuotaRoot("INBOX")
	if err != nil {
		t.Fatalf("QuotaRoot: %v", err)
	}
	if !q.Available {
		t.Fatal("QuotaRoot Available = false, want true for a QUOTA server")
	}
	if q.Used != 1024 || q.Limit != 2048 {
		t.Errorf("QuotaRoot used/limit = %d/%d, want 1024/2048", q.Used, q.Limit)
	}
	if got := srv.quotaCommand(); !strings.Contains(got, "GETQUOTAROOT") {
		t.Errorf("recorded command = %q, want a GETQUOTAROOT", got)
	}
}

// TestQuotaRootIgnoresNonStorageResources pins the resource selection: only the
// STORAGE resource feeds the folder pane, so a server that reports MESSAGE
// quota but no STORAGE yields the unavailable state.
func TestQuotaRootIgnoresNonStorageResources(t *testing.T) {
	srv := newQuotaServer(t, quotaConfig{
		advertiseQuota: true,
		quotaLine:      `* QUOTA "" (MESSAGE 3 100)`,
	})

	q, err := dialQuota(t, srv).QuotaRoot("INBOX")
	if err != nil {
		t.Fatalf("QuotaRoot: %v", err)
	}
	if q.Available {
		t.Errorf("QuotaRoot = %+v, want unavailable without a STORAGE resource", q)
	}
}

// TestQuotaRootUnavailableWithoutQuotaCapability covers the graceful path for a
// server that does not advertise QUOTA (the provided dev server): no error and
// no GETQUOTAROOT sent.
func TestQuotaRootUnavailableWithoutQuotaCapability(t *testing.T) {
	srv := newQuotaServer(t, quotaConfig{})

	q, err := dialQuota(t, srv).QuotaRoot("INBOX")
	if err != nil {
		t.Fatalf("QuotaRoot: %v", err)
	}
	if q.Available {
		t.Errorf("QuotaRoot = %+v, want unavailable against a server without QUOTA", q)
	}
	if got := srv.quotaCommand(); got != "" {
		t.Errorf("recorded command = %q, want no GETQUOTAROOT against a server without QUOTA", got)
	}
}

// TestQuotaRootErrorsWhenCommandRejected keeps a server that advertises QUOTA
// but rejects GETQUOTAROOT distinct from the unavailable state, so the caller
// can log the failure yet still treat the whole fetch as non-fatal.
func TestQuotaRootErrorsWhenCommandRejected(t *testing.T) {
	for _, status := range []string{"NO", "BAD"} {
		t.Run(status, func(t *testing.T) {
			srv := newQuotaServer(t, quotaConfig{advertiseQuota: true, quotaErr: status})

			q, err := dialQuota(t, srv).QuotaRoot("INBOX")
			if err == nil {
				t.Fatalf("QuotaRoot = %+v, want an error when the server rejects GETQUOTAROOT", q)
			}
			if q.Available {
				t.Errorf("QuotaRoot = %+v, want unavailable alongside the error", q)
			}
			if !strings.Contains(err.Error(), "quota root") {
				t.Errorf("error = %v, want it wrapped with the quota-root context", err)
			}
		})
	}
}

// TestQuotaRootResolvesStorageFromALaterRoot pins the multi-root scan: when the
// first quota root the server names carries no STORAGE resource, the loop must
// keep looking and resolve the STORAGE reported by a later root.
func TestQuotaRootResolvesStorageFromALaterRoot(t *testing.T) {
	srv := newQuotaServer(t, quotaConfig{
		advertiseQuota: true,
		quotaRoots:     []string{"root-a", "root-b"},
		quotaLines: []string{
			`* QUOTA "root-a" (MESSAGE 3 100)`,
			`* QUOTA "root-b" (STORAGE 4096 8192)`,
		},
	})

	q, err := dialQuota(t, srv).QuotaRoot("INBOX")
	if err != nil {
		t.Fatalf("QuotaRoot: %v", err)
	}
	if !q.Available {
		t.Fatal("QuotaRoot Available = false, want the STORAGE entry of the later root")
	}
	if q.Used != 4096 || q.Limit != 8192 {
		t.Errorf("QuotaRoot used/limit = %d/%d, want 4096/8192", q.Used, q.Limit)
	}
}

// quotaConfig configures the fake QUOTA server.
type quotaConfig struct {
	// advertiseQuota adds QUOTA to the advertised capabilities.
	advertiseQuota bool
	// quotaErr, when set, is the status ("NO" or "BAD") GETQUOTAROOT returns.
	quotaErr string
	// quotaRoots lists the quota roots named in the untagged QUOTAROOT
	// response. Empty means the single root "".
	quotaRoots []string
	// quotaLine is the untagged QUOTA response sent after QUOTAROOT.
	quotaLine string
	// quotaLines lists several untagged QUOTA responses sent in order, for a
	// server that reports more than one quota root.
	quotaLines []string
}

// quotaServer is a minimal implicit-TLS IMAP server that answers CAPABILITY,
// LOGIN, GETQUOTAROOT and LOGOUT. It records the raw GETQUOTAROOT command so a
// test can assert whether the command was issued at all.
type quotaServer struct {
	host string
	port int

	mu       sync.Mutex
	quotaCmd string
}

func newQuotaServer(t *testing.T, cfg quotaConfig) *quotaServer {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	tlsLn := tls.NewListener(ln, selfSignedTLSConfig(t))
	s := &quotaServer{}
	go func() {
		for {
			conn, err := tlsLn.Accept()
			if err != nil {
				return // listener closed at cleanup
			}
			go s.serve(conn, cfg)
		}
	}()
	t.Cleanup(func() { tlsLn.Close() })

	host, portStr, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatalf("split addr: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("parse port: %v", err)
	}
	s.host, s.port = host, port
	return s
}

func (s *quotaServer) config() imap.Config {
	return imap.Config{
		Host:      s.host,
		Port:      s.port,
		TLSConfig: &tls.Config{InsecureSkipVerify: true},
	}
}

func (s *quotaServer) quotaCommand() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.quotaCmd
}

func (s *quotaServer) serve(conn net.Conn, cfg quotaConfig) {
	defer conn.Close()

	if _, err := conn.Write([]byte("* OK [CAPABILITY IMAP4rev1] fake ready\r\n")); err != nil {
		return
	}
	br := bufio.NewReader(conn)
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return
		}
		tag, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		command, _, _ := strings.Cut(rest, " ")

		switch strings.ToUpper(command) {
		case "CAPABILITY":
			caps := "IMAP4rev1"
			if cfg.advertiseQuota {
				caps = "IMAP4rev1 QUOTA"
			}
			fmt.Fprintf(conn, "* CAPABILITY %s\r\n%s OK CAPABILITY completed\r\n", caps, tag)
		case "LOGIN":
			fmt.Fprintf(conn, "%s OK LOGIN completed\r\n", tag)
		case "GETQUOTAROOT":
			s.mu.Lock()
			s.quotaCmd = strings.TrimSpace(line)
			s.mu.Unlock()
			if cfg.quotaErr != "" {
				fmt.Fprintf(conn, "%s %s GETQUOTAROOT failed\r\n", tag, cfg.quotaErr)
				continue
			}
			roots := cfg.quotaRoots
			if len(roots) == 0 {
				roots = []string{""}
			}
			quoted := make([]string, len(roots))
			for i, root := range roots {
				quoted[i] = strconv.Quote(root)
			}
			fmt.Fprintf(conn, "* QUOTAROOT INBOX %s\r\n", strings.Join(quoted, " "))
			for _, line := range cfg.quotaLines {
				fmt.Fprintf(conn, "%s\r\n", line)
			}
			if cfg.quotaLine != "" {
				fmt.Fprintf(conn, "%s\r\n", cfg.quotaLine)
			}
			fmt.Fprintf(conn, "%s OK GETQUOTAROOT completed\r\n", tag)
		case "LOGOUT":
			fmt.Fprintf(conn, "* BYE Logging out\r\n%s OK LOGOUT completed\r\n", tag)
			return
		default:
			fmt.Fprintf(conn, "%s OK completed\r\n", tag)
		}
	}
}

// dialQuota dials the fake server and authenticates, returning the ready client.
func dialQuota(t *testing.T, srv *quotaServer) *imap.Client {
	t.Helper()
	c, err := imap.Dial(srv.config())
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	t.Cleanup(func() { c.Close() })
	if err := c.Login("alice", "s3cret"); err != nil {
		t.Fatalf("Login: %v", err)
	}
	return c
}
