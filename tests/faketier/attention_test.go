// This file drives the attention endpoint (POST /mail/attention, v1.5 ticket 08)
// over the real HTTP server and the in-process fake IMAP server. Nothing here is
// a stand-in for the code under test: the handler, the imap.FolderCreator's LIST
// then CREATE, the CachedMessageStore, the imap.Mover and the connection registry
// all run their production paths, so the test proves the wiring as well as the
// flow — the folder is created on first use, reused on the second, and the
// messages land in it with their unread state and a refreshed destination cache.
package faketier

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// postAttention posts the attention form, as the message view's Reply Later/Set
// Aside controls and the list's `l`/`a` shortcuts do: the folder to move into is
// `which` in the URL, and the body carries the view, the UID set and the CSRF
// token the page rendered.
func (s *bulkMoveStack) postAttention(t *testing.T, which string, form url.Values) (*http.Response, string) {
	t.Helper()
	return s.postForm(t, "/mail/attention?which="+which, form)
}

// fakeMailboxes returns the top-level mailbox names the fake server currently
// holds, so a test can prove a CREATE happened once and that a second use did not
// repeat it.
func fakeMailboxes(t *testing.T, fake *fakeIMAP) []string {
	t.Helper()
	c := fake.dialClient(t)
	data, err := c.List("", "*", nil).Collect()
	if err != nil {
		t.Fatalf("LIST fake mailboxes: %v", err)
	}
	names := make([]string, 0, len(data))
	for _, d := range data {
		names = append(names, d.Mailbox)
	}
	return names
}

// countMailbox counts how many of names equal name, so a test can prove a folder
// was created once and not a second time.
func countMailbox(names []string, name string) int {
	n := 0
	for _, got := range names {
		if got == name {
			n++
		}
	}
	return n
}

