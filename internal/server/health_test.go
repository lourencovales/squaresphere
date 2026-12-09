package server_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/server"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// probeFunc adapts a function to server.HealthProbe.
type probeFunc func(context.Context) error

func (f probeFunc) Ping(ctx context.Context) error { return f(ctx) }

func newHealthHandler(t *testing.T, probe server.HealthProbe) http.Handler {
	t.Helper()
	ren, err := web.New(squaresphere.Templates())
	if err != nil {
		t.Fatalf("parse embedded templates: %v", err)
	}
	return server.New(discardLogger(), ren, squaresphere.Static(), server.WithHealthProbe(probe)).Handler()
}

func getHealth(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

// TestHealthzDoesNotConsultStorage proves liveness is about the process, not the
// database: a probe that depends on a backing service turns that service's
// outage into a restart loop, destroying in-flight work without fixing anything.
func TestHealthzDoesNotConsultStorage(t *testing.T) {
	h := newHealthHandler(t, probeFunc(func(context.Context) error {
		t.Error("liveness consulted the storage backend; it must not")
		return errors.New("database is down")
	}))

	rec := getHealth(t, h, "/healthz")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Body.String(); got != "ok\n" {
		t.Errorf("body = %q, want %q", got, "ok\n")
	}
}

func TestReadyzReportsReadyWhenStorageAnswers(t *testing.T) {
	h := newHealthHandler(t, probeFunc(func(context.Context) error { return nil }))

	rec := getHealth(t, h, "/readyz")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Body.String(); got != "ok\n" {
		t.Errorf("body = %q, want %q", got, "ok\n")
	}
}

// TestReadyzReportsUnavailableAndLeaksNothing is the endpoint's security
// property: it is unauthenticated, so a driver error — which can carry a DSN
// with a password, a host, or a file path — must be logged, never returned.
func TestReadyzReportsUnavailableAndLeaksNothing(t *testing.T) {
	// Shaped like a real driver error, but not a credential: this test asserts
	// that the value never reaches the response body.
	const leaked = "postgres://webmail:not-a-real-password@db.internal:5432/webmail"
	h := newHealthHandler(t, probeFunc(func(context.Context) error {
		return errors.New(leaked)
	}))

	rec := getHealth(t, h, "/readyz")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}
	if got := rec.Body.String(); got != "unavailable\n" {
		t.Errorf("body = %q, want %q", got, "unavailable\n")
	}
	if strings.Contains(rec.Body.String(), "not-a-real-password") {
		t.Errorf("the readiness body leaked the driver error:\n%s", rec.Body.String())
	}
}

// TestReadyzIsBoundedByADeadline proves the probe cannot hang the endpoint: a
// readiness check with no bound is worse than none, because an orchestrator
// waiting on it never restarts the process.
func TestReadyzIsBoundedByADeadline(t *testing.T) {
	var hadDeadline bool
	h := newHealthHandler(t, probeFunc(func(ctx context.Context) error {
		_, hadDeadline = ctx.Deadline()
		<-ctx.Done() // block until the endpoint's own deadline fires
		return ctx.Err()
	}))

	start := time.Now()
	rec := getHealth(t, h, "/readyz")
	elapsed := time.Since(start)

	if !hadDeadline {
		t.Error("the readiness probe was given no deadline")
	}
	if elapsed > 5*time.Second {
		t.Errorf("readiness took %v; the deadline is not bounding the probe", elapsed)
	}
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}
}

// TestHealthEndpointsNeedNoSession proves a probe can reach them before any
// login: anything that redirected to /login would be useless to an orchestrator.
func TestHealthEndpointsNeedNoSession(t *testing.T) {
	h := newHealthHandler(t, nil)
	for _, path := range []string{"/healthz", "/readyz"} {
		rec := getHealth(t, h, path)
		if rec.Code != http.StatusOK {
			t.Errorf("%s with no session = %d, want 200", path, rec.Code)
		}
		if loc := rec.Header().Get("Location"); loc != "" {
			t.Errorf("%s redirected to %q; health checks cannot log in", path, loc)
		}
	}
}

// TestReadyzWithoutAProbeReportsReady covers the degenerate wiring: a server with
// no storage probe answers from the process alone rather than failing closed.
func TestReadyzWithoutAProbeReportsReady(t *testing.T) {
	rec := getHealth(t, newHandler(t), "/readyz")
	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rec.Code)
	}
}
