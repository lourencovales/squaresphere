package server

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"

	"github.com/emersion/go-message"
)

// formFile is one file part of a compose submission: a filename, the
// Content-Type the browser sent for it, and the bytes.
type formFile struct {
	filename string
	// expectedFilename is the filename parameter the message carries. It differs
	// from filename for a non-ASCII name, which the writer emits as an RFC 2047
	// encoded-word inside the quoted parameter (a known defect, finding L2-F).
	expectedFilename string
	contentType      string
	data             []byte
}

// composeMultipartFiles encodes the form fields and the given file parts in
// submission order, honouring each file's own Content-Type (which
// composeMultipart cannot: CreateFormFile forces application/octet-stream).
func composeMultipartFiles(t *testing.T, fields map[string]string, files []formFile) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for name, value := range fields {
		if err := mw.WriteField(name, value); err != nil {
			t.Fatalf("write field %s: %v", name, err)
		}
	}
	for _, f := range files {
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{
			"name":     "attachments",
			"filename": f.filename,
		}))
		h.Set("Content-Type", f.contentType)
		part, err := mw.CreatePart(h)
		if err != nil {
			t.Fatalf("create file part %q: %v", f.filename, err)
		}
		if _, err := part.Write(f.data); err != nil {
			t.Fatalf("write file %q: %v", f.filename, err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}
	return &buf, mw.FormDataContentType()
}

// messagePart is one part of the transmitted message as the recipient sees it.
type messagePart struct {
	contentType string
	disposition string
	encoding    string
	body        []byte
}

// decodeParts reads every part of a multipart message, decoding each body.
func decodeParts(t *testing.T, e *message.Entity) (parts []messagePart) {
	t.Helper()
	mr := e.MultipartReader()
	if mr == nil {
		t.Fatalf("message is not multipart: %+v", e.Header)
	}
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("NextPart: %v", err)
		}
		body, err := io.ReadAll(p.Body)
		if err != nil {
			t.Fatalf("read part body: %v", err)
		}
		parts = append(parts, messagePart{
			contentType: p.Header.Get("Content-Type"),
			disposition: p.Header.Get("Content-Disposition"),
			encoding:    p.Header.Get("Content-Transfer-Encoding"),
			body:        body,
		})
	}
	return parts
}

