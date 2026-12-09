// This file exercises the move flow (internal/imap/move.go) two ways: the Mover
// against a fake MoveConn, so the ordering and the cache bookkeeping are pinned
// without a server, and the pooled connection against a minimal IMAP server that
// records its commands, so "UID MOVE and nothing else" — no COPY + STORE +
// EXPUNGE fallback (D10) — is proven at the wire.
package imap_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// fakeMoveConn is the MoveConn seam stand-in: it records the mailbox the Mover
// selected and the moves it sent, reports the capability and the identity the
// test configured, and remembers what an undo resolved.
type fakeMoveConn struct {
	supports      bool
	uidPlus       bool
	uidValidity   uint32
	selectErr     error
	capabilityErr error
	moveErr       error

	// destUIDs is what the server reports in COPYUID, messageIDs what a FETCH
	// of the source answers, and searchUIDs what a Message-ID search finds.
	destUIDs     []goimap.UID
	messageIDs   []string
	messageIDErr error
	searchUIDs   []goimap.UID
	searchErr    error

	selected []string
	moves    []moveCall
	fetched  []string
	searched [][]string
}

// moveCall is one recorded UID MOVE: the UID set as the server would see it and
// the destination mailbox.
type moveCall struct {
	set  string
	dest string
}

func (f *fakeMoveConn) Select(_ context.Context, mailbox string) (*goimap.SelectData, error) {
	f.selected = append(f.selected, mailbox)
	if f.selectErr != nil {
		return nil, f.selectErr
	}
	return &goimap.SelectData{UIDValidity: f.uidValidity}, nil
}

func (f *fakeMoveConn) UIDValidity() uint32 { return f.uidValidity }

func (f *fakeMoveConn) SupportsMove(context.Context) (bool, error) {
	if f.capabilityErr != nil {
		return false, f.capabilityErr
	}
	return f.supports, nil
}

func (f *fakeMoveConn) SupportsUIDPlus(context.Context) (bool, error) {
	if f.capabilityErr != nil {
		return false, f.capabilityErr
	}
	return f.uidPlus, nil
}

func (f *fakeMoveConn) MessageIDs(_ context.Context, set goimap.UIDSet) ([]string, error) {
	f.fetched = append(f.fetched, set.String())
	if f.messageIDErr != nil {
		return nil, f.messageIDErr
	}
	return f.messageIDs, nil
}

func (f *fakeMoveConn) SearchMessageIDs(_ context.Context, ids []string) ([]goimap.UID, error) {
	f.searched = append(f.searched, ids)
	if f.searchErr != nil {
		return nil, f.searchErr
	}
	return f.searchUIDs, nil
}

func (f *fakeMoveConn) Move(_ context.Context, set goimap.UIDSet, dest string) ([]goimap.UID, error) {
	f.moves = append(f.moves, moveCall{set: set.String(), dest: dest})
	if f.moveErr != nil {
		return nil, f.moveErr
	}
	return f.destUIDs, nil
}

// moveCacheDelete is one recorded source-row delete.
type moveCacheDelete struct {
	userID      int64
	mailbox     string
	uidValidity uint32
	uid         uint32
}

// moveCache records the cache bookkeeping the Mover performed — the source rows
// it dropped and the destination index it invalidated — so a test can prove both
// halves happened, keyed the way the cache keys them, and can make either half
// fail.
type moveCache struct {
	deleted       []moveCacheDelete
	deleteFails   map[uint32]error
	invalidated   []string
	invalidateErr error
	// expunged is every (mailbox, count) the Mover reported to the index, so a
	// test can prove the source's cached count followed the moved messages out.
	expunged []moveCacheExpunge
}

// moveCacheExpunge is one recorded RecordExpunged call.
type moveCacheExpunge struct {
	mailbox string
	n       uint32
}

// RecordExpunged subtracts n from the source's cached count, the half of the
// move's bookkeeping that keeps the next sync patching rather than rebuilding.
func (c *moveCache) RecordExpunged(_ context.Context, _ int64, mailbox string, n uint32) error {
	c.expunged = append(c.expunged, moveCacheExpunge{mailbox: mailbox, n: n})
	return nil
}

func (c *moveCache) Delete(_ context.Context, userID int64, mailbox string, uidValidity, uid uint32) error {
	if err, ok := c.deleteFails[uid]; ok {
		return err
	}
	c.deleted = append(c.deleted, moveCacheDelete{userID: userID, mailbox: mailbox, uidValidity: uidValidity, uid: uid})
	return nil
}

