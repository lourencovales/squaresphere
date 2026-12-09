package server

import (
	"bytes"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/auth"
)

// TestLoginStoreOutageDoesNotRefuseAFirstAttempt proves a store error alone does
// not refuse a sign-in: the first attempt of a window is counted in the
// in-process fallback and reaches the mail server, so a store blip does not turn
// into a site-wide login outage.
func TestLoginStoreOutageDoesNotRefuseAFirstAttempt(t *testing.T) {
	f := newLoginFixture(t)
	f.failures.errPrefix = "login:"

	if code := f.postFrom(t, "192.0.2.1:1234", "alice@example.org", "s3cret"); code != http.StatusSeeOther {
		t.Fatalf("first attempt during a store outage = %d, want 303", code)
	}
	if got := f.auth.callCount(); got != 1 {
		t.Errorf("authenticator was called %d times, want 1", got)
	}
}

// TestLoginFallbackRefusesAfterThresholdDuringStoreOutage proves the lockout
// survives a store outage: with the durable counter failing on every write, the
// keyed threshold is still reached after the same number of failures, and the
// attempt past it is refused without an authentication round trip — the
// guarantee this path used to drop entirely.
func TestLoginFallbackRefusesAfterThresholdDuringStoreOutage(t *testing.T) {
	f := newLoginFixture(t, func(c *AuthConfig) { c.LockoutThreshold = 3 })
	f.failures.errPrefix = "login:"
	f.auth.err = auth.ErrInvalidCredentials

	for i := range 3 {
		if code := f.postFrom(t, "192.0.2.1:1234", "alice@example.org", "wrong"); code != http.StatusUnauthorized {
			t.Fatalf("failure %d during the outage = %d, want 401", i+1, code)
		}
	}
	callsBefore := f.auth.callCount()
	if code := f.postFrom(t, "192.0.2.1:1234", "alice@example.org", "wrong"); code != http.StatusTooManyRequests {
		t.Fatalf("attempt past the fallback threshold = %d, want 429", code)
	}
	if got := f.auth.callCount(); got != callsBefore {
		t.Errorf("authenticator was called %d extra times while refused, want 0", got-callsBefore)
	}

	// The fallback is keyed the same way as the store: another address is
	// untouched by this client's failures.
	if code := f.postFrom(t, "198.51.100.7:4321", "alice@example.org", "wrong"); code != http.StatusUnauthorized {
		t.Errorf("an unrelated address = %d, want 401: the fallback leaked across addresses", code)
	}
}

// TestLoginFallbackCarriesThePreviousWindow proves the fallback runs the same
// two-window arithmetic as the primary path: a burst straddling a fixed-window
// boundary still cannot spend the threshold twice, and a correct password after
// the fallback threshold is refused with the same advertised wait, because it is
// the same reserveAttempt/lockoutWait code counting in a different place.
func TestLoginFallbackCarriesThePreviousWindow(t *testing.T) {
	const window = time.Hour
	start := time.Date(2025, time.January, 2, 3, 40, 0, 0, time.UTC)
	f, setNow := lockoutClockFixture(t, start, func(c *AuthConfig) {
		c.LockoutThreshold = 3
		c.RateWindow = window
	})
	f.failures.errPrefix = "login:"
	f.auth.err = auth.ErrInvalidCredentials

	// Two failures late in this window.
	for i := range 2 {
		if rec := lockoutPost(t, f, "wrong"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("failure %d status = %d, want 401", i+1, rec.Code)
		}
	}

	// One failure in the next window brings the carried count to the threshold.
	setNow(start.Add(30 * time.Minute))
	if rec := lockoutPost(t, f, "wrong"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("first attempt in the next window = %d, want 401 (3 is the threshold, not above it)", rec.Code)
	}

	// The correct password is refused: the count it would carry is over the
	// threshold, exactly as it would be with the store answering.
	f.auth.err = nil
	callsBefore := f.auth.callCount()
	rec := lockoutPost(t, f, "right-password")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("correct password after the fallback threshold = %d, want 429", rec.Code)
	}
	if got := f.auth.callCount(); got != callsBefore {
		t.Errorf("authenticator was called %d extra times while refused, want 0", got-callsBefore)
	}
	// 50 minutes remain in the window, and the current count (2) stays under the
	// threshold, so the wait is that remainder and no more.
	if got, want := rec.Header().Get("Retry-After"), "3000"; got != want {
		t.Errorf("Retry-After = %q, want %q", got, want)
	}

	// Two windows after the fallback's failures, the correct password is accepted.
	setNow(start.Add(150 * time.Minute))
	if rec := lockoutPost(t, f, "right-password"); rec.Code != http.StatusSeeOther {
		t.Errorf("correct password after the fallback's windows = %d, want 303", rec.Code)
	}
}

