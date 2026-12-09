package imap_test

import (
	"context"
	"log/slog"
	"sync"
	"testing"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// captureHandler keeps every record a call site logs, so a test can assert the
// policy tier it chose without a logging framework.
type captureHandler struct {
	mu      sync.Mutex
	records []capturedRecord
}

// capturedRecord is one log record's level, message and attributes.
type capturedRecord struct {
	level slog.Level
	msg   string
	attrs map[string]any
}

func (h *captureHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *captureHandler) Handle(_ context.Context, r slog.Record) error {
	rec := capturedRecord{level: r.Level, msg: r.Message, attrs: map[string]any{}}
	r.Attrs(func(a slog.Attr) bool {
		rec.attrs[a.Key] = a.Value.Any()
		return true
	})
	h.mu.Lock()
	h.records = append(h.records, rec)
	h.mu.Unlock()
	return nil
}

func (h *captureHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *captureHandler) WithGroup(string) slog.Handler      { return h }

// find returns the first record whose message is msg.
func (h *captureHandler) find(msg string) (capturedRecord, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, rec := range h.records {
		if rec.msg == msg {
			return rec, true
		}
	}
	return capturedRecord{}, false
}

// TestSyncerLogsLadderMissAtInfo proves the expensive ladder rung — a rebuild
// that refetches the whole mailbox — is one info line per folder, the outcome an
// operator reading the default level should see.
func TestSyncerLogsLadderMissAtInfo(t *testing.T) {
	handler := &captureHandler{}
	syncer := imap.NewSyncerWithLogger(&fakeEnvelopeWriter{}, &fakeIndexWriter{}, slog.New(handler))
	conn := &fakeMailboxConn{
		selectData: &goimap.SelectData{UIDValidity: 1000, UIDNext: 11, NumMessages: 2, HighestModSeq: 42},
		uids:       []goimap.UID{10, 9},
	}

	res, err := syncer.Sync(t.Context(), conn, 1, "INBOX", 10)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if res.Branch != imap.BranchRebuild {
		t.Fatalf("branch = %s, want rebuild", res.Branch)
	}

	rec, ok := handler.find("imap: sync ladder branch")
	if !ok {
		t.Fatal("a ladder rebuild logged nothing")
	}
	if rec.level != slog.LevelInfo {
		t.Errorf("ladder miss logged at %s, want INFO (one line per outcome)", rec.level)
	}
	if got := rec.attrs["branch"]; got != imap.BranchRebuild {
		t.Errorf("branch field = %v, want %v", got, imap.BranchRebuild)
	}
	if got := rec.attrs["indexed"]; got != false {
		t.Errorf("indexed field = %v, want false for a cold sync", got)
	}
}

// TestSyncerLogsRevalidateAtDebug proves the cheap rung — a folder whose index
// still validates — logs below the default level, because it is a per-folder
// re-validate and not an outcome.
func TestSyncerLogsRevalidateAtDebug(t *testing.T) {
	handler := &captureHandler{}
	index := &fakeIndexWriter{stored: &imap.MailboxState{
		UserID: 1, Mailbox: "INBOX", UIDValidity: 1000, UIDNext: 11, HighestModSeq: 42, Exists: 2,
	}}
	syncer := imap.NewSyncerWithLogger(&fakeEnvelopeWriter{}, index, slog.New(handler))
	conn := &fakeMailboxConn{
		selectData: &goimap.SelectData{UIDValidity: 1000, UIDNext: 11, NumMessages: 2, HighestModSeq: 42},
	}

	res, err := syncer.Sync(t.Context(), conn, 1, "INBOX", 10)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if res.Branch != imap.BranchValid {
		t.Fatalf("branch = %s, want valid", res.Branch)
	}

	rec, ok := handler.find("imap: sync ladder branch")
	if !ok {
		t.Fatal("the ladder logged nothing for a valid cache")
	}
	if rec.level != slog.LevelDebug {
		t.Errorf("ladder re-validate logged at %s, want DEBUG (per-folder re-validate)", rec.level)
	}
}

// TestSyncerLogsDegradedDecodeAtWarn proves a message the app could not fully
// read is reported once at the warn tier on the branch that wipes and rebuilds
// the folder: that row is a first decode attempt, and a folder carrying an
// unreadable message is a degraded path an operator should see at the default
// level. Per-message work on the patch path stays at debug, so a permanently
// degraded message cannot flood the log.
func TestSyncerLogsDegradedDecodeAtWarn(t *testing.T) {
	const decodeErr = "line 2 is not a header field"
	handler := &captureHandler{}
	syncer := imap.NewSyncerWithLogger(&fakeEnvelopeWriter{}, &fakeIndexWriter{}, slog.New(handler))
	conn := &fakeMailboxConn{
		selectData: &goimap.SelectData{UIDValidity: 1000, UIDNext: 3, NumMessages: 2, HighestModSeq: 42},
		uids:       []goimap.UID{2, 1},
		degraded:   map[goimap.UID]string{1: decodeErr},
	}

	if _, err := syncer.Sync(t.Context(), conn, 7, "INBOX", 10); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	rec, ok := handler.find("imap: degraded message metadata")
	if !ok {
		t.Fatal("a degraded decode logged nothing")
	}
	if rec.level != slog.LevelWarn {
		t.Errorf("degraded decode logged at %s, want WARN (a carried-on message)", rec.level)
	}
	if got := rec.attrs["uid"]; got != uint64(1) {
		t.Errorf("uid field = %v, want 1", got)
	}
	if got := rec.attrs["decode_error"]; got != decodeErr {
		t.Errorf("decode_error field = %v, want %q", got, decodeErr)
	}
	if got := rec.attrs["mailbox"]; got != "INBOX" {
		t.Errorf("mailbox field = %v, want INBOX", got)
	}
}
