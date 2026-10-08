package server

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
)

// TestPartHandlerReportsDecodeError proves the part handler surfaces a damaged
// part (review-13): the lenient decoder's recovered bytes are still served, but
// the decode error reaches the log instead of dead-ending in the adapter.
func TestPartHandlerReportsDecodeError(t *testing.T) {
	parts := &fakePartSource{data: &PartData{
		ContentType: "image/png",
		Bytes:       []byte("recovered"),
		DecodeError: errors.New("invalid base64"),
	}}
	ren, err := web.New(webmail.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	var logbuf bytes.Buffer
	s := New(slog.New(slog.NewTextHandler(&logbuf, nil)), ren, nil, WithPartSource(parts))

	rec := httptest.NewRecorder()
	s.handleMailPart(rec, authedRequest(t, http.MethodGet,
		"/mail/message/part?folder=INBOX&uid=7&section=2", "", remoteUser("")))

	if rec.Code != http.StatusOK {
		t.Fatalf("handleMailPart status = %d, want 200", rec.Code)
	}
	if got := rec.Body.String(); got != "recovered" {
		t.Errorf("body = %q, want the recovered bytes", got)
	}
	logged := logbuf.String()
	if !strings.Contains(logged, "did not decode cleanly") || !strings.Contains(logged, "invalid base64") {
		t.Errorf("damaged part not reported in the log:\n%s", logged)
	}
}