// TestComposeSendAttachmentMIME pins the MIME shape a send with two attachments
// of different types produces: the part count and order, each part's
// Content-Type and parameters, base64 bodies that decode back to the uploaded
// bytes at the same size, the Content-Disposition with its filename parameters,
// and the multipart boundary structure. It is the fixed target for the
// streaming rewrite: it must pass unchanged before and after.
func TestComposeSendAttachmentMIME(t *testing.T) {
	plain := []byte("plain attachment body\n")
	pdf := []byte("%PDF-1.4\n%âãÏÓ\n1 0 obj\n<< /Type /Catalog >>\nendobj\n")
	files := []formFile{
		{
			filename:         "notes with space.txt",
			expectedFilename: "notes with space.txt",
			contentType:      "text/plain",
			data:             plain,
		},
		{
			filename: "résumé final.pdf",
			// Pinned as-is: the writer hands an encoded-word to
			// mime.FormatMediaType, so the parameter carries the encoded-word
			// rather than RFC 2231's filename*. Recipients render it literally.
			expectedFilename: "=?utf-8?q?r=C3=A9sum=C3=A9_final.pdf?=",
			contentType:      "application/pdf",
			data:             pdf,
		},
	}
	fields := map[string]string{
		"csrf_token":  "csrf-1",
		"to":          "bob@example.com",
		"subject":     "Report",
		"body":        "See attached.",
		"body_format": "text",
	}
	sender := &fakeSender{}
	s := sendTestServer(t, sender)

	body, contentType := composeMultipartFiles(t, fields, files)
	req := composeRequest(http.MethodPost, "/compose/send", body)
	req.Header.Set("Content-Type", contentType)
	rec := httptest.NewRecorder()
	s.handleComposeSend(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if sender.calls != 1 {
		t.Fatalf("Send calls = %d, want 1", sender.calls)
	}

	raw := sender.msg.Data
	top, err := message.Read(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("message.Read: %v", err)
	}
	mediaType, params, err := mime.ParseMediaType(top.Header.Get("Content-Type"))
	if err != nil {
		t.Fatalf("parse top Content-Type %q: %v", top.Header.Get("Content-Type"), err)
	}
	if mediaType != "multipart/mixed" {
		t.Fatalf("top Content-Type = %q, want multipart/mixed", mediaType)
	}
	if params["boundary"] == "" {
		t.Fatalf("top Content-Type carries no boundary: %q", top.Header.Get("Content-Type"))
	}
	if got := strings.Count(string(raw), "--"+params["boundary"]); got != 4 {
		t.Errorf("boundary delimiters = %d, want 4 (three parts, open and close):\n%s", got, raw)
	}

	parts := decodeParts(t, top)
	if len(parts) != 3 {
		t.Fatalf("parts = %d, want 3 (body + two attachments):\n%s", len(parts), raw)
	}

	// Part 1: the inline body, plain first.
	if mt, _, err := mime.ParseMediaType(parts[0].contentType); err != nil || mt != "text/plain" {
		t.Errorf("body part Content-Type = %q (err %v), want text/plain", parts[0].contentType, err)
	}
	if !strings.Contains(parts[0].contentType, "charset=utf-8") {
		t.Errorf("body part Content-Type = %q, want charset=utf-8", parts[0].contentType)
	}
	if !strings.Contains(string(parts[0].body), "See attached.") {
		t.Errorf("body part = %q, want the submitted body", parts[0].body)
	}

	// Parts 2 and 3: the attachments, in submission order, base64-encoded.
	for i, want := range files {
		part := parts[i+1]
		mt, cparams, err := mime.ParseMediaType(part.contentType)
		if err != nil {
			t.Errorf("attachment %d Content-Type %q: %v", i, part.contentType, err)
		}
		if mt != want.contentType {
			t.Errorf("attachment %d Content-Type = %q, want %q", i, mt, want.contentType)
		}
		if _, ok := cparams["charset"]; ok {
			t.Errorf("attachment %d Content-Type carries charset: %q", i, part.contentType)
		}
		if part.encoding != "base64" {
			t.Errorf("attachment %d Content-Transfer-Encoding = %q, want base64", i, part.encoding)
		}
		// go-message decodes the transfer encoding for the part body, so this is
		// the recipient's bytes; the wire form is base64, checked below.
		decoded := part.body
		if !bytes.Equal(decoded, want.data) {
			t.Errorf("attachment %d decodes to %q, want %q", i, decoded, want.data)
		}
		if len(decoded) != len(want.data) {
			t.Errorf("attachment %d decoded size = %d, want %d", i, len(decoded), len(want.data))
		}

		disp, dparams, err := mime.ParseMediaType(part.disposition)
		if err != nil {
			t.Fatalf("attachment %d Content-Disposition %q: %v", i, part.disposition, err)
		}
		if disp != "attachment" {
			t.Errorf("attachment %d disposition = %q, want attachment", i, disp)
		}
		if got := dparams["filename"]; got != want.expectedFilename {
			t.Errorf("attachment %d filename = %q, want %q (raw %q)", i, got, want.expectedFilename, part.disposition)
		}
	}

	// The exotic filename must travel RFC 2231-encoded, not as raw UTF-8.
	var pdfDisposition string
	for _, p := range parts {
		if strings.Contains(p.contentType, "application/pdf") {
			pdfDisposition = p.disposition
		}
	}
	// Pinned defect (finding L2-F): a non-ASCII filename is not RFC 2231
	// encoded. It travels as a quoted encoded-word, which RFC 6266 forbids in a
	// parameter, so a recipient shows the encoded-word instead of the name.
	if !strings.Contains(pdfDisposition, `filename="=?utf-8?q?r=C3=A9sum=C3=A9_final.pdf?="`) {
		t.Errorf("non-ASCII filename encoding changed: %q", pdfDisposition)
	}
	if !strings.Contains(parts[1].disposition, `filename="notes with space.txt"`) {
		t.Errorf("space-bearing filename is not quoted: %q", parts[1].disposition)
	}

	// Both payloads travel base64-encoded on the wire, not as raw bytes.
	unwrapped := strings.ReplaceAll(strings.ReplaceAll(string(raw), "\r\n", ""), "\n", "")
	for i, want := range files {
		b64 := base64.StdEncoding.EncodeToString(want.data)
		if len(b64) > 40 {
			b64 = b64[:40]
		}
		if !strings.Contains(unwrapped, b64) {
			t.Errorf("attachment %d payload is not base64 on the wire (looking for %q)", i, b64)
		}
		if bytes.Contains(raw, want.data) {
			t.Errorf("attachment %d payload appears raw in the message", i)
		}
	}
}

// TestComposeDraftAttachmentMIME pins the same attachment shape on the draft
// save path, which shares readAttachments with the send path: the saved draft
// carries the body part first and both attachments in order, base64-encoded,
// with the same Content-Type and Content-Disposition headers. The streaming
// change must leave this identical to what the send path produces.
func TestComposeDraftAttachmentMIME(t *testing.T) {
	plain := []byte("plain attachment body\n")
	pdf := []byte("%PDF-1.4\n%âãÏÓ\n")
	files := []formFile{
		{filename: "notes with space.txt", expectedFilename: "notes with space.txt", contentType: "text/plain", data: plain},
		{filename: "report.pdf", expectedFilename: "report.pdf", contentType: "application/pdf", data: pdf},
	}
	saver := &fakeDraftSaver{}
	s := composeTestServer(t, saver)

	body, contentType := composeMultipartFiles(t, map[string]string{
		"csrf_token":  "csrf-1",
		"to":          "bob@example.com",
		"subject":     "Report",
		"body":        "See attached.",
		"body_format": "text",
	}, files)
	req := composeRequest(http.MethodPost, "/compose/draft", body)
	req.Header.Set("Content-Type", contentType)
	rec := httptest.NewRecorder()
	s.handleComposeDraft(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if saver.calls != 1 {
		t.Fatalf("SaveDraft calls = %d, want 1", saver.calls)
	}

	parts := decodeParts(t, mustReadMessage(t, saver.raw))
	if len(parts) != 3 {
		t.Fatalf("parts = %d, want 3 (body + two attachments)", len(parts))
	}
	for i, want := range files {
		part := parts[i+1]
		if !strings.Contains(part.contentType, want.contentType) {
			t.Errorf("attachment %d Content-Type = %q, want %q", i, part.contentType, want.contentType)
		}
		if part.encoding != "base64" {
			t.Errorf("attachment %d Content-Transfer-Encoding = %q, want base64", i, part.encoding)
		}
		if !bytes.Equal(part.body, want.data) {
			t.Errorf("attachment %d decodes to %q, want %q", i, part.body, want.data)
		}
		_, params, err := mime.ParseMediaType(part.disposition)
		if err != nil {
			t.Fatalf("attachment %d Content-Disposition %q: %v", i, part.disposition, err)
		}
		if params["filename"] != want.expectedFilename {
			t.Errorf("attachment %d filename = %q, want %q", i, params["filename"], want.expectedFilename)
		}
	}
}
