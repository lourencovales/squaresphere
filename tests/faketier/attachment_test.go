// This file exercises the message-open and part-download paths (internal/imap's
// open.go and part.go) against the in-process fake server: it APPENDs a
// multipart/mixed message carrying a base64 attachment and an inline image,
// opens it, asserts the decoded subject/body and attachment metadata, then
// downloads both parts and checks the decoded bytes.
package faketier

import (
	"encoding/base64"
	"slices"
	"strings"
	"testing"
	"time"

	webimap "git.assilvestrar.club/lourenco/squaresphere/internal/imap"
	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
)

// attachmentPDF and attachmentPNG are the raw payloads the test expects to get
// back, base64-encoded in the seeded message.
const (
	attachmentPDF = "%PDF-1.4 fake attachment body"
	attachmentPNG = "\x89PNG\r\n\x1a\nfake-image"
)

// TestOpenAndDownloadParts opens a multipart message and downloads its
// attachment and inline image.
func TestOpenAndDownloadParts(t *testing.T) {
	fake := startFakeIMAP(t)
	ctx := t.Context()

	seed := fake.dialClient(t)
	fake.createMailbox(t, seed, "AttachTest")
	uid := fake.appendMessage(t, seed, "AttachTest", time.Date(2026, 2, 25, 12, 0, 0, 0, time.UTC), []byte(attachmentMessage()))

	registry, err := webimap.NewRegistry(fake.config(), webimap.RegistryOptions{
		Pool: webimap.PoolOptions{MaxConns: 1},
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	t.Cleanup(func() { _ = registry.Close() })

	lease, err := registry.Acquire(ctx, fakeUser, fakePass)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer lease.Release()
	if _, err := lease.Select(ctx, "AttachTest"); err != nil {
		t.Fatalf("Select: %v", err)
	}

	opened, err := lease.OpenMessage(ctx, uid, webimap.OpenOptions{})
	if err != nil {
		t.Fatalf("OpenMessage: %v", err)
	}
	if opened.Message.Header.Subject != "Attachment download" {
		t.Errorf("subject = %q, want %q", opened.Message.Header.Subject, "Attachment download")
	}
	if !strings.Contains(opened.Message.Plain, "See the attachment.") {
		t.Errorf("plain body = %q, want it to contain the body text", opened.Message.Plain)
	}

	pdf := findAttachment(t, opened.Message.Attachments, "résumé.pdf")
	if pdf.ContentType != "application/pdf" || pdf.Disposition != "attachment" {
		t.Errorf("pdf metadata = %+v, want application/pdf attachment", pdf)
	}
	if !slices.Equal(pdf.Section, []int{2}) {
		t.Errorf("pdf section = %v, want [2]", pdf.Section)
	}

	png := findAttachment(t, opened.Message.Attachments, "pixel.png")
	if png.ContentType != "image/png" || !png.Inline {
		t.Errorf("png metadata = %+v, want inline image/png", png)
	}
	if got := opened.Message.InlineCID["pixel-1"]; got != "3" {
		t.Errorf("inline cid section = %q, want 3", got)
	}

	downloaded, err := lease.DownloadPart(ctx, uid, "2", webimap.PartOptions{})
	if err != nil {
		t.Fatalf("DownloadPart pdf: %v", err)
	}
	if string(downloaded.Bytes) != attachmentPDF {
		t.Errorf("pdf bytes = %q, want %q", downloaded.Bytes, attachmentPDF)
	}
	if downloaded.Filename != "résumé.pdf" || downloaded.Truncated {
		t.Errorf("pdf download = %+v, want decoded filename and no truncation", downloaded)
	}

	inline, err := lease.DownloadPart(ctx, uid, "3", webimap.PartOptions{})
	if err != nil {
		t.Fatalf("DownloadPart png: %v", err)
	}
	if string(inline.Bytes) != attachmentPNG {
		t.Errorf("png bytes = %q, want %q", inline.Bytes, attachmentPNG)
	}
}

// findAttachment returns the attachment with the given filename, failing the
// test when it is absent.
func findAttachment(t *testing.T, attachments []mailparse.Attachment, filename string) mailparse.Attachment {
	t.Helper()
	for _, a := range attachments {
		if a.Filename == filename {
			return a
		}
	}
	t.Fatalf("no attachment named %q in %+v", filename, attachments)
	return mailparse.Attachment{}
}

// attachmentMessage builds a deterministic multipart/mixed message with a base64
// PDF attachment and an inline PNG, mirroring the real-stack fixture.
func attachmentMessage() string {
	const boundary = "attach-boundary"
	pdf := base64.StdEncoding.EncodeToString([]byte(attachmentPDF))
	png := base64.StdEncoding.EncodeToString([]byte(attachmentPNG))
	body := "--" + boundary + "\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"Content-Transfer-Encoding: 7bit\r\n\r\n" +
		"See the attachment.\r\n" +
		"--" + boundary + "\r\n" +
		"Content-Type: application/pdf; name=\"r\u00e9sum\u00e9.pdf\"\r\n" +
		"Content-Transfer-Encoding: base64\r\n" +
		"Content-Disposition: attachment; filename*=UTF-8''r%C3%A9sum%C3%A9.pdf\r\n\r\n" +
		pdf + "\r\n" +
		"--" + boundary + "\r\n" +
		"Content-Type: image/png; name=\"pixel.png\"\r\n" +
		"Content-Transfer-Encoding: base64\r\n" +
		"Content-ID: <pixel-1>\r\n" +
		"Content-Disposition: inline; filename=\"pixel.png\"\r\n\r\n" +
		png + "\r\n" +
		"--" + boundary + "--\r\n"
	headers := []string{
		"From: Attach Fixture <fixture@webmail.test>",
		"To: Attach Inbox <inbox@webmail.test>",
		"Subject: Attachment download",
		"Date: Wed, 07 Oct 2026 12:00:00 +0000",
		"Message-ID: <attach-download@webmail.test>",
		"MIME-Version: 1.0",
		"Content-Type: multipart/mixed; boundary=\"" + boundary + "\"",
	}
	return strings.Join(headers, "\r\n") + "\r\n\r\n" + body
}
