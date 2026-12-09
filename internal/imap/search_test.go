package imap_test

import (
	"bufio"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// fakeSearchServer is a minimal implicit-TLS IMAP server for the SEARCH
// fallback. It advertises SORT and/or ESEARCH on request, answers SELECT, and
// replies to UID SORT / UID SEARCH with a fixed result set and to UID FETCH
// with canned list metadata. It records every command line so a test can assert
// what the fallback sent.
type fakeSearchServer struct {
	host string
	port int

	sortable bool
	esearch  bool

	result   []goimap.UID
	messages map[goimap.UID]searchMessage

	listener  net.Listener
	startOnce sync.Once

	mu       sync.Mutex
	commands []string
}

// searchMessage is the canned list metadata one UID FETCH returns.
type searchMessage struct {
	subject string
	from    string
	date    time.Time
	size    int64
	flags   []goimap.Flag
}

// newFakeSearchServer starts the server on a loopback port and serves until the
// test ends.
func newFakeSearchServer(t *testing.T) *fakeSearchServer {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	tlsLn := tls.NewListener(ln, selfSignedTLSConfig(t))
	f := &fakeSearchServer{listener: tlsLn, messages: map[goimap.UID]searchMessage{}}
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

// start begins serving connections. It must run after the test has configured
// the server (capabilities, result, messages), so those writes happen-before
// the serving goroutines that read them — the -race detector has no other
// happens-before edge across the socket.
func (f *fakeSearchServer) start() {
	f.startOnce.Do(func() {
		go func() {
			for {
				conn, err := f.listener.Accept()
				if err != nil {
					return // listener closed at cleanup
				}
				go f.serve(conn)
			}
		}()
	})
}

// config returns the connection configuration pointing at the fake server.
func (f *fakeSearchServer) config() imap.Config {
	return imap.Config{
		Host:      f.host,
		Port:      f.port,
		TLSConfig: &tls.Config{InsecureSkipVerify: true},
	}
}

// recordedCommands returns a copy of the command lines seen so far.
func (f *fakeSearchServer) recordedCommands() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.commands...)
}

func (f *fakeSearchServer) capabilities() string {
	caps := "IMAP4rev1"
	if f.sortable {
		caps += " SORT"
	}
	if f.esearch {
		caps += " ESEARCH"
	}
	return caps
}

func (f *fakeSearchServer) serve(conn net.Conn) {
	defer conn.Close()

	if _, err := fmt.Fprintf(conn, "* OK [CAPABILITY %s] fake ready\r\n", f.capabilities()); err != nil {
		return
	}
	br := bufio.NewReader(conn)
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimSpace(line)
		tag, rest, _ := strings.Cut(line, " ")
		command, _, _ := strings.Cut(rest, " ")

		switch strings.ToUpper(command) {
		case "CAPABILITY":
			fmt.Fprintf(conn, "* CAPABILITY %s\r\n%s OK CAPABILITY completed\r\n", f.capabilities(), tag)
		case "LOGIN":
			fmt.Fprintf(conn, "%s OK LOGIN completed\r\n", tag)
		case "SELECT":
			fmt.Fprintf(conn, "* 3 EXISTS\r\n* OK [UIDVALIDITY 5] valid\r\n* OK [UIDNEXT 20] next\r\n%s OK [READ-WRITE] SELECT completed\r\n", tag)
		case "UID":
			f.serveUID(conn, tag, rest)
		case "LOGOUT":
			fmt.Fprintf(conn, "* BYE Logging out\r\n%s OK LOGOUT completed\r\n", tag)
			return
		default:
			fmt.Fprintf(conn, "%s OK completed\r\n", tag)
		}
	}
}

