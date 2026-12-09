package imap_test

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// TestDeleteManyUsesUIDExpungeWhenUIDPlusAdvertised proves the UIDPLUS path: the
// server sees UID STORE + UID EXPUNGE and never a plain EXPUNGE, only the
// requested UID is expunged, and exactly that UID leaves the cache.
func TestDeleteManyUsesUIDExpungeWhenUIDPlusAdvertised(t *testing.T) {
	srv := newExpungeServer(t, true, []goimap.UID{1, 2, 3})
	srv.preDelete(1) // an unrelated message already flagged \Deleted

	store := new(fakeEnvelopeDeleter)
	idx := new(fakeExpungeRecorder)
	p := newExpungePool(t, srv)
	conn := acquireExpunge(t, p)
	res, err := imap.NewDeleter(store, idx).DeleteMany(t.Context(), conn, 7, "INBOX", []goimap.UID{2})
	conn.Release()
	if err != nil {
		t.Fatalf("DeleteMany: %v", err)
	}

	if res.Path != imap.ExpungeUIDPlus {
		t.Errorf("path = %v, want uidplus", res.Path)
	}
	if !slices.Equal(res.Expunged, []goimap.UID{2}) {
		t.Errorf("expunged = %v, want [2]", res.Expunged)
	}
	if !srv.sawCommand("UID STORE 2 +FLAGS.SILENT") {
		t.Errorf("server commands = %v, want a UID STORE of uid 2", srv.commands())
	}
	if !srv.sawCommand("UID EXPUNGE 2") {
		t.Errorf("server commands = %v, want UID EXPUNGE 2", srv.commands())
	}
	if srv.sawCommandPrefix("EXPUNGE") {
		t.Errorf("server commands = %v, want no plain EXPUNGE on the UIDPLUS path", srv.commands())
	}
	// UID EXPUNGE leaves the pre-existing \Deleted message (uid 1) in place.
	if got := srv.presentUIDs(); !slices.Equal(got, []goimap.UID{1, 3}) {
		t.Errorf("mailbox holds %v, want [1 3] (uid 1 untouched)", got)
	}
	want := []deletedRow{{uidValidity: srv.uidValidity, uid: 2}}
	if !slices.Equal(store.deleted, want) {
		t.Errorf("cache deletes = %v, want %v", store.deleted, want)
	}
	// The cached count follows the message out, so the next sync patches this
	// folder instead of rebuilding it.
	if want := []expungedCount{{mailbox: "INBOX", n: 1}}; !slices.Equal(idx.counts, want) {
		t.Errorf("recorded expunges = %v, want %v", idx.counts, want)
	}
}

// TestDeleteManyFallsBackToSearchDiffWithoutUIDPlus proves the fallback path: the
// server sees plain EXPUNGE (never UID EXPUNGE), and the cache rows removed are
// exactly the UIDs a UID SEARCH 1:* diff shows vanished — including a message
// another client had already flagged \Deleted.
func TestDeleteManyFallsBackToSearchDiffWithoutUIDPlus(t *testing.T) {
	srv := newExpungeServer(t, false, []goimap.UID{1, 2, 3})
	srv.preDelete(1) // concurrently flagged \Deleted, so plain EXPUNGE takes it too

	store := new(fakeEnvelopeDeleter)
	idx := new(fakeExpungeRecorder)
	p := newExpungePool(t, srv)
	conn := acquireExpunge(t, p)
	res, err := imap.NewDeleter(store, idx).DeleteMany(t.Context(), conn, 7, "INBOX", []goimap.UID{3})
	conn.Release()
	if err != nil {
		t.Fatalf("DeleteMany: %v", err)
	}

	if res.Path != imap.ExpungeFallback {
		t.Errorf("path = %v, want fallback", res.Path)
	}
	// UIDs 1 (already \Deleted) and 3 (requested) both vanished; 2 survives.
	if !slices.Equal(res.Expunged, []goimap.UID{1, 3}) {
		t.Errorf("expunged = %v, want [1 3]", res.Expunged)
	}
	if !srv.sawCommand("UID STORE 3 +FLAGS.SILENT") {
		t.Errorf("server commands = %v, want a UID STORE of uid 3", srv.commands())
	}
	if !srv.sawCommandPrefix("EXPUNGE") || srv.sawCommand("UID EXPUNGE") {
		t.Errorf("server commands = %v, want a plain EXPUNGE and no UID EXPUNGE", srv.commands())
	}
	if srv.searchCount() < 2 {
		t.Errorf("UID SEARCH calls = %d, want 2 (before and after the expunge)", srv.searchCount())
	}
	if got := srv.presentUIDs(); !slices.Equal(got, []goimap.UID{2}) {
		t.Errorf("mailbox holds %v, want [2]", got)
	}
	want := []deletedRow{
		{uidValidity: srv.uidValidity, uid: 1},
		{uidValidity: srv.uidValidity, uid: 3},
	}
	if !slices.Equal(store.deleted, want) {
		t.Errorf("cache deletes = %v, want %v", store.deleted, want)
	}
	// One count adjustment for the whole batch, covering both UIDs the search
	// diff showed had vanished.
	if want := []expungedCount{{mailbox: "INBOX", n: 2}}; !slices.Equal(idx.counts, want) {
		t.Errorf("recorded expunges = %v, want %v", idx.counts, want)
	}
}

