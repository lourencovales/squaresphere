package dav

import "testing"

func TestRedactedURL(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{"password redacted", "https://alice:s3cret@dav.example.com/radicale/", "https://alice:xxxxx@dav.example.com/radicale/"},
		{"no userinfo unchanged", "https://dav.example.com/radicale/", "https://dav.example.com/radicale/"},
		{"unparseable is empty", "://missing-scheme", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := RedactedURL(tt.raw); got != tt.want {
				t.Errorf("RedactedURL(%q) = %q, want %q", tt.raw, got, tt.want)
			}
		})
	}
}

func TestEndpointPath(t *testing.T) {
	tests := []struct {
		name     string
		endpoint string
		want     string
	}{
		{"collection path", "https://dav.example.com/radicale/alice/", "/radicale/alice/"},
		{"empty path falls back to root", "https://dav.example.com", "/"},
		{"unparseable falls back to root", "://missing-scheme", "/"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := EndpointPath(tt.endpoint); got != tt.want {
				t.Errorf("EndpointPath(%q) = %q, want %q", tt.endpoint, got, tt.want)
			}
		})
	}
}