// serveUID handles the UID subcommands the fallback issues: SORT, SEARCH and
// FETCH.
func (f *fakeSearchServer) serveUID(conn net.Conn, tag, rest string) {
	f.mu.Lock()
	f.commands = append(f.commands, tag+" "+rest)
	f.mu.Unlock()

	_, afterUID, _ := strings.Cut(rest, " ")
	sub, _, _ := strings.Cut(afterUID, " ")

	switch strings.ToUpper(sub) {
	case "SORT":
		fmt.Fprintf(conn, "* SORT %s\r\n%s OK SORT completed\r\n", uidList(f.result), tag)
	case "SEARCH":
		if strings.Contains(afterUID, "RETURN") {
			fmt.Fprintf(conn, "* ESEARCH (TAG %q) UID ALL %s\r\n%s OK SEARCH completed\r\n", tag, uidSet(f.result), tag)
			return
		}
		fmt.Fprintf(conn, "* SEARCH %s\r\n%s OK SEARCH completed\r\n", uidList(f.result), tag)
	case "FETCH":
		f.serveFetch(conn, tag, afterUID)
	default:
		fmt.Fprintf(conn, "%s OK completed\r\n", tag)
	}
}

// serveFetch answers a UID FETCH with one FETCH response per requested UID. A
// real server replies in ascending UID order regardless of the order the UID
// set was sent, so the fake does too — that is what makes the sort path's
// re-ordering observable.
func (f *fakeSearchServer) serveFetch(conn net.Conn, tag, afterUID string) {
	requested := parseUIDSet(afterUID)
	uids := make([]goimap.UID, 0, len(requested))
	for uid := range requested {
		uids = append(uids, uid)
	}
	slices.Sort(uids)

	var b strings.Builder
	for _, uid := range uids {
		f.mu.Lock()
		msg, ok := f.messages[uid]
		f.mu.Unlock()
		if !ok {
			continue
		}
		header := fmt.Appendf(nil,
			"From: %s <sender@example.test>\r\nSubject: %s\r\nDate: %s\r\n\r\n",
			msg.from, msg.subject, msg.date.Format(time.RFC1123Z))
		fmt.Fprintf(&b, "* 1 FETCH (UID %d FLAGS (%s) INTERNALDATE %q RFC822.SIZE %d BODYSTRUCTURE (\"TEXT\" \"PLAIN\" (\"CHARSET\" \"utf-8\") NIL NIL \"7BIT\" 1 1) BODY[HEADER.FIELDS (From To Cc Subject Date Message-ID In-Reply-To References)] {%d}\r\n",
			uid, strings.Join(flagNames(msg.flags), " "), msg.date.Format("_2-Jan-2006 15:04:05 -0700"), msg.size, len(header))
		b.Write(header)
		b.WriteString(")\r\n")
	}
	b.WriteString(tag + " OK FETCH completed\r\n")
	io.WriteString(conn, b.String())
}

func flagNames(flags []goimap.Flag) []string {
	out := make([]string, 0, len(flags))
	for _, f := range flags {
		out = append(out, string(f))
	}
	return out
}

// uidList renders uids space-separated, as SEARCH and SORT do.
func uidList(uids []goimap.UID) string {
	parts := make([]string, 0, len(uids))
	for _, uid := range uids {
		parts = append(parts, strconv.FormatUint(uint64(uid), 10))
	}
	return strings.Join(parts, " ")
}

// uidSet renders uids comma-separated, as an ESEARCH ALL result does.
func uidSet(uids []goimap.UID) string {
	parts := make([]string, 0, len(uids))
	for _, uid := range uids {
		parts = append(parts, strconv.FormatUint(uint64(uid), 10))
	}
	return strings.Join(parts, ",")
}

