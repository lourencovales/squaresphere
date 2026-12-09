package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strconv"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// Middleware wraps an HTTP handler with a single cross-cutting behaviour.
type Middleware func(http.Handler) http.Handler

// Chain applies middleware so the first entry is the outermost wrapper, i.e.
// the first to see a request and the last to see a response.
func Chain(h http.Handler, middleware ...Middleware) http.Handler {
	for i := len(middleware) - 1; i >= 0; i-- {
		h = middleware[i](h)
	}
	return h
}

// responseWriter records the status code and whether the header was sent, so
// logging and panic recovery can act on the outcome.
type responseWriter struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (w *responseWriter) WriteHeader(status int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *responseWriter) Write(b []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the underlying writer for flush,
// hijack, and deadline control through the wrapper.
func (w *responseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Flush forwards to the wrapped writer when it supports flushing. Streaming
// handlers (SSE) behind Logging and Recover need the flush to land on the
// connection, not vanish into this wrapper.
func (w *responseWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// setWriteDeadline arms this response's write deadline at now + budget, through
// http.ResponseController and the wrapper's Unwrap, so it lands on the net/http
// connection and overrides the server-level WriteTimeout for this one response.
// That override is what lets a path that legitimately takes long — a long poll
// waiting its full timeout, a part streaming to a slow link — be bounded by its
// own number instead of by the listener's. An error means the writer carries no
// deadline (a ResponseRecorder in a test, or a wrapper without Unwrap), in which
// case the caller is served anyway and the server-level backstop applies.
func setWriteDeadline(w http.ResponseWriter, budget time.Duration) error {
	return http.NewResponseController(w).SetWriteDeadline(time.Now().Add(budget))
}

// requestIDKey is the context key under which Logging stores the request id.
type requestIDKey struct{}

// RequestID returns the request id Logging attached to ctx, or "" when none is
// present (e.g. the context of a handler invoked outside the chain).
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// newRequestID returns a random 128-bit hex id.
func newRequestID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand failing is effectively impossible; fall back to a
		// timestamp so the chain never breaks.
		return time.Now().UTC().Format("20060102150405.000000000")
	}
	return hex.EncodeToString(b[:])
}

// errorView is the generic error fragment's data. Message overrides the
// fragment's default copy; an empty Message keeps the generic wording.
type errorView struct {
	Message string
}

// sessionExpiredError is the message shown when a request fails its CSRF check.
// It names no cause, so it cannot help a forger, and matches the login form's
// expired-session wording.
const sessionExpiredError = "Your session expired. Please try again."

// renderError writes the generic error fragment with status. htmx 4 swaps every
// response except 204/304, so an htmx request that hits an error would otherwise
// swap a plain-text http.Error body into its target and corrupt the pane. The
// error fragment is the floor for failures with no section-specific fragment.
//
// Callers must invoke renderError before writing any header or body: on a
// template-render failure the plain-text fallback calls http.Error, which
// appends to whatever the response already holds. The fallback is safe because
// web.RenderStatus renders the whole template into memory and only then writes
// headers, so a render error leaves the response untouched. Every current
// caller satisfies this, as each renders before its first write.
func (s *Server) renderError(w http.ResponseWriter, r *http.Request, status int, msg string) {
	if err := s.render.RenderStatus(w, r, status, "error", errorView{Message: msg}); err != nil {
		s.logger.ErrorContext(r.Context(), "render error fragment",
			"request_id", RequestID(r.Context()), "status", status, "error", err)
		http.Error(w, http.StatusText(status), status)
	}
}

// Recover catches panics from downstream handlers and turns them into a 500.
// It is htmx-aware: htmx requests get a fragment, other requests the full
// error page. A panic before any header is written renders the error page; a
// panic after the header is sent is only logged, since the response cannot be
// changed.
func Recover(logger *slog.Logger, renderer *web.Renderer) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rw := &responseWriter{ResponseWriter: w}
			defer func() {
				rec := recover()
				if rec == nil {
					return
				}
				if rec == http.ErrAbortHandler {
					// A deliberate abort; let net/http handle it.
					panic(rec)
				}
				logger.ErrorContext(r.Context(), "recovered panic",
					"request_id", RequestID(r.Context()),
					"method", r.Method,
					"path", r.URL.Path,
					"panic", rec,
					"stack", string(debug.Stack()),
				)
				if rw.wroteHeader {
					return
				}
				if err := renderer.RenderStatus(rw, r, http.StatusInternalServerError, "error", errorView{}); err != nil {
					logger.ErrorContext(r.Context(), "render error page",
						"request_id", RequestID(r.Context()), "error", err)
					http.Error(rw, "internal server error", http.StatusInternalServerError)
				}
			}()
			next.ServeHTTP(rw, r)
		})
	}
}

// Logging assigns each request a random id, exposes it via X-Request-Id and the
// request context, and logs the request once it completes.
func Logging(logger *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := newRequestID()
			r = r.WithContext(context.WithValue(r.Context(), requestIDKey{}, id))
			w.Header().Set("X-Request-Id", id)

			rw := &responseWriter{ResponseWriter: w}
			start := time.Now()
			next.ServeHTTP(rw, r)

			status := rw.status
			if status == 0 {
				status = http.StatusOK
			}
			logger.InfoContext(r.Context(), "http request",
				"request_id", id,
				"method", r.Method,
				"path", r.URL.Path,
				"status", status,
				"duration", time.Since(start),
				"remote_addr", r.RemoteAddr,
			)
		})
	}
}

// csp is the app-global Content-Security-Policy for the outer document. The
// sandboxed message iframe has its own stricter policy; per ADR-0005 the two
// scopes stay distinct.
//
// form-action, base-uri and object-src do not inherit from default-src, so each
// is named explicitly: without form-action a sanitizer bypass could repoint a
// form and post what the reader typed off-origin, and without base-uri an
// injected <base href> would retarget every relative URL on the page. The app
// loads no plugin content, so object-src is 'none' rather than left to the
// fallback.
//
// htmx's script-evaluating forms (`hx-on:`, `js:` expressions, `hx-vals='js:…'`)
// are blocked by design: script-src 'self' carries no 'unsafe-eval', so no
// markup can reach eval. Use server-rendered data attributes and the ordinary
// event listeners in static/ instead.
const csp = "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; worker-src 'self'; manifest-src 'self'; form-action 'self'; base-uri 'none'; object-src 'none'; frame-ancestors 'none'"

// hstsMaxAge is the Strict-Transport-Security max-age, one year. The header is
// sent on every response; browsers apply it only over TLS, and a
// TLS-terminating reverse proxy still delivers it over TLS to the browser.
const hstsMaxAge = 31536000

// permissionsPolicy disables browser features the app never uses, so a
// compromised frame cannot reach them.
const permissionsPolicy = "camera=(), microphone=(), geolocation=(), payment=(), usb=()"

// SecurityHeaders sets the baseline security response headers on every
// response. X-Frame-Options is DENY: no app page may be framed, and the
// sandboxed message frame is an srcdoc document that is not affected by the
// parent response's frame policy.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", permissionsPolicy)
		h.Set("Strict-Transport-Security", "max-age="+strconv.Itoa(hstsMaxAge)+"; includeSubDomains")
		next.ServeHTTP(w, r)
	})
}

// BodyLimit caps every request body at limit bytes. Handlers that read past the
// cap observe an *http.MaxBytesError from their read, so a hostile client
// cannot stream an unbounded body at any route.
func BodyLimit(limit int64) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, limit)
			}
			next.ServeHTTP(w, r)
		})
	}
}
