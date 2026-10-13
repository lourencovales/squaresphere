package session

import (
	"slices"
	"testing"
)

// TestPlanRotationCountsWithoutWriting proves the dry run reports the shape of
// the vault and writes nothing at all.
func TestPlanRotationCountsWithoutWriting(t *testing.T) {
	oldCfg := testSessionConfig(t, "old")
	old, err := NewVault(oldCfg)
	if err != nil {
		t.Fatalf("NewVault(old): %v", err)
	}
	store := sealRows(t, old, map[string]string{"a": "pw-a", "b": "pw-b"})

	newCfg := testSessionConfig(t, "new")
	active, err := NewVault(newCfg)
	if err != nil {
		t.Fatalf("NewVault(new): %v", err)
	}
	// One row already sits under the active key, so only the others would move.
	ct, keyID, err := active.Encrypt("pw-c", testUserBinding(3))
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	store.rows = append(store.rows, RotationRow{ID: "c", UserID: 3, EncryptedPassword: ct, KeyID: keyID})

	plan, err := PlanRotation(t.Context(), store, keyringFor(t, newCfg, oldCfg))
	if err != nil {
		t.Fatalf("PlanRotation: %v", err)
	}

	if plan.Rows != 3 {
		t.Errorf("Rows = %d, want 3", plan.Rows)
	}
	if got := plan.PerKey["old"]; got != 2 {
		t.Errorf("PerKey[old] = %d, want 2", got)
	}
	if got := plan.PerKey["new"]; got != 1 {
		t.Errorf("PerKey[new] = %d, want 1", got)
	}
	if got := plan.Planned(); got != 2 {
		t.Errorf("Planned = %d, want 2 (everything not already under the active key)", got)
	}
	if want := []string{"new", "old"}; !slices.Equal(plan.KeyIDs(), want) {
		t.Errorf("KeyIDs = %v, want %v sorted", plan.KeyIDs(), want)
	}
	if len(plan.Unreadable) != 0 {
		t.Errorf("Unreadable = %v, want none", plan.Unreadable)
	}
	if store.updates != 0 {
		t.Errorf("the dry run wrote %d rows; it must write none", store.updates)
	}
}

// TestPlanRotationFlagsUnreadableRows proves the dry run surfaces exactly the
// rows a real rotation would stop on. A rotation stops at the first row the
// keyring cannot open, so an operator needs to know before starting, not
// half-way through.
func TestPlanRotationFlagsUnreadableRows(t *testing.T) {
	oldCfg := testSessionConfig(t, "old")
	old, err := NewVault(oldCfg)
	if err != nil {
		t.Fatalf("NewVault(old): %v", err)
	}
	store := sealRows(t, old, map[string]string{"a": "pw-a", "b": "pw-b"})

	// The keyring holds only the active key, so the old rows cannot be opened.
	plan, err := PlanRotation(t.Context(), store, keyringFor(t, testSessionConfig(t, "new")))
	if err != nil {
		t.Fatalf("PlanRotation: %v", err)
	}
	if want := []string{"a", "b"}; !slices.Equal(plan.Unreadable, want) {
		t.Errorf("Unreadable = %v, want %v", plan.Unreadable, want)
	}
	if store.updates != 0 {
		t.Errorf("the dry run wrote %d rows; it must write none", store.updates)
	}
}

// TestPlanRotationCountsVersion1RowUnderActiveKeyAsPlanned pins the v2
// migration in the dry run: a version-1 row under the active key is re-sealed
// as version 2 by a real rotation, so it must count as planned rather than be
// subtracted as "already under the active key".
func TestPlanRotationCountsVersion1RowUnderActiveKeyAsPlanned(t *testing.T) {
	activeCfg := testSessionConfig(t, "new")
	active, err := NewVault(activeCfg)
	if err != nil {
		t.Fatalf("NewVault(active): %v", err)
	}
	store := &fakeRotationStore{rows: []RotationRow{
		{ID: "v1", UserID: 1, EncryptedPassword: sealVersion1(t, active, "pw"), KeyID: "new"},
	}}

	plan, err := PlanRotation(t.Context(), store, keyringFor(t, activeCfg))
	if err != nil {
		t.Fatalf("PlanRotation: %v", err)
	}
	if got := plan.Planned(); got != 1 {
		t.Errorf("Planned = %d, want 1 (a version-1 row under the active key still needs re-sealing)", got)
	}
	if len(plan.Unreadable) != 0 {
		t.Errorf("Unreadable = %v, want none", plan.Unreadable)
	}
	if store.updates != 0 {
		t.Errorf("the dry run wrote %d rows; it must write none", store.updates)
	}
}

// TestPlanRotationOnAnEmptyVault covers the degenerate case an operator hits
// before any session exists.
func TestPlanRotationOnAnEmptyVault(t *testing.T) {
	keyring := keyringFor(t, testSessionConfig(t, "new"))
	plan, err := PlanRotation(t.Context(), &fakeRotationStore{}, keyring)
	if err != nil {
		t.Fatalf("PlanRotation: %v", err)
	}
	if plan.Rows != 0 || plan.Planned() != 0 || len(plan.KeyIDs()) != 0 {
		t.Errorf("empty vault plan = %+v, want all zero", plan)
	}
}