// TestDeleteManyNoUIDsIsNoOp proves deleting nothing issues no command and removes
// no cache row.
func TestDeleteManyNoUIDsIsNoOp(t *testing.T) {
	srv := newExpungeServer(t, true, []goimap.UID{1})
	store := new(fakeEnvelopeDeleter)
	p := newExpungePool(t, srv)
	conn := acquireExpunge(t, p)
	res, err := imap.NewDeleter(store, new(fakeExpungeRecorder)).DeleteMany(t.Context(), conn, 7, "INBOX", nil)
	conn.Release()
	if err != nil {
		t.Fatalf("DeleteMany: %v", err)
	}
	if res.Path != imap.ExpungeUIDPlus || len(res.Expunged) != 0 {
		t.Errorf("result = %+v, want an empty uidplus-path result", res)
	}
	if srv.sawCommand("UID ") || srv.sawCommandPrefix("EXPUNGE") {
		t.Errorf("server commands = %v, want no delete command", srv.commands())
	}
	if len(store.deleted) != 0 {
		t.Errorf("cache deletes = %v, want none", store.deleted)
	}
}

// deletedRow is one recorded EnvelopeDeleter.Delete call.
type deletedRow struct {
	uidValidity uint32
	uid         uint32
}

// fakeEnvelopeDeleter records the cache rows Delete removed.
type fakeEnvelopeDeleter struct {
	deleted []deletedRow
}

func (f *fakeEnvelopeDeleter) Delete(_ context.Context, _ int64, _ string, uidValidity, uid uint32) error {
	f.deleted = append(f.deleted, deletedRow{uidValidity: uidValidity, uid: uid})
	return nil
}

// expungedCount is one recorded ExpungeRecorder.RecordExpunged call.
type expungedCount struct {
	mailbox string
	n       uint32
}

// fakeExpungeRecorder records the counts the Deleter reports to the mailbox
// index, so a test can prove the cached count followed the messages out.
type fakeExpungeRecorder struct {
	counts []expungedCount
}

func (f *fakeExpungeRecorder) RecordExpunged(_ context.Context, _ int64, mailbox string, n uint32) error {
	f.counts = append(f.counts, expungedCount{mailbox: mailbox, n: n})
	return nil
}

// expungeServer is a minimal implicit-TLS IMAP server for the delete tests. It
// keeps the selected mailbox's UIDs and their \Deleted flag in memory, so a UID
// STORE actually changes what UID EXPUNGE and EXPUNGE remove and what UID SEARCH
// reports, and it records every command so a test can prove which path ran.
type expungeServer struct {
	host        string
	port        int
	uidValidity uint32

	mu      sync.Mutex
	uidplus bool
	present []goimap.UID
	deleted map[goimap.UID]bool
	log     []string
}

// newExpungeServer starts a fake server advertising (or not) UIDPLUS with the
// given mailbox contents.
func newExpungeServer(t *testing.T, uidplus bool, present []goimap.UID) *expungeServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	tlsLn := tls.NewListener(ln, selfSignedTLSConfig(t))
	s := &expungeServer{
		uidValidity: 1000,
		uidplus:     uidplus,
		present:     append([]goimap.UID(nil), present...),
		deleted:     map[goimap.UID]bool{},
	}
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

// config returns the Conn configuration pointing at the fake server.
func (s *expungeServer) config() imap.Config {
	return imap.Config{
		Host:      s.host,
		Port:      s.port,
		TLSConfig: &tls.Config{InsecureSkipVerify: true},
	}
}

