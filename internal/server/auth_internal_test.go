package server

import (
	"net/http"
	"testing"
	"time"
)

// TestRequireAuthSkipsTheTouchWhenRecentlySeen is ticket 10's reproduction.
// requireAuth touched the session on every authenticated request, so an idle
// open tab wrote sessions.last_seen on every 25-second long-poll re-arm. The
// touch is skipped when the session was last seen inside sessionTouchInterval:
// the idle window is hours long, so deferring the write by a minute cannot
// change when a session expires.
func TestRequireAuthSkipsTheTouchWhenRecentlySeen(t *testing.T) {
	tests := []struct {
		name     string
		lastSeen time.Time
		want     int
	}{
		{
			// A session created a moment ago has nothing to update: the idle
			// window measures hours, so two requests inside the interval write
			// nothing at all.
			name:     "a session seen now is not touched",
			lastSeen: time.Now(),
			want:     0,
		},
		{
			// The first request refreshes it; the second lands inside the
			// interval the first wrote and is skipped.
			name:     "a stale session is touched once, then left alone",
			lastSeen: time.Now().Add(-2 * sessionTouchInterval),
			want:     1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newLoginFixture(t, func(c *AuthConfig) { c.IdleTTL = 12 * time.Hour })
			f.seedSession(t, "sid-seen", time.Now().Add(24*time.Hour), tt.lastSeen)

			for range 2 {
				if rec := f.getMail(t, "sid-seen"); rec.Code != http.StatusOK {
					t.Fatalf("status = %d, want 200", rec.Code)
				}
			}
			if got := f.sessions.touchCount(); got != tt.want {
				t.Errorf("touch count = %d, want %d", got, tt.want)
			}
		})
	}
}
