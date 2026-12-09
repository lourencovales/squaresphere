package main

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// unitPath is the unit file the release ships, relative to this package.
const unitPath = "../../systemd/squaresphere.service"

// unitDirective returns the value of the last assignment of key in the unit's
// [Service] section, and whether the key is present at all.
func unitDirective(t *testing.T, body, key string) (string, bool) {
	t.Helper()

	inService := false
	value, found := "", false
	for line := range strings.SplitSeq(body, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "["):
			inService = line == "[Service]"
		case !inService || line == "" || strings.HasPrefix(line, "#"):
		default:
			k, v, ok := strings.Cut(line, "=")
			if ok && k == key {
				value, found = v, true
			}
		}
	}
	return value, found
}

// TestSystemdUnitAllowsTheSQLiteDeployment covers the documented single-instance
// install: storage.driver = "sqlite" with sqlite.path under /var/lib/squaresphere.
// ProtectSystem=strict mounts the whole filesystem read-only, so without a
// writable path for that directory the server cannot create the database or its
// WAL sidecars and the documented deployment cannot start at all.
func TestSystemdUnitAllowsTheSQLiteDeployment(t *testing.T) {
	t.Parallel()

	body := readFile(t, unitPath)

	if got, _ := unitDirective(t, body, "ProtectSystem"); got != "strict" {
		t.Fatalf("ProtectSystem = %q, want strict; update this test if the hardening model changes", got)
	}
	if got, _ := unitDirective(t, body, "StateDirectory"); got != "" && got != "squaresphere" {
		t.Errorf("StateDirectory = %q, want squaresphere (the documented sqlite.path is /var/lib/squaresphere)", got)
	} else if got == "" {
		writable, ok := unitDirective(t, body, "ReadWritePaths")
		if !ok || !slices.Contains(strings.Fields(writable), "/var/lib/squaresphere") {
			t.Errorf("neither StateDirectory=squaresphere nor ReadWritePaths=/var/lib/squaresphere is set, so "+
				"ProtectSystem=strict makes the documented sqlite.path read-only (StateDirectory=%q, "+
				"ReadWritePaths=%q)", got, writable)
		}
	}
	if got, ok := unitDirective(t, body, "StateDirectoryMode"); ok && got != "0700" {
		t.Errorf("StateDirectoryMode = %q, want 0700: the daemon copies sqlite.Path into a state "+
			"directory every other user can enter", got)
	}
}

// TestSystemdUnitRestrictsFileModes covers the vault on disk. The sessions table
// holds the AES-GCM-encrypted password vault, and SQLite writes its -wal/-shm
// sidecars next to the database; without a umask the process creates them 0644,
// which publishes vault pages to every local user.
func TestSystemdUnitRestrictsFileModes(t *testing.T) {
	t.Parallel()

	body := readFile(t, unitPath)

	umask, ok := unitDirective(t, body, "UMask")
	if !ok {
		t.Fatal("no UMask= directive: the SQLite -wal/-shm sidecars carrying the vault would be " +
			"created 0644 by the default 0022 umask")
	}
	// The umask is an octal mode mask; 0077 is the documented value and anything
	// stricter only removes permissions the service does not use.
	if umask != "0077" && umask != "077" && umask != "0077 " {
		t.Errorf("UMask = %q, want 0077", umask)
	}
}

// readFile reads a file relative to the package directory.
func readFile(t *testing.T, path string) string {
	t.Helper()

	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}
