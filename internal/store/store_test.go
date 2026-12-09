package store

import (
	"os"
	"testing"
)

// TestOpenWithConfigAppliesPoolLimits checks that the store forwards the
// configured connection limits to the pgx pool it builds. It names the account
// count so the derivation runs from that count and not from whatever the test
// database happens to hold.
func TestOpenWithConfigAppliesPoolLimits(t *testing.T) {
	dsn := devEnv("SQUARESPHERE_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("SQUARESPHERE_POSTGRES_DSN is not set; skipping Postgres-backed store tests")
	}
	st, err := OpenWithConfig(t.Context(), Config{DSN: dsn, NumAccounts: 4, MaxConns: 7, MinConns: 2})
	if err != nil {
		t.Fatalf("OpenWithConfig: %v", err)
	}
	t.Cleanup(st.Close)

	got := st.Pool().Config()
	if got.MaxConns != 7 {
		t.Errorf("MaxConns = %d, want 7", got.MaxConns)
	}
	if got.MinConns != 2 {
		t.Errorf("MinConns = %d, want 2", got.MinConns)
	}
}

// devEnv reads a dev-environment variable under its SQUARESPHERE_ name and
// falls back to the WEBMAIL_ spelling the outside-the-repo dev environment
// still carries (ADR-0034). The fallback ends at v2.1, when the dev
// environment itself is renamed; until then tests pass on either prefix.
func devEnv(name string) string {
	if v, ok := os.LookupEnv(name); ok {
		return v
	}
	const cur = "SQUARESPHERE_"
	if len(name) > len(cur) && name[:len(cur)] == cur {
		return os.Getenv("WEBMAIL_" + name[len(cur):])
	}
	return ""
}