func (c *moveCache) Invalidate(_ context.Context, _ int64, mailbox string) error {
	if c.invalidateErr != nil {
		return c.invalidateErr
	}
	c.invalidated = append(c.invalidated, mailbox)
	return nil
}

// discardLogger is the logger the Mover tests that do not assert on logs use.
func discardLogger() *slog.Logger { return slog.New(slog.NewTextHandler(new(bytes.Buffer), nil)) }

// TestMoverMovesOneMessage proves a single-message move selects the source once,
// sends one UID MOVE of that UID, drops exactly that source row under the
// selected UIDVALIDITY, and invalidates the destination index.
func TestMoverMovesOneMessage(t *testing.T) {
	conn := &fakeMoveConn{supports: true, uidValidity: 4242}
	cache := new(moveCache)

	res, err := imap.NewMover(cache, cache, discardLogger()).Move(t.Context(), conn, 7, "INBOX", []uint32{3}, "Archive")
	if err != nil {
		t.Fatalf("Move: %v", err)
	}

	if !slices.Equal(conn.selected, []string{"INBOX"}) {
		t.Errorf("selected mailboxes = %v, want [INBOX] once", conn.selected)
	}
	want := []moveCall{{set: "3", dest: "Archive"}}
	if !slices.Equal(conn.moves, want) {
		t.Errorf("moves = %v, want %v", conn.moves, want)
	}
	if !slices.Equal(res.Moved, []goimap.UID{3}) {
		t.Errorf("Moved = %v, want [3]", res.Moved)
	}
	wantDeletes := []moveCacheDelete{{userID: 7, mailbox: "INBOX", uidValidity: 4242, uid: 3}}
	if !slices.Equal(cache.deleted, wantDeletes) {
		t.Errorf("cache deletes = %v, want %v", cache.deleted, wantDeletes)
	}
	if !slices.Equal(cache.invalidated, []string{"Archive"}) {
		t.Errorf("invalidated = %v, want [Archive]", cache.invalidated)
	}
	// The source's cached count loses the moved message, so the next sync
	// patches the source rather than rebuilding it.
	if want := []moveCacheExpunge{{mailbox: "INBOX", n: 1}}; !slices.Equal(cache.expunged, want) {
		t.Errorf("recorded expunges = %v, want %v", cache.expunged, want)
	}
}

// TestMoverMovesASetInOneCommand proves a whole selection travels in one UID
// MOVE — not one command per message — and that every moved UID's source row is
// dropped.
func TestMoverMovesASetInOneCommand(t *testing.T) {
	conn := &fakeMoveConn{supports: true, uidValidity: 9}
	cache := new(moveCache)

	res, err := imap.NewMover(cache, cache, discardLogger()).Move(t.Context(), conn, 7, "INBOX", []uint32{2, 4, 7}, "Archive")
	if err != nil {
		t.Fatalf("Move: %v", err)
	}

	if len(conn.moves) != 1 {
		t.Fatalf("moves = %v, want one command for the whole set", conn.moves)
	}
	if got := conn.moves[0].set; got != "2:2,4:4,7:7" && got != "2,4,7" {
		t.Errorf("moved UID set = %q, want the set 2,4,7", got)
	}
	if got := len(res.Moved); got != 3 {
		t.Errorf("Moved = %v, want all three UIDs", res.Moved)
	}
	if got := len(cache.deleted); got != 3 {
		t.Errorf("cache deletes = %v, want one per moved UID", cache.deleted)
	}
}

// TestMoverUnsupportedSendsNoCommand proves a server without MOVE is refused
// before anything is sent: no UID MOVE, no cache write, and the error is the
// sentinel a caller can react to (D11).
func TestMoverUnsupportedSendsNoCommand(t *testing.T) {
	conn := &fakeMoveConn{supports: false, uidValidity: 1}
	cache := new(moveCache)

	res, err := imap.NewMover(cache, cache, discardLogger()).Move(t.Context(), conn, 7, "INBOX", []uint32{3}, "Archive")
	if !errors.Is(err, imap.ErrMoveUnsupported) {
		t.Fatalf("Move error = %v, want ErrMoveUnsupported", err)
	}
	if len(conn.moves) != 0 {
		t.Errorf("moves = %v, want none without MOVE", conn.moves)
	}
	if len(res.Moved) != 0 {
		t.Errorf("Moved = %v, want none", res.Moved)
	}
	if len(cache.deleted) != 0 || len(cache.invalidated) != 0 {
		t.Errorf("cache = %v / %v, want no writes", cache.deleted, cache.invalidated)
	}
}

