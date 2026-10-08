package mailparse

import "testing"

// TestSanitizeHeaderValue covers the CR/LF-injection guard: every CR and LF is
// removed, a run collapses to one space, and a clean value is untouched.
func TestSanitizeHeaderValue(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "clean value untouched", input: "Hello world", want: "Hello world"},
		{name: "encoded newline", input: "Hi\r\nInjected: evil", want: "Hi Injected: evil"},
		{name: "bare lf", input: "a\nb", want: "a b"},
		{name: "bare cr", input: "a\rb", want: "a b"},
		{name: "run collapses to one space", input: "a\r\n\r\nb", want: "a b"},
		{name: "leading newline", input: "\r\n leading", want: "  leading"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := sanitizeHeaderValue(tt.input)
			if got != tt.want {
				t.Errorf("sanitizeHeaderValue(%q) = %q, want %q", tt.input, got, tt.want)
			}
			if containsNewline(got) {
				t.Errorf("sanitizeHeaderValue(%q) = %q, still carries a newline", tt.input, got)
			}
		})
	}
}

func containsNewline(s string) bool {
	for _, r := range s {
		if r == '\r' || r == '\n' {
			return true
		}
	}
	return false
}

// TestParseMediaValue covers the lenient Content-Type/Content-Disposition
// splitter: an absent value is empty, a well-formed value keeps its parameters,
// and a malformed value falls back to the leading token with best-effort
// parameters.
func TestParseMediaValue(t *testing.T) {
	tests := []struct {
		name      string
		value     string
		wantType  string
		wantParam string // the boundary or charset to expect, "" for none
	}{
		{name: "absent", value: "", wantType: ""},
		{name: "plain", value: "text/plain", wantType: "text/plain"},
		{name: "charset", value: "text/plain; charset=utf-8", wantType: "text/plain", wantParam: "utf-8"},
		{name: "quoted boundary", value: `multipart/mixed; boundary="b-1"`, wantType: "multipart/mixed", wantParam: "b-1"},
		{name: "case folded", value: "TEXT/HTML", wantType: "text/html"},
		{
			name:     "malformed keeps leading token",
			value:    "multipart/mixed; boundary=b-1; charset",
			wantType: "multipart/mixed",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotType, params := parseMediaValue(tt.value)
			if gotType != tt.wantType {
				t.Errorf("parseMediaValue(%q) type = %q, want %q", tt.value, gotType, tt.wantType)
			}
			if tt.wantParam != "" && params[paramKey(tt.wantParam)] != tt.wantParam {
				t.Errorf("parseMediaValue(%q) params = %v, want a param %q", tt.value, params, tt.wantParam)
			}
		})
	}
}

// paramKey names the parameter that carries the value under test.
func paramKey(value string) string {
	if value == "utf-8" {
		return "charset"
	}
	return "boundary"
}
