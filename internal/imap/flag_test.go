package imap_test

import (
	"context"
	"slices"
	"testing"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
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

// flagRow is one recorded EnvelopeFlagger.SetFlag call.
type flagRow struct {
	userID      int64
	mailbox     string
	uidValidity uint32
	uid         uint32
	flag        int32
	on          bool
}

// fakeEnvelopeFlagger records the cache flag updates SetFlagged made.
type fakeEnvelopeFlagger struct {
	calls []flagRow
}

func (f *fakeEnvelopeFlagger) SetFlag(_ context.Context, userID int64, mailbox string, uidValidity, uid uint32, flag int32, on bool) error {
	f.calls = append(f.calls, flagRow{userID: userID, mailbox: mailbox, uidValidity: uidValidity, uid: uid, flag: flag, on: on})
	return nil
}
