package server

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

// TestRequestOrigin pins the three spoofing boundaries of requestOrigin: only
// the http and https X-Forwarded-Proto values are honored (a javascript: or
// ftp: scheme falls back to the request's own, so it can never reach the CSP),
// the host always comes from r.Host, never X-Forwarded-Host, and the header is
// trusted only when the transport peer is a configured trusted proxy — the same
// rule X-Forwarded-For follows. A direct client sending X-Forwarded-Proto gets
// the request's own scheme, so it cannot spoof the frame's CSP origin.
func TestRequestOrigin(t *testing.T) {
	trustedPeers := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}

	cases := []struct {
		name    string
		proto   string
		fwdHost string
		tls     bool
		host    string
		trusted bool
		want    string
	}{
		{
			name: "plain http",
			host: "webmail.test",
			want: "http://webmail.test",
		},
		{
			name: "tls request",
			tls:  true,
			host: "webmail.test",
			want: "https://webmail.test",
		},
		{
			name:  "forwarded https ignored from an untrusted peer",
			proto: "https",
			host:  "webmail.test",
			want:  "http://webmail.test",
		},
		{
			name:  "forwarded http ignored from an untrusted peer",
			proto: "http",
			tls:   true,
			host:  "webmail.test",
			want:  "https://webmail.test",
		},
		{
			name:    "forwarded https honored from a trusted peer",
			proto:   "https",
			host:    "webmail.test",
			trusted: true,
			want:    "https://webmail.test",
		},
		{
			name:    "forwarded http honored from a trusted peer",
			proto:   "http",
			tls:     true,
			host:    "webmail.test",
			trusted: true,
			want:    "http://webmail.test",
		},
		{
			name:    "javascript scheme rejected",
			proto:   "javascript:",
			host:    "webmail.test",
			trusted: true,
			want:    "http://webmail.test",
		},
		{
			name:    "ftp scheme rejected",
			proto:   "ftp:",
			host:    "webmail.test",
			trusted: true,
			want:    "http://webmail.test",
		},
		{
			name:    "forwarded host ignored",
			fwdHost: "evil.test",
			host:    "webmail.test",
			trusted: true,
			want:    "http://webmail.test",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// A server with no configured proxies treats every peer as
			// untrusted; the trusted cases configure one and set the peer.
			var s Server
			if tc.trusted {
				s.auth.TrustedProxies = trustedPeers
			}
			r := httptest.NewRequest(http.MethodGet, "http://"+tc.host+"/mail/message", nil)
			r.Host = tc.host
			r.RemoteAddr = "198.51.100.9:5000"
			if tc.trusted {
				r.RemoteAddr = "10.0.0.5:5000"
			}
			if tc.proto != "" {
				r.Header.Set("X-Forwarded-Proto", tc.proto)
			}
			if tc.fwdHost != "" {
				r.Header.Set("X-Forwarded-Host", tc.fwdHost)
			}
			if tc.tls {
				r.TLS = &tls.ConnectionState{}
			}
			if got := s.requestOrigin(r); got != tc.want {
				t.Errorf("requestOrigin = %q, want %q", got, tc.want)
			}
		})
	}
}
