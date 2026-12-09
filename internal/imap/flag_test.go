package imap_test

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// TestFlaggerSetsFlaggedViaStore proves the star toggle issues a UID STORE that
// adds \Flagged and then records the flag bit in the cache, keyed by UID under
// the mailbox's UIDVALIDITY.
func TestFlaggerSetsFlaggedViaStore(t *testing.T) {
	srv := newExpungeServer(t, true, []goimap.UID{5})
	store := new(fakeEnvelopeFlagger)
	p := newExpungePool(t, srv)
	conn := acquireExpunge(t, p)
	if err := imap.NewFlagger(store).SetFlagged(t.Context(), conn, 7, "INBOX", 5, true); err != nil {
		t.Fatalf("SetFlagged(true): %v", err)
	}
	conn.Release()

	if !srv.sawCommand(`UID STORE 5 +FLAGS.SILENT (\FLAGGED)`) {
		t.Errorf("server commands = %v, want UID STORE add \\Flagged", srv.commands())
	}
	want := []flagRow{{userID: 7, mailbox: "INBOX", uidValidity: srv.uidValidity, uid: 5, flag: imap.FlagFlagged, on: true}}
	if !slices.Equal(store.calls, want) {
		t.Errorf("cache flag calls = %v, want %v", store.calls, want)
	}
}

// TestFlaggerClearsFlaggedViaStore proves clearing the star uses a UID STORE
// DEL of \Flagged and records the cleared bit.
func TestFlaggerClearsFlaggedViaStore(t *testing.T) {
	srv := newExpungeServer(t, true, []goimap.UID{5})
	store := new(fakeEnvelopeFlagger)
	p := newExpungePool(t, srv)
	conn := acquireExpunge(t, p)
	if err := imap.NewFlagger(store).SetFlagged(t.Context(), conn, 7, "INBOX", 5, false); err != nil {
		t.Fatalf("SetFlagged(false): %v", err)
	}
	conn.Release()

	if !srv.sawCommand(`UID STORE 5 -FLAGS.SILENT (\FLAGGED)`) {
		t.Errorf("server commands = %v, want UID STORE remove \\Flagged", srv.commands())
	}
	want := []flagRow{{userID: 7, mailbox: "INBOX", uidValidity: srv.uidValidity, uid: 5, flag: imap.FlagFlagged, on: false}}
	if !slices.Equal(store.calls, want) {
		t.Errorf("cache flag calls = %v, want %v", store.calls, want)
	}
}

// flagRow is one recorded cache flag update: the per-message SetFlag call or the
// batch SetFlags call, whichever the Flagger made.
type flagRow struct {
	userID      int64
	mailbox     string
	uidValidity uint32
	uid         uint32
	uids        string // the batch call's UID set, joined as "2,4"
	flag        int32
	on          bool
}

// fakeEnvelopeFlagger records the cache flag updates the Flagger made, keeping
// the per-message and batch calls apart so a test can prove which one ran.
type fakeEnvelopeFlagger struct {
	calls      []flagRow
	batchCalls []flagRow
}

func (f *fakeEnvelopeFlagger) SetFlag(_ context.Context, userID int64, mailbox string, uidValidity, uid uint32, flag int32, on bool) error {
	f.calls = append(f.calls, flagRow{userID: userID, mailbox: mailbox, uidValidity: uidValidity, uid: uid, flag: flag, on: on})
	return nil
}

func (f *fakeEnvelopeFlagger) SetFlags(_ context.Context, userID int64, mailbox string, uidValidity uint32, uids []uint32, flag int32, on bool) (int64, error) {
	f.batchCalls = append(f.batchCalls, flagRow{
		userID: userID, mailbox: mailbox, uidValidity: uidValidity, uids: uidSetLabel(uids), flag: flag, on: on,
	})
	// The real repository reports the rows its statement matched; the fake
	// matches every UID it was given.
	return int64(len(uids)), nil
}

// uidSetLabel renders a UID set for comparison, so the recorded batch call stays
// a comparable value.
func uidSetLabel(uids []uint32) string {
	parts := make([]string, len(uids))
	for i, uid := range uids {
		parts[i] = strconv.FormatUint(uint64(uid), 10)
	}
	return strings.Join(parts, ",")
}

