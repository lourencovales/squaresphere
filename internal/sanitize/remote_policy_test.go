package sanitize

import "testing"

// TestParseRemotePolicy pins the mapping from a stored preference to the
// render policy, including the safe default: any value the app does not
// recognize (empty, unknown, or odd casing/whitespace) blocks remote images
// until the user chooses, it never silently allows them.
func TestParseRemotePolicy(t *testing.T) {
	tests := map[string]RemotePolicy{
		"allow":          RemoteAllow,
		"Allow":          RemoteAllow,
		"  ALLOW  ":      RemoteAllow,
		"never":          RemoteNever,
		"NEVER":          RemoteNever,
		"never\r\n":      RemoteNever,
		"ask":            RemoteAsk,
		"ASK":            RemoteAsk,
		"":               RemoteAsk,
		"   ":            RemoteAsk,
		"bogus":          RemoteAsk,
		"allowlist":      RemoteAsk,
		"never-allow-me": RemoteAsk,
	}
	for in, want := range tests {
		if got := ParseRemotePolicy(in); got != want {
			t.Errorf("ParseRemotePolicy(%q) = %q, want %q", in, got, want)
		}
	}
}
