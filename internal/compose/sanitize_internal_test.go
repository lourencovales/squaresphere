package compose

import "testing"

func TestSanitizeHeaderValue(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"clean", "Report Q1", "Report Q1"},
		{"crlf injection", "Hi\r\nX-Injected: 1", "HiX-Injected: 1"},
		{"bare lf", "Hi\nX-Injected: 1", "HiX-Injected: 1"},
		{"bare cr", "Hi\rX-Injected: 1", "HiX-Injected: 1"},
		{"nul", "a\x00b", "ab"},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sanitizeHeaderValue(tt.in); got != tt.want {
				t.Errorf("sanitizeHeaderValue(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}