// TestMoverRejectsAnEmptySet proves moving nothing is refused rather than
// treated as a folder-wide operation: no mailbox is selected, no command is
// sent, nothing is cached.
func TestMoverRejectsAnEmptySet(t *testing.T) {
	conn := &fakeMoveConn{supports: true, uidValidity: 1}
	cache := new(moveCache)

	_, err := imap.NewMover(cache, cache, discardLogger()).Move(t.Context(), conn, 7, "INBOX", nil, "Archive")
	if err == nil {
		t.Fatal("Move of an empty set error = nil, want a refusal")
	}
	if len(conn.selected) != 0 || len(conn.moves) != 0 {
		t.Errorf("selected = %v, moves = %v, want no command", conn.selected, conn.moves)
	}
	if len(cache.deleted) != 0 || len(cache.invalidated) != 0 {
		t.Errorf("cache = %v / %v, want no writes", cache.deleted, cache.invalidated)
	}
}

// TestMoverCacheCleanupFailureIsLoggedAndMoveSucceeds proves the IMAP move is
// authoritative: a source row that cannot be dropped costs a stale row until the
// next sync reconciles, not a reported failure, and the destination is still
// invalidated.
func TestMoverCacheCleanupFailureIsLoggedAndMoveSucceeds(t *testing.T) {
	conn := &fakeMoveConn{supports: true, uidValidity: 5}
	cache := &moveCache{deleteFails: map[uint32]error{4: errors.New("database is down")}}
	var logs bytes.Buffer

	res, err := imap.NewMover(cache, cache, slog.New(slog.NewTextHandler(&logs, nil))).
		Move(t.Context(), conn, 7, "INBOX", []uint32{4}, "Archive")
	if err != nil {
		t.Fatalf("Move error = %v, want the move reported as successful", err)
	}
	if !slices.Equal(res.Moved, []goimap.UID{4}) {
		t.Errorf("Moved = %v, want [4] despite the cache failure", res.Moved)
	}
	if !slices.Equal(cache.invalidated, []string{"Archive"}) {
		t.Errorf("invalidated = %v, want the destination invalidated anyway", cache.invalidated)
	}
	if got := logs.String(); !strings.Contains(got, "drop cached source row") {
		t.Errorf("logs = %q, want the cache-cleanup failure logged", got)
	}
}

// TestMoverInvalidationFailureIsReported proves the destination invalidation is
// mandatory: its failure is returned, and the result still names the messages
// that did move, so a caller can report "moved, but the folder needs a resync"
// rather than pretending nothing happened.
func TestMoverInvalidationFailureIsReported(t *testing.T) {
	conn := &fakeMoveConn{supports: true, uidValidity: 5}
	cache := &moveCache{invalidateErr: errors.New("database is down")}

	res, err := imap.NewMover(cache, cache, discardLogger()).Move(t.Context(), conn, 7, "INBOX", []uint32{4}, "Archive")
	if err == nil {
		t.Fatal("Move with a failing destination invalidation error = nil, want an error")
	}
	if !slices.Equal(res.Moved, []goimap.UID{4}) {
		t.Errorf("Moved = %v, want [4]: the messages did move", res.Moved)
	}
}

// moveServer is a minimal implicit-TLS IMAP server for the move tests. It
// answers CAPABILITY with (or without) MOVE, SELECT with a UIDVALIDITY, and UID
// MOVE with OK. Every other modifying command is refused, so a COPY + STORE +
// EXPUNGE fallback fails loudly instead of passing quietly, and every command is
// logged so a test can prove which one ran.
type moveServer struct {
	host        string
	port        int
	uidValidity uint32

	mu     sync.Mutex
	move   bool
	log    []string
	probes int

	// copyUIDs is the COPYUID pair list the MOVE reply carries ("3 9"), and
	// messageID / searchUIDs are what the undo's FETCH and SEARCH answer.
	copyUIDs   string
	messageID  string
	searchUIDs string
	searches   []string
}