// TestLoginFallbackCountsDiscardedWhenStoreRecovers proves the fallback's counts
// are dropped rather than promoted: a client that reached the fallback threshold
// during an outage is not then locked out by the store once it answers again, and
// the store's own counter is left untouched by the outage's failures.
func TestLoginFallbackCountsDiscardedWhenStoreRecovers(t *testing.T) {
	f := newLoginFixture(t, func(c *AuthConfig) { c.LockoutThreshold = 2 })
	f.failures.errPrefix = "login:"
	f.auth.err = auth.ErrInvalidCredentials

	for i := range 2 {
		if code := f.postFrom(t, "192.0.2.1:1234", "alice@example.org", "wrong"); code != http.StatusUnauthorized {
			t.Fatalf("failure %d during the outage = %d, want 401", i+1, code)
		}
	}
	if code := f.postFrom(t, "192.0.2.1:1234", "alice@example.org", "wrong"); code != http.StatusTooManyRequests {
		t.Fatalf("attempt past the fallback threshold = %d, want 429", code)
	}

	// The store answers again. The correct password is accepted: the fallback's
	// counts are discarded, not written into the store.
	f.failures.errPrefix = ""
	f.auth.err = nil
	if code := f.postFrom(t, "192.0.2.1:1234", "alice@example.org", "s3cret"); code != http.StatusSeeOther {
		t.Fatalf("correct password after the store recovered = %d, want 303 (fallback counts must not be promoted)", code)
	}
	window := time.Now().Truncate(f.srv.rateWindow())
	if got := f.failures.countFor("login:ip:192.0.2.1|user:alice@example.org", window); got != 0 {
		t.Errorf("store keyed count after recovery = %d, want 0: the fallback's failures were promoted", got)
	}
	if got := f.failures.countFor("login:coarse:ip:192.0.2.1", window); got != 0 {
		t.Errorf("store coarse count after recovery = %d, want 0: the fallback's failures were promoted", got)
	}
}

// TestLoginFallbackLogsOneLinePerTransition proves the fallback is announced once
// when it takes over and once when the store comes back, not once per request:
// the repo's log policy reserves warn for a degraded path and gives it one line
// per decision.
func TestLoginFallbackLogsOneLinePerTransition(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	f := newLoginFixtureOpts(t, logger, func(c *AuthConfig) { c.LockoutThreshold = 5 })
	f.failures.errPrefix = "login:"
	f.auth.err = auth.ErrInvalidCredentials

	for range 4 {
		f.postFrom(t, "192.0.2.1:1234", "alice@example.org", "wrong")
	}
	if got := strings.Count(logs.String(), "rate-limit store unavailable, using in-process fallback"); got != 1 {
		t.Errorf("fallback warn lines after 4 attempts = %d, want 1\n%s", got, logs.String())
	}

	f.failures.errPrefix = ""
	f.auth.err = nil
	if code := f.postFrom(t, "192.0.2.1:1234", "alice@example.org", "s3cret"); code != http.StatusSeeOther {
		t.Fatalf("correct password after recovery = %d, want 303", code)
	}
	if got := strings.Count(logs.String(), "rate-limit store recovered"); got != 1 {
		t.Errorf("recovery lines = %d, want 1\n%s", got, logs.String())
	}
}
