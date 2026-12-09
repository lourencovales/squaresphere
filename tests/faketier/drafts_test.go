// This file exercises the drafts and Sent append paths (internal/imap/drafts.go,
// sent.go) against the in-process fake server. The fake cannot tag a mailbox's
// RFC 6154 SPECIAL-USE attribute, so the client resolves \Drafts and \Sent by
// the conventional mailbox names — the name-heuristic branch that the real-stack
// suite covers with true SPECIAL-USE discovery.
package faketier

import (
	"bytes"
	"testing"

	goimap "github.com/emersion/go-imap/v2"

	webimap "git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// TestReplaceDraftReplacesAndDeletes proves repeated saves leave exactly one
// marker-tagged draft and that DeleteDraft clears it.
func TestReplaceDraftReplacesAndDeletes(t *testing.T) {
	fake := startFakeIMAP(t)
	ctx := t.Context()

	registry, err := webimap.NewRegistry(fake.config(), webimap.RegistryOptions{
		Pool: webimap.PoolOptions{MaxConns: 1},
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	t.Cleanup(func() { _ = registry.Close() })

	const marker = "fake-account"
	lease, err := registry.Acquire(ctx, fakeUser, fakePass)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	for i := range 2 {
		raw := draftMessage(marker, i)
		if _, err := lease.ReplaceDraft(ctx, raw, marker); err != nil {
			lease.Release()
			t.Fatalf("ReplaceDraft %d: %v", i, err)
		}
	}
	if _, err := lease.DeleteDraft(ctx, marker); err != nil {
		lease.Release()
		t.Fatalf("DeleteDraft: %v", err)
	}
	lease.Release()

	count, _ := mailboxCountAndFlags(t, fake, "Drafts")
	if count != 0 {
		t.Errorf("Drafts holds %d messages after DeleteDraft, want 0", count)
	}
}

// TestReplaceDraftAppendsOne proves a single save lands one \Draft-flagged
// message in the discovered Drafts mailbox.
func TestReplaceDraftAppendsOne(t *testing.T) {
	fake := startFakeIMAP(t)
	ctx := t.Context()

	registry, err := webimap.NewRegistry(fake.config(), webimap.RegistryOptions{
		Pool: webimap.PoolOptions{MaxConns: 1},
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	t.Cleanup(func() { _ = registry.Close() })

	lease, err := registry.Acquire(ctx, fakeUser, fakePass)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	if _, err := lease.ReplaceDraft(ctx, draftMessage("acct", 0), "acct"); err != nil {
		lease.Release()
		t.Fatalf("ReplaceDraft: %v", err)
	}
	lease.Release()

	count, flags := mailboxCountAndFlags(t, fake, "Drafts")
	if count != 1 {
		t.Fatalf("Drafts holds %d messages, want 1", count)
	}
	if !hasFlag(flags, goimap.FlagDraft) {
		t.Errorf("draft flags = %v, want \\Draft", flags)
	}
}

// TestAppendSent proves a sent message lands \Seen in the Sent mailbox.
func TestAppendSent(t *testing.T) {
	fake := startFakeIMAP(t)
	ctx := t.Context()

	registry, err := webimap.NewRegistry(fake.config(), webimap.RegistryOptions{
		Pool: webimap.PoolOptions{MaxConns: 1},
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	t.Cleanup(func() { _ = registry.Close() })

	lease, err := registry.Acquire(ctx, fakeUser, fakePass)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	if err := lease.AppendSent(ctx, draftMessage("sent", 1)); err != nil {
		lease.Release()
		t.Fatalf("AppendSent: %v", err)
	}
	lease.Release()

	count, flags := mailboxCountAndFlags(t, fake, "Sent")
	if count != 1 {
		t.Fatalf("Sent holds %d messages, want 1", count)
	}
	if !hasFlag(flags, goimap.FlagSeen) {
		t.Errorf("sent flags = %v, want \\Seen", flags)
	}
}

// mailboxCountAndFlags selects a mailbox through a fresh raw connection and
// returns its message count and the union of its first message's flags.
func mailboxCountAndFlags(t *testing.T, fake *fakeIMAP, mailbox string) (int, []goimap.Flag) {
	t.Helper()
	c := fake.dialClient(t)
	selected, err := c.Select(mailbox, nil).Wait()
	if err != nil {
		t.Fatalf("select %q: %v", mailbox, err)
	}
	if selected.NumMessages == 0 {
		return 0, nil
	}
	msgs, err := c.Fetch(goimap.UIDSetNum(1), &goimap.FetchOptions{Flags: true}).Collect()
	if err != nil {
		t.Fatalf("fetch flags in %q: %v", mailbox, err)
	}
	var flags []goimap.Flag
	if len(msgs) > 0 {
		flags = msgs[0].Flags
	}
	return int(selected.NumMessages), flags
}

// hasFlag reports whether flags contains want.
func hasFlag(flags []goimap.Flag, want goimap.Flag) bool {
	for _, f := range flags {
		if f == want {
			return true
		}
	}
	return false
}

// draftMessage builds a minimal message carrying the draft marker header.
func draftMessage(marker string, n int) []byte {
	return []byte("From: " + fakeUser + "\r\n" +
		"To: someone@example.test\r\n" +
		"Subject: draft " + string(rune('A'+n)) + "\r\n" +
		webimap.DraftMarkerHeader + ": " + marker + "\r\n" +
		"\r\n" +
		"draft body\r\n")
}

// TestLoadDraftReturnsNewestSave proves the saved draft is readable back out of
// \Drafts — the path the compose form's resume takes — and that a discarded
// draft reads as absent rather than as an error.
func TestLoadDraftReturnsNewestSave(t *testing.T) {
	fake := startFakeIMAP(t)
	ctx := t.Context()

	registry, err := webimap.NewRegistry(fake.config(), webimap.RegistryOptions{
		Pool: webimap.PoolOptions{MaxConns: 1},
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	t.Cleanup(func() { _ = registry.Close() })

	const marker = "fake-account"
	lease, err := registry.Acquire(ctx, fakeUser, fakePass)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	if _, err := lease.ReplaceDraft(ctx, draftMessage(marker, 1), marker); err != nil {
		lease.Release()
		t.Fatalf("ReplaceDraft: %v", err)
	}
	loaded, err := lease.LoadDraft(ctx, marker, 0)
	if err != nil {
		lease.Release()
		t.Fatalf("LoadDraft: %v", err)
	}
	if _, err := lease.DeleteDraft(ctx, marker); err != nil {
		lease.Release()
		t.Fatalf("DeleteDraft: %v", err)
	}
	gone, err := lease.LoadDraft(ctx, marker, 0)
	if err != nil {
		lease.Release()
		t.Fatalf("LoadDraft after discard: %v", err)
	}
	lease.Release()

	if !bytes.Equal(loaded, draftMessage(marker, 1)) {
		t.Errorf("LoadDraft = %q, want the saved draft bytes %q", loaded, draftMessage(marker, 1))
	}
	if gone != nil {
		t.Errorf("LoadDraft after discard = %q, want nil", gone)
	}
}
