// This file unit-tests the sent-copy IMAP helper against a minimal in-process
// IMAP server: AppendSent must target the account's \Sent special-use folder
// (resolved through LIST discovery, never a hardcoded name) with the \Seen flag
// and DeleteDraft must expunge the marker-tagged draft. The fake records the
// commands it sees so the test proves the discovery path, not just the outcome.
package imap_test

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// sentServer is a minimal implicit-TLS IMAP server for the sent-copy tests. It
// answers CAPABILITY, LOGIN, LIST, SELECT, APPEND and the UID SEARCH/STORE/
// EXPUNGE trio, keeps the marker draft UIDs in memory, and records every command
// and APPEND payload.
type sentServer struct {
	host string
	port int

	mu       sync.Mutex
	list     []string
	drafts   []goimap.UID
	appends  []sentAppend
	commands []string
}

// sentAppend is one recorded APPEND: its target mailbox, its flag list, and the
// exact payload bytes that followed the literal.
type sentAppend struct {
	mailbox string
	flags   string
	data    []byte
}

// newSentServer starts the fake with the given LIST response lines and marker
// draft UIDs.
func newSentServer(t *testing.T, list []string, draftUIDs []goimap.UID) *sentServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	tlsLn := tls.NewListener(ln, selfSignedTLSConfig(t))
	s := &sentServer{list: list, drafts: append([]goimap.UID(nil), draftUIDs...)}
	go func() {
		for {
			conn, err := tlsLn.Accept()
			if err != nil {
				return // listener closed at cleanup
			}
			go s.serve(conn)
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

func (s *sentServer) config() imap.Config {
	return imap.Config{
		Host:      s.host,
		Port:      s.port,
		TLSConfig: &tls.Config{InsecureSkipVerify: true},
	}
}

// pool builds a one-connection pool against the fake server.
func (s *sentServer) pool(t *testing.T) *imap.Pool {
	t.Helper()
	p, err := imap.NewPool(s.config(), "alice", "s3cret", imap.PoolOptions{MaxConns: 1})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Logf("pool close: %v", err)
		}
	})
	return p
}

// acquire checks out a connection for the test.
func (s *sentServer) acquire(t *testing.T, p *imap.Pool) *imap.Conn {
	t.Helper()
	c, err := p.Acquire(t.Context())
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	return c
}

func (s *sentServer) recordedAppends() []sentAppend {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]sentAppend(nil), s.appends...)
}

func (s *sentServer) recordedCommands() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.commands...)
}

func (s *sentServer) remainingDrafts() []goimap.UID {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]goimap.UID(nil), s.drafts...)
}