// newMoveServer starts the fake server advertising MOVE when move is true.
func newMoveServer(t *testing.T, move bool) *moveServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	tlsLn := tls.NewListener(ln, selfSignedTLSConfig(t))
	s := &moveServer{uidValidity: 777, move: move}
	go func() {
		for {
			conn, err := tlsLn.Accept()
			if err != nil {
				return // listener closed at cleanup
			}
			go s.serve(conn)
		}
	}()
	t.Cleanup(func() { _ = tlsLn.Close() })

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
func (s *moveServer) config() imap.Config {
	return imap.Config{
		Host:      s.host,
		Port:      s.port,
		TLSConfig: &tls.Config{InsecureSkipVerify: true},
	}
}

// commands returns a copy of the command log.
func (s *moveServer) commands() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.log...)
}

// capabilityProbes returns how many CAPABILITY commands the server has read.
func (s *moveServer) capabilityProbes() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.probes
}

func (s *moveServer) serve(conn net.Conn) {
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
		s.log = append(s.log, rest)
		s.mu.Unlock()

		var reply string
		switch strings.ToUpper(command) {
		case "CAPABILITY":
			s.mu.Lock()
			s.probes++
			s.mu.Unlock()
			caps := "IMAP4rev1 UIDPLUS"
			if s.move {
				caps += " MOVE"
			}
			reply = fmt.Sprintf("* CAPABILITY %s\r\n%s OK CAPABILITY completed\r\n", caps, tag)
		case "LOGIN":
			reply = fmt.Sprintf("%s OK LOGIN completed\r\n", tag)
		case "SELECT":
			reply = fmt.Sprintf("* 3 EXISTS\r\n* OK [UIDVALIDITY %d] UIDs valid\r\n* OK [UIDNEXT 20] Predicted next UID\r\n%s OK [READ-WRITE] SELECT completed\r\n",
				s.uidValidity, tag)
		case "UID":
			reply = s.handleUID(tag, args)
		case "NOOP":
			reply = fmt.Sprintf("%s OK NOOP completed\r\n", tag)
		case "LOGOUT":
			fmt.Fprintf(conn, "* BYE Logging out\r\n%s OK LOGOUT completed\r\n", tag)
			return
		default:
			// COPY, STORE and EXPUNGE land here: the fake refuses them so a
			// fallback move cannot pass as a successful one.
			reply = fmt.Sprintf("%s NO unsupported in this fake\r\n", tag)
		}
		if _, err := conn.Write([]byte(reply)); err != nil {
			return
		}
	}
}

// handleUID answers the UID subcommands the move and undo flows use. MOVE,
// SEARCH and FETCH are accepted; a COPY, STORE or EXPUNGE is refused.
func (s *moveServer) handleUID(tag, args string) string {
	sub, rest, _ := strings.Cut(args, " ")
	switch {
	case strings.EqualFold(sub, "MOVE"):
		// A UIDPLUS server names the destination UIDs in COPYUID; the fake
		// answers with the number a test configured, which is what the inverse
		// move is then addressed to.
		if s.copyUIDs == "" {
			return fmt.Sprintf("%s OK MOVE completed\r\n", tag)
		}
		return fmt.Sprintf("* OK [COPYUID %d %s] copied\r\n%s OK MOVE completed\r\n", s.uidValidity, s.copyUIDs, tag)
	case strings.EqualFold(sub, "SEARCH"):
		s.mu.Lock()
		s.searches = append(s.searches, rest)
		s.mu.Unlock()
		if s.searchUIDs == "" {
			return fmt.Sprintf("%s OK SEARCH completed\r\n", tag)
		}
		return fmt.Sprintf("* SEARCH %s\r\n%s OK SEARCH completed\r\n", s.searchUIDs, tag)
	case strings.EqualFold(sub, "FETCH"):
		if s.messageID == "" {
			return fmt.Sprintf("* 1 FETCH (UID 3)\r\n%s OK FETCH completed\r\n", tag)
		}
		payload := fmt.Sprintf("Message-ID: <%s>\r\n\r\n", s.messageID)
		return fmt.Sprintf("* 1 FETCH (UID 3 BODY[HEADER.FIELDS (Message-ID)] {%d}\r\n%s)\r\n%s OK FETCH completed\r\n",
			len(payload), payload, tag)
	}
	return fmt.Sprintf("%s NO unsupported in this fake\r\n", tag)
}

