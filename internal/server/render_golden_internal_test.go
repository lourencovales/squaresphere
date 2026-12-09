package server

import (
	"bytes"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/compose"

	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
)

// updateRenderBaseline rewrites the baselines instead of comparing against them.
// It exists because a change to a rendered page is sometimes the point (v2.0's
// tickets 04-08 each change one), and it must then be a deliberate, reviewable
// edit rather than a silent drift.
var updateRenderBaseline = flag.Bool("update-render-baseline", false,
	"rewrite the plain-GET render baselines under testdata/golden")

// plainGETBaselines is the document a page load must render, pinned byte for
// byte: the mailbox and the calendar, the two surfaces v2.0 ticket 03 promised
// not to move while it replaced the layout's view model; the mailbox list route,
// whose page v2.0 ticket 04 converted from a bare list; the two delete
// confirmations, which v2.0 ticket 05 converted the same way; the contacts
// search route, whose page v2.0 ticket 04b converted from the bare results; and
// the search route, whose page v2.0 ticket 06 converted from the dedicated
// search document to the mailbox page.
//
// This is a golden, not a substring check, on purpose: ticket 03's whole risk
// was that restructuring the renderer shifted markup nobody was looking at. A
// change here means a rendered page changed, which is a layout change and
// belongs to its own ticket with its own baseline commit.
// goldenDraft is a saved draft with a fixed date: the recovery notice names when
// the draft was saved, so a fixture dated now would age the golden.
func goldenDraft(t *testing.T) []byte {
	t.Helper()
	return storedDraft(t, &compose.Message{
		From:    mustAddresses(t, "Alice <alice@example.org>"),
		To:      mustAddresses(t, "Bob <bob@example.com>"),
		Subject: "Draft subject",
		Text:    "Draft body",
		Date:    time.Date(2001, 1, 2, 3, 4, 5, 0, time.UTC),
	})
}

