package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
)

// TestAttachmentHandlerServesDownload proves the download handler streams the
// part with an RFC 2231 Content-Disposition, a correct length, and a truncation
// signal when the source reports one.
func TestAttachmentHandlerServesDownload(t *testing.T) {
	parts := &fakePartSource{data: &PartData{
		ContentType: "application/pdf",
		Filename:    "café.pdf",
		Bytes:       []byte("%PDF-1.4"),
		Size:        8,
		Truncated:   true,
	}}
	s := remoteServer(t, &fakeMessageSource{}, parts)

	rec := httptest.NewRecorder()
	s.handleMailAttachment(rec, authedRequest(t, http.MethodGet,
		"/mail/message/attachment?folder=INBOX&uid=7&section=2", "", remoteUser("")))

	if rec.Code != http.StatusOK {
		t.Fatalf("handleMailAttachment status = %d, want 200", rec.Code)
	}
	if got := rec.Body.String(); got != "%PDF-1.4" {
		t.Errorf("body = %q, want the part bytes", got)
	}
	// A download is always served as an octet-stream attachment, never with the
	// part's declared type, so a text/html or application/javascript part cannot
	// render.
	if got := rec.Header().Get("Content-Type"); got != "application/octet-stream" {
		t.Errorf("Content-Type = %q, want application/octet-stream", got)
	}
	disposition := rec.Header().Get("Content-Disposition")
	if !strings.HasPrefix(disposition, "attachment;") {
		t.Errorf("Content-Disposition = %q, want an attachment", disposition)
	}
	if !strings.Contains(disposition, "filename*=utf-8''caf%C3%A9.pdf") {
		t.Errorf("Content-Disposition = %q, want the RFC 2231 filename", disposition)
	}
	if got := rec.Header().Get("Content-Length"); got != "8" {
		t.Errorf("Content-Length = %q, want 8", got)
	}
	if got := rec.Header().Get("X-Part-Truncated"); got != "true" {
		t.Errorf("X-Part-Truncated = %q, want true", got)
	}
	if parts.last.Mailbox != "INBOX" || parts.last.UID != 7 || parts.last.Section != "2" {
		t.Errorf("part query = %+v, want INBOX/7/2", parts.last)
	}
}

// TestAttachmentHandlerForcesOctetStream proves the download handler overrides
// a dangerous declared type with an octet-stream attachment.
func TestAttachmentHandlerForcesOctetStream(t *testing.T) {
	parts := &fakePartSource{data: &PartData{
		ContentType: "application/javascript",
		Filename:    "evil.js",
		Bytes:       []byte("alert(1)"),
	}}
	s := remoteServer(t, &fakeMessageSource{}, parts)

	rec := httptest.NewRecorder()
	s.handleMailAttachment(rec, authedRequest(t, http.MethodGet,
		"/mail/message/attachment?folder=INBOX&uid=7&section=2", "", remoteUser("")))

	if rec.Code != http.StatusOK {
		t.Fatalf("handleMailAttachment status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/octet-stream" {
		t.Errorf("Content-Type = %q, want application/octet-stream", got)
	}
	if got := rec.Header().Get("Content-Disposition"); !strings.HasPrefix(got, "attachment;") {
		t.Errorf("Content-Disposition = %q, want an attachment", got)
	}
}

// TestAttachmentHandlerRejectsBadSection proves the download path validates the
// section before reaching the fetch seam.
func TestAttachmentHandlerRejectsBadSection(t *testing.T) {
	parts := &fakePartSource{data: &PartData{Bytes: []byte("x")}}
	s := remoteServer(t, &fakeMessageSource{}, parts)

	rec := httptest.NewRecorder()
	s.handleMailAttachment(rec, authedRequest(t, http.MethodGet,
		"/mail/message/attachment?folder=INBOX&uid=7&section=../secret", "", remoteUser("")))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad section status = %d, want 400", rec.Code)
	}
	if parts.calls != 0 {
		t.Errorf("bad section reached the source %d times, want 0", parts.calls)
	}
}

// TestMessageViewListsAttachments proves the message view renders a download
// link per attachment, including a fallback name for a part without one.
func TestMessageViewListsAttachments(t *testing.T) {
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 1, Message: &mailparse.Message{
		Plain: "see attachments",
		Attachments: []mailparse.Attachment{
			{Section: []int{2}, Filename: "report.pdf", ContentType: "application/pdf", Size: 2048},
			{Section: []int{3}, ContentType: "image/gif", Size: 5, Inline: true},
		},
	}}}
	s := messageViewServer(t, &fakeMessageStore{}, src)

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&uid=1")

	for _, want := range []string{
		`class="message-attachments"`,
		`href="/mail/message/attachment?folder=INBOX&amp;section=2&amp;uid=1"`,
		`report.pdf`,
		`application/pdf`,
		`2.0 KB`,
		`attachment.gif`, // the MIME-derived fallback name
	} {
		if !strings.Contains(body, want) {
			t.Errorf("attachment list missing %q:\n%s", want, body)
		}
	}
}

// TestPartHandlerRejectsTraversalSection proves the inline-part path validates
// the section label against traversal before reaching the fetch seam.
func TestPartHandlerRejectsTraversalSection(t *testing.T) {
	parts := &fakePartSource{data: &PartData{Bytes: []byte("x")}}
	s := remoteServer(t, &fakeMessageSource{}, parts)

	rec := httptest.NewRecorder()
	s.handleMailPart(rec, authedRequest(t, http.MethodGet,
		"/mail/message/part?folder=INBOX&uid=7&section=../../etc/passwd", "", remoteUser("")))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("traversal section status = %d, want 400", rec.Code)
	}
	if parts.calls != 0 {
		t.Errorf("traversal section reached the fetch seam %d times, want 0", parts.calls)
	}
}

// TestAttachmentFilenameCannotInjectHeaders proves a hostile filename cannot
// break out of the Content-Disposition header.
func TestAttachmentFilenameCannotInjectHeaders(t *testing.T) {
	parts := &fakePartSource{data: &PartData{
		ContentType: "application/pdf",
		Filename:    "a\"\r\nX-Evil: 1",
		Bytes:       []byte("x"),
	}}
	s := remoteServer(t, &fakeMessageSource{}, parts)

	rec := httptest.NewRecorder()
	s.handleMailAttachment(rec, authedRequest(t, http.MethodGet,
		"/mail/message/attachment?folder=INBOX&uid=7&section=2", "", remoteUser("")))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if disp := rec.Header().Get("Content-Disposition"); strings.ContainsAny(disp, "\r\n") {
		t.Errorf("Content-Disposition contains a raw newline: %q", disp)
	}
	if rec.Header().Get("X-Evil") != "" {
		t.Error("hostile filename injected an X-Evil header")
	}
}
