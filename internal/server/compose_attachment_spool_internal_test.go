package server

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/compose"
)

// TestReadAttachmentsSpoolsAndBoundsPeakBytes pins how an upload's payload is
// held: not in a []byte of the payload's size, but in a temp file the writer
// streams one chunk at a time. It fails against a reader that buffers the whole
// upload (the memory finding L2): the retained-bytes assertion below reports the
// attachment's full size instead of zero.
func TestReadAttachmentsSpoolsAndBoundsPeakBytes(t *testing.T) {
	const size = 8 << 20
	payload := bytes.Repeat([]byte("0123456789abcdef"), size/16)
	s := sendTestServer(t, &fakeSender{}, WithComposeLimits(size+1<<20, 2))

	body, contentType := composeMultipartFiles(t, map[string]string{
		"csrf_token": "csrf-1",
		"to":         "bob@example.com",
		"subject":    "Big",
		"body":       "See attached.",
	}, []formFile{{
		filename:         "big.bin",
		expectedFilename: "big.bin",
		contentType:      "application/octet-stream",
		data:             payload,
	}})
	req := composeRequest(http.MethodPost, "/compose/draft", body)
	req.Header.Set("Content-Type", contentType)
	if err := req.ParseMultipartForm(size); err != nil {
		t.Fatalf("ParseMultipartForm: %v", err)
	}

	attachments, cleanup, err := s.readAttachments(req)
	if err != nil {
		t.Fatalf("readAttachments: %v", err)
	}
	if len(attachments) != 1 {
		t.Fatalf("attachments = %d, want 1", len(attachments))
	}
	att := attachments[0]

	// The bytes held in memory per request: one chunk, not the whole upload.
	var retained int
	for _, a := range attachments {
		retained += len(a.Data)
	}
	if retained > compose.AttachmentChunk {
		t.Fatalf("attachment bytes retained in memory = %d, want <= %d (one chunk)", retained, compose.AttachmentChunk)
	}
	if bytes.Contains(att.Data, payload[:64]) {
		t.Fatalf("the upload's payload is held in a slice of the attachment's size")
	}
	if att.Len() != size {
		t.Fatalf("attachment length = %d, want %d", att.Len(), size)
	}

	// The payload is on disk, whole, and reads back a chunk at a time.
	open, err := att.Open()
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	peak, total := measureReads(t, open, compose.AttachmentChunk)
	if err := open.Close(); err != nil {
		t.Fatalf("close attachment: %v", err)
	}
	if total != size {
		t.Errorf("streamed bytes = %d, want %d", total, size)
	}
	if peak > compose.AttachmentChunk {
		t.Errorf("peak in-flight bytes = %d, want <= %d", peak, compose.AttachmentChunk)
	}

	// The cleanup removes the spool file: no temp file outlives the message.
	path := spoolPath(t, att)
	cleanup()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("spool file %q survived cleanup (err %v)", path, err)
	}
}

// measureReads drains r through a buffer of bufSize, reporting the most bytes
// one read returned and the total.
func measureReads(t *testing.T, r io.Reader, bufSize int) (peak int, total int64) {
	t.Helper()
	buf := make([]byte, bufSize)
	for {
		n, err := r.Read(buf)
		peak = max(peak, n)
		total += int64(n)
		if err == io.EOF {
			return peak, total
		}
		if err != nil {
			t.Fatalf("read attachment: %v", err)
		}
	}
}

// spoolPath reports the temp file an attachment streams from, so a test can
// check that cleanup removed it.
func spoolPath(t *testing.T, att compose.Attachment) string {
	t.Helper()
	open, err := att.Open()
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	f, ok := open.(*os.File)
	if !ok {
		t.Fatalf("attachment opens a %T, want a *os.File", open)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	return f.Name()
}