func (s *sentServer) serve(conn net.Conn) {
	defer conn.Close()

	if _, err := io.WriteString(conn, "* OK [CAPABILITY IMAP4rev1 UIDPLUS] fake ready\r\n"); err != nil {
		return
	}
	br := bufio.NewReader(conn)
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		tag, rest, _ := strings.Cut(line, " ")
		command, args, _ := strings.Cut(rest, " ")

		s.mu.Lock()
		s.commands = append(s.commands, strings.ToUpper(rest))
		s.mu.Unlock()

		switch strings.ToUpper(command) {
		case "CAPABILITY":
			fmt.Fprintf(conn, "* CAPABILITY IMAP4rev1 UIDPLUS\r\n%s OK CAPABILITY completed\r\n", tag)
		case "LOGIN":
			fmt.Fprintf(conn, "%s OK LOGIN completed\r\n", tag)
		case "LIST":
			var b strings.Builder
			for _, l := range s.list {
				b.WriteString(l)
				b.WriteString("\r\n")
			}
			fmt.Fprintf(conn, "%s%s OK LIST completed\r\n", b.String(), tag)
		case "SELECT":
			fmt.Fprintf(conn, "* 1 EXISTS\r\n* OK [UIDVALIDITY 9] valid\r\n* OK [UIDNEXT 10] next\r\n%s OK [READ-WRITE] SELECT completed\r\n", tag)
		case "APPEND":
			s.handleAppend(conn, br, tag, args, line)
		case "UID":
			s.handleUID(conn, tag, args)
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

// handleAppend reads the synchronizing literal (the fake does not advertise
// LITERAL+), records the target mailbox, flags, and payload, and completes the
// command.
func (s *sentServer) handleAppend(conn net.Conn, br *bufio.Reader, tag, args, line string) {
	open := strings.LastIndex(args, "{")
	closeIdx := strings.LastIndex(args, "}")
	if open < 0 || closeIdx < open {
		fmt.Fprintf(conn, "%s BAD malformed APPEND\r\n", tag)
		return
	}
	size, err := strconv.Atoi(strings.TrimRight(args[open+1:closeIdx], "+"))
	if err != nil {
		fmt.Fprintf(conn, "%s BAD bad literal size\r\n", tag)
		return
	}

	mailbox, flags, _ := strings.Cut(strings.TrimSpace(args[:open]), " ")
	mailbox = strings.Trim(mailbox, `"`)
	flags = strings.TrimSpace(flags)
	flags = strings.TrimPrefix(flags, "(")
	flags = strings.TrimSuffix(flags, ")")

	if _, err := io.WriteString(conn, "+ Ready for literal data\r\n"); err != nil {
		return
	}
	data := make([]byte, size)
	if _, err := io.ReadFull(br, data); err != nil {
		return
	}
	// The client terminates the literal with CRLF.
	if _, err := br.ReadString('\n'); err != nil {
		return
	}

	s.mu.Lock()
	s.appends = append(s.appends, sentAppend{mailbox: mailbox, flags: flags, data: data})
	s.mu.Unlock()

	fmt.Fprintf(conn, "%s OK APPEND completed\r\n", tag)
}

// handleUID answers the draft-delete subcommands: SEARCH returns the marker
// draft UIDs, STORE is acknowledged, and UID EXPUNGE removes the requested UIDs.
func (s *sentServer) handleUID(conn net.Conn, tag, args string) {
	sub, rest, _ := strings.Cut(args, " ")
	switch strings.ToUpper(sub) {
	case "SEARCH":
		s.mu.Lock()
		uids := append([]goimap.UID(nil), s.drafts...)
		s.mu.Unlock()
		nums := make([]string, 0, len(uids))
		for _, uid := range uids {
			nums = append(nums, strconv.FormatUint(uint64(uid), 10))
		}
		fmt.Fprintf(conn, "* SEARCH %s\r\n%s OK SEARCH completed\r\n", strings.Join(nums, " "), tag)
	case "STORE":
		fmt.Fprintf(conn, "%s OK STORE completed\r\n", tag)
	case "EXPUNGE":
		setStr, _, _ := strings.Cut(rest, " ")
		drop := map[goimap.UID]bool{}
		for _, uid := range sentParseSet(setStr) {
			drop[uid] = true
		}
		s.mu.Lock()
		kept := s.drafts[:0]
		for _, uid := range s.drafts {
			if !drop[uid] {
				kept = append(kept, uid)
			}
		}
		s.drafts = kept
		s.mu.Unlock()
		fmt.Fprintf(conn, "%s OK UID EXPUNGE completed\r\n", tag)
	default:
		fmt.Fprintf(conn, "%s OK completed\r\n", tag)
	}
}

// sentParseSet expands a UID set such as "1" or "1:3" for the fake's expunge.
func sentParseSet(set string) []goimap.UID {
	var out []goimap.UID
	for part := range strings.SplitSeq(set, ",") {
		lo, hi, ranged := strings.Cut(part, ":")
		start, err := strconv.ParseUint(lo, 10, 32)
		if err != nil {
			continue
		}
		end := start
		if ranged {
			end, _ = strconv.ParseUint(hi, 10, 32)
		}
		for u := start; u > 0 && u <= end; u++ {
			out = append(out, goimap.UID(u))
		}
	}
	return out
}

// TestAppendSentTargetsDiscoveredSentFolderWithSeenFlag proves the message is
// APPENDed to the folder the server tags \Sent — not a hardcoded "Sent" — with
// the \Seen flag and the exact payload.
func TestAppendSentTargetsDiscoveredSentFolderWithSeenFlag(t *testing.T) {
	srv := newSentServer(t, []string{
		`* LIST (\HasNoChildren \Drafts) "/" "Drafts"`,
		`* LIST (\HasNoChildren \Sent) "/" "Gesendet"`,
	}, nil)
	conn := srv.acquire(t, srv.pool(t))

	raw := []byte("From: alice@example.org\r\nSubject: hi\r\n\r\nbody\r\n")
	if err := conn.AppendSent(t.Context(), raw); err != nil {
		t.Fatalf("AppendSent: %v", err)
	}

	appends := srv.recordedAppends()
	if len(appends) != 1 {
		t.Fatalf("APPEND count = %d, want 1", len(appends))
	}
	if appends[0].mailbox != "Gesendet" {
		t.Errorf("APPEND mailbox = %q, want the \\Sent folder Gesendet", appends[0].mailbox)
	}
	if !strings.Contains(appends[0].flags, `\Seen`) {
		t.Errorf("APPEND flags = %q, want \\Seen", appends[0].flags)
	}
	if string(appends[0].data) != string(raw) {
		t.Errorf("APPEND payload = %q, want %q", appends[0].data, raw)
	}
}

// TestAppendSentFailsWithoutSentFolder proves the helper resolves the folder by
// discovery: a server that lists no \Sent folder is an error, never a fallback
// to a hardcoded name.
func TestAppendSentFailsWithoutSentFolder(t *testing.T) {
	srv := newSentServer(t, []string{
		`* LIST (\HasNoChildren \Drafts) "/" "Drafts"`,
	}, nil)
	conn := srv.acquire(t, srv.pool(t))

	err := conn.AppendSent(t.Context(), []byte("raw"))
	if err == nil || !strings.Contains(err.Error(), "no \\Sent folder discovered") {
		t.Fatalf("AppendSent error = %v, want a missing \\Sent folder error", err)
	}
	if got := len(srv.recordedAppends()); got != 0 {
		t.Errorf("APPEND count = %d, want 0", got)
	}
}

// TestDeleteDraftExpungesMarkedDraft proves the send path clears the saved
// draft: it selects the discovered \Drafts folder, searches by the draft marker,
// and expunges the marked message.
func TestDeleteDraftExpungesMarkedDraft(t *testing.T) {
	srv := newSentServer(t, []string{
		`* LIST (\HasNoChildren \Drafts) "/" "Drafts"`,
	}, []goimap.UID{1})
	conn := srv.acquire(t, srv.pool(t))

	expunged, err := conn.DeleteDraft(t.Context(), "alice")
	if err != nil {
		t.Fatalf("DeleteDraft: %v", err)
	}
	// The expunge names what it removed, so the caller can drop the cache rows:
	// a draft left in the envelope cache is a list row whose open fails.
	if expunged.Folder != "Drafts" {
		t.Errorf("DeleteDraft folder = %q, want Drafts", expunged.Folder)
	}
	// The fake server reports UIDVALIDITY 9 on every SELECT.
	if expunged.UIDValidity != 9 {
		t.Errorf("DeleteDraft UIDVALIDITY = %d, want 9", expunged.UIDValidity)
	}
	if len(expunged.UIDs) != 1 || expunged.UIDs[0] != 1 {
		t.Errorf("DeleteDraft expunged = %v, want [1]", expunged.UIDs)
	}

	if got := srv.remainingDrafts(); len(got) != 0 {
		t.Errorf("drafts remaining after DeleteDraft = %v, want none", got)
	}
	marker := strings.ToUpper(imap.DraftMarkerHeader)
	var sawSelect, sawMarkerSearch bool
	for _, c := range srv.recordedCommands() {
		if strings.HasPrefix(c, "SELECT ") && strings.Contains(c, "DRAFTS") {
			sawSelect = true
		}
		if strings.Contains(c, "UID SEARCH") && strings.Contains(c, marker) && strings.Contains(c, "ALICE") {
			sawMarkerSearch = true
		}
	}
	if !sawSelect {
		t.Errorf("commands = %v, want a SELECT of \\Drafts", srv.recordedCommands())
	}
	if !sawMarkerSearch {
		t.Errorf("commands = %v, want a UID SEARCH by %s", srv.recordedCommands(), imap.DraftMarkerHeader)
	}
}