// newMovePool builds a one-connection pool against the fake server and closes it
// at cleanup.
func newMovePool(t *testing.T, srv *moveServer) *imap.Pool {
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

// acquireMove checks out a connection, failing the test on error.
func acquireMove(t *testing.T, p *imap.Pool) *imap.Conn {
	t.Helper()
	c, err := p.Acquire(t.Context())
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	return c
}

// TestConnMoveSendsOneUIDMove proves the successful path is exactly one
// UID MOVE: no COPY, no STORE, no EXPUNGE.
func TestConnMoveSendsOneUIDMove(t *testing.T) {
	srv := newMoveServer(t, true)
	conn := acquireMove(t, newMovePool(t, srv))
	defer conn.Release()

	ctx := t.Context()
	if _, err := conn.Select(ctx, "INBOX"); err != nil {
		t.Fatalf("Select: %v", err)
	}
	if ok, err := conn.SupportsMove(ctx); err != nil || !ok {
		t.Fatalf("SupportsMove = (%v, %v), want (true, nil)", ok, err)
	}
	if _, err := conn.Move(t.Context(), goimap.UIDSetNum(3), "Archive"); err != nil {
		t.Fatalf("Move: %v", err)
	}

	commands := srv.commands()
	if got := countCommands(commands, "UID MOVE"); got != 1 {
		t.Errorf("UID MOVE count = %d (%v), want exactly 1", got, commands)
	}
	if !strings.Contains(strings.Join(commands, "\n"), `UID MOVE 3 "Archive"`) {
		t.Errorf("server commands = %v, want UID MOVE 3 Archive", commands)
	}
	for _, fallback := range []string{"COPY", "STORE", "EXPUNGE"} {
		if got := countCommands(commands, fallback); got != 0 {
			t.Errorf("%s count = %d (%v), want no COPY+STORE+EXPUNGE fallback (D10)", fallback, got, commands)
		}
	}
}

// TestConnSupportsMoveCachesTheProbe proves the capability answer is asked once
// per connection: a page render and the move it precedes do not pay for
// CAPABILITY twice.
func TestConnSupportsMoveCachesTheProbe(t *testing.T) {
	srv := newMoveServer(t, true)
	conn := acquireMove(t, newMovePool(t, srv))
	defer conn.Release()

	ctx := t.Context()
	if ok, err := conn.SupportsMove(ctx); err != nil || !ok {
		t.Fatalf("SupportsMove = (%v, %v), want (true, nil)", ok, err)
	}
	probes := srv.capabilityProbes()
	if ok, err := conn.SupportsMove(ctx); err != nil || !ok {
		t.Fatalf("second SupportsMove = (%v, %v), want (true, nil)", ok, err)
	}
	if got := srv.capabilityProbes(); got != probes {
		t.Errorf("CAPABILITY probes = %d after a second ask, want the cached answer (no new probe)", got)
	}
}

// TestConnMoveRefusesWithoutAProbe proves the fallback is structurally
// unreachable: without a prior SupportsMove on the same connection, Move refuses
// rather than letting go-imap's client fall back to COPY + STORE + EXPUNGE.
func TestConnMoveRefusesWithoutAProbe(t *testing.T) {
	srv := newMoveServer(t, true)
	conn := acquireMove(t, newMovePool(t, srv))
	defer conn.Release()

	if _, err := conn.Move(t.Context(), goimap.UIDSetNum(3), "Archive"); !errors.Is(err, imap.ErrMoveUnsupported) {
		t.Fatalf("Move without a probe error = %v, want ErrMoveUnsupported", err)
	}
	commands := srv.commands()
	for _, forbidden := range []string{"MOVE", "COPY", "STORE", "EXPUNGE"} {
		if got := countCommands(commands, forbidden); got != 0 {
			t.Errorf("%s count = %d (%v), want no command at all", forbidden, got, commands)
		}
	}
}

// TestMoverRefusesAServerWithoutMove proves the whole flow against a server that
// does not advertise MOVE: the flow reports ErrMoveUnsupported and no modifying
// command — MOVE or fallback — reaches the server.
func TestMoverRefusesAServerWithoutMove(t *testing.T) {
	srv := newMoveServer(t, false)
	conn := acquireMove(t, newMovePool(t, srv))
	defer conn.Release()
	cache := new(moveCache)

	_, err := imap.NewMover(cache, cache, discardLogger()).Move(t.Context(), conn, 7, "INBOX", []uint32{3}, "Archive")
	if !errors.Is(err, imap.ErrMoveUnsupported) {
		t.Fatalf("Move error = %v, want ErrMoveUnsupported", err)
	}
	commands := srv.commands()
	for _, forbidden := range []string{"MOVE", "COPY", "STORE", "EXPUNGE"} {
		if got := countCommands(commands, forbidden); got != 0 {
			t.Errorf("%s count = %d (%v), want no move command", forbidden, got, commands)
		}
	}
	if len(cache.deleted) != 0 || len(cache.invalidated) != 0 {
		t.Errorf("cache = %v / %v, want no writes after a refusal", cache.deleted, cache.invalidated)
	}
}

// TestMoverRecordsCopyUIDsAndSkipsTheHeaderFetch proves the UIDPLUS path: the
// destination UIDs the server reported are the identity an undo uses, so the
// move pays no extra command for a Message-ID it does not need.
func TestMoverRecordsCopyUIDsAndSkipsTheHeaderFetch(t *testing.T) {
	conn := &fakeMoveConn{
		supports:   true,
		uidPlus:    true,
		destUIDs:   []goimap.UID{41, 42},
		messageIDs: []string{"ignored@example.test"},
	}

	res, err := imap.NewMover(new(moveCache), new(moveCache), discardLogger()).
		Move(t.Context(), conn, 7, "INBOX", []uint32{3, 4}, "Trash")
	if err != nil {
		t.Fatalf("Move: %v", err)
	}
	if !slices.Equal(res.DestUIDs, []goimap.UID{41, 42}) {
		t.Errorf("DestUIDs = %v, want the COPYUID pair [41 42]", res.DestUIDs)
	}
	if len(res.MessageIDs) != 0 {
		t.Errorf("MessageIDs = %v, want none: the server names the destination", res.MessageIDs)
	}
	if len(conn.fetched) != 0 {
		t.Errorf("fetched = %v, want no header fetch on a UIDPLUS server", conn.fetched)
	}
}

// TestMoverCapturesMessageIDsWithoutUIDPLUS proves the fallback identity: a
// server that will not report COPYUID gets one FETCH of the source's Message-ID
// headers before the move, so the undo can find the messages afterwards.
func TestMoverCapturesMessageIDsWithoutUIDPLUS(t *testing.T) {
	conn := &fakeMoveConn{
		supports:   true,
		uidPlus:    false,
		messageIDs: []string{"abc@example.test"},
	}
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))

	res, err := imap.NewMover(new(moveCache), new(moveCache), logger).
		Move(t.Context(), conn, 7, "INBOX", []uint32{3}, "Junk")
	if err != nil {
		t.Fatalf("Move: %v", err)
	}
	if !slices.Equal(conn.fetched, []string{"3"}) {
		t.Errorf("fetched = %v, want one FETCH of the moved set", conn.fetched)
	}
	if !slices.Equal(res.MessageIDs, []string{"abc@example.test"}) {
		t.Errorf("MessageIDs = %v, want the captured header", res.MessageIDs)
	}
	if got := logs.String(); !strings.Contains(got, "undo resolves by Message-ID") || !strings.Contains(got, "level=DEBUG") {
		t.Errorf("logs = %q, want the fallback logged at debug", got)
	}
}