func TestPlainGETRendersTheBaseline(t *testing.T) {
	for _, tc := range []struct {
		name    string
		target  string
		server  func(*testing.T) *Server
		handler func(*Server) http.HandlerFunc
	}{
		{
			name:    "mail",
			server:  func(t *testing.T) *Server { return messageTestServer(t, &fakeMessageStore{}) },
			handler: func(s *Server) http.HandlerFunc { return s.handleMail },
		},
		{
			name:    "mail-messages",
			target:  "/mail/messages?folder=INBOX",
			server:  func(t *testing.T) *Server { return messageTestServer(t, &fakeMessageStore{}) },
			handler: func(s *Server) http.HandlerFunc { return s.handleMailMessages },
		},
		{
			name:   "mail-message-delete-confirm",
			target: "/mail/message/delete/confirm?folder=INBOX&page=1&uid=42",
			server: func(t *testing.T) *Server {
				return actionTestServer(t, &fakeMessageStore{}, &fakeMessageSource{opened: &OpenedMessage{
					UID: 42,
					Message: &mailparse.Message{Header: mailparse.Header{
						Subject: "Quarterly report",
						From:    []mailparse.Address{{Name: "Ada Example", Mailbox: "ada", Host: "example.test"}},
					}},
				}}, nil)
			},
			handler: func(s *Server) http.HandlerFunc { return s.handleMailDeleteConfirm },
		},
		{
			name:    "mail-bulk-delete-confirm",
			target:  "/mail/bulk/delete/confirm?folder=INBOX&page=1&uid=42&uid=41",
			server:  func(t *testing.T) *Server { return bulkTestServer(t, &fakeMessageStore{}, &fakeBulkActions{}) },
			handler: func(s *Server) http.HandlerFunc { return s.handleMailBulkDeleteConfirm },
		},
		{
			name:    "calendar",
			server:  func(t *testing.T) *Server { return calendarTestServer(t, nil, nil) },
			handler: func(s *Server) http.HandlerFunc { return s.handleCalendar },
		},
		{
			// The search route's page: the mailbox document with the criteria form
			// and one result in #mail-pane. The date is far enough back that its
			// label carries the year, so the golden does not age.
			name:   "mail-search",
			target: "/mail/search?folder=INBOX&subject=report",
			server: func(t *testing.T) *Server {
				return searchTestServer(t, &fakeSearchStore{result: SearchResults{
					Messages: []MailMessage{{
						UID: 9, From: "Alice Example", Subject: "Quarterly report",
						Date: time.Date(2001, 1, 2, 3, 4, 5, 0, time.UTC), Size: 1024, Unread: true,
					}},
					Source: SearchSourceCache,
				}})
			},
			handler: func(s *Server) http.HandlerFunc { return s.handleMailSearch },
		},
		{
			// The compose route's page (v2.0 ticket 07): the mailbox document with
			// the compose form in #mail-pane, the sent completion, and the two
			// saved-draft views. Each is a plain GET of its own route, so the four
			// pins say a compose view is the one page whatever reached it.
			name:    "compose",
			server:  func(t *testing.T) *Server { return composeTestServer(t, nil) },
			handler: func(s *Server) http.HandlerFunc { return s.handleCompose },
		},
		{
			name:   "compose-complete",
			target: "/compose",
			server: func(t *testing.T) *Server { return composeTestServer(t, nil) },
			handler: func(s *Server) http.HandlerFunc {
				return func(w http.ResponseWriter, r *http.Request) {
					s.renderComposeSent(w, r, composePage{To: "bob@example.test", Subject: "Hi"})
				}
			},
		},
		{
			name:   "compose-draft",
			target: "/compose/draft",
			server: func(t *testing.T) *Server {
				return composeTestServer(t, &fakeDraftSaver{saved: goldenDraft(t)})
			},
			handler: func(s *Server) http.HandlerFunc { return s.handleComposeDraftNotice },
		},
		{
			name:   "compose-draft-discard-confirm",
			target: "/compose/draft/discard/confirm",
			server: func(t *testing.T) *Server {
				return composeTestServer(t, &fakeDraftSaver{saved: goldenDraft(t)})
			},
			handler: func(s *Server) http.HandlerFunc { return s.handleComposeDraftDiscardConfirm },
		},
		{
			// The contacts list route's page, filtered: the query is in it so the
			// golden pins the results region and the field that started the search,
			// which the swap site's hx-select leaves in place (v2.0 ticket 04b).
			name:   "contacts-list",
			target: "/contacts/list?q=bob",
			server: func(t *testing.T) *Server {
				return contactsTestServer(t, &fakeContactsFactory{store: seededContacts()})
			},
			handler: func(s *Server) http.HandlerFunc { return s.handleContactList },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := tc.target
			if target == "" {
				target = "/" + tc.name
			}
			rec := httptest.NewRecorder()
			tc.handler(tc.server(t))(rec, messageRequest(t, target))
			if rec.Code != http.StatusOK {
				t.Fatalf("a plain GET %s returned %d, want 200:\n%s", target, rec.Code, rec.Body.String())
			}
			got := rec.Body.Bytes()
			path := filepath.Join("testdata", "golden", tc.name+".html")

			if *updateRenderBaseline {
				if err := os.WriteFile(path, got, 0o600); err != nil {
					t.Fatalf("rewrite the baseline %s: %v", path, err)
				}
				t.Logf("rewrote the baseline %s (%d bytes)", path, len(got))
				return
			}

			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read the baseline %s: %v", path, err)
			}
			if bytes.Equal(got, want) {
				return
			}
			t.Errorf("a plain GET %s no longer renders the baseline %s: %s\n"+
				"If the change is intended, that is a layout change and belongs in its own "+
				"ticket: re-capture the baseline there with -update-render-baseline, and record "+
				"the diff in that ticket.",
				target, path, firstDifference(want, got))
		})
	}
}

// firstDifference describes where two documents stop agreeing: the first line
// that differs, and the first line either has and the other does not.
func firstDifference(want, got []byte) string {
	wantLines := strings.Split(string(want), "\n")
	gotLines := strings.Split(string(got), "\n")
	for i := range min(len(wantLines), len(gotLines)) {
		if wantLines[i] != gotLines[i] {
			return fmt.Sprintf("line %d differs:\n  baseline: %q\n  rendered: %q",
				i+1, wantLines[i], gotLines[i])
		}
	}
	if len(wantLines) != len(gotLines) {
		return fmt.Sprintf("the baseline has %d lines, the render has %d",
			len(wantLines), len(gotLines))
	}
	return "the documents differ but no line does: they end differently"
}
