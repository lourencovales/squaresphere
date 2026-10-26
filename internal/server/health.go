package server

import (
	"context"
	"io"
	"net/http"
	"time"
)

// readinessTimeout bounds a readiness probe. A readiness check that can hang is
// worse than none: the endpoint would become an un-killable health check, and an
// orchestrator waiting on it would never restart the process.
const readinessTimeout = 2 * time.Second

// HealthProbe reports whether the storage backend is reachable. It is a seam so
// readiness can be exercised without a database; *storage.Backend satisfies it.
type HealthProbe interface {
	Ping(ctx context.Context) error
}

// WithHealthProbe supplies the readiness probe. A server built without one
// answers readiness from the process alone, consulting no dependency.
func WithHealthProbe(p HealthProbe) Option {
	return func(s *Server) { s.probe = p }
}

// handleHealthz is liveness: it answers 200 whenever the process is serving, and
// deliberately does not touch the database. A liveness probe that depends on a
// backing service turns that service's outage into a restart loop, which
// destroys in-flight work without fixing anything.
func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeHealth(w, http.StatusOK, "ok")
}

// handleReadyz is readiness: 200 only when the storage backend answers inside
// readinessTimeout, 503 otherwise, so a process that can render pages but cannot
// reach its store is reported as not ready rather than quietly serving errors.
func (s *Server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	if s.probe == nil {
		writeHealth(w, http.StatusOK, "ok")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), readinessTimeout)
	defer cancel()
	if err := s.probe.Ping(ctx); err != nil {
		// Log the reason, never return it: the endpoint is unauthenticated, and a
		// driver error can carry a DSN, a host name or a file path.
		s.logger.ErrorContext(r.Context(), "readiness probe failed",
			"request_id", RequestID(r.Context()), "error", err)
		writeHealth(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	writeHealth(w, http.StatusOK, "ok")
}

// writeHealth answers with a constant, non-identifying body. Both endpoints are
// unauthenticated — a probe cannot log in — so they must disclose nothing about
// the deployment beyond the status code: no version, no dependency names, no
// error detail.
func writeHealth(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body+"\n")
}