// TestFlaggerSetsFlaggedManyInOneStore proves the batch star change selects
// once, sends one UID STORE naming the whole set, and writes every UID's cached
// flag bit in one cache call.
func TestFlaggerSetsFlaggedManyInOneStore(t *testing.T) {
	srv := newExpungeServer(t, true, []goimap.UID{2, 3, 4})
	store := new(fakeEnvelopeFlagger)
	p := newExpungePool(t, srv)
	conn := acquireExpunge(t, p)
	n, err := imap.NewFlagger(store).SetFlaggedMany(t.Context(), conn, 7, "INBOX", []uint32{2, 4}, true)
	if err != nil {
		t.Fatalf("SetFlaggedMany: %v", err)
	}
	if n != 2 {
		t.Errorf("SetFlaggedMany affected %d rows, want 2 (the cached rows it matched)", n)
	}
	conn.Release()

	if got := countCommands(srv.commands(), "UID STORE"); got != 1 {
		t.Errorf("UID STORE count = %d (%v), want 1 for the whole set", got, srv.commands())
	}
	if !srv.sawCommand(`UID STORE 2,4 +FLAGS.SILENT (\FLAGGED)`) {
		t.Errorf("server commands = %v, want one UID STORE of the set 2,4", srv.commands())
	}
	want := []flagRow{{
		userID: 7, mailbox: "INBOX", uidValidity: srv.uidValidity,
		uids: "2,4", flag: imap.FlagFlagged, on: true,
	}}
	if !slices.Equal(store.batchCalls, want) {
		t.Errorf("cache batch flag calls = %v, want %v", store.batchCalls, want)
	}
	if len(store.calls) != 0 {
		t.Errorf("per-message cache flag calls = %v, want the batch call alone", store.calls)
	}
}

// TestFlaggerClearsFlaggedMany proves clearing a batch uses one UID STORE del
// and records the cleared bit for the whole set.
func TestFlaggerClearsFlaggedMany(t *testing.T) {
	srv := newExpungeServer(t, true, []goimap.UID{2, 3})
	store := new(fakeEnvelopeFlagger)
	p := newExpungePool(t, srv)
	conn := acquireExpunge(t, p)
	if _, err := imap.NewFlagger(store).SetFlaggedMany(t.Context(), conn, 7, "INBOX", []uint32{2, 3}, false); err != nil {
		t.Fatalf("SetFlaggedMany(false): %v", err)
	}
	conn.Release()

	if !srv.sawCommand(`UID STORE 2:3 -FLAGS.SILENT (\FLAGGED)`) {
		t.Errorf("server commands = %v, want one UID STORE removing \\Flagged", srv.commands())
	}
	want := []flagRow{{
		userID: 7, mailbox: "INBOX", uidValidity: srv.uidValidity,
		uids: "2,3", flag: imap.FlagFlagged, on: false,
	}}
	if !slices.Equal(store.batchCalls, want) {
		t.Errorf("cache batch flag calls = %v, want %v", store.batchCalls, want)
	}
}

// TestFlaggerOnNoUIDsIsNoOp proves an empty selection never reaches the server
// or the cache.
func TestFlaggerOnNoUIDsIsNoOp(t *testing.T) {
	srv := newExpungeServer(t, true, []goimap.UID{2})
	store := new(fakeEnvelopeFlagger)
	p := newExpungePool(t, srv)
	conn := acquireExpunge(t, p)
	if n, err := imap.NewFlagger(store).SetFlaggedMany(t.Context(), conn, 7, "INBOX", nil, true); err != nil {
		t.Fatalf("SetFlaggedMany(nil): %v", err)
	} else if n != 0 {
		t.Errorf("SetFlaggedMany(nil) affected %d rows, want 0", n)
	}
	conn.Release()

	if srv.sawCommand("UID STORE") {
		t.Errorf("server commands = %v, want no STORE", srv.commands())
	}
	if len(store.calls) != 0 || len(store.batchCalls) != 0 {
		t.Errorf("cache flag calls = %v / %v, want none", store.calls, store.batchCalls)
	}
}

// countCommands returns how many logged commands contain sub (case-insensitive).
func countCommands(commands []string, sub string) int {
	sub = strings.ToUpper(sub)
	n := 0
	for _, c := range commands {
		if strings.Contains(c, sub) {
			n++
		}
	}
	return n
}
