package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
)

func TestWantsVersion(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		args []string
		want bool
	}{
		{"no args", nil, false},
		{"long flag", []string{"-version"}, true},
		{"double dash", []string{"--version"}, true},
		{"flag not first", []string{"-config", "x", "-version"}, false},
		{"unrelated flag", []string{"-config", "webmail.toml"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := wantsVersion(tc.args); got != tc.want {
				t.Errorf("wantsVersion(%q) = %v, want %v", tc.args, got, tc.want)
			}
		})
	}
}

func TestVersionDefault(t *testing.T) {
	t.Parallel()
	if version == "" {
		t.Fatal("version must have a non-empty default so ldflags injection replaces a real value")
	}
}

// TestLogSchemaTooNewNamesBothVersions covers the server's side of the rollback
// case: opening a SQLite backend migrates it, so an older binary meets a newer
// schema as a storage.Open error. It must be logged as a refusal with both
// versions as fields, not as a generic open failure.
func TestLogSchemaTooNewNamesBothVersions(t *testing.T) {
	var out bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&out, nil))
	err := fmt.Errorf("migrate sqlite database %q: %w", "/var/lib/squaresphere/squaresphere.sqlite3",
		store.ErrSchemaTooNew{DBVersion: 12, BuildVersion: 9})

	if !logSchemaTooNew(logger, err) {
		t.Fatal("logSchemaTooNew on a schema-too-new error = false, want true")
	}
	var record map[string]any
	if err := json.Unmarshal(out.Bytes(), &record); err != nil {
		t.Fatalf("decode log line %q: %v", out.String(), err)
	}
	if record["level"] != "ERROR" {
		t.Errorf("level = %v, want ERROR", record["level"])
	}
	if record["db_version"] != float64(12) || record["build_version"] != float64(9) {
		t.Errorf("db_version/build_version = %v/%v, want 12/9",
			record["db_version"], record["build_version"])
	}
	errText, _ := record["error"].(string)
	if !strings.Contains(errText, "restore the pre-migration backup") {
		t.Errorf("error = %q, want the rollback remedy in it", errText)
	}
}

// TestLogSchemaTooNewLeavesOtherErrorsAlone keeps the branch narrow: a database
// that simply cannot be opened is still reported as such, by the caller.
func TestLogSchemaTooNewLeavesOtherErrorsAlone(t *testing.T) {
	var out bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&out, nil))
	if logSchemaTooNew(logger, errors.New("connection refused")) {
		t.Error("logSchemaTooNew on an ordinary error = true, want false")
	}
	if out.Len() != 0 {
		t.Errorf("logged %q for an ordinary error, want nothing", out.String())
	}
}
