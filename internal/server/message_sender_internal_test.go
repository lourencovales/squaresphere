package server

import (
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/addressbook"
	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// senderViewServer builds the real templates over a fake message source and an
// optional address book, so the sender actions are rendered through the same
// seam the mailbox uses.
func senderViewServer(t *testing.T, src MessageSource, book ContactStoreFactory) *Server {
	t.Helper()
	ren, err := web.New(squaresphere.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if book == nil {
		return New(logger, ren, nil, WithMessages(&fakeMessageStore{}), WithMessageSource(src))
	}
	return New(logger, ren, nil, WithMessages(&fakeMessageStore{}), WithMessageSource(src), WithContacts(book))
}

// bookHolding is an address book factory whose store holds one contact per
// address given.
func bookHolding(addresses ...string) *fakeContactsFactory {
	store := newFakeContacts()
	for _, addr := range addresses {
		store.add(addressbook.Contact{
			Path:        "/book/" + addr + ".vcf",
			UID:         "uid-" + addr,
			DisplayName: "Contact " + addr,
			Emails:      []string{addr},
		})
	}
	return &fakeContactsFactory{store: store}
}

// TestMailboxAddress pins the extraction: the bare mailbox@host of the first
// complete From address, whatever the display name says.
func TestMailboxAddress(t *testing.T) {
	tests := []struct {
		name string
		from []mailparse.Address
		want string
	}{
		{
			name: "display name",
			from: []mailparse.Address{{Name: "Alice Example", Mailbox: "alice", Host: "example.test"}},
			want: "alice@example.test",
		},
		{
			name: "bare address",
			from: []mailparse.Address{{Mailbox: "alice", Host: "example.test"}},
			want: "alice@example.test",
		},
		{
			name: "multiple addresses takes the first",
			from: []mailparse.Address{
				{Name: "Alice", Mailbox: "alice", Host: "example.test"},
				{Name: "Bob", Mailbox: "bob", Host: "example.test"},
			},
			want: "alice@example.test",
		},
		{
			name: "incomplete first entry is skipped",
			from: []mailparse.Address{
				{Name: "Undisclosed recipients"},
				{Mailbox: "alice", Host: "example.test"},
			},
			want: "alice@example.test",
		},
		{
			name: "nothing usable",
			from: []mailparse.Address{{Name: "Undisclosed recipients"}},
			want: "",
		},
		{
			name: "no addresses",
			from: nil,
			want: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := mailboxAddress(tt.from); got != tt.want {
				t.Errorf("mailboxAddress(%v) = %q, want %q", tt.from, got, tt.want)
			}
		})
	}
}

// TestSenderURLs pins both header links: the search handoff is url-encoded into
// the dedicated search page across all folders, and the contact handoff carries
// the address to the contacts form.
func TestSenderURLs(t *testing.T) {
	const addr = "alice+lists@example.test"

	if got, want := senderSearchURL(addr), "/mail/search?from=alice%2Blists%40example.test&scope=all"; got != want {
		t.Errorf("senderSearchURL(%q) = %q, want %q", addr, got, want)
	}
	if got, want := addContactURL(addr), "/contacts?email=alice%2Blists%40example.test"; got != want {
		t.Errorf("addContactURL(%q) = %q, want %q", addr, got, want)
	}
}

// TestMessageViewRendersSenderActions covers the two header links: the search
// link opens every folder for the exact address, and the contact link is
// offered because this sender is not in the address book yet.
func TestMessageViewRendersSenderActions(t *testing.T) {
	src := quietHeaderSource(mailparse.Header{
		From: []mailparse.Address{{Name: "Alice", Mailbox: "alice", Host: "example.test"}},
		To:   []mailparse.Address{{Mailbox: "bob", Host: "example.test"}},
		Date: time.Date(2026, 3, 4, 5, 6, 0, 0, time.UTC),
	})
	s := senderViewServer(t, src, bookHolding("bob@example.test"))

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&uid=2")

	for _, want := range []string{
		`<a class="message-sender-search" href="/mail/search?from=alice%40example.test&amp;scope=all">From this sender<span class="visually-hidden">, searching all folders</span></a>`,
		`<a class="message-sender-contact" href="/contacts?email=alice%40example.test" hx-get="/contacts?email=alice%40example.test" hx-target="#mail-pane" hx-swap="innerHTML" hx-push-url="true">Add to contacts</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("message view missing %q:\n%s", want, body)
		}
	}

	// Both actions sit on the From line, and the interpunct-joined meta line
	// (From · date) comes first, so the actions trail the value they act on.
	row := metaRowContaining(t, body, "message-from")
	for _, want := range []string{"message-sender-search", "message-sender-contact", "message-meta-date"} {
		if !strings.Contains(row, want) {
			t.Errorf("From row is missing %q, so the sender actions left the header line:\n%s", want, row)
		}
	}
	if i, j := strings.Index(row, "message-meta-date"), strings.Index(row, "message-sender-search"); i > j {
		t.Errorf("the sender actions come before the meta line they follow:\n%s", row)
	}
	// The disclosure and its summary are untouched by the new row cell.
	for _, want := range []string{
		`<details class="message-recipients">`,
		`<summary class="message-recipients-summary">To bob@example.test</summary>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("message view missing %q:\n%s", want, body)
		}
	}
}