// TestMoverLogsAUIDPLUSMoveWithoutCOPYUID proves the second way to end up with
// no destination UIDs is named in the log: a UIDPLUS server that answers MOVE
// without a COPYUID leaves the undo without an identity, and no header fetch
// was made to fall back on.
func TestMoverLogsAUIDPLUSMoveWithoutCOPYUID(t *testing.T) {
	conn := &fakeMoveConn{supports: true, uidPlus: true}
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))

	res, err := imap.NewMover(new(moveCache), new(moveCache), logger).
		Move(t.Context(), conn, 7, "INBOX", []uint32{3}, "Junk")
	if err != nil {
		t.Fatalf("Move: %v", err)
	}
	if len(res.DestUIDs) != 0 || len(res.MessageIDs) != 0 {
		t.Errorf("result = %+v, want no undo identity", res)
	}
	if len(conn.fetched) != 0 {
		t.Errorf("fetched = %v, want no header fetch on a UIDPLUS server", conn.fetched)
	}
	if got := logs.String(); !strings.Contains(got, "advertised UIDPLUS but reported no COPYUID") {
		t.Errorf("logs = %q, want the missing COPYUID logged", got)
	}
}

// TestMoverMovesWithoutAnUndoWhenTheHeaderFetchFails proves the header fetch is
// for the undo only: its failure is logged and the move still happens.
func TestMoverMovesWithoutAnUndoWhenTheHeaderFetchFails(t *testing.T) {
	conn := &fakeMoveConn{
		supports:     true,
		messageIDErr: errors.New("FETCH failed"),
	}
	var logs bytes.Buffer

	res, err := imap.NewMover(new(moveCache), new(moveCache), slog.New(slog.NewTextHandler(&logs, nil))).
		Move(t.Context(), conn, 7, "INBOX", []uint32{3}, "Trash")
	if err != nil {
		t.Fatalf("Move error = %v, want the move reported as successful", err)
	}
	if len(conn.moves) != 1 {
		t.Errorf("moves = %v, want the move sent anyway", conn.moves)
	}
	if len(res.MessageIDs) != 0 || len(res.DestUIDs) != 0 {
		t.Errorf("result = %+v, want no undo identity", res)
	}
	if got := logs.String(); !strings.Contains(got, "will not be undoable") {
		t.Errorf("logs = %q, want the lost undo logged", got)
	}
}

