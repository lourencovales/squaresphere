package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail/internal/store"
	"git.assilvestrar.club/lourenco/webmail/internal/updates"
)

// densityRequest builds an authenticated mail request whose user carries the
// list density the settings loader would have put on it, which is how the
// preference reaches the handlers.
func densityRequest(t *testing.T, target, density string) *http.Request {
	t.Helper()
	ctx := context.WithValue(t.Context(), authUserKey{}, &AuthUser{
		ID:          7,
		Username:    "test1@example.test",
		Password:    "s3cret",
		ListDensity: density,
	})
	return httptest.NewRequest(http.MethodGet, target, nil).WithContext(ctx)
}

// renderedList drives the list fragment for one density and returns its markup.
func renderedList(t *testing.T, s *Server, target, density string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	s.handleMailMessages(rec, densityRequest(t, target, density))
	if rec.Code != http.StatusOK {
		t.Fatalf("handleMailMessages(%s) status = %d, want 200", target, rec.Code)
	}
	return rec.Body.String()
}

// TestMessageListRendersTheStoredDensity pins the contract the stylesheet reads:
// the list root names the chosen shape, so auto keeps the viewport rule and the
// explicit values can override it.
func TestMessageListRendersTheStoredDensity(t *testing.T) {
	cases := []struct {
		name    string
		density string
	}{
		{name: "auto", density: store.ListDensityAuto},
		{name: "compact", density: store.ListDensityCompact},
		{name: "comfortable", density: store.ListDensityComfortable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := messageTestServer(t, &fakeMessageStore{rows: []MailMessage{{UID: 1, Subject: "one"}}})
			body := renderedList(t, s, "/mail/messages?folder=INBOX", tc.density)

			for _, want := range []string{
				`id="message-list"`,
				`data-density="` + tc.density + `"`,
			} {
				if !strings.Contains(body, want) {
					t.Errorf("list fragment missing %q:\n%s", want, body)
				}
			}
		})
	}
}

// TestMessagePageDefaultsToAutoDensity proves the list still has a shape when the
// user's density is unset or is not one the list can render.
func TestMessagePageDefaultsToAutoDensity(t *testing.T) {
	for _, stored := range []string{"", "cosy", "COMFORTABLE"} {
		t.Run("stored "+stored, func(t *testing.T) {
			s := messageTestServer(t, &fakeMessageStore{})
			page := s.messagePage(t.Context(), &AuthUser{ID: 7, ListDensity: stored}, "INBOX", 1, listFilter{})
			if page.Density != store.ListDensityAuto {
				t.Errorf("Density = %q, want %q for stored %q", page.Density, store.ListDensityAuto, stored)
			}
		})
	}
}

// TestMailPageListCarriesTheDensity proves the folder list the mail page renders
// carries the preference too: mail.html draws the list through .Messages, so the
// page needs no density field of its own.
func TestMailPageListCarriesTheDensity(t *testing.T) {
	s := messageTestServer(t, &fakeMessageStore{rows: []MailMessage{{UID: 1, Subject: "one"}}})
	rec := httptest.NewRecorder()
	s.handleMail(rec, densityRequest(t, "/mail?folder=INBOX", store.ListDensityComfortable))
	if rec.Code != http.StatusOK {
		t.Fatalf("handleMail status = %d, want 200", rec.Code)
	}

	body := rec.Body.String()
	if got := strings.Count(body, `data-density="`+store.ListDensityComfortable+`"`); got != 1 {
		t.Errorf("mail page density attributes = %d, want 1 (the list root):\n%s", got, body)
	}
}

// TestRealtimeSwapKeepsTheDensity proves a realtime OOB swap re-renders the list
// with the user's preference rather than falling back to auto: the swap replaces
// the whole list element, so a missing attribute would silently reset the shape.
func TestRealtimeSwapKeepsTheDensity(t *testing.T) {
	fake := &fakeMessageStore{rows: []MailMessage{{UID: 1, Subject: "live update"}}}
	src := &fakeFolderSource{folders: []*FolderNode{{Name: "INBOX", Unread: 2}}}
	factory := liveBusFactory()
	mgr := NewWatcherManager(factory.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	t.Cleanup(mgr.Close)
	s := realtimeTestServer(t, fake, src, mgr)

	req := densityRequest(t, "/mail/updates?folder=INBOX&page=1", store.ListDensityCompact)
	req.Header.Set("HX-Request", "true")
	rec := awaitEvent(t, s, req, factory, updates.Event{Mailbox: "INBOX", Kind: updates.KindNew, NumMessages: 3})

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `hx-swap-oob="true"`) || !strings.Contains(body, `id="message-list"`) {
		t.Fatalf("realtime swap did not re-render the list:\n%s", body)
	}
	if !strings.Contains(body, `data-density="`+store.ListDensityCompact+`"`) {
		t.Errorf("realtime swap dropped the list density:\n%s", body)
	}
}
