package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail"
	"git.assilvestrar.club/lourenco/webmail/internal/imap"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
)

// fakeFolderSource is the FolderSource seam stand-in: it records the account it
// was asked about and returns a fixed tree.
type fakeFolderSource struct {
	folders []*FolderNode
	err     error

	user string
	pass string
	// calls counts ListFolders calls, so a test can prove a render skipped the
	// destination-tree LIST when MOVE is unavailable.
	calls int
}

func (f *fakeFolderSource) ListFolders(_ context.Context, username, password string) ([]*FolderNode, error) {
	f.calls++
	f.user, f.pass = username, password
	return f.folders, f.err
}

// folderTestServer builds the real templates over a fake folder source. A nil
// source builds the server without one, as production is until the registry
// ticket wires it.
func folderTestServer(t *testing.T, src FolderSource) *Server {
	t.Helper()
	ren, err := web.New(webmail.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if src == nil {
		return New(logger, ren, nil)
	}
	return New(logger, ren, nil, WithFolders(src))
}

// folderRequest builds an authenticated GET request, as requireAuth leaves it.
func folderRequest(t *testing.T, target string) *http.Request {
	t.Helper()
	ctx := context.WithValue(t.Context(), authUserKey{}, &AuthUser{
		Username: "test1@example.test",
		Password: "s3cret",
	})
	return httptest.NewRequest(http.MethodGet, target, nil).WithContext(ctx)
}

// renderMail drives handleMail and asserts a 200, returning the body.
func renderMail(t *testing.T, s *Server, target string, htmx bool) string {
	t.Helper()
	req := folderRequest(t, target)
	if htmx {
		req.Header.Set("HX-Request", "true")
	}
	rec := httptest.NewRecorder()
	s.handleMail(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("handleMail(%s) status = %d, want 200", target, rec.Code)
	}
	return rec.Body.String()
}

// TestFolderTreeRendersNestedTreeWithUnreadAndSelection covers the render from
// the folder model: nesting, unread badges, the default selection, and the
// account credentials handed to the seam.
// folderLinkCurrents returns the opening tag of every folder link in body that
// states aria-current, so a count of the current folder is a count inside the
// tree: the layout's app bar marks the mailbox mode current on the same page, and
// that marking is not a folder's.
func folderLinkCurrents(body string) []string {
	var marked []string
	for _, tag := range strings.Split(body, `<a class="folder-link`)[1:] {
		opening, _, _ := strings.Cut(tag, ">")
		if strings.Contains(opening, "aria-current") {
			marked = append(marked, opening)
		}
	}
	return marked
}

func TestFolderTreeRendersNestedTreeWithUnreadAndSelection(t *testing.T) {
	src := &fakeFolderSource{folders: []*FolderNode{
		{Name: "INBOX", Unread: 3, Children: []*FolderNode{
			{Name: "INBOX.Work", Unread: 1},
		}},
		{Name: "Sent", SpecialUse: imap.SpecialUseSent},
	}}
	s := folderTestServer(t, src)

	body := renderMail(t, s, "/mail", false)

	for _, want := range []string{
		`class="folder-list"`,
		`>INBOX<`,
		`>INBOX.Work<`,
		`>Sent<`,
		`class="unread-badge">3<`,
		`class="unread-badge">1<`,
		`class="folder-children"`,
		`data-special-use="1"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("mail page missing %q:\n%s", want, body)
		}
	}

	// The child is nested in a children list that follows its parent.
	parent := strings.Index(body, `>INBOX<`)
	children := strings.Index(body, `class="folder-children"`)
	child := strings.Index(body, `>INBOX.Work<`)
	if !(parent >= 0 && parent < children && children < child) {
		t.Errorf("INBOX.Work is not nested under INBOX (parent=%d children=%d child=%d)", parent, children, child)
	}

	// INBOX is highlighted by default, and only it.
	if !strings.Contains(body, `class="folder-link selected"`) {
		t.Errorf("default folder is not highlighted:\n%s", body)
	}
	if got := len(folderLinkCurrents(body)); got != 1 {
		t.Errorf("aria-current=page count in the folder tree = %d, want 1", got)
	}

	// The seam received the authenticated account's credentials.
	if src.user != "test1@example.test" || src.pass != "s3cret" {
		t.Errorf("ListFolders got (%q, %q), want the session identity", src.user, src.pass)
	}
}

// TestFolderSelectionHighlightsNamedFolder covers selecting a folder through
// the existing /mail route and the htmx request markup the link carries.
func TestFolderSelectionHighlightsNamedFolder(t *testing.T) {
	src := &fakeFolderSource{folders: []*FolderNode{
		{Name: "INBOX"},
		{Name: "Sent", Children: []*FolderNode{{Name: "Sent.Old"}}},
	}}
	s := folderTestServer(t, src)

	body := renderMail(t, s, "/mail?folder=Sent.Old", false)

	if !strings.Contains(body, `href="/mail?folder=Sent.Old"`) {
		t.Errorf("selected folder link has the wrong href:\n%s", body)
	}
	if !strings.Contains(body, `hx-get="/mail?folder=Sent.Old"`) {
		t.Errorf("folder link does not issue an htmx request:\n%s", body)
	}
	if !strings.Contains(body, `hx-target="#main"`) {
		t.Errorf("folder link does not target the mail pane:\n%s", body)
	}

	// Exactly one folder is current, and it is the nested one.
	if got := strings.Count(body, `class="folder-link selected"`); got != 1 {
		t.Errorf("selected link count = %d, want 1:\n%s", got, body)
	}
	if got := len(folderLinkCurrents(body)); got != 1 {
		t.Errorf("aria-current=page count in the folder tree = %d, want 1", got)
	}
	if idx := strings.Index(body, `class="folder-link selected"`); idx >= 0 {
		if !strings.Contains(body[idx:], `href="/mail?folder=Sent.Old"`) {
			t.Errorf("the highlighted link is not Sent.Old:\n%s", body)
		}
	}
}

// TestFolderLinksMarkOnlyTheCurrentFolder pins the attribute itself, not only
// its count: the folder the user is viewing states aria-current="page" and every
// other folder states nothing at all. The retired spelling wrote
// aria-current="false" on the inactive links, which is a real value — "the item
// this attribute marks is not current" — so a screen reader touring the sidebar
// met a current-state marker on every folder but the one it was in.
func TestFolderLinksMarkOnlyTheCurrentFolder(t *testing.T) {
	src := &fakeFolderSource{folders: []*FolderNode{
		{Name: "INBOX"},
		{Name: "Sent.Old"},
	}}
	s := folderTestServer(t, src)

	body := renderMail(t, s, "/mail?folder=Sent.Old", false)

	if got := len(folderLinkCurrents(body)); got != 1 {
		t.Errorf("aria-current count in the folder tree = %d, want 1 (only the current folder states it):\n%s", got, body)
	}
	// The first chunk is everything above the first folder link — the layout's bar
	// marks the mailbox mode current up there — so the per-link scan starts at the
	// first anchor.
	chunks := strings.Split(body, `<a class="folder-link`)
	for _, link := range chunks[1:] {
		if !strings.Contains(link, "</a>") {
			// Trailing markup after the last folder link.
			continue
		}
		selected := strings.HasPrefix(link, ` selected"`)
		switch {
		case selected && !strings.Contains(link, `aria-current="page"`):
			t.Errorf("the current folder states no aria-current=page:\n%s", link)
		case !selected && strings.Contains(link, "aria-current"):
			t.Errorf("an inactive folder states aria-current:\n%s", link)
		}
	}
}

// TestFolderSelectionFallsBackToInboxForUnknownFolder covers a ?folder= value
// that matches no folder: previously nothing was highlighted, so the tree read
// as if no folder were selected. It must fall back to INBOX.
func TestFolderSelectionFallsBackToInboxForUnknownFolder(t *testing.T) {
	src := &fakeFolderSource{folders: []*FolderNode{
		{Name: "INBOX"},
		{Name: "Sent"},
	}}
	s := folderTestServer(t, src)

	body := renderMail(t, s, "/mail?folder=NoSuchFolder", false)

	if got := strings.Count(body, `class="folder-link selected"`); got != 1 {
		t.Fatalf("selected link count = %d, want 1 (fall back to INBOX):\n%s", got, body)
	}
	idx := strings.Index(body, `class="folder-link selected"`)
	if !strings.Contains(body[idx:], `>INBOX<`) {
		t.Errorf("fallback selection is not INBOX:\n%s", body)
	}
}

// TestFolderTreeDepthCapDropsPathologicalDepth guards the recursion bound: a
// synthetic tree far deeper than any real IMAP hierarchy must render only
// maxFolderDepth levels and must not overflow the stack in markSelected or the
// folder-list template.
func TestFolderTreeDepthCapDropsPathologicalDepth(t *testing.T) {
	root := &FolderNode{Name: "INBOX"}
	cur := root
	for i := 1; i < 200; i++ {
		child := &FolderNode{Name: "INBOX." + strconv.Itoa(i)}
		cur.Children = []*FolderNode{child}
		cur = child
	}
	s := folderTestServer(t, &fakeFolderSource{folders: []*FolderNode{root}})

	body := renderMail(t, s, "/mail", false)

	if got := strings.Count(body, `class="folder-item"`); got != maxFolderDepth {
		t.Errorf("rendered folder-item count = %d, want the maxFolderDepth cap of %d", got, maxFolderDepth)
	}
	if !strings.Contains(body, `>INBOX.`+strconv.Itoa(maxFolderDepth-1)+`<`) {
		t.Errorf("deepest in-cap folder INBOX.%d is missing:\n%s", maxFolderDepth-1, body)
	}
	if strings.Contains(body, `>INBOX.`+strconv.Itoa(maxFolderDepth)+`<`) {
		t.Errorf("folder beyond the depth cap INBOX.%d was rendered", maxFolderDepth)
	}
}

// TestFolderNamesRenderEscaped pins html/template escaping for hostile folder
// names: a name that looks like a tag or attribute-breaking markup must come
// out escaped, never as live markup.
func TestFolderNamesRenderEscaped(t *testing.T) {
	const (
		scriptName = `<script>alert(1)</script>`
		imgName    = `"><img src=x onerror=alert(1)>`
	)
	src := &fakeFolderSource{folders: []*FolderNode{
		{Name: scriptName},
		{Name: imgName},
	}}
	s := folderTestServer(t, src)

	body := renderMail(t, s, "/mail", false)

	if strings.Contains(body, scriptName) {
		t.Errorf("folder name rendered as raw script:\n%s", body)
	}
	if !strings.Contains(body, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Errorf("folder name is not HTML-escaped:\n%s", body)
	}
	if strings.Contains(body, imgName) {
		t.Errorf("folder name rendered as raw attribute-breaking markup:\n%s", body)
	}
	if !strings.Contains(body, "&lt;img src=x onerror=alert(1)&gt;") {
		t.Errorf("folder name markup is not escaped:\n%s", body)
	}
}

// TestFolderTreePartialVersusFullPage pins the render helper's HX-Request
// behaviour: a fragment for htmx, the layout otherwise.
func TestFolderTreePartialVersusFullPage(t *testing.T) {
	src := &fakeFolderSource{folders: []*FolderNode{{Name: "INBOX"}}}
	s := folderTestServer(t, src)

	full := renderMail(t, s, "/mail", false)
	if !strings.Contains(full, "<!doctype html>") {
		t.Errorf("non-htmx response is not a full page:\n%s", full)
	}
	if !strings.Contains(full, `class="folder-list"`) {
		t.Errorf("full page is missing the folder tree:\n%s", full)
	}

	fragment := renderMail(t, s, "/mail", true)
	if strings.Contains(fragment, "<!doctype html>") {
		t.Errorf("htmx response is a full page, want a fragment:\n%s", fragment)
	}
	if !strings.Contains(fragment, `class="folder-list"`) {
		t.Errorf("htmx fragment is missing the folder tree:\n%s", fragment)
	}
}

// TestFolderTreeEmptyState covers an account with no folders.
func TestFolderTreeEmptyState(t *testing.T) {
	s := folderTestServer(t, &fakeFolderSource{})

	body := renderMail(t, s, "/mail", false)

	if !strings.Contains(body, "No folders") {
		t.Errorf("empty tree is missing the empty state:\n%s", body)
	}
	if strings.Contains(body, `class="folder-item"`) {
		t.Errorf("empty tree rendered folder items:\n%s", body)
	}
}

// TestMailWithoutFolderSourceRendersEmptyTree keeps the mail page working
// before the production source is wired.
func TestMailWithoutFolderSourceRendersEmptyTree(t *testing.T) {
	s := folderTestServer(t, nil)

	body := renderMail(t, s, "/mail", false)

	if !strings.Contains(body, "No folders") {
		t.Errorf("mail without a folder source is missing the empty state:\n%s", body)
	}
}

// TestFolderSourceErrorRendersEmptyTree keeps a source failure from failing the
// page.
func TestFolderSourceErrorRendersEmptyTree(t *testing.T) {
	s := folderTestServer(t, &fakeFolderSource{err: errors.New("imap unavailable")})

	body := renderMail(t, s, "/mail", false)

	if !strings.Contains(body, "No folders") {
		t.Errorf("failed folder listing is missing the empty state:\n%s", body)
	}
}

// TestFolderTreePinsTheAttentionFolders proves the sidebar's order (D17 with D20):
// INBOX first, then Reply Later and Set Aside, then every other folder in the
// order the server reported — the two pins do not reshuffle the rest.
func TestFolderTreePinsTheAttentionFolders(t *testing.T) {
	src := &fakeFolderSource{folders: []*FolderNode{
		{Name: "Trash"},
		{Name: AttentionReplyLater},
		{Name: "INBOX"},
		{Name: "Archive"},
		{Name: AttentionSetAside},
	}}
	s := folderTestServer(t, src)

	body := renderMail(t, s, "/mail", false)

	want := []string{"INBOX", AttentionReplyLater, AttentionSetAside, "Trash", "Archive"}
	at := -1
	for _, name := range want {
		idx := strings.Index(body, `class="folder-name">`+name+"<")
		if idx < 0 {
			t.Fatalf("folder %q is missing from the sidebar:\n%s", name, body)
		}
		if idx < at {
			t.Errorf("folder %q renders at %d, after the folder at %d; want %v", name, idx, at, want)
		}
		at = idx
	}
}

// TestAttentionFoldersStayOrdinaryFoldersWithoutMove proves D11's other half: a
// server that cannot move still lists and reads the folders that already exist —
// they just cannot be reached with the two actions.
func TestAttentionFoldersStayOrdinaryFoldersWithoutMove(t *testing.T) {
	folders := &fakeFolderSource{folders: []*FolderNode{
		{Name: "INBOX"},
		{Name: AttentionReplyLater, Unread: 2},
		{Name: AttentionSetAside},
	}}
	s := bulkMoveTestServer(t, &fakeMessageStore{}, &fakeBulkActions{}, folders, &fakeMoveProbe{available: false})

	body := renderMail(t, s, "/mail", false)

	for _, want := range []string{
		`class="folder-link" id="folder-Reply Later"`,
		`class="folder-link" id="folder-Set Aside"`,
		`hx-get="/mail?folder=Reply&#43;Later"`,
		`class="unread-badge">2<`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("mail page missing %q without MOVE:\n%s", want, body)
		}
	}
	for _, unwanted := range []string{`class="bulk-move"`, `data-attention-submit=`} {
		if strings.Contains(body, unwanted) {
			t.Errorf("mail page still offers %q without MOVE:\n%s", unwanted, body)
		}
	}
}
