package dav

import (
	"context"
	"net/http"

	gowebdav "github.com/emersion/go-webdav"
)

// The go-webdav client reports a non-2xx response as an unexported error type,
// so a 404 cannot be told from a 403 with errors.As: the status is readable only
// from the message text. StatusRecorder wraps the per-user HTTP client the DAV
// clients are built on, so the status of the response a call received is
// available next to the error it returned.

type statusKey struct{}

// Status is the HTTP status of the last response a recorded request received. A
// zero Code means no response arrived (a transport failure), which is never a
// not-found.
type Status struct{ Code int }

// WithStatus returns ctx carrying a Status that a StatusRecorder fills in, plus
// that Status.
func WithStatus(ctx context.Context) (context.Context, *Status) {
	status := &Status{}
	return context.WithValue(ctx, statusKey{}, status), status
}

// StatusRecorder is a WebDAV HTTP client that records the response status of
// each request into the Status carried on that request's context.
type StatusRecorder struct{ inner gowebdav.HTTPClient }

// NewStatusRecorder wraps inner so requests made with a WithStatus context
// record their status.
func NewStatusRecorder(inner gowebdav.HTTPClient) *StatusRecorder {
	return &StatusRecorder{inner: inner}
}

func (r *StatusRecorder) Do(req *http.Request) (*http.Response, error) {
	resp, err := r.inner.Do(req)
	if resp != nil {
		if status, ok := req.Context().Value(statusKey{}).(*Status); ok {
			status.Code = resp.StatusCode
		}
	}
	return resp, err
}

// Remover is the part of a WebDAV client that DeleteResource needs. Both the
// CardDAV and the CalDAV client satisfy it. The options carry conditional
// headers (go-webdav v0.8 RemoveAllOptions); nil is an unconditional delete.
type Remover interface {
	RemoveAll(ctx context.Context, name string, opts *gowebdav.RemoveAllOptions) error
}

// DeleteResource deletes name, and treats a 404 as success: the resource the
// caller asked to remove is already absent, which is the state they asked for,
// so deleting a row whose backing object vanished out of band settles instead
// of failing.
//
// Every other failure is returned unchanged. A 403, a 5xx or a transport error
// means the object may well still be there, so it must stay an error: only a
// not-found proves the caller's intent is already satisfied.
func DeleteResource(ctx context.Context, client Remover, name string) error {
	ctx, status := WithStatus(ctx)
	err := client.RemoveAll(ctx, name, nil)
	if err == nil {
		return nil
	}
	if status.Code == http.StatusNotFound {
		return nil
	}
	return err
}
