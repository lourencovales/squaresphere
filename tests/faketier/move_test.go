// This file exercises message moves (internal/imap/move.go) against the
// in-process fake server: it syncs a source folder cold, moves one message and
// then a set through UID MOVE, and asserts the source rows are gone from the
// cache, the destination's index row was invalidated, and a fresh sync of the
// destination lists the moved messages under the UIDs the server assigned.
// A server that does not advertise MOVE must be refused with
// ErrMoveUnsupported and nothing sent (D10, D11).
package faketier

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"testing"
	"time"

	goimap "github.com/emersion/go-imap/v2"

	webimap "git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// moveFixture is a fake server, a registry and the in-memory cache the move
// tests share: a source folder holding messages and an empty destination, both
// synced cold so the cache has a row for each.
type moveFixture struct {
	fake      *fakeIMAP
	registry  *webimap.Registry
	envelopes *memEnvelopes
	index     *memIndex
	source    string
	dest      string
	uids      []goimap.UID
}

// newMoveFixture seeds source with count messages and dest empty, then syncs both
// cold through the client under test. It returns the fixture with the source's
// UIDs in append order.
func newMoveFixture(t *testing.T, fake *fakeIMAP, source, dest string, count int) *moveFixture {
	t.Helper()

	seed := fake.dialClient(t)
	fake.createMailbox(t, seed, source)
	fake.createMailbox(t, seed, dest)
	base := time.Date(2026, 2, 20, 12, 0, 0, 0, time.UTC)
	uids := make([]goimap.UID, 0, count)
	for i := range count {
		uids = append(uids, fake.appendMessage(t, seed, source, base.Add(time.Duration(i)*time.Minute), syncMessage(i, base)))
	}

	registry, err := webimap.NewRegistry(fake.config(), webimap.RegistryOptions{
		Pool: webimap.PoolOptions{MaxConns: 1},
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	t.Cleanup(func() { _ = registry.Close() })

	f := &moveFixture{
		fake:      fake,
		registry:  registry,
		envelopes: newMemEnvelopes(),
		index:     newMemIndex(),
		source:    source,
		dest:      dest,
		uids:      uids,
	}
	f.sync(t, source)
	f.sync(t, dest)
	return f
}

// sync cold-syncs mailbox into the fixture's cache, so the source has rows to
// drop and the destination has an index row to invalidate.
func (f *moveFixture) sync(t *testing.T, mailbox string) {
	t.Helper()
	lease, err := f.registry.Acquire(t.Context(), fakeUser, fakePass)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer lease.Release()
	if _, err := webimap.NewSyncer(f.envelopes, f.index).Sync(t.Context(), lease, 1, mailbox, 50); err != nil {
		t.Fatalf("cold sync %q: %v", mailbox, err)
	}
}

// move runs one move through the Mover on a leased connection.
func (f *moveFixture) move(t *testing.T, uids []uint32) (webimap.MoveResult, error) {
	t.Helper()
	lease, err := f.registry.Acquire(t.Context(), fakeUser, fakePass)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer lease.Release()
	mover := webimap.NewMover(f.envelopes, f.index, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return mover.Move(t.Context(), lease, 1, f.source, uids, f.dest)
}

// subjectOf decodes a cached row's envelope metadata and returns its subject.
// The destination's UIDs are the server's to assign, so the messages are matched
// by what was moved rather than by number.
func subjectOf(t *testing.T, row webimap.EnvelopeRecord) string {
	t.Helper()
	var env webimap.Envelope
	if err := json.Unmarshal(row.Envelope, &env); err != nil {
		t.Fatalf("decode cached envelope for uid %d: %v", row.UID, err)
	}
	return env.Subject
}

// serverCount returns how many messages the fake server reports in mailbox.
func (f *moveFixture) serverCount(t *testing.T, mailbox string) uint32 {
	t.Helper()
	c := f.fake.dialClient(t)
	selected, err := c.Select(mailbox, nil).Wait()
	if err != nil {
		t.Fatalf("select %q: %v", mailbox, err)
	}
	return selected.NumMessages
}

// TestMoveOneMessageLeavesTheSourceAndReachesTheDestination moves a single
// message and proves the whole cache contract: the source row is gone, the
// destination's index row was invalidated, and a fresh sync of the destination
// lists that message under the UID the server assigned.
func TestMoveOneMessageLeavesTheSourceAndReachesTheDestination(t *testing.T) {
	f := newMoveFixture(t, startFakeIMAP(t), "MoveSource", "MoveDest", 3)
	moved := f.uids[1]

	if _, err := f.index.Get(t.Context(), 1, f.dest); err != nil {
		t.Fatalf("destination index before the move: %v", err)
	}

	res, err := f.move(t, []uint32{uint32(moved)})
	if err != nil {
		t.Fatalf("Move: %v", err)
	}
	if len(res.Moved) != 1 || res.Moved[0] != moved {
		t.Errorf("Moved = %v, want [%d]", res.Moved, moved)
	}

	// The source cache no longer holds the moved message, and the server agrees.
	rows := f.envelopes.list(1, f.source)
	if len(rows) != 2 {
		t.Fatalf("source cache holds %d rows after the move, want 2", len(rows))
	}
	for _, row := range rows {
		if row.UID == uint32(moved) {
			t.Errorf("cached source row for moved uid %d survived", moved)
		}
	}
	if got := f.serverCount(t, f.source); got != 2 {
		t.Errorf("server reports %d messages in the source, want 2", got)
	}

	// The destination index row is gone, so the next open cold-syncs it.
	if _, err := f.index.Get(t.Context(), 1, f.dest); !errors.Is(err, webimap.ErrNotIndexed) {
		t.Errorf("destination index after the move = %v, want ErrNotIndexed", err)
	}

	f.sync(t, f.dest)
	destRows := f.envelopes.list(1, f.dest)
	if len(destRows) != 1 {
		t.Fatalf("destination cache holds %d rows after the sync, want 1", len(destRows))
	}
	if got := subjectOf(t, destRows[0]); got != "Sync message 001" {
		t.Errorf("destination subject = %q, want the moved message", got)
	}
}

// TestMoveSetMovesEverySelectedMessageInOneCommand moves a set of messages and
// proves only the selected ones left the source and every one of them is listed
// in the destination after its sync.
func TestMoveSetMovesEverySelectedMessageInOneCommand(t *testing.T) {
	f := newMoveFixture(t, startFakeIMAP(t), "MoveBatchSource", "MoveBatchDest", 4)
	moved := []goimap.UID{f.uids[0], f.uids[2], f.uids[3]}

	res, err := f.move(t, []uint32{uint32(moved[0]), uint32(moved[1]), uint32(moved[2])})
	if err != nil {
		t.Fatalf("Move: %v", err)
	}
	if len(res.Moved) != len(moved) {
		t.Errorf("Moved = %v, want the %d requested uids", res.Moved, len(moved))
	}

	rows := f.envelopes.list(1, f.source)
	if len(rows) != 1 {
		t.Fatalf("source cache holds %d rows after the move, want the 1 unselected message", len(rows))
	}
	if rows[0].UID != uint32(f.uids[1]) {
		t.Errorf("surviving source row uid = %d, want the unselected %d", rows[0].UID, f.uids[1])
	}
	if got := f.serverCount(t, f.source); got != 1 {
		t.Errorf("server reports %d messages in the source, want 1", got)
	}

	f.sync(t, f.dest)
	destRows := f.envelopes.list(1, f.dest)
	if len(destRows) != len(moved) {
		t.Fatalf("destination cache holds %d rows after the sync, want %d", len(destRows), len(moved))
	}
	subjects := make(map[string]bool, len(destRows))
	for _, row := range destRows {
		subjects[subjectOf(t, row)] = true
	}
	for _, want := range []string{"Sync message 000", "Sync message 002", "Sync message 003"} {
		if !subjects[want] {
			t.Errorf("destination is missing %q (has %v)", want, subjects)
		}
	}
}

// TestMoveWithoutCapabilityIsRefused removes MOVE from the advertised set and
// proves the client reports the capability as unavailable and refuses the move
// with ErrMoveUnsupported, leaving the server and the cache untouched (D10, D11).
func TestMoveWithoutCapabilityIsRefused(t *testing.T) {
	caps := maps.Clone(fakeIMAPCaps)
	delete(caps, goimap.CapMove)
	f := newMoveFixture(t, startFakeIMAPWithCaps(t, caps), "MoveUnsupportedSource", "MoveUnsupportedDest", 2)

	lease, err := f.registry.Acquire(t.Context(), fakeUser, fakePass)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	available, err := lease.SupportsMove(t.Context())
	lease.Release()
	if err != nil {
		t.Fatalf("SupportsMove: %v", err)
	}
	if available {
		t.Fatal("SupportsMove = true against a server without MOVE")
	}

	_, err = f.move(t, []uint32{uint32(f.uids[0])})
	if !errors.Is(err, webimap.ErrMoveUnsupported) {
		t.Fatalf("Move error = %v, want ErrMoveUnsupported", err)
	}
	if got := f.serverCount(t, f.source); got != 2 {
		t.Errorf("server reports %d messages in the source, want 2 untouched", got)
	}
	if got := len(f.envelopes.list(1, f.source)); got != 2 {
		t.Errorf("source cache holds %d rows after the refusal, want 2", got)
	}
	if _, err := f.index.Get(t.Context(), 1, f.dest); err != nil {
		t.Errorf("destination index after the refusal: %v, want it untouched", err)
	}
}
