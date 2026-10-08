package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestResponseWriterUnwrapReachesFlusher proves http.ResponseController can
// reach the wrapped writer's Flusher through the logging wrapper, which is the
// whole reason Unwrap exists (flush, hijack, and deadline control all need the
// underlying writer, not the wrapper).
func TestResponseWriterUnwrapReachesFlusher(t *testing.T) {
	rec := httptest.NewRecorder()
	w := &responseWriter{ResponseWriter: rec}

	rc := http.NewResponseController(w)
	if err := rc.Flush(); err != nil {
		t.Fatalf("Flush through responseWriter: %v", err)
	}
	if !rec.Flushed {
		t.Fatal("underlying recorder was not flushed through the wrapper")
	}
	if got := w.Unwrap(); got != http.ResponseWriter(rec) {
		t.Fatalf("Unwrap() = %v, want the wrapped writer", got)
	}
}
