package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/config"
	"git.assilvestrar.club/lourenco/squaresphere/internal/session"
)

// rowsStore is a RotationStore that fails the test if anything is written: the
// dry run must not touch a single row.
type rowsStore []session.RotationRow

func (r rowsStore) RotationRows(context.Context) ([]session.RotationRow, error) { return r, nil }

func (rowsStore) RewritePassword(context.Context, string, []byte, string) error {
	return errors.New("the dry run must not write")
}

func testSession(t *testing.T, keyID string, fill byte) config.Session {
	t.Helper()
	return config.Session{
		KeyID:         keyID,
		EncryptionKey: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{fill}, 32)),
	}
}

func keyring(t *testing.T, cfg config.Session) *session.Vault {
	t.Helper()
	v, err := session.NewVault(cfg)
	if err != nil {
		t.Fatalf("NewVault: %v", err)
	}
	return v
}

// TestReportPlanReportsAndWritesNothing proves the dry run is a read: it prints
// the plan, exits 0 when every row is openable, and writes nothing.
func TestReportPlanReportsAndWritesNothing(t *testing.T) {
	oldCfg := testSession(t, "old", 1)
	old := keyring(t, oldCfg)
	ct, keyID, err := old.Encrypt("pw", strconv.FormatInt(1, 10))
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	store := rowsStore{{ID: "s1", UserID: 1, EncryptedPassword: ct, KeyID: keyID}}

	// The keyring holds the old key as a retired (decrypt-only) key, so the row
	// is readable and the rotation can proceed.
	newCfg := testSession(t, "new", 2)
	newCfg.RetiredKeys = []config.RetiredKey{{KeyID: oldCfg.KeyID, EncryptionKey: oldCfg.EncryptionKey}}

	var out bytes.Buffer
	code := reportPlan(t.Context(), store, keyring(t, newCfg), slog.New(slog.NewTextHandler(&out, nil)))

	if code != 0 {
		t.Errorf("exit code = %d, want 0; output:\n%s", code, out.String())
	}
	for _, want := range []string{"to_rotate=1", "rows=1", "unreadable=0", "dry_run=true", "key_id=old"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output does not mention %q:\n%s", want, out.String())
		}
	}
}

// TestReportPlanFailsWhenRowsAreUnreadable proves the dry run catches what would
// break a real rotation: a keyring missing the key a row was sealed under.
func TestReportPlanFailsWhenRowsAreUnreadable(t *testing.T) {
	old := keyring(t, testSession(t, "old", 1))
	ct, keyID, err := old.Encrypt("pw", strconv.FormatInt(1, 10))
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	store := rowsStore{{ID: "s1", UserID: 1, EncryptedPassword: ct, KeyID: keyID}}

	// The keyring holds only the new key: it cannot open the old row.
	var out bytes.Buffer
	code := reportPlan(t.Context(), store, keyring(t, testSession(t, "new", 2)),
		slog.New(slog.NewTextHandler(&out, nil)))

	if code == 0 {
		t.Errorf("exit code = 0, want non-zero when a row is unreadable; output:\n%s", out.String())
	}
	for _, want := range []string{"unreadable=1", "cannot open these rows"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output does not mention %q:\n%s", want, out.String())
		}
	}
}
