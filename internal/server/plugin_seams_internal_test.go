package server

import (
	"context"
	"slices"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
	"git.assilvestrar.club/lourenco/squaresphere/internal/plugins"
	"git.assilvestrar.club/lourenco/squaresphere/internal/sanitize"
)

// These tests prove each retrofitted seam actually consults its hook: the hook
// runs, its mutation takes effect, and Abort stops the operation.

func TestMessageRenderHookRewritesBody(t *testing.T) {
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 1, Message: &mailparse.Message{
		Header: mailparse.Header{Subject: "hooked"},
		HTML:   "<p>original body</p>",
	}}}
	s := messageViewServer(t, &fakeMessageStore{}, src)

	if _, err := plugins.Register(s.hooks, plugins.HookMessageRender, func(_ context.Context, args *messageRenderArgs) plugins.Outcome {
		if args.Folder != "INBOX" || args.UID != 1 {
			t.Errorf("hook args = %s/%d, want INBOX/1", args.Folder, args.UID)
		}
		args.HTML = "<p>rewritten body</p>"
		return plugins.Outcome{}
	}); err != nil {
		t.Fatalf("Register: %v", err)
	}

	body := renderMessage(t, s, "/mail/message?folder=INBOX&page=1&uid=1", htmlReader())

	if !strings.Contains(body, "rewritten body") {
		t.Errorf("rendered message missing the hook's rewritten body:\n%s", body)
	}
	if strings.Contains(body, "original body") {
		t.Errorf("rendered message still carries the original body:\n%s", body)
	}
}

func TestMessageRenderHookAbortSuppressesHTML(t *testing.T) {
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 1, Message: &mailparse.Message{
		Header: mailparse.Header{Subject: "hooked"},
		HTML:   "<p>original body</p>",
	}}}
	s := messageViewServer(t, &fakeMessageStore{}, src)

	if _, err := plugins.Register(s.hooks, plugins.HookMessageRender, func(_ context.Context, _ *messageRenderArgs) plugins.Outcome {
		return plugins.Outcome{Abort: true}
	}); err != nil {
		t.Fatalf("Register: %v", err)
	}

	body := renderMessage(t, s, "/mail/message?folder=INBOX&page=1&uid=1", htmlReader())

	if strings.Contains(body, `class="message-body message-html"`) {
		t.Errorf("Abort still rendered the HTML frame:\n%s", body)
	}
	if strings.Contains(body, "original body") {
		t.Errorf("Abort still rendered the body:\n%s", body)
	}
}

// TestMessageRenderHookAbortFallsBackToPlain pins the hook's Abort contract: an
// Abort suppresses the HTML frame, and when the message also carries a plain
// part that plain body is shown rather than an empty view.
func TestMessageRenderHookAbortFallsBackToPlain(t *testing.T) {
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 1, Message: &mailparse.Message{
		Header: mailparse.Header{Subject: "hooked"},
		Plain:  "plain body",
		HTML:   "<p>html body</p>",
	}}}
	s := messageViewServer(t, &fakeMessageStore{}, src)

	if _, err := plugins.Register(s.hooks, plugins.HookMessageRender, func(_ context.Context, _ *messageRenderArgs) plugins.Outcome {
		return plugins.Outcome{Abort: true}
	}); err != nil {
		t.Fatalf("Register: %v", err)
	}

	// Force the HTML path so Abort is what decides the displayed body, even
	// though a plain part exists.
	user := &AuthUser{ID: 7, Username: "test1@example.test", Password: "s3cret", BodyPreference: bodyHTML}
	view := s.messageViewPolicy(t.Context(), user, "INBOX", 1, 1, "", darkMailDefault, sanitize.RemoteAsk, "http://example.com")

	if view.Body != "plain body" {
		t.Errorf("body after Abort = %q, want the plain part %q", view.Body, "plain body")
	}
	if view.SRCDoc != "" {
		t.Errorf("Abort produced an HTML frame: %q", view.SRCDoc)
	}
}

// TestMessageRenderHookRewriteBypassesCache pins the cache-key folding that
// keeps a hook rewrite from serving the cached original: a first open caches
// the sanitized body, and after a hook rewrites the body the second open must
// render the rewrite, never the cached original.
func TestMessageRenderHookRewriteBypassesCache(t *testing.T) {
	const realBody = `<p>original body</p>`
	const rewritten = `<p>hooked body</p>`
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 1, Message: &mailparse.Message{
		Header: mailparse.Header{Subject: "hooked"},
		HTML:   realBody,
	}}}
	s := messageViewServer(t, &fakeMessageStore{}, src)

	first := renderMessage(t, s, "/mail/message?folder=INBOX&page=1&uid=1", htmlReader())
	if !strings.Contains(first, "original body") {
		t.Fatalf("first render missing the original body:\n%s", first)
	}

	if _, err := plugins.Register(s.hooks, plugins.HookMessageRender, func(_ context.Context, args *messageRenderArgs) plugins.Outcome {
		args.HTML = rewritten
		return plugins.Outcome{}
	}); err != nil {
		t.Fatalf("Register: %v", err)
	}

	second := renderMessage(t, s, "/mail/message?folder=INBOX&page=1&uid=1", htmlReader())
	if !strings.Contains(second, "hooked body") {
		t.Errorf("hook rewrite was not rendered:\n%s", second)
	}
	if strings.Contains(second, "original body") {
		t.Errorf("cached unhooked body was served for the rewritten body:\n%s", second)
	}
}

