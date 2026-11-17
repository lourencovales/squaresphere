package server

import (
	"bytes"
	"html/template"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail"
	"git.assilvestrar.club/lourenco/webmail/internal/mailparse"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
)

// parseTemplateSet parses the embedded templates directly, so a rendered-markup
// assertion does not have to go through a handler to see the attributes the
// browser is given.
func parseTemplateSet(t *testing.T) *template.Template {
	t.Helper()
	tpl, err := web.ParseTemplates(webmail.Templates())
	if err != nil {
		t.Fatalf("parse templates: %v", err)
	}
	return tpl
}

// renderTemplate executes one template from the embedded set.
func renderTemplate(t *testing.T, name string, data any) string {
	t.Helper()
	var buf bytes.Buffer
	if err := parseTemplateSet(t).ExecuteTemplate(&buf, name, data); err != nil {
		t.Fatalf("execute %q: %v", name, err)
	}
	return buf.String()
}

// TestFolderLinkPushesItsPageURL pins the fix for the reported bug: selecting a
// folder has to be a history entry naming the folder, or Back from a message
// opened there restores whatever page the address bar last held — INBOX.
func TestFolderLinkPushesItsPageURL(t *testing.T) {
	body := renderTemplate(t, "folder-list", []*FolderNode{{Name: "Archive"}})

	if !strings.Contains(body, `href="/mail?folder=Archive"`) {
		t.Errorf("folder link is not a page URL:\n%s", body)
	}
	if !strings.Contains(body, `hx-push-url="true"`) {
		t.Errorf("folder link does not push a history entry:\n%s", body)
	}
}

// TestPagerLinksPushThePageURLButRequestTheFragment proves the two URLs the
// pager needs stay distinct: htmx swaps the list fragment, while the href (the
// no-JS path) and the history entry are the mail page. The fragment route is
// not a page — loading it renders a bare list with no shell.
func TestPagerLinksPushThePageURLButRequestTheFragment(t *testing.T) {
	page := MessagePage{Folder: "Archive", Page: 2, HasPrev: true, HasNext: true}
	body := renderTemplate(t, "message-pager", page)

	// html/template escapes the ampersands inside attribute values.
	for _, page := range []int{1, 3} {
		escaped := strings.ReplaceAll("/mail?folder=Archive&page="+strconv.Itoa(page), "&", "&amp;")
		for _, attr := range []string{"href", "hx-push-url"} {
			want := attr + `="` + escaped + `"`
			if !strings.Contains(body, want) {
				t.Errorf("pager is missing %s:\n%s", want, body)
			}
		}
		fragment := strings.ReplaceAll(
			"/mail/messages?focus=list&folder=Archive&page="+strconv.Itoa(page), "&", "&amp;")
		if wantGet := `hx-get="` + fragment + `"`; !strings.Contains(body, wantGet) {
			t.Errorf("pager is missing %s:\n%s", wantGet, body)
		}
	}
}

// TestQuickFilterReplacesTheHistoryEntryWithThePageURL proves the filter's own
// refinement replaces the entry rather than adding one — and that the value it
// writes is the mail page, not the list fragment route htmx would otherwise
// take from the response URL.
func TestQuickFilterReplacesTheHistoryEntryWithThePageURL(t *testing.T) {
	page := mailPage{
		Username:   "alice@example.test",
		CSRFToken:  "token",
		Selected:   "Archive",
		FolderName: "Archive",
		Messages:   MessagePage{Folder: "Archive", Page: 2, Query: "invoice"},
		Shortcuts:  keyboardShortcuts,
	}
	body := renderTemplate(t, "mail", page)

	if strings.Contains(body, `hx-replace-url="true"`) {
		t.Errorf("quick filter falls back to htmx's response URL:\n%s", body)
	}
	if strings.Contains(body, `hx-replace-url="/mail/messages`) {
		t.Errorf("quick filter writes the fragment route into the address bar:\n%s", body)
	}
}

// TestFilterRefinementReplacesWithThePageURL drives the list fragment route the
// quick filter calls and asserts the response tells htmx to replace the entry
// with the mail page carrying the filter, never the fragment route.
func TestFilterRefinementReplacesWithThePageURL(t *testing.T) {
	s := messageTestServer(t, &fakeMessageStore{})
	req := messageRequest(t, "/mail/messages?folder=Archive&page=1&q=invoice&refine=1")
	req.Header.Set("HX-Request", "true")
	rec := httptest.NewRecorder()

	s.handleMailMessages(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got, want := rec.Header().Get("HX-Replace-Url"), "/mail?folder=Archive&page=1&q=invoice"; got != want {
		t.Errorf("HX-Replace-Url = %q, want %q", got, want)
	}
	// The marker that asked for the replacement is not part of the page URL.
	if strings.Contains(rec.Header().Get("HX-Replace-Url"), "refine") {
		t.Errorf("HX-Replace-Url leaks the request marker: %q", rec.Header().Get("HX-Replace-Url"))
	}
}

// TestPagerFragmentRequestDoesNotReplaceTheHistoryEntry proves the marker is
// what distinguishes a refinement from an ordinary pager request, which pushes
// its own page URL and must not be replaced by a server header.
func TestPagerFragmentRequestDoesNotReplaceTheHistoryEntry(t *testing.T) {
	s := messageTestServer(t, &fakeMessageStore{})
	req := messageRequest(t, "/mail/messages?folder=Archive&page=2")
	req.Header.Set("HX-Request", "true")
	rec := httptest.NewRecorder()

	s.handleMailMessages(rec, req)

	if got := rec.Header().Get("HX-Replace-Url"); got != "" {
		t.Errorf("pager request got HX-Replace-Url = %q, want none", got)
	}
}

// TestMessagePageWithoutAUserKeepsTheFragment proves the shell is only composed
// when the request carries the identity the chrome needs: otherwise the message
// still renders (as the plain fragment path did) instead of failing.
func TestMessagePageWithoutAUserKeepsTheFragment(t *testing.T) {
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 2, Message: &mailparse.Message{Plain: "body"}}}
	s := messageViewServer(t, &fakeMessageStore{}, src)

	rec := httptest.NewRecorder()
	s.renderMessageStatus(rec, httptest.NewRequest(http.MethodGet, "/mail/message?folder=INBOX&uid=2", nil),
		http.StatusOK, MessageView{Folder: "INBOX", UID: 2})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `class="message-view"`) {
		t.Errorf("message did not render without a user:\n%s", body)
	}
	if strings.Contains(body, `class="mail-toolbar"`) {
		t.Errorf("shell was composed without a user:\n%s", body)
	}
}