// TestMessageViewSenderActionsJoinTheInterpunctLine pins the tail of the reader's
// meta line (v1.9 ticket 07, F7): the date, the sender search and the contact
// action are one interpunct-separated line, not three runs of words. Each joining
// separator is decorative — an aria-hidden span with no text of its own — so the
// line still announces as "From … · Date … · From this sender · Add to contacts".
func TestMessageViewSenderActionsJoinTheInterpunctLine(t *testing.T) {
	src := quietHeaderSource(mailparse.Header{
		From: []mailparse.Address{{Name: "Alice", Mailbox: "alice", Host: "example.test"}},
		Date: time.Date(2026, 3, 4, 5, 6, 0, 0, time.UTC),
	})
	s := senderViewServer(t, src, bookHolding("bob@example.test"))

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&uid=2")

	const sep = `<span class="message-meta-sep" aria-hidden="true"> &middot; </span>`
	row := metaRowContaining(t, body, "message-sender-actions")
	want := `message-sender-actions">` + sep + `
<a class="message-sender-search"`
	if !strings.Contains(row, want) {
		t.Errorf("the sender group does not open with an interpunct separator (%q):\n%s", want, row)
	}
	open := strings.Index(row, `<a class="message-sender-search"`)
	close, contact := strings.Index(row, "</a>"), strings.Index(row, `<a class="message-sender-contact"`)
	if open < 0 || close < open || contact < close || !strings.Contains(row[close:contact], "message-meta-sep") {
		t.Errorf("the two sender actions are not separated by an interpunct:\n%s", row)
	}
	if n := strings.Count(row[strings.Index(row, "message-sender-actions"):], "message-meta-sep"); n != 2 {
		t.Errorf("the action group carries %d separators, want 2 (before it and between its links):\n%s", n, row)
	}
}

// TestMessageViewSenderActionsOmitAKnownContact: an address already in the
// address book still gets the search link but no "Add to contacts".
func TestMessageViewSenderActionsOmitAKnownContact(t *testing.T) {
	src := quietHeaderSource(mailparse.Header{
		From: []mailparse.Address{{Name: "Alice", Mailbox: "alice", Host: "example.test"}},
	})
	s := senderViewServer(t, src, bookHolding("alice@example.test"))

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&uid=2")

	if !strings.Contains(body, "message-sender-search") {
		t.Errorf("a known contact lost the sender search link:\n%s", body)
	}
	if strings.Contains(body, "message-sender-contact") || strings.Contains(body, "Add to contacts") {
		t.Errorf("a known contact still offers Add to contacts:\n%s", body)
	}
}

// TestMessageViewSenderActionsHiddenWithoutAddressBook: an unreadable address
// book hides the contact action outright — no dead link, no error in the header.
func TestMessageViewSenderActionsHiddenWithoutAddressBook(t *testing.T) {
	src := quietHeaderSource(mailparse.Header{
		From: []mailparse.Address{{Name: "Alice", Mailbox: "alice", Host: "example.test"}},
	})
	s := senderViewServer(t, src, nil)

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&uid=2")

	if !strings.Contains(body, "message-sender-search") {
		t.Errorf("the search link does not depend on the address book:\n%s", body)
	}
	if strings.Contains(body, "message-sender-contact") || strings.Contains(body, "Add to contacts") {
		t.Errorf("an unavailable address book still offers Add to contacts:\n%s", body)
	}
	if strings.Contains(body, "address book is unavailable") {
		t.Errorf("the header reported the address book failure instead of hiding it:\n%s", body)
	}
}

// TestMessageViewSenderActionsNeedAFromAddress: a From header with no complete
// mailbox has nothing to search for or add, so the header keeps its original
// one-line shape.
func TestMessageViewSenderActionsNeedAFromAddress(t *testing.T) {
	src := quietHeaderSource(mailparse.Header{
		From: []mailparse.Address{{Name: "Undisclosed recipients"}},
	})
	s := senderViewServer(t, src, bookHolding())

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&uid=2")

	if strings.Contains(body, "message-sender-actions") {
		t.Errorf("a From with no mailbox still rendered the sender actions:\n%s", body)
	}
	if !strings.Contains(body, "Undisclosed recipients") {
		t.Errorf("message view lost the From value:\n%s", body)
	}
}

// TestSenderSearchURLRunsAcrossAllFolders follows the header link the way a
// click does: the generated URL is handed to the dedicated search page, which
// must search every folder for exactly that sender — not the folder the message
// was open in (D24).
func TestSenderSearchURLRunsAcrossAllFolders(t *testing.T) {
	store := &fakeSearchStore{}
	s := searchTestServer(t, store)

	renderSearch(t, s, senderSearchURL("alice@example.test"))

	if store.calls != 1 {
		t.Fatalf("search calls = %d, want 1", store.calls)
	}
	if !store.lastQuery.AllFolders {
		t.Errorf("query.AllFolders = false, so the sender search stayed in one folder")
	}
	if store.lastQuery.From != "alice@example.test" {
		t.Errorf("query.From = %q, want alice@example.test", store.lastQuery.From)
	}
}
