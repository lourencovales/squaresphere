// This file exercises the IMAP search fallback (internal/imap/search.go) against
// the in-process fake server: it seeds a mailbox, searches by subject, sender
// and flag, and asserts the matching list metadata comes back newest-first. The
// fake does not advertise SORT or ESEARCH, so the client takes its plain
// SEARCH + client-side ordering path.
package faketier

import (
	"encoding/json"
	"testing"
	"time"

	goimap "github.com/emersion/go-imap/v2"

	webimap "git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// TestSearchMessages runs subject, sender and flag searches over a seeded
// mailbox and checks the newest-first result set each time.
func TestSearchMessages(t *testing.T) {
	fake := startFakeIMAP(t)
	ctx := t.Context()

	seed := fake.dialClient(t)
	fake.createMailbox(t, seed, "SearchTest")
	base := time.Date(2026, 2, 20, 12, 0, 0, 0, time.UTC)
	invoices := []string{"alice@example.test", "bob@example.test"}
	var flagged goimap.UID
	for i, from := range invoices {
		raw := searchMessage(from, "Invoice "+string(rune('A'+i)), "please pay", base.Add(time.Duration(i)*time.Minute))
		uid := fake.appendMessage(t, seed, "SearchTest", base.Add(time.Duration(i)*time.Minute), raw)
		if i == 1 {
			flagged = uid
		}
	}
	fake.appendMessage(t, seed, "SearchTest", base.Add(time.Hour), searchMessage("carol@example.test", "Meeting notes", "agenda", base))

	// Mark the second invoice \Flagged so the flag predicate has one match. A
	// STORE needs the mailbox selected first.
	if _, err := seed.Select("SearchTest", nil).Wait(); err != nil {
		t.Fatalf("select to flag: %v", err)
	}
	if err := seed.Store(goimap.UIDSetNum(flagged), &goimap.StoreFlags{
		Op:     goimap.StoreFlagsAdd,
		Flags:  []goimap.Flag{goimap.FlagFlagged},
		Silent: true,
	}, nil).Close(); err != nil {
		t.Fatalf("store flag: %v", err)
	}

	registry, err := webimap.NewRegistry(fake.config(), webimap.RegistryOptions{
		Pool: webimap.PoolOptions{MaxConns: 1},
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	t.Cleanup(func() { _ = registry.Close() })

	cases := []struct {
		name     string
		criteria webimap.SearchCriteria
		wantFrom []string
	}{
		{"subject", webimap.SearchCriteria{Subject: "Invoice"}, []string{invoices[1], invoices[0]}},
		{"from", webimap.SearchCriteria{From: "alice@example.test"}, invoices[:1]},
		{"flagged", webimap.SearchCriteria{HasFlags: webimap.FlagFlagged}, invoices[1:]},
		{"body", webimap.SearchCriteria{Body: "agenda"}, []string{"carol@example.test"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lease, err := registry.Acquire(ctx, fakeUser, fakePass)
			if err != nil {
				t.Fatalf("Acquire: %v", err)
			}
			defer lease.Release()
			if _, err := lease.Select(ctx, "SearchTest"); err != nil {
				t.Fatalf("Select: %v", err)
			}
			got, err := lease.SearchMessages(t.Context(), tc.criteria)
			if err != nil {
				t.Fatalf("SearchMessages: %v", err)
			}
			if len(got) != len(tc.wantFrom) {
				t.Fatalf("matched %d messages, want %d", len(got), len(tc.wantFrom))
			}
			for i, msg := range got {
				var env webimap.Envelope
				if err := json.Unmarshal(msg.Envelope, &env); err != nil {
					t.Fatalf("decode envelope %d: %v", i, err)
				}
				if len(env.From) == 0 || env.From[0].Mailbox+"@"+env.From[0].Host != tc.wantFrom[i] {
					t.Errorf("result %d from = %+v, want %s", i, env.From, tc.wantFrom[i])
				}
			}
		})
	}
}

// searchMessage builds a message with the given sender, subject and body.
func searchMessage(from, subject, body string, when time.Time) []byte {
	return []byte("From: " + from + "\r\n" +
		"To: " + fakeUser + "\r\n" +
		"Subject: " + subject + "\r\n" +
		"Date: " + when.Format(time.RFC1123Z) + "\r\n" +
		"Message-ID: <" + subject + "@example.test>\r\n" +
		"\r\n" +
		body + "\r\n")
}
