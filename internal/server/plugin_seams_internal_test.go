package server

import (
	"context"
	"slices"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail/internal/mailparse"
	"git.assilvestrar.club/lourenco/webmail/internal/plugins"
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

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&page=1&uid=1")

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

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&page=1&uid=1")

	if strings.Contains(body, `class="message-body message-html"`) {
		t.Errorf("Abort still rendered the HTML frame:\n%s", body)
	}
	if strings.Contains(body, "original body") {
		t.Errorf("Abort still rendered the body:\n%s", body)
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