// parseUIDSet extracts the UID set that follows "FETCH " and precedes the
// parenthesised item list, e.g. "FETCH 10:12 (UID FLAGS)", and expands ranges
// into the set of requested UIDs. go-imap encodes an ascending UID list as a
// range, so both forms must be understood.
func parseUIDSet(afterUID string) map[goimap.UID]struct{} {
	_, args, _ := strings.Cut(afterUID, " ")
	args, _, _ = strings.Cut(args, " ")
	args = strings.TrimSpace(args)
	if end := strings.IndexByte(args, ' '); end >= 0 {
		args = args[:end]
	}
	set := map[goimap.UID]struct{}{}
	for part := range strings.SplitSeq(args, ",") {
		lo, hi, ranged := strings.Cut(strings.TrimSpace(part), ":")
		loNum, err := strconv.ParseUint(lo, 10, 32)
		if err != nil {
			continue
		}
		hiNum := loNum
		if ranged {
			if n, err := strconv.ParseUint(hi, 10, 32); err == nil {
				hiNum = n
			}
		}
		for n := loNum; n <= hiNum; n++ {
			set[goimap.UID(n)] = struct{}{}
		}
	}
	return set
}

// searchTestConn returns a selected connection against the fake server.
func searchTestConn(t *testing.T, srv *fakeSearchServer) *imap.Conn {
	t.Helper()
	srv.start()
	p, err := imap.NewPool(srv.config(), "alice", "s3cret", imap.PoolOptions{MaxConns: 1})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Logf("pool close: %v", err)
		}
	})
	c, err := p.Acquire(t.Context())
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	t.Cleanup(c.Release)
	if _, err := c.Select(t.Context(), "INBOX"); err != nil {
		t.Fatalf("Select: %v", err)
	}
	return c
}

// searchUIDs returns the UID of each fetched message in order.
func searchUIDs(msgs []imap.FetchedMessage) []goimap.UID {
	out := make([]goimap.UID, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, m.UID)
	}
	return out
}

// TestSearchMessagesUsesServerSort proves that a SORT-capable server is asked to
// sort and its order is preserved without a client-side re-sort.
func TestSearchMessagesUsesServerSort(t *testing.T) {
	srv := newFakeSearchServer(t)
	srv.sortable = true
	srv.esearch = true
	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	srv.result = []goimap.UID{12, 11, 10}
	srv.messages[12] = searchMessage{subject: "newest", from: "Nina", date: base.Add(3 * time.Hour), size: 300, flags: []goimap.Flag{goimap.FlagSeen}}
	srv.messages[11] = searchMessage{subject: "middle", from: "Mia", date: base.Add(2 * time.Hour), size: 200}
	srv.messages[10] = searchMessage{subject: "oldest", from: "Omar", date: base.Add(1 * time.Hour), size: 100}
	c := searchTestConn(t, srv)

	msgs, err := c.SearchMessages(t.Context(), imap.SearchCriteria{Subject: "report"})
	if err != nil {
		t.Fatalf("SearchMessages: %v", err)
	}
	if got, want := searchUIDs(msgs), []goimap.UID{12, 11, 10}; !equalUIDs(got, want) {
		t.Errorf("uids = %v, want server SORT order %v", got, want)
	}

	var sortCmd string
	for _, cmd := range srv.recordedCommands() {
		if strings.Contains(cmd, "SORT") {
			sortCmd = cmd
		}
	}
	if sortCmd == "" {
		t.Fatalf("no UID SORT issued; commands: %v", srv.recordedCommands())
	}
	for _, want := range []string{"REVERSE ARRIVAL", "SUBJECT", "report"} {
		if !strings.Contains(sortCmd, want) {
			t.Errorf("SORT command %q missing %q", sortCmd, want)
		}
	}
}

