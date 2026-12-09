package sqlite

import (
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"modernc.org/sqlite"
)

// swapOFDLocking replaces the driver's OFD-lock switch for one test and restores
// it afterwards. Tests in this package do not run in parallel, so a package
// level hook is safe.
func swapOFDLocking(t *testing.T, fn func(bool) (bool, error)) {
	t.Helper()
	if fn == nil {
		fn = sqlite.OFDLocking
	}
	prev := ofdLocking
	ofdLocking = fn
	t.Cleanup(func() { ofdLocking = prev })
}

// swapOpenDB replaces database/sql's Open for one test and restores it.
func swapOpenDB(t *testing.T, fn func(string, string) (*sql.DB, error)) {
	t.Helper()
	if fn == nil {
		fn = sql.Open
	}
	prev := openDB
	openDB = fn
	t.Cleanup(func() { openDB = prev })
}

// unsetEnv removes key for one test and restores it, so a developer or CI
// environment that set the OFD escape hatch cannot change what a test observes.
// (t.Setenv cannot unset.)
func unsetEnv(t *testing.T, key string) {
	t.Helper()
	value, ok := os.LookupEnv(key)
	if !ok {
		return
	}
	if err := os.Unsetenv(key); err != nil {
		t.Fatalf("unset %s: %v", key, err)
	}
	t.Cleanup(func() {
		if err := os.Setenv(key, value); err != nil {
			t.Errorf("restore %s: %v", key, err)
		}
	})
}

// envWithout returns env with every entry for key removed.
func envWithout(env []string, key string) []string {
	kept := make([]string, 0, len(env))
	for _, kv := range env {
		if strings.HasPrefix(kv, key+"=") {
			continue
		}
		kept = append(kept, kv)
	}
	return kept
}

// TestOpenEnablesOFDLockingBeforeConnecting pins the ordering: the switch is
// process-wide and one-shot, so Open must flip it before the driver opens (and
// locks) the database file.
func TestOpenEnablesOFDLockingBeforeConnecting(t *testing.T) {
	unsetEnv(t, envOFDLocking)

	opened := false
	called := false
	swapOpenDB(t, func(driver, dsn string) (*sql.DB, error) {
		opened = true
		return sql.Open(driver, dsn)
	})
	swapOFDLocking(t, func(on bool) (bool, error) {
		if !on {
			t.Errorf("OFDLocking called with on=false, want true")
		}
		if opened {
			t.Error("OFD locking enabled after the first connection was opened")
		}
		called = true
		return false, nil
	})

	db, err := Open(t.Context(), filepath.Join(t.TempDir(), "squaresphere.sqlite3"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	if !called {
		t.Error("Open did not enable OFD locking")
	}
}

// TestOpenToleratesUnavailableOFDLocking pins that a platform or filesystem
// without OFD locks does not fail startup: the driver falls back to POSIX locks.
func TestOpenToleratesUnavailableOFDLocking(t *testing.T) {
	unsetEnv(t, envOFDLocking)
	swapOFDLocking(t, func(bool) (bool, error) {
		return false, sqlite.ErrOFDLockingUnavailable
	})

	db, err := Open(t.Context(), filepath.Join(t.TempDir(), "squaresphere.sqlite3"))
	if err != nil {
		t.Fatalf("Open with OFD locking unavailable: %v", err)
	}
	defer db.Close()
}

// TestOpenToleratesLateOFDLocking pins that a caller which already opened a
// database file does not crash the process when Open tries to enable the switch.
func TestOpenToleratesLateOFDLocking(t *testing.T) {
	unsetEnv(t, envOFDLocking)
	swapOFDLocking(t, func(bool) (bool, error) {
		return false, sqlite.ErrOFDLockingTooLate
	})

	db, err := Open(t.Context(), filepath.Join(t.TempDir(), "squaresphere.sqlite3"))
	if err != nil {
		t.Fatalf("Open after OFD locking became too late: %v", err)
	}
	defer db.Close()
}

// TestOpenHonoursExplicitOFDLockingEnv pins the escape hatch: when an operator
// has set MODERNC_SQLITE_OFD_LOCK, the driver already decided at initialization
// and Open must not override it, so =0 really does switch OFD locks off.
func TestOpenHonoursExplicitOFDLockingEnv(t *testing.T) {
	t.Setenv(envOFDLocking, "0")
	called := false
	swapOFDLocking(t, func(bool) (bool, error) {
		called = true
		return false, nil
	})

	db, err := Open(t.Context(), filepath.Join(t.TempDir(), "squaresphere.sqlite3"))
	if err != nil {
		t.Fatalf("Open with an explicit OFD setting: %v", err)
	}
	defer db.Close()
	if called {
		t.Error("Open overrode an explicit MODERNC_SQLITE_OFD_LOCK setting")
	}
}

const ofdChildEnv = "SQUARESPHERE_TEST_OFD_CHILD"

// TestOpenEnablesOFDLockingInFreshProcess proves, against the real driver, that
// Open beats the process's first lock attempt to the switch: it re-execs the
// test binary so no earlier test in this process has already fixed the mode.
// If Open did not enable OFD locking first, the driver fixes POSIX locks on the
// first lock attempt and a later enable returns ErrOFDLockingTooLate.
func TestOpenEnablesOFDLockingInFreshProcess(t *testing.T) {
	if os.Getenv(ofdChildEnv) != "" {
		t.Skip("only runs as the re-exec'd child")
	}
	unsetEnv(t, envOFDLocking)
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestOFDLockingChildProcess$")
	cmd.Env = append(envWithout(os.Environ(), envOFDLocking), ofdChildEnv+"=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("child process: %v\n%s", err, out)
	}
}

// TestOFDLockingChildProcess is not a test of its own: it is the child process
// TestOpenEnablesOFDLockingInFreshProcess re-execs. It skips in a normal run.
func TestOFDLockingChildProcess(t *testing.T) {
	if os.Getenv(ofdChildEnv) == "" {
		t.Skip("only runs as the re-exec'd child of TestOpenEnablesOFDLockingInFreshProcess")
	}
	unsetEnv(t, envOFDLocking)
	path := filepath.Join(t.TempDir(), "squaresphere.sqlite3")
	db, err := Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	// ErrOFDLockingUnavailable is a tolerated outcome (non-Linux, or a
	// filesystem that rejects OFD locks); ErrOFDLockingTooLate is not — it means
	// Open let the first connection fix the mode before enabling the switch.
	if _, err := sqlite.OFDLocking(true); errors.Is(err, sqlite.ErrOFDLockingTooLate) {
		t.Fatalf("Open fixed the lock mode before enabling OFD locking: %v", err)
	}
}