func TestFolderListHookFiltersTree(t *testing.T) {
	src := &fakeFolderSource{folders: []*FolderNode{
		{Name: "INBOX"},
		{Name: "Sent"},
	}}
	s := folderTestServer(t, src)

	if _, err := plugins.Register(s.hooks, plugins.HookFolderList, func(_ context.Context, args *folderListArgs) plugins.Outcome {
		args.Folders = slices.DeleteFunc(args.Folders, func(n *FolderNode) bool { return n.Name == "Sent" })
		return plugins.Outcome{}
	}); err != nil {
		t.Fatalf("Register: %v", err)
	}

	body := renderMail(t, s, "/mail", false)

	if !strings.Contains(body, ">INBOX<") {
		t.Errorf("filtered tree lost INBOX:\n%s", body)
	}
	if strings.Contains(body, ">Sent<") {
		t.Errorf("filtered tree still lists Sent:\n%s", body)
	}
}

func TestComposeSendHookCanAddRecipient(t *testing.T) {
	sender := &fakeSender{}
	s := sendTestServer(t, sender)

	if _, err := plugins.Register(s.hooks, plugins.HookMessageSend, func(_ context.Context, args *messageSendArgs) plugins.Outcome {
		if args.Subject != "Hi" || args.Size == 0 {
			t.Errorf("hook args subject/size = %q/%d, want Hi/>0", args.Subject, args.Size)
		}
		args.Recipients = append(args.Recipients, "archive@example.org")
		return plugins.Outcome{}
	}); err != nil {
		t.Fatalf("Register: %v", err)
	}

	rec := postSend(t, s, map[string]string{
		"csrf_token":  "csrf-1",
		"to":          "Bob <bob@example.com>",
		"subject":     "Hi",
		"body":        "Hello there",
		"body_format": "text",
	}, true)

	if rec.Code != 200 {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if sender.calls != 1 {
		t.Fatalf("Send calls = %d, want 1", sender.calls)
	}
	if !slices.Contains(sender.msg.Recipients, "archive@example.org") {
		t.Errorf("envelope recipients = %v, want the hook's added recipient", sender.msg.Recipients)
	}
}

func TestComposeSendHookRecipientsAreRenormalized(t *testing.T) {
	sender := &fakeSender{}
	s := sendTestServer(t, sender)

	if _, err := plugins.Register(s.hooks, plugins.HookMessageSend, func(_ context.Context, args *messageSendArgs) plugins.Outcome {
		// A hook may rewrite the recipient list; blanks and duplicates it
		// injects must not reach RCPT TO.
		args.Recipients = []string{"bob@example.com", " bob@example.com ", "", "carol@example.com"}
		return plugins.Outcome{}
	}); err != nil {
		t.Fatalf("Register: %v", err)
	}

	rec := postSend(t, s, map[string]string{
		"csrf_token":  "csrf-1",
		"to":          "Bob <bob@example.com>",
		"subject":     "Hi",
		"body":        "Hello there",
		"body_format": "text",
	}, true)

	if rec.Code != 200 {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if sender.calls != 1 {
		t.Fatalf("Send calls = %d, want 1", sender.calls)
	}
	want := []string{"bob@example.com", "carol@example.com"}
	if !slices.Equal(sender.msg.Recipients, want) {
		t.Errorf("envelope recipients = %v, want %v", sender.msg.Recipients, want)
	}
}

// TestComposeSendHookRemovingAllRecipientsCancelsSend proves a hook that
// rewrites the recipient list down to nothing is rejected after
// re-normalization, rather than transmitting an envelope with no RCPT TO.
func TestComposeSendHookRemovingAllRecipientsCancelsSend(t *testing.T) {
	sender := &fakeSender{}
	s := sendTestServer(t, sender)

	if _, err := plugins.Register(s.hooks, plugins.HookMessageSend, func(_ context.Context, args *messageSendArgs) plugins.Outcome {
		args.Recipients = []string{"  ", ""}
		return plugins.Outcome{}
	}); err != nil {
		t.Fatalf("Register: %v", err)
	}

	rec := postSend(t, s, map[string]string{
		"csrf_token":  "csrf-1",
		"to":          "Bob <bob@example.com>",
		"subject":     "Hi",
		"body":        "Hello there",
		"body_format": "text",
	}, true)

	if rec.Code != 200 {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if sender.calls != 0 {
		t.Fatalf("Send calls = %d, want 0 when no recipient remains", sender.calls)
	}
}

func TestComposeSendHookAbortCancelsSend(t *testing.T) {
	sender := &fakeSender{}
	s := sendTestServer(t, sender)

	if _, err := plugins.Register(s.hooks, plugins.HookMessageSend, func(_ context.Context, _ *messageSendArgs) plugins.Outcome {
		return plugins.Outcome{Abort: true}
	}); err != nil {
		t.Fatalf("Register: %v", err)
	}

	rec := postSend(t, s, map[string]string{
		"csrf_token":  "csrf-1",
		"to":          "Bob <bob@example.com>",
		"subject":     "Hi",
		"body":        "Hello there",
		"body_format": "text",
	}, true)

	if sender.calls != 0 {
		t.Fatalf("Send calls = %d, want 0 after Abort", sender.calls)
	}
	if !strings.Contains(rec.Body.String(), "blocked") {
		t.Errorf("Abort did not report a blocked send:\n%s", rec.Body.String())
	}
}
