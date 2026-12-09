// This file exercises the attachment path (internal/imap/part.go plus the
// BODYSTRUCTURE attachment model) end to end against the provided mail server:
// it APPENDs a multipart/mixed message carrying a base64 attachment and an
// inline cid image into a scratch mailbox, opens it, asserts the decoded
// metadata, and downloads both parts.
//
// It reuses the open test's dev-environment and IMAP helpers (same package) and
// the test3 lane; it skips cleanly when the shared dev environment file is
// absent.
package integration

import (
	"encoding/base64"
	"strconv"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
)

// attachmentMailbox is a scratch mailbox this test owns.
var attachmentMailbox = scratchName("AttachmentDownloadTest")

// attachmentPDF and attachmentPNG are the decoded payloads the test expects to
// get back from the server.
const (
	attachmentPDF = "%PDF-1.4\nreal attachment bytes\n"
	attachmentPNG = "PNGDATA-inline-image"
)

// attachmentCap forces truncation well below the attachment sizes.
const attachmentCap int64 = 8

// TestDownloadRealAttachment APPENDs a message with a base64 attachment and an
// inline cid image, opens it, and downloads both parts.
func TestDownloadRealAttachment(t *testing.T) {
	host, port, user, pass := openAccountEnv(t)
	ctx := t.Context()

	seeder := openDial(t, host, port, user, pass)
	if err := seeder.Delete(attachmentMailbox).Wait(); err != nil {
		t.Logf("delete pre-existing %q: %v", attachmentMailbox, err)
	}
	if err := seeder.Create(attachmentMailbox, nil).Wait(); err != nil {
		t.Fatalf("create %q: %v", attachmentMailbox, err)
	}
	uid := openAppend(t, seeder, attachmentMailbox, attachmentMessage())
	t.Cleanup(func() { openRemoveMailbox(t, host, port, user, pass, attachmentMailbox) })

	registry, err := imap.NewRegistry(imap.Config{Host: host, Port: port}, imap.RegistryOptions{
		Pool: imap.PoolOptions{MaxConns: 1},
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	t.Cleanup(func() {
		if err := registry.Close(); err != nil {
			t.Logf("registry close: %v", err)
		}
	})

	lease, err := registry.Acquire(ctx, user, pass)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer lease.Release()
	if _, err := lease.Select(ctx, attachmentMailbox); err != nil {
		t.Fatalf("Select %q: %v", attachmentMailbox, err)
	}

	opened, err := lease.OpenMessage(ctx, uid, imap.OpenOptions{})
	if err != nil {
		t.Fatalf("OpenMessage: %v", err)
	}

	atts := opened.Message.Attachments
	if len(atts) != 2 {
		t.Fatalf("Attachments = %d (%+v), want 2", len(atts), atts)
	}
	pdf := findAttachment(t, atts, "résumé.pdf")
	if pdf.ContentType != "application/pdf" || pdf.Inline {
		t.Errorf("pdf attachment = %+v, want an application/pdf attachment", pdf)
	}
	png := findAttachment(t, atts, "pixel.png")
	if png.ContentType != "image/png" || !png.Inline {
		t.Errorf("png attachment = %+v, want an inline image", png)
	}
	if got := opened.Message.InlineCID["pixel-1"]; got == "" {
		t.Errorf("InlineCID has no entry for pixel-1: %v", opened.Message.InlineCID)
	}

	t.Run("attachment download", func(t *testing.T) {
		part, err := lease.DownloadPart(ctx, uid, sectionLabel(pdf.Section), imap.PartOptions{})
		if err != nil {
			t.Fatalf("DownloadPart(pdf): %v", err)
		}
		if got := string(part.Bytes); got != attachmentPDF {
			t.Errorf("pdf bytes = %q, want %q", got, attachmentPDF)
		}
		if part.Filename != "résumé.pdf" {
			t.Errorf("pdf Filename = %q, want the RFC 2231 decoded name", part.Filename)
		}
		if part.Truncated {
			t.Error("pdf Truncated = true for a small attachment")
		}
	})

	t.Run("inline image download", func(t *testing.T) {
		part, err := lease.DownloadPart(ctx, uid, sectionLabel(png.Section), imap.PartOptions{})
		if err != nil {
			t.Fatalf("DownloadPart(png): %v", err)
		}
		if got := string(part.Bytes); got != attachmentPNG {
			t.Errorf("png bytes = %q, want %q", got, attachmentPNG)
		}
	})

	t.Run("download capped", func(t *testing.T) {
		part, err := lease.DownloadPart(ctx, uid, sectionLabel(pdf.Section), imap.PartOptions{MaxBytes: attachmentCap})
		if err != nil {
			t.Fatalf("DownloadPart(pdf, capped): %v", err)
		}
		if !part.Truncated {
			t.Error("Truncated = false, want true for a capped attachment")
		}
		if int64(len(part.Bytes)) > attachmentCap {
			t.Errorf("len(Bytes) = %d, want at most the %d-byte cap", len(part.Bytes), attachmentCap)
		}
	})
}

// findAttachment returns the attachment with the given decoded filename.
func findAttachment(t *testing.T, atts []mailparse.Attachment, filename string) mailparse.Attachment {
	t.Helper()
	for _, a := range atts {
		if a.Filename == filename {
			return a
		}
	}
	t.Fatalf("no attachment named %q in %+v", filename, atts)
	return mailparse.Attachment{}
}

// sectionLabel renders an IMAP part path as its dotted label.
func sectionLabel(path []int) string {
	labels := make([]string, len(path))
	for i, n := range path {
		labels[i] = strconv.Itoa(n)
	}
	return strings.Join(labels, ".")
}

// attachmentMessage builds a deterministic multipart/mixed message with a
// base64 PDF attachment (RFC 2231 filename) and an inline PNG.
func attachmentMessage() string {
	const boundary = "attach-boundary"
	pdf := base64.StdEncoding.EncodeToString([]byte(attachmentPDF))
	png := base64.StdEncoding.EncodeToString([]byte(attachmentPNG))
	body := "--" + boundary + "\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"Content-Transfer-Encoding: 7bit\r\n\r\n" +
		"See the attachment.\r\n" +
		"--" + boundary + "\r\n" +
		"Content-Type: application/pdf; name=\"résumé.pdf\"\r\n" +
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
