package server

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// TestPartHandlerRefusesInlineSVG proves the inline cid-image endpoint never
// serves image/svg+xml inline: an SVG is a scriptable document, so it is
// demoted to an octet-stream attachment (like text/html) instead of rendering
// on Squaresphere's own origin. Every other image/* type stays inline, and the
// declared media type is matched case-insensitively, ignoring surrounding
// whitespace and any parameters.
func TestPartHandlerRefusesInlineSVG(t *testing.T) {
	svgTypes := []string{
		"image/svg+xml",
		"image/SVG+XML",
		"image/svg+xml; charset=utf-8",
		" image/svg+xml ",
	}
	for _, declared := range svgTypes {
		t.Run(declared, func(t *testing.T) {
			parts := &fakePartSource{data: &PartData{ContentType: declared, Bytes: []byte("<svg onload='alert(1)'/>")}}
			s := remoteServer(t, &fakeMessageSource{}, parts)

			rec := httptest.NewRecorder()
			s.handleMailPart(rec, authedRequest(t, http.MethodGet,
				"/mail/message/part?folder=INBOX&uid=7&section=2", "", remoteUser("")))

			if rec.Code != http.StatusOK {
				t.Fatalf("handleMailPart status = %d, want 200", rec.Code)
			}
			if got := rec.Header().Get("Content-Type"); got != "application/octet-stream" {
				t.Errorf("Content-Type = %q, want application/octet-stream", got)
			}
			if got := rec.Header().Get("Content-Disposition"); !strings.HasPrefix(got, "attachment;") {
				t.Errorf("Content-Disposition = %q, want an attachment", got)
			}
		})
	}
}

// TestPartHandlerKeepsOtherImagesInline proves the SVG exclusion does not
// demote the other image types: a png still renders inline with its own type
// and no attachment disposition.
func TestPartHandlerKeepsOtherImagesInline(t *testing.T) {
	parts := &fakePartSource{data: &PartData{ContentType: "image/png", Bytes: []byte("PNGDATA")}}
	s := remoteServer(t, &fakeMessageSource{}, parts)

	rec := httptest.NewRecorder()
	s.handleMailPart(rec, authedRequest(t, http.MethodGet,
		"/mail/message/part?folder=INBOX&uid=7&section=2", "", remoteUser("")))

	if rec.Code != http.StatusOK {
		t.Fatalf("handleMailPart status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "image/png" {
		t.Errorf("Content-Type = %q, want image/png", got)
	}
	if got := rec.Header().Get("Content-Disposition"); got != "" {
		t.Errorf("Content-Disposition = %q, want none for an inline image", got)
	}
}

// TestPartHandlerReportsDecodeError proves the part handler surfaces a damaged
// part (review-13): the lenient decoder's recovered bytes are still served, but
// the decode error reaches the log instead of dead-ending in the adapter.
func TestPartHandlerReportsDecodeError(t *testing.T) {
	parts := &fakePartSource{data: &PartData{
		ContentType: "image/png",
		Bytes:       []byte("recovered"),
		DecodeError: errors.New("invalid base64"),
	}}
	ren, err := web.New(squaresphere.Templates())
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