// TestAttentionEndpointCreatesTheFolderThenReusesIt proves the whole first-use
// path and the second use after it: the folder is created on the first `l`, the
// message moves into it with the source's cache row dropped, a second action
// reuses the same folder instead of failing on an already-exists CREATE, and the
// destination's index is invalidated so its next open syncs the moved messages.
func TestAttentionEndpointCreatesTheFolderThenReusesIt(t *testing.T) {
	fake := startFakeIMAP(t)
	source := "AttentionSource"
	seed := fake.dialClient(t)
	fake.createMailbox(t, seed, source)
	base := time.Date(2026, 4, 6, 9, 0, 0, 0, time.UTC)
	uids := make([]uint32, 0, 2)
	for i := range 2 {
		uids = append(uids, uint32(fake.appendMessage(t, seed, source, base.Add(time.Duration(i)*time.Minute), syncMessage(i, base))))
	}

	stack := startBulkMoveStack(t, fake)
	if _, err := stack.store.SyncFolder(t.Context(), stack.query(source)); err != nil {
		t.Fatalf("sync source: %v", err)
	}
	if got := stack.cachedUIDs(t, source); len(got) != 2 {
		t.Fatalf("source cache holds %v before the action, want both messages", got)
	}
	if names := fakeMailboxes(t, fake); slices.Contains(names, "Reply Later") {
		t.Fatalf("the fake server already has %q before the first use: %v", "Reply Later", names)
	}

	// First use: the folder does not exist, so the request creates it and moves
	// the open message into it.
	resp, body := stack.postAttention(t, "reply-later", url.Values{
		"csrf_token": {"csrf-1"},
		"folder":     {source},
		"page":       {"1"},
		"uid":        {strconv.FormatUint(uint64(uids[0]), 10)},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("first use status = %d, want 200 (body: %s)", resp.StatusCode, body)
	}
	if !strings.Contains(body, "Moved 1 message to Reply Later.") {
		t.Errorf("the list does not report the move:\n%s", body)
	}
	// The sidebar is re-rendered out of band, so the folder the request created is
	// visible without a reload.
	if !strings.Contains(body, `id="folder-list"`) || !strings.Contains(body, `>Reply Later<`) {
		t.Errorf("the response does not refresh the sidebar with the new folder:\n%s", body)
	}
	if names := fakeMailboxes(t, fake); !slices.Contains(names, "Reply Later") {
		t.Errorf("the fake server has no %q after the first use: %v", "Reply Later", names)
	}
	if got := stack.cachedUIDs(t, source); len(got) != 1 || got[0] != uids[1] {
		t.Errorf("source cache holds %v after the first use, want the unmoved uid %d", got, uids[1])
	}

	// Second use: the folder exists, so the LIST-first check reuses it. No CREATE
	// is sent, which is what an already-exists error would prove the absence of.
	resp, body = stack.postAttention(t, "reply-later", url.Values{
		"csrf_token": {"csrf-1"},
		"folder":     {source},
		"page":       {"1"},
		"uid":        {strconv.FormatUint(uint64(uids[1]), 10)},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("second use status = %d, want 200 (body: %s)", resp.StatusCode, body)
	}
	if strings.Contains(body, "could not be created") {
		t.Errorf("the second use reported a creation failure:\n%s", body)
	}
	if !strings.Contains(body, "Moved 1 message to Reply Later.") {
		t.Errorf("the second use did not move the message:\n%s", body)
	}
	if names := fakeMailboxes(t, fake); countMailbox(names, "Reply Later") != 1 {
		t.Errorf("the fake server holds %q %d times after two uses: %v", "Reply Later", countMailbox(names, "Reply Later"), names)
	}

	// The source is empty and the destination, once opened, holds both messages:
	// the moved rows left the source's cache and the destination's index was
	// invalidated so its next open cold-syncs them.
	if got := stack.cachedUIDs(t, source); len(got) != 0 {
		t.Errorf("source cache holds %v after both actions, want none", got)
	}
	if _, err := stack.store.SyncFolder(t.Context(), stack.query("Reply Later")); err != nil {
		t.Fatalf("sync the attention folder: %v", err)
	}
	if got := stack.cachedUIDs(t, "Reply Later"); len(got) != 2 {
		t.Errorf("attention folder cache holds %d rows, want the 2 moved messages", len(got))
	}
}

// TestAttentionEndpointMovesTheWholeSelection proves D28's batch half over the
// real stack: one request moves every posted UID into Set Aside, creating that
// folder too, and the source keeps only the message that was not selected.
func TestAttentionEndpointMovesTheWholeSelection(t *testing.T) {
	fake := startFakeIMAP(t)
	source := "AttentionBatchSource"
	seed := fake.dialClient(t)
	fake.createMailbox(t, seed, source)
	base := time.Date(2026, 4, 7, 9, 0, 0, 0, time.UTC)
	uids := make([]uint32, 0, 3)
	for i := range 3 {
		uids = append(uids, uint32(fake.appendMessage(t, seed, source, base.Add(time.Duration(i)*time.Minute), syncMessage(i, base))))
	}

	stack := startBulkMoveStack(t, fake)
	if _, err := stack.store.SyncFolder(t.Context(), stack.query(source)); err != nil {
		t.Fatalf("sync source: %v", err)
	}

	form := url.Values{
		"csrf_token": {"csrf-1"},
		"folder":     {source},
		"page":       {"1"},
	}
	for _, uid := range uids[:2] {
		form.Add("uid", strconv.FormatUint(uint64(uid), 10))
	}
	resp, body := stack.postAttention(t, "set-aside", form)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", resp.StatusCode, body)
	}
	if !strings.Contains(body, "Moved 2 messages to Set Aside.") {
		t.Errorf("the list does not name the count and folder:\n%s", body)
	}
	if got := stack.cachedUIDs(t, source); len(got) != 1 || got[0] != uids[2] {
		t.Errorf("source cache holds %v, want only the unselected uid %d", got, uids[2])
	}
	if got := fakeServerCount(t, fake, "Set Aside"); got != 2 {
		t.Errorf("the fake server holds %d messages in Set Aside, want 2", got)
	}
	if got := fakeServerCount(t, fake, source); got != 1 {
		t.Errorf("the fake server holds %d messages in the source, want 1", got)
	}
}