// TestMoveBackMovesTheRecordedDestinationUIDs proves the inverse of a UIDPLUS
// move is one UID MOVE of the destination UIDs, and that the cache bookkeeping
// runs the other way: the destination's rows are dropped and the source's index
// is invalidated.
func TestMoveBackMovesTheRecordedDestinationUIDs(t *testing.T) {
	conn := &fakeMoveConn{supports: true, uidPlus: true, uidValidity: 31}
	cache := new(moveCache)

	res, err := imap.NewMover(cache, cache, discardLogger()).
		MoveBack(t.Context(), conn, 7, "Trash", []goimap.UID{41}, nil, "INBOX")
	if err != nil {
		t.Fatalf("MoveBack: %v", err)
	}
	want := []moveCall{{set: "41", dest: "INBOX"}}
	if !slices.Equal(conn.moves, want) {
		t.Errorf("moves = %v, want %v", conn.moves, want)
	}
	if len(conn.searched) != 0 {
		t.Errorf("searched = %v, want no search when the UIDs are known", conn.searched)
	}
	if !slices.Equal(res.Moved, []goimap.UID{41}) {
		t.Errorf("Moved = %v, want [41]", res.Moved)
	}
	wantDeletes := []moveCacheDelete{{userID: 7, mailbox: "Trash", uidValidity: 31, uid: 41}}
	if !slices.Equal(cache.deleted, wantDeletes) {
		t.Errorf("cache deletes = %v, want %v", cache.deleted, wantDeletes)
	}
	if !slices.Equal(cache.invalidated, []string{"INBOX"}) {
		t.Errorf("invalidated = %v, want [INBOX]", cache.invalidated)
	}
}

// TestMoveBackResolvesByMessageIDInTheDestination proves the fallback: without
// COPYUID the inverse selects the folder the messages are in now, searches it by
// Message-ID, and moves what it found.
func TestMoveBackResolvesByMessageIDInTheDestination(t *testing.T) {
	conn := &fakeMoveConn{supports: true, uidValidity: 31, searchUIDs: []goimap.UID{88}}

	_, err := imap.NewMover(new(moveCache), new(moveCache), discardLogger()).
		MoveBack(t.Context(), conn, 7, "Trash", nil, []string{"abc@example.test"}, "INBOX")
	if err != nil {
		t.Fatalf("MoveBack: %v", err)
	}
	if !slices.Equal(conn.selected, []string{"Trash", "Trash"}) {
		t.Errorf("selected = %v, want the search and the move to address the destination", conn.selected)
	}
	if len(conn.searched) != 1 || !slices.Equal(conn.searched[0], []string{"abc@example.test"}) {
		t.Errorf("searched = %v, want the recorded Message-ID", conn.searched)
	}
	want := []moveCall{{set: "88", dest: "INBOX"}}
	if !slices.Equal(conn.moves, want) {
		t.Errorf("moves = %v, want %v", conn.moves, want)
	}
}

// TestMoveBackRefusesWithoutAnIdentity proves a move that recorded neither UID
// nor Message-ID is refused instead of moving something else.
func TestMoveBackRefusesWithoutAnIdentity(t *testing.T) {
	conn := &fakeMoveConn{supports: true}

	_, err := imap.NewMover(new(moveCache), new(moveCache), discardLogger()).
		MoveBack(t.Context(), conn, 7, "Trash", nil, nil, "INBOX")
	if err == nil {
		t.Fatal("MoveBack without an identity error = nil, want a refusal")
	}
	if len(conn.moves) != 0 || len(conn.selected) != 0 {
		t.Errorf("selected = %v, moves = %v, want no command", conn.selected, conn.moves)
	}
}

