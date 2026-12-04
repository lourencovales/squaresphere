package store

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// TestLogPoolStatsEmitsOnlyAtDebug proves the pool-health sample reaches the
// handler when debug is configured and is dropped at the info default. The
// second half is the finding: a probe written to make an exhausted pool
// observable is itself invisible unless the level is selectable, so the test
// pins both directions.
//
// The pool is built from a DSN that never connects (pgxpool dials lazily), so
// this runs without a database and still exercises the real Stat snapshot.
func TestLogPoolStatsEmitsOnlyAtDebug(t *testing.T) {
	cfg, err := pgxpool.ParseConfig("postgres://webmail:webmail@127.0.0.1:1/webmail?sslmode=disable&connect_timeout=1")
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}
	cfg.MaxConns = 1
	cfg.MinConns = 0
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatalf("NewWithConfig: %v", err)
	}
	defer pool.Close()
	s := New(pool)

	for _, tc := range []struct {
		name    string
		level   slog.Level
		emitted bool
	}{
		{name: "debug selects the sample", level: slog.LevelDebug, emitted: true},
		{name: "info default drops it", level: slog.LevelInfo, emitted: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			prev := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: tc.level})))
			t.Cleanup(func() { slog.SetDefault(prev) })

			s.LogPoolStats(t.Context())

			out := buf.String()
			if !tc.emitted {
				if out != "" {
					t.Fatalf("LogPoolStats logged at %v, want nothing:\n%s", tc.level, out)
				}
				return
			}
			for _, want := range []string{"store: postgres pool health", "acquired=", "empty_acquires="} {
				if !strings.Contains(out, want) {
					t.Errorf("debug record does not mention %q:\n%s", want, out)
				}
			}
		})
	}
}