// TestSearchMessagesClientSortsWithoutSort proves the fallback without SORT:
// the SEARCH result is fetched and ordered newest-first client-side.
func TestSearchMessagesClientSortsWithoutSort(t *testing.T) {
	srv := newFakeSearchServer(t)
	srv.esearch = true
	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	// Ascending arrival order, as SEARCH reports; the client must reverse it.
	srv.result = []goimap.UID{10, 11, 12}
	srv.messages[10] = searchMessage{subject: "oldest", from: "Omar", date: base.Add(1 * time.Hour), size: 100}
	srv.messages[11] = searchMessage{subject: "middle", from: "Mia", date: base.Add(2 * time.Hour), size: 200}
	srv.messages[12] = searchMessage{subject: "newest", from: "Nina", date: base.Add(3 * time.Hour), size: 300}
	c := searchTestConn(t, srv)

	msgs, err := c.SearchMessages(t.Context(), imap.SearchCriteria{Subject: "report"})
	if err != nil {
		t.Fatalf("SearchMessages: %v", err)
	}
	if got, want := searchUIDs(msgs), []goimap.UID{12, 11, 10}; !equalUIDs(got, want) {
		t.Errorf("uids = %v, want client-sorted newest-first %v", got, want)
	}

	var searchCmd string
	for _, cmd := range srv.recordedCommands() {
		if strings.Contains(cmd, "SEARCH") {
			searchCmd = cmd
		}
	}
	if !strings.Contains(searchCmd, "RETURN (ALL)") {
		t.Errorf("SEARCH command %q did not request RETURN (ALL) from an ESEARCH server", searchCmd)
	}
}

// TestSearchMessagesWindowsBeforeFetch proves the fallback FETCHes only the
// requested page, not every matching UID: with a large result set and a small
// limit the FETCH carries exactly the window's UIDs.
func TestSearchMessagesWindowsBeforeFetch(t *testing.T) {
	srv := newFakeSearchServer(t)
	srv.sortable = true
	srv.esearch = true
	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	// 60 matches, newest first: UID 60 down to 1.
	for uid := 60; uid >= 1; uid-- {
		srv.result = append(srv.result, goimap.UID(uid))
		srv.messages[goimap.UID(uid)] = searchMessage{
			subject: fmt.Sprintf("m%d", uid),
			date:    base.Add(time.Duration(uid) * time.Minute),
		}
	}
	c := searchTestConn(t, srv)

	msgs, err := c.SearchMessages(t.Context(), imap.SearchCriteria{Subject: "report", Limit: 5, Offset: 10})
	if err != nil {
		t.Fatalf("SearchMessages: %v", err)
	}
	if got, want := searchUIDs(msgs), []goimap.UID{50, 49, 48, 47, 46}; !equalUIDs(got, want) {
		t.Errorf("window uids = %v, want %v", got, want)
	}
	fetched := fetchUIDSet(t, srv)
	if len(fetched) != 5 {
		t.Fatalf("FETCHed %d UIDs, want only the 5-UID window: %v", len(fetched), fetched)
	}
	for _, uid := range []goimap.UID{60, 55, 51, 45, 1} {
		if _, ok := fetched[uid]; ok {
			t.Errorf("FETCH included out-of-window UID %d", uid)
		}
	}
}

// TestSearchMessagesWithoutSortWindowsNewestUIDs proves the non-SORT fallback
// approximates newest-first by UID and also fetches only the window.
func TestSearchMessagesWithoutSortWindowsNewestUIDs(t *testing.T) {
	srv := newFakeSearchServer(t)
	srv.esearch = true
	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	// SEARCH reports ascending UID; UID 60 is the newest by approximation.
	for uid := 1; uid <= 60; uid++ {
		srv.result = append(srv.result, goimap.UID(uid))
		srv.messages[goimap.UID(uid)] = searchMessage{
			subject: fmt.Sprintf("m%d", uid),
			date:    base.Add(time.Duration(uid) * time.Minute),
		}
	}
	c := searchTestConn(t, srv)

	msgs, err := c.SearchMessages(t.Context(), imap.SearchCriteria{Subject: "report", Limit: 3, Offset: 2})
	if err != nil {
		t.Fatalf("SearchMessages: %v", err)
	}
	if got, want := searchUIDs(msgs), []goimap.UID{58, 57, 56}; !equalUIDs(got, want) {
		t.Errorf("window uids = %v, want newest-first window %v", got, want)
	}
	if fetched := fetchUIDSet(t, srv); len(fetched) != 3 {
		t.Errorf("FETCHed %d UIDs, want only the 3-UID window: %v", len(fetched), fetched)
	}
}

