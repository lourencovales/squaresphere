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
	dsn := os.Getenv("WEBMAIL_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("WEBMAIL_POSTGRES_DSN is not set; skipping Postgres-backed store tests")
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
