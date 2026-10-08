package server

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestRequestOrigin pins the two spoofing boundaries of requestOrigin: only the
// http and https X-Forwarded-Proto values are honored (a javascript: or ftp:
// scheme falls back to the request's own, so it can never reach the CSP), and
// the host always comes from r.Host, never X-Forwarded-Host.
func TestRequestOrigin(t *testing.T) {
	cases := []struct {
		name    string
		proto   string
		fwdHost string
		tls     bool
		host    string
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
			name:  "forwarded https honored",
			proto: "https",
			host:  "webmail.test",
			want:  "https://webmail.test",
		},
		{
			name:  "forwarded http honored",
			proto: "http",
			tls:   true,
			host:  "webmail.test",
			want:  "http://webmail.test",
		},
		{
			name:  "javascript scheme rejected",
			proto: "javascript:",
			host:  "webmail.test",
			want:  "http://webmail.test",
		},
		{
			name:  "ftp scheme rejected",
			proto: "ftp:",
			host:  "webmail.test",
			want:  "http://webmail.test",
		},
		{
			name:    "forwarded host ignored",
			fwdHost: "evil.test",
			host:    "webmail.test",
			want:    "http://webmail.test",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "http://"+tc.host+"/mail/message", nil)
			r.Host = tc.host
			if tc.proto != "" {
				r.Header.Set("X-Forwarded-Proto", tc.proto)
			}
			if tc.fwdHost != "" {
				r.Header.Set("X-Forwarded-Host", tc.fwdHost)
			}
			if tc.tls {
				r.TLS = &tls.ConnectionState{}
			}
			if got := requestOrigin(r); got != tc.want {
				t.Errorf("requestOrigin = %q, want %q", got, tc.want)
			}
		})
	}
}
