package server

import (
	"net/http"
	"testing"
	"time"
)

// TestRequireAuthSkipsTheTouchWhenRecentlySeen is ticket 10's reproduction.
// requireAuth touched the session on every authenticated request, so an idle
// open tab wrote sessions.last_seen on every 25-second long-poll re-arm. The
// touch is skipped when the session was last seen inside a minute: the idle
// window is hours long, so deferring the write by a minute cannot change when a
// session expires.
func TestRequireAuthSkipsTheTouchWhenRecentlySeen(t *testing.T) {
	tests := []struct {
		name     string
		lastSeen time.Time
		want     int
	}{
		{
			name:     "two requests inside the interval touch once",
			lastSeen: time.Now(),
			want:     1,
		},
		{
			name:     "two requests across the interval touch twice",
			lastSeen: time.Now().Add(-2 * time.Minute),
			want:     2,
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