// TestSearchMessagesWithoutSortRefusesHugeResult proves the non-SORT fallback
// bounds the result set it will consider rather than iterating forever.
func TestSearchMessagesWithoutSortRefusesHugeResult(t *testing.T) {
	srv := newFakeSearchServer(t)
	srv.esearch = true
	for uid := 1; uid <= 10_001; uid++ {
		srv.result = append(srv.result, goimap.UID(uid))
	}
	c := searchTestConn(t, srv)

	_, err := c.SearchMessages(t.Context(), imap.SearchCriteria{Subject: "report"})
	if !errors.Is(err, imap.ErrSearchResultTooLarge) {
		t.Fatalf("SearchMessages error = %v, want ErrSearchResultTooLarge", err)
	}
}

// fetchUIDSet returns the set of UIDs named by the last recorded UID FETCH.
func fetchUIDSet(t *testing.T, srv *fakeSearchServer) map[goimap.UID]struct{} {
	t.Helper()
	for _, cmd := range srv.recordedCommands() {
		if _, rest, ok := strings.Cut(cmd, "UID "); ok && strings.HasPrefix(rest, "FETCH") {
			return parseUIDSet(rest)
		}
	}
	t.Fatalf("no UID FETCH recorded; commands: %v", srv.recordedCommands())
	return nil
}

// TestSearchMessagesSendsCriteria proves every criterion reaches the server as a
// SEARCH key, and that a plain (non-ESEARCH) server is asked with no RETURN.
func TestSearchMessagesSendsCriteria(t *testing.T) {
	srv := newFakeSearchServer(t)
	srv.result = nil // no matches; the command line is what matters
	c := searchTestConn(t, srv)

	_, err := c.SearchMessages(t.Context(), imap.SearchCriteria{
		Subject:  "needle",
		From:     "alice",
		To:       "bob",
		Body:     "hello",
		Since:    time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC),
		HasFlags: imap.FlagFlagged,
		NotFlags: imap.FlagSeen,
	})
	if err != nil {
		t.Fatalf("SearchMessages: %v", err)
	}

	commands := srv.recordedCommands()
	if len(commands) == 0 {
		t.Fatal("no SEARCH command recorded")
	}
	cmd := commands[len(commands)-1]
	for _, want := range []string{`SUBJECT "needle"`, `FROM "alice"`, `TO "bob"`, `BODY "hello"`, "SINCE", "FLAGGED", "UNSEEN"} {
		if !strings.Contains(cmd, want) {
			t.Errorf("SEARCH command %q missing %q", cmd, want)
		}
	}
	if strings.Contains(cmd, "RETURN") {
		t.Errorf("plain SEARCH server was asked for RETURN: %q", cmd)
	}
}

// TestSearchMessagesEmptyResult proves no FETCH is issued when the server
// matches nothing.
func TestSearchMessagesEmptyResult(t *testing.T) {
	srv := newFakeSearchServer(t)
	c := searchTestConn(t, srv)

	msgs, err := c.SearchMessages(t.Context(), imap.SearchCriteria{Subject: "absent"})
	if err != nil {
		t.Fatalf("SearchMessages: %v", err)
	}
	if len(msgs) != 0 {
		t.Errorf("SearchMessages = %v, want no messages", msgs)
	}
	for _, cmd := range srv.recordedCommands() {
		if strings.Contains(cmd, "FETCH") {
			t.Errorf("empty search issued a FETCH: %q", cmd)
		}
	}
}

// equalUIDs reports whether two UID slices are equal in order.
func equalUIDs(a, b []goimap.UID) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
