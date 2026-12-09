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
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
	"git.assilvestrar.club/lourenco/squaresphere/internal/updates"
)

// The production incident (2026-12-09 15:02:17): a watcher's connection sat
// 289 seconds after its IDLE finished without issuing another command, and the
// desynchronised reader's error surfaced at Stop. These tests pin the two
// watcher behaviours the incident exposes: a server that ends the IDLE itself
// must not retire the watcher, and a malformed response must not wedge it on a
// dead stream — the watcher re-issues on a healthy connection either way.

// misbehavingIdleServer is an IMAP server the test scripts per IDLE: the
// scenario runs after "+ idling" is sent and returns when that IDLE's script
// is over, handing the connection back to the command loop — so a re-issued
// IDLE is read and counted like the first.
type misbehavingIdleServer struct {
	host string
	port int

	mu    sync.Mutex
	conns int
	idled int
	// complaints records protocol violations the scenarios observe, so the
	// server goroutines never call t.Errorf after the test has moved on.
	complaints []string

	// scenario is installed per test.
	scenario func(s *misbehavingIdleServer, conn net.Conn, br *bufio.Reader, tag string)
}

func newMisbehavingIdleServer(t *testing.T) *misbehavingIdleServer {
	t.Helper()
	srv := &misbehavingIdleServer{}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	tlsLn := tls.NewListener(ln, selfSignedTLSConfig(t))
	go func() {
		for {
			conn, err := tlsLn.Accept()
			if err != nil {
				return
			}
			go srv.serve(conn)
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
	srv.host, srv.port = host, port
	return srv
}

func (s *misbehavingIdleServer) config() imap.Config {
	return imap.Config{Host: s.host, Port: s.port, TLSConfig: &tls.Config{InsecureSkipVerify: true}}
}

// idleCount reports how many IDLE commands have been issued, across every
// connection: the signal a surviving watcher raises.
func (s *misbehavingIdleServer) idleCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.idled
}

// complaint records a protocol violation from a server goroutine.
func (s *misbehavingIdleServer) complaint(format string, args ...any) {
	s.mu.Lock()
	s.complaints = append(s.complaints, fmt.Sprintf(format, args...))
	s.mu.Unlock()
}

func (s *misbehavingIdleServer) serve(conn net.Conn) {
	defer conn.Close()
	s.mu.Lock()
	s.conns++
	s.mu.Unlock()

	if _, err := conn.Write([]byte("* OK [CAPABILITY IMAP4rev1] misbehaving ready\r\n")); err != nil {
		return
	}
	br := bufio.NewReader(conn)
	idleTag := ""
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return
		}
		tag, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		command, _, _ := strings.Cut(rest, " ")
		switch strings.ToUpper(command) {
		case "LOGIN":
			fmt.Fprintf(conn, "%s OK [CAPABILITY IMAP4rev1] LOGIN completed\r\n", tag)
		case "SELECT":
			fmt.Fprintf(conn, "* 1 EXISTS\r\n* OK [UIDVALIDITY 1] UIDs valid\r\n* OK [UIDNEXT 2] Predicted next UID\r\n%s OK [READ-WRITE] SELECT completed\r\n", tag)
		case "IDLE":
			idleTag = tag
			fmt.Fprintf(conn, "+ idling\r\n")
			s.mu.Lock()
			s.idled++
			fn := s.scenario
			s.mu.Unlock()
			if fn != nil {
				fn(s, conn, br, tag)
			}
			// The scenario handled this IDLE's script; the loop reads the next
			// command, where a re-issued IDLE lands.
		case "DONE":
			// The teardown of the IDLE whose tag the scenario era captured.
			fmt.Fprintf(conn, "%s OK Idle completed\r\n", idleTag)
		default:
			fmt.Fprintf(conn, "%s OK completed\r\n", tag)
		}
	}
}

