package imap_test

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// startIDFakeIMAP starts a minimal TLS IMAP server advertising caps (e.g.
// "IMAP4rev1 ID") and passing every ID command's argument list to recordID.
// It serves until the test ends, answering LOGIN for alice/s3cret.
func startIDFakeIMAP(t *testing.T, caps string, recordID func(args string)) (string, int) {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { ln.Close() })

	tlsLn := tls.NewListener(ln, selfSignedTLSConfig(t))
	go func() {
		for {
			conn, err := tlsLn.Accept()
			if err != nil {
				return
			}
			go serveIDFakeIMAP(conn, caps, recordID)
		}
	}()

	host, portStr, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatalf("split addr: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("parse port: %v", err)
	}
	return host, port
}

// serveIDFakeIMAP answers one connection: greeting, CAPABILITY (advertising
// caps), LOGIN for alice/s3cret, ID (recorded), LOGOUT.
func serveIDFakeIMAP(conn net.Conn, caps string, recordID func(args string)) {
	defer conn.Close()

	if _, err := conn.Write([]byte("* OK [CAPABILITY " + caps + "] fake ready\r\n")); err != nil {
		return
	}
	br := bufio.NewReader(conn)
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return
		}
		tag, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		command, args, _ := strings.Cut(rest, " ")

		var reply string
		switch strings.ToUpper(command) {
		case "CAPABILITY":
			reply = fmt.Sprintf("* CAPABILITY %s\r\n%s OK CAPABILITY completed\r\n", caps, tag)
		case "LOGIN":
			reply = fmt.Sprintf("%s OK LOGIN completed\r\n", tag)
		case "ID":
			recordID(strings.TrimSpace(args))
			reply = fmt.Sprintf("%s OK ID completed\r\n", tag)
		case "LOGOUT":
			fmt.Fprintf(conn, "* BYE Logging out\r\n%s OK LOGOUT completed\r\n", tag)
			return
		default:
			reply = fmt.Sprintf("%s OK completed\r\n", tag)
		}
		if _, err := conn.Write([]byte(reply)); err != nil {
			return
		}
	}
}

// idConfig builds a Config pointed at the fake server with the given identity.
func idConfig(host string, port int, id imap.IDData) imap.Config {
	return imap.Config{
		Host:      host,
		Port:      port,
		TLSConfig: &tls.Config{InsecureSkipVerify: true},
		ID:        id,
	}
}

// acquireAndRelease dials through a pool and returns after the connection is
// back, so the dial path (Login + identify) has fully run.
func acquireAndRelease(t *testing.T, cfg imap.Config) {
	t.Helper()
	pool, err := imap.NewPool(cfg, "alice", "s3cret", imap.PoolOptions{})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	defer pool.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	conn.Release()
}

// TestPoolDialAnnouncesIDWhenAdvertised proves a pooled connection announces
// the configured identity once the server's capability set names ID: the fake
// server records one ID command whose arguments carry the name and version.
func TestPoolDialAnnouncesIDWhenAdvertised(t *testing.T) {
	ids := make(chan string, 1)
	host, port := startIDFakeIMAP(t, "IMAP4rev1 ID", func(args string) {
		select {
		case ids <- args:
		default:
		}
	})

	acquireAndRelease(t, idConfig(host, port, imap.IDData{Name: "webmail", Version: "test"}))

	select {
	case args := <-ids:
		if !strings.Contains(args, `"name" "webmail"`) || !strings.Contains(args, `"version" "test"`) {
			t.Errorf("ID arguments = %q, want the configured name and version", args)
		}
	default:
		t.Fatal("no ID command reached the server")
	}
}

// TestPoolDialSkipsIDWhenNotAdvertised proves the capability gates the
// announcement: a server that does not advertise ID is never sent one.
func TestPoolDialSkipsIDWhenNotAdvertised(t *testing.T) {
	ids := make(chan string, 1)
	host, port := startIDFakeIMAP(t, "IMAP4rev1", func(args string) {
		select {
		case ids <- args:
		default:
		}
	})

	acquireAndRelease(t, idConfig(host, port, imap.IDData{Name: "webmail", Version: "test"}))

	select {
	case args := <-ids:
		t.Errorf("ID command sent to a server without the extension: %q", args)
	default:
	}
}

// TestPoolDialSkipsIDWhenUnconfigured proves an identity-less Config announces
// nothing even on a server that advertises ID.
func TestPoolDialSkipsIDWhenUnconfigured(t *testing.T) {
	ids := make(chan string, 1)
	host, port := startIDFakeIMAP(t, "IMAP4rev1 ID", func(args string) {
		select {
		case ids <- args:
		default:
		}
	})

	acquireAndRelease(t, idConfig(host, port, imap.IDData{}))

	select {
	case args := <-ids:
		t.Errorf("ID command sent without a configured identity: %q", args)
	default:
	}
}