// preDelete flags uid \Deleted before the test runs, modelling another client
// that already marked a message for removal.
func (s *expungeServer) preDelete(uid goimap.UID) {
	s.mu.Lock()
	s.deleted[uid] = true
	s.mu.Unlock()
}

// commands returns a copy of the command log.
func (s *expungeServer) commands() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.log...)
}

// sawCommand reports whether a logged command contains sub (case-insensitive).
func (s *expungeServer) sawCommand(sub string) bool {
	sub = strings.ToUpper(sub)
	for _, c := range s.commands() {
		if strings.Contains(c, sub) {
			return true
		}
	}
	return false
}

// sawCommandPrefix reports whether a logged command begins with prefix
// (case-insensitive), so a plain EXPUNGE can be told from UID EXPUNGE.
func (s *expungeServer) sawCommandPrefix(prefix string) bool {
	prefix = strings.ToUpper(prefix)
	for _, c := range s.commands() {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

// searchCount returns how many UID SEARCH commands the server saw.
func (s *expungeServer) searchCount() int {
	n := 0
	for _, c := range s.commands() {
		if strings.Contains(c, "UID SEARCH") {
			n++
		}
	}
	return n
}

// presentUIDs returns the surviving UIDs, ascending.
func (s *expungeServer) presentUIDs() []goimap.UID {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]goimap.UID(nil), s.present...)
}

// removeDeleted drops every uid in set that is flagged \Deleted.
func (s *expungeServer) removeDeleted(set []goimap.UID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	drop := map[goimap.UID]bool{}
	for _, uid := range set {
		if s.deleted[uid] {
			drop[uid] = true
			delete(s.deleted, uid)
		}
	}
	s.present = dropUIDs(s.present, drop)
}

// expungeAll drops every \Deleted UID.
func (s *expungeServer) expungeAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	drop := make(map[goimap.UID]bool, len(s.deleted))
	for uid := range s.deleted {
		drop[uid] = true
	}
	clear(s.deleted)
	s.present = dropUIDs(s.present, drop)
}

func dropUIDs(in []goimap.UID, drop map[goimap.UID]bool) []goimap.UID {
	out := in[:0]
	for _, uid := range in {
		if !drop[uid] {
			out = append(out, uid)
		}
	}
	return out
}