// TestMoveBackRefusesWhenTheMessagesAreGone proves a Message-ID search that
// finds nothing refuses rather than sending an empty move.
func TestMoveBackRefusesWhenTheMessagesAreGone(t *testing.T) {
	conn := &fakeMoveConn{supports: true}

	_, err := imap.NewMover(new(moveCache), new(moveCache), discardLogger()).
		MoveBack(t.Context(), conn, 7, "Trash", nil, []string{"gone@example.test"}, "INBOX")
	if err == nil {
		t.Fatal("MoveBack with nothing found error = nil, want a refusal")
	}
	if len(conn.moves) != 0 {
		t.Errorf("moves = %v, want none", conn.moves)
	}
}

// TestConnMoveReturnsTheCopyUIDs proves the wire half of the inverse: go-imap
// hands the MOVE reply's COPYUID back, and Conn surfaces the destination UIDs an
// undo is addressed to.
func TestConnMoveReturnsTheCopyUIDs(t *testing.T) {
	srv := newMoveServer(t, true)
	srv.copyUIDs = "3 9"
	conn := acquireMove(t, newMovePool(t, srv))
	defer conn.Release()

	ctx := t.Context()
	if _, err := conn.Select(ctx, "INBOX"); err != nil {
		t.Fatalf("Select: %v", err)
	}
	if ok, err := conn.SupportsMove(ctx); err != nil || !ok {
		t.Fatalf("SupportsMove = (%v, %v), want (true, nil)", ok, err)
	}
	destUIDs, err := conn.Move(t.Context(), goimap.UIDSetNum(3), "Archive")
	if err != nil {
		t.Fatalf("Move: %v", err)
	}
	if !slices.Equal(destUIDs, []goimap.UID{9}) {
		t.Errorf("dest UIDs = %v, want the COPYUID answer [9]", destUIDs)
	}
}

// TestConnMessageIDsFetchesOneHeaderField proves the fallback identity comes off
// the wire: one UID FETCH of BODY.PEEK[HEADER.FIELDS (Message-ID)], parsed into
// the bare id the search will use.
func TestConnMessageIDsFetchesOneHeaderField(t *testing.T) {
	srv := newMoveServer(t, true)
	srv.messageID = "abc@example.test"
	conn := acquireMove(t, newMovePool(t, srv))
	defer conn.Release()

	ids, err := conn.MessageIDs(t.Context(), goimap.UIDSetNum(3))
	if err != nil {
		t.Fatalf("MessageIDs: %v", err)
	}
	if !slices.Equal(ids, []string{"abc@example.test"}) {
		t.Errorf("ids = %v, want [abc@example.test]", ids)
	}
	commands := strings.Join(srv.commands(), "\n")
	if !strings.Contains(commands, "UID FETCH 3 ") || !strings.Contains(commands, "BODY.PEEK[HEADER.FIELDS") || !strings.Contains(commands, "Message-ID") {
		t.Errorf("commands = %q, want one UID FETCH of the Message-ID header", commands)
	}
}

// TestConnSearchMessageIDsSendsAnOrTree proves several Message-IDs travel in one
// SEARCH as an OR tree — the fields of one criteria are AND-ed, so a flat list
// would match nothing — and that the matching UIDs come back.
func TestConnSearchMessageIDsSendsAnOrTree(t *testing.T) {
	srv := newMoveServer(t, true)
	srv.searchUIDs = "9"
	conn := acquireMove(t, newMovePool(t, srv))
	defer conn.Release()

	if _, err := conn.Select(t.Context(), "Trash"); err != nil {
		t.Fatalf("Select: %v", err)
	}
	uids, err := conn.SearchMessageIDs(t.Context(), []string{"a@example.test", "b@example.test"})
	if err != nil {
		t.Fatalf("SearchMessageIDs: %v", err)
	}
	if !slices.Equal(uids, []goimap.UID{9}) {
		t.Errorf("uids = %v, want [9]", uids)
	}
	srv.mu.Lock()
	searches := append([]string(nil), srv.searches...)
	srv.mu.Unlock()
	if len(searches) != 1 {
		t.Fatalf("searches = %v, want one command", searches)
	}
	if got := searches[0]; !strings.Contains(got, "OR HEADER Message-ID") && !strings.Contains(got, "OR (HEADER") {
		t.Errorf("search = %q, want the two ids OR-ed", got)
	}
}