// waitIdle asserts the server has counted at least n IDLE commands within the
// deadline, then surfaces any scenario complaints.
func waitIdle(t *testing.T, srv *misbehavingIdleServer, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if srv.idleCount() >= n {
			srv.mu.Lock()
			complaints := append([]string(nil), srv.complaints...)
			srv.mu.Unlock()
			for _, c := range complaints {
				t.Errorf("%s", c)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	srv.mu.Lock()
	complaints := append([]string(nil), srv.complaints...)
	srv.mu.Unlock()
	for _, c := range complaints {
		t.Logf("complaint: %s", c)
	}
	t.Fatalf("the server only saw %d IDLE commands, want %d", srv.idleCount(), n)
}

// TestWatcherSurvivesAServerInitiatedIdleEnd pins the fix for the production
// stall's clean variant: Dovecot can end the IDLE itself — the tagged
// completion arrives without the client's DONE — and the watcher must treat
// that as "re-issue now", not as "I am done". Before the fix, run() returned
// on the clean watch exit and the watcher was gone: the user received no
// realtime events until a reload, which is the 289-second command gap the
// server logged.
func TestWatcherSurvivesAServerInitiatedIdleEnd(t *testing.T) {
	srv := newMisbehavingIdleServer(t)
	aborted := false
	srv.scenario = func(s *misbehavingIdleServer, conn net.Conn, br *bufio.Reader, tag string) {
		if !aborted {
			// The server aborts the first IDLE: the tagged completion arrives
			// without a DONE, as a successful one.
			aborted = true
			fmt.Fprintf(conn, "%s OK Idle completed\r\n", tag)
			return // the command loop reads the re-issued IDLE next
		}
		// Every later IDLE is held open until the client tears it down, so the
		// test controls when the watcher's cycles end.
		for {
			if _, err := br.ReadString('\n'); err != nil {
				return
			}
		}
	}

	bus := updates.NewBus()
	defer bus.Close()
	w, err := imap.NewWatcher(srv.config(), "alice", "s3cret", "INBOX", bus, imap.WatcherOptions{
		// A short cycle: the re-issue timer is what unblocks a server-initiated
		// end (the manager does not notice its child's completion), so the test
		// proves the timer path recovers within one cycle.
		IdleReissue: 200 * time.Millisecond,
		BackoffMin:  20 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewWatcher: %v", err)
	}
	w.Start(t.Context())
	t.Cleanup(func() { _ = w.Stop() })

	waitIdle(t, srv, 2)
}

// TestWatcherRecoversFromAMalformedResponse pins the desync fix: a line the
// parser cannot place (the production "(" at tag position) must not leave the
// watcher wedged on a dead stream. The watcher reports the drop, dials a fresh
// connection, and idles again — and the poisoned connection is discarded, not
// handed to the next IDLE.
func TestWatcherRecoversFromAMalformedResponse(t *testing.T) {
	srv := newMisbehavingIdleServer(t)
	poisoned := false
	srv.scenario = func(s *misbehavingIdleServer, conn net.Conn, br *bufio.Reader, tag string) {
		if !poisoned {
			poisoned = true
			// Mid-IDLE, a line that starts with "(" — no tag, no asterisk. The
			// parser cannot place it, and the production incident's error is
			// exactly this shape.
			fmt.Fprintf(conn, "( this line never happens in IMAP\r\n")
			// Then behave: answer the teardown DONE the client sends, so the
			// watcher's own teardown is not the thing under test.
			for {
				line, err := br.ReadString('\n')
				if err != nil {
					return
				}
				if strings.Contains(strings.ToUpper(line), "DONE") {
					fmt.Fprintf(conn, "%s OK Idle completed\r\n", tag)
					return
				}
			}
		}
		// Every later IDLE (the recovery's) is held open until the client tears
		// it down.
		for {
			if _, err := br.ReadString('\n'); err != nil {
				return
			}
		}
	}

	bus := updates.NewBus()
	defer bus.Close()
	w, err := imap.NewWatcher(srv.config(), "alice", "s3cret", "INBOX", bus, imap.WatcherOptions{
		IdleReissue: time.Minute,
		BackoffMin:  20 * time.Millisecond,
		BackoffMax:  200 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewWatcher: %v", err)
	}
	w.Start(t.Context())
	t.Cleanup(func() { _ = w.Stop() })

	waitIdle(t, srv, 2)
}