func (s *expungeServer) serve(conn net.Conn) {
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
		command, args, _ := strings.Cut(rest, " ")

		s.mu.Lock()
		s.log = append(s.log, strings.ToUpper(rest))
		s.mu.Unlock()

		var reply string
		switch strings.ToUpper(command) {
		case "CAPABILITY":
			caps := "IMAP4rev1"
			if s.uidplus {
				caps += " UIDPLUS"
			}
			reply = fmt.Sprintf("* CAPABILITY %s\r\n%s OK CAPABILITY completed\r\n", caps, tag)
		case "LOGIN":
			reply = fmt.Sprintf("%s OK LOGIN completed\r\n", tag)
		case "SELECT":
			s.mu.Lock()
			exists := len(s.present)
			s.mu.Unlock()
			reply = fmt.Sprintf("* %d EXISTS\r\n* OK [UIDVALIDITY %d] UIDs valid\r\n* OK [UIDNEXT 100] Predicted next UID\r\n%s OK [READ-WRITE] SELECT completed\r\n",
				exists, s.uidValidity, tag)
		case "UID":
			reply = s.handleUID(tag, args)
		case "EXPUNGE":
			s.expungeAll()
			reply = fmt.Sprintf("%s OK EXPUNGE completed\r\n", tag)
		case "NOOP":
			reply = fmt.Sprintf("%s OK NOOP completed\r\n", tag)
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

// handleUID answers the UID subcommands the delete flow uses: STORE
// +FLAGS.SILENT, EXPUNGE and SEARCH 1:*.
func (s *expungeServer) handleUID(tag, args string) string {
	sub, rest, _ := strings.Cut(args, " ")
	switch strings.ToUpper(sub) {
	case "STORE":
		setStr, _, _ := strings.Cut(rest, " ")
		for _, uid := range s.parseSet(setStr) {
			s.mu.Lock()
			s.deleted[uid] = true
			s.mu.Unlock()
		}
		return fmt.Sprintf("%s OK STORE completed\r\n", tag)
	case "EXPUNGE":
		setStr, _, _ := strings.Cut(rest, " ")
		s.removeDeleted(s.parseSet(setStr))
		return fmt.Sprintf("%s OK UID EXPUNGE completed\r\n", tag)
	case "SEARCH":
		s.mu.Lock()
		nums := make([]string, 0, len(s.present))
		for _, uid := range s.present {
			nums = append(nums, strconv.FormatUint(uint64(uid), 10))
		}
		s.mu.Unlock()
		return fmt.Sprintf("* SEARCH %s\r\n%s OK SEARCH completed\r\n", strings.Join(nums, " "), tag)
	default:
		return fmt.Sprintf("%s OK completed\r\n", tag)
	}
}

// parseSet expands a UID set such as "2" or "1:3" (with "*" meaning the last
// present UID) into its members.
func (s *expungeServer) parseSet(set string) []goimap.UID {
	s.mu.Lock()
	maxUID := goimap.UID(0)
	if len(s.present) > 0 {
		maxUID = s.present[len(s.present)-1]
	}
	s.mu.Unlock()

	var out []goimap.UID
	for part := range strings.SplitSeq(set, ",") {
		lo, hi, ranged := strings.Cut(part, ":")
		start, err := strconv.ParseUint(lo, 10, 32)
		if err != nil {
			continue
		}
		end := start
		if ranged {
			if hi == "*" {
				end = uint64(maxUID)
			} else {
				end, _ = strconv.ParseUint(hi, 10, 32)
			}
		}
		for u := start; u > 0 && u <= end; u++ {
			out = append(out, goimap.UID(u))
		}
	}
	return out
}

// newExpungePool builds a one-connection pool against the fake server and closes
// it at cleanup.
func newExpungePool(t *testing.T, srv *expungeServer) *imap.Pool {
	t.Helper()
	p, err := imap.NewPool(srv.config(), "alice", "s3cret", imap.PoolOptions{MaxConns: 1})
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

// acquireExpunge checks out a connection, failing the test on error.
func acquireExpunge(t *testing.T, p *imap.Pool) *imap.Conn {
	t.Helper()
	c, err := p.Acquire(t.Context())
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	return c
}

// TestDeleteManySendsOneStoreAndOneExpunge proves a batch delete of several
// messages is one UID STORE and one UID EXPUNGE naming the whole set, and that
// every expunged UID leaves the cache — not one command per message.
func TestDeleteManySendsOneStoreAndOneExpunge(t *testing.T) {
	srv := newExpungeServer(t, true, []goimap.UID{1, 2, 3, 4})
	store := new(fakeEnvelopeDeleter)
	p := newExpungePool(t, srv)
	conn := acquireExpunge(t, p)
	res, err := imap.NewDeleter(store, new(fakeExpungeRecorder)).DeleteMany(t.Context(), conn, 7, "INBOX", []goimap.UID{1, 2, 4})
	conn.Release()
	if err != nil {
		t.Fatalf("DeleteMany: %v", err)
	}

	if res.Path != imap.ExpungeUIDPlus {
		t.Errorf("path = %v, want uidplus", res.Path)
	}
	if !slices.Equal(res.Expunged, []goimap.UID{1, 2, 4}) {
		t.Errorf("expunged = %v, want [1 2 4]", res.Expunged)
	}
	if got := countCommands(srv.commands(), "UID STORE"); got != 1 {
		t.Errorf("UID STORE count = %d (%v), want 1 for the whole set", got, srv.commands())
	}
	if !srv.sawCommand("UID STORE 1:2,4 +FLAGS.SILENT") {
		t.Errorf("server commands = %v, want one UID STORE of the set 1:2,4", srv.commands())
	}
	if got := countCommands(srv.commands(), "UID EXPUNGE"); got != 1 {
		t.Errorf("UID EXPUNGE count = %d (%v), want 1 for the whole set", got, srv.commands())
	}
	if got := srv.presentUIDs(); !slices.Equal(got, []goimap.UID{3}) {
		t.Errorf("mailbox holds %v, want [3]", got)
	}
	want := []deletedRow{
		{uidValidity: srv.uidValidity, uid: 1},
		{uidValidity: srv.uidValidity, uid: 2},
		{uidValidity: srv.uidValidity, uid: 4},
	}
	if !slices.Equal(store.deleted, want) {
		t.Errorf("cache deletes = %v, want %v", store.deleted, want)
	}
}

// TestDeleteManyFallbackDropsTheWholeSet proves the fallback path keeps its
// single plain EXPUNGE for a set too, and removes the cache rows of every UID
// the expunge actually took.
func TestDeleteManyFallbackDropsTheWholeSet(t *testing.T) {
	srv := newExpungeServer(t, false, []goimap.UID{1, 2, 3})
	store := new(fakeEnvelopeDeleter)
	p := newExpungePool(t, srv)
	conn := acquireExpunge(t, p)
	res, err := imap.NewDeleter(store, new(fakeExpungeRecorder)).DeleteMany(t.Context(), conn, 7, "INBOX", []goimap.UID{1, 3})
	conn.Release()
	if err != nil {
		t.Fatalf("DeleteMany: %v", err)
	}

	if res.Path != imap.ExpungeFallback {
		t.Errorf("path = %v, want fallback", res.Path)
	}
	if !slices.Equal(res.Expunged, []goimap.UID{1, 3}) {
		t.Errorf("expunged = %v, want [1 3]", res.Expunged)
	}
	if got := countCommands(srv.commands(), "UID STORE"); got != 1 {
		t.Errorf("UID STORE count = %d (%v), want 1 for the whole set", got, srv.commands())
	}
	if got := countCommands(srv.commands(), "EXPUNGE"); got != 1 || srv.sawCommand("UID EXPUNGE") {
		t.Errorf("server commands = %v, want one plain EXPUNGE and no UID EXPUNGE", srv.commands())
	}
	want := []deletedRow{
		{uidValidity: srv.uidValidity, uid: 1},
		{uidValidity: srv.uidValidity, uid: 3},
	}
	if !slices.Equal(store.deleted, want) {
		t.Errorf("cache deletes = %v, want %v", store.deleted, want)
	}
}

// fakeDeleteConn is the DeleteConn seam for the tests that delete without a
// server: it keeps the mailbox's UIDs in memory, so UID EXPUNGE and the
// fallback EXPUNGE really remove what they name, and it records the commands the
// Deleter sent.
type fakeDeleteConn struct {
	uidPlus     bool
	uidValidity uint32
	uids        []goimap.UID

	marked        []goimap.UID
	uidExpunges   []string
	plainExpunges int
}

// Select reports the mailbox with the UIDVALIDITY the cache is keyed by.
func (f *fakeDeleteConn) Select(context.Context, string) (*goimap.SelectData, error) {
	return &goimap.SelectData{UIDValidity: f.uidValidity, NumMessages: uint32(len(f.uids))}, nil
}

// UIDValidity is the selected mailbox's UIDVALIDITY.
func (f *fakeDeleteConn) UIDValidity() uint32 { return f.uidValidity }

// SupportsUIDPlus reports the capability the test configured.
func (f *fakeDeleteConn) SupportsUIDPlus(context.Context) (bool, error) { return f.uidPlus, nil }

// MarkDeleted records the \Deleted flag the Deleter set.
func (f *fakeDeleteConn) MarkDeleted(_ context.Context, set goimap.UIDSet) error {
	for _, uid := range f.uids {
		if set.Contains(uid) {
			f.marked = append(f.marked, uid)
		}
	}
	return nil
}

// ExpungeUIDs removes exactly the flagged UIDs in set, as UID EXPUNGE does.
func (f *fakeDeleteConn) ExpungeUIDs(_ context.Context, set goimap.UIDSet) error {
	f.uidExpunges = append(f.uidExpunges, set.String())
	f.remove(func(uid goimap.UID) bool { return set.Contains(uid) })
	return nil
}

// ExpungeAll removes every flagged UID, as plain EXPUNGE does.
func (f *fakeDeleteConn) ExpungeAll(_ context.Context) error {
	f.plainExpunges++
	f.remove(func(uid goimap.UID) bool { return slices.Contains(f.marked, uid) })
	return nil
}

// SearchUIDs reports the surviving UIDs, as UID SEARCH 1:* does.
func (f *fakeDeleteConn) SearchUIDs(_ context.Context) ([]goimap.UID, error) {
	return slices.Clone(f.uids), nil
}

// remove drops the UIDs matching gone from the mailbox.
func (f *fakeDeleteConn) remove(gone func(goimap.UID) bool) {
	f.uids = slices.DeleteFunc(f.uids, gone)
}
