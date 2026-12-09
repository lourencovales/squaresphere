package compose_test

import (
	"bytes"
	"errors"
	"io"
	"net/mail"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/compose"
)

// errReader fails after n bytes, standing in for a spool file that disappears
// or a disk that fails mid-send.
type errReader struct {
	remaining int
}

func (r *errReader) Read(p []byte) (int, error) {
	if r.remaining <= 0 {
		return 0, errors.New("read failed mid-stream")
	}
	n := min(len(p), r.remaining)
	for i := range n {
		p[i] = 'x'
	}
	r.remaining -= n
	return n, nil
}

// TestWriteStreamsAttachmentAndAbortsOnReadError proves an attachment supplied
// through Open is streamed into the part, and that a read failure part-way
// through makes Write fail: the caller must not transmit a truncated part as a
// successful send.
func TestWriteStreamsAttachmentAndAbortsOnReadError(t *testing.T) {
	content := strings.Repeat("attachment bytes ", 1000)
	msg := &compose.Message{
		From:        []*mail.Address{{Address: "alice@example.org"}},
		To:          []*mail.Address{{Address: "bob@example.com"}},
		Subject:     "Report",
		Text:        "See attached.",
		Date:        time.Date(2025, 3, 4, 5, 6, 7, 0, time.UTC),
		Attachments: []compose.Attachment{streamedAttachment(t, "notes.txt", "text/plain", content)},
	}

	var buf bytes.Buffer
	if err := compose.Write(&buf, msg); err != nil {
		t.Fatalf("compose.Write: %v", err)
	}
	if !strings.Contains(buf.String(), "attachment; filename=notes.txt") {
		t.Errorf("attachment part header missing:\n%s", buf.String())
	}
	if !strings.Contains(buf.String(), "Content-Transfer-Encoding: base64") {
		t.Errorf("attachment is not base64 encoded:\n%s", buf.String())
	}

	failing := &compose.Message{
		From:    []*mail.Address{{Address: "alice@example.org"}},
		To:      []*mail.Address{{Address: "bob@example.com"}},
		Subject: "Report",
		Text:    "See attached.",
		Attachments: []compose.Attachment{{
			Filename: "notes.txt",
			Open: func() (io.ReadCloser, error) {
				return io.NopCloser(&errReader{remaining: 10}), nil
			},
			Size: 1000,
		}},
	}
	var out bytes.Buffer
	if err := compose.Write(&out, failing); err == nil {
		t.Fatalf("compose.Write with a failing attachment reader returned nil; a truncated message would be sent")
	}
}

// TestWriteCallsCleanupOnSuccessAndFailure proves a message's Cleanup runs on
// both outcomes, so a spool file is removed whether or not the message is
// written.
func TestWriteCallsCleanupOnSuccessAndFailure(t *testing.T) {
	for _, tc := range []struct {
		name    string
		att     compose.Attachment
		wantErr bool
	}{
		{name: "success", att: streamedAttachment(t, "notes.txt", "text/plain", "hi")},
		{name: "failure", att: compose.Attachment{
			Filename: "notes.txt",
			Open: func() (io.ReadCloser, error) {
				return nil, errors.New("open failed")
			},
		}, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			msg := &compose.Message{
				From:        []*mail.Address{{Address: "alice@example.org"}},
				To:          []*mail.Address{{Address: "bob@example.com"}},
				Subject:     "Report",
				Text:        "See attached.",
				Attachments: []compose.Attachment{tc.att},
				Cleanup:     func() { calls++ },
			}
			err := compose.Write(&bytes.Buffer{}, msg)
			if tc.wantErr && err == nil {
				t.Fatalf("compose.Write = nil, want an error")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("compose.Write: %v", err)
			}
			if calls != 1 {
				t.Fatalf("Cleanup calls = %d, want 1", calls)
			}
		})
	}
}

// streamedAttachment builds an attachment whose content is supplied through
// Open rather than held in Data.
func streamedAttachment(t *testing.T, filename, contentType, content string) compose.Attachment {
	t.Helper()
	return compose.Attachment{
		Filename:    filename,
		ContentType: contentType,
		Size:        int64(len(content)),
		Open: func() (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader(content)), nil
		},
	}
}
