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
)

// modSeqServer is a minimal implicit-TLS IMAP server that reports a non-zero
// MODSEQ in its FETCH reply and, when CONDSTORE is not advertised, rejects a
// client that asks for MODSEQ anyway. It is just enough for the list-metadata
// sync path: greeting, CAPABILITY, LOGIN, SELECT, UID SORT and UID FETCH.
type modSeqServer struct {
	host      string
	port      int
	caps      string
	condstore bool

	mu             sync.Mutex
	modSeqRequest  bool
	modSeqRejected bool
}

func newModSeqServer(t *testing.T, condstore bool) *modSeqServer {
	t.Helper()

	caps := "IMAP4rev1 SORT"
	if condstore {
		caps += " CONDSTORE"
	}
	f := &modSeqServer{caps: caps, condstore: condstore}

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
			go f.serve(conn)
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
	f.host, f.port = host, port
	return f
}

func (f *modSeqServer) pool(t *testing.T) *imap.Pool {
	t.Helper()
	p, err := imap.NewPool(imap.Config{
		Host:      f.host,
		Port:      f.port,
		TLSConfig: &tls.Config{InsecureSkipVerify: true},
	}, "alice", "s3cret", imap.PoolOptions{MaxConns: 1, CommandTimeout: 5 * time.Second})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	t.Cleanup(func() { _ = p.Close() })
	return p
}

func (f *modSeqServer) stats() (requested, rejected bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.modSeqRequest, f.modSeqRejected
}

func (f *modSeqServer) serve(conn net.Conn) {
	defer conn.Close()

	fmt.Fprintf(conn, "* OK [CAPABILITY %s] fake ready\r\n", f.caps)
	br := bufio.NewReader(conn)
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return
		}
		tag, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		command, args, _ := strings.Cut(rest, " ")

		switch strings.ToUpper(command) {
		case "CAPABILITY":
			fmt.Fprintf(conn, "* CAPABILITY %s\r\n%s OK CAPABILITY completed\r\n", f.caps, tag)
		case "LOGIN":
			fmt.Fprintf(conn, "%s OK LOGIN completed\r\n", tag)
		case "SELECT":
			fmt.Fprintf(conn, "* 1 EXISTS\r\n"+
				"* OK [UIDVALIDITY 1000] UIDs valid\r\n"+
				"* OK [UIDNEXT 6] Predicted next UID\r\n"+
				"* OK [HIGHESTMODSEQ 42] Highest mod-sequence\r\n"+
				"%s OK [READ-WRITE] SELECT completed\r\n", tag)
		case "UID":
			sub, _, _ := strings.Cut(args, " ")
			switch strings.ToUpper(sub) {
			case "SORT":
				fmt.Fprintf(conn, "* SORT 5\r\n%s OK SORT completed\r\n", tag)
			case "FETCH":
				askedModSeq := strings.Contains(strings.ToUpper(rest), "MODSEQ")
				f.mu.Lock()
				f.modSeqRequest = f.modSeqRequest || askedModSeq
				if askedModSeq && !f.condstore {
					f.modSeqRejected = true
				}
				f.mu.Unlock()
				if askedModSeq && !f.condstore {
					fmt.Fprintf(conn, "%s BAD MODSEQ requires CONDSTORE\r\n", tag)
					continue
				}
				if f.condstore && askedModSeq {
					fmt.Fprintf(conn, "* 1 FETCH (UID 5 MODSEQ (42))\r\n%s OK FETCH completed\r\n", tag)
				} else {
					fmt.Fprintf(conn, "* 1 FETCH (UID 5)\r\n%s OK FETCH completed\r\n", tag)
				}
			default:
				fmt.Fprintf(conn, "%s OK completed\r\n", tag)
			}
		case "NOOP":
			fmt.Fprintf(conn, "%s OK NOOP completed\r\n", tag)
		case "LOGOUT":
			fmt.Fprintf(conn, "* BYE Logging out\r\n%s OK LOGOUT completed\r\n", tag)
			return
		default:
			fmt.Fprintf(conn, "%s OK completed\r\n", tag)
		}
	}
}

// TestSyncPersistsModSeqWhenCondStore proves that a CONDSTORE-aware server's
// non-zero MODSEQ is requested and persisted in the envelope record, rather than
// silently staying zero. Without this the cache's modseq column is useless to
// the incremental ladder.
func TestSyncPersistsModSeqWhenCondStore(t *testing.T) {
	srv := newModSeqServer(t, true)
	conn, err := srv.pool(t).Acquire(t.Context())
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer conn.Release()

	env := new(fakeEnvelopeWriter)
	idx := new(fakeIndexWriter)

	result, err := imap.NewSyncer(env, idx).Sync(t.Context(), conn, 7, "INBOX", 0)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if result.Cached != 1 {
		t.Fatalf("cached = %d, want 1", result.Cached)
	}
	if len(env.records) != 1 {
		t.Fatalf("wrote %d records, want 1", len(env.records))
	}
	if got := env.records[0].ModSeq; got != 42 {
		t.Errorf("persisted modseq = %d, want 42", got)
	}
	if idx.state == nil || idx.state.HighestModSeq != 42 {
		t.Errorf("index = %+v, want HighestModSeq 42", idx.state)
	}
	if requested, _ := srv.stats(); !requested {
		t.Error("FETCH did not request MODSEQ on a CONDSTORE server")
	}
}

// TestSyncKeepsZeroModSeqWithoutCondStore proves that on a server with no
// CONDSTORE the fetch does not ask for MODSEQ (the server would reject it) and
// the record keeps a zero modseq, which the ladder treats as untrackable. A
// zero is acceptable only here, where the server cannot supply a value.
func TestSyncKeepsZeroModSeqWithoutCondStore(t *testing.T) {
	srv := newModSeqServer(t, false)
	conn, err := srv.pool(t).Acquire(t.Context())
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer conn.Release()

	env := new(fakeEnvelopeWriter)
	idx := new(fakeIndexWriter)

	result, err := imap.NewSyncer(env, idx).Sync(t.Context(), conn, 7, "INBOX", 0)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if result.Cached != 1 || len(env.records) != 1 {
		t.Fatalf("cached %d records, want 1", len(env.records))
	}
	if got := env.records[0].ModSeq; got != 0 {
		t.Errorf("persisted modseq = %d, want 0 without CONDSTORE", got)
	}
	if requested, rejected := srv.stats(); requested || rejected {
		t.Errorf("FETCH asked for MODSEQ without CONDSTORE (requested %v, rejected %v)", requested, rejected)
	}
}
