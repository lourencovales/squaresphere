package store

import (
	"context"
	"testing"
)

// TestIdentityRoundTrip proves an inserted identity is read back unchanged and
// an update replaces the row instead of inserting a second one.
func TestIdentityRoundTrip(t *testing.T) {
	st := testStore(t)
	ctx := t.Context()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	userID, err := st.EnsureUser(ctx, "identities-roundtrip@example.org")
	if err != nil {
		t.Fatalf("EnsureUser: %v", err)
	}

	created, err := st.SaveIdentity(ctx, Identity{
		UserID:      userID,
		DisplayName: "Alice Alias",
		Address:     "alias@example.org",
		ReplyTo:     "replies@example.org",
	})
	if err != nil {
		t.Fatalf("SaveIdentity insert: %v", err)
	}
	if created.ID == 0 {
		t.Fatal("SaveIdentity insert returned id 0")
	}

	list, err := st.ListIdentities(ctx, userID)
	if err != nil {
		t.Fatalf("ListIdentities: %v", err)
	}
	if len(list) != 1 || list[0] != created {
		t.Fatalf("list = %+v, want [%+v]", list, created)
	}

	list[0].DisplayName = "Alice Renamed"
	list[0].ReplyTo = ""
	updated, err := st.SaveIdentity(ctx, list[0])
	if err != nil {
		t.Fatalf("SaveIdentity update: %v", err)
	}
	if updated != list[0] {
		t.Errorf("updated = %+v, want %+v", updated, list[0])
	}
	list, err = st.ListIdentities(ctx, userID)
	if err != nil {
		t.Fatalf("ListIdentities after update: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("identity rows = %d, want 1 (update, not insert)", len(list))
	}
	if list[0].DisplayName != "Alice Renamed" || list[0].ReplyTo != "" {
		t.Errorf("updated row = %+v, want renamed with empty reply-to", list[0])
	}
}

// TestListIdentitiesScopedToUserAndOrder proves listings are per-user and keep
// insertion order.
func TestListIdentitiesScopedToUserAndOrder(t *testing.T) {
	st := testStore(t)
	ctx := t.Context()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	alice, err := st.EnsureUser(ctx, "identities-alice@example.org")
	if err != nil {
		t.Fatalf("EnsureUser alice: %v", err)
	}
	bob, err := st.EnsureUser(ctx, "identities-bob@example.org")
	if err != nil {
		t.Fatalf("EnsureUser bob: %v", err)
	}

	for _, addr := range []string{"one@example.org", "two@example.org"} {
		if _, err := st.SaveIdentity(ctx, Identity{UserID: alice, Address: addr}); err != nil {
			t.Fatalf("SaveIdentity %s: %v", addr, err)
		}
	}
	if _, err := st.SaveIdentity(ctx, Identity{UserID: bob, Address: "bob-alias@example.org"}); err != nil {
		t.Fatalf("SaveIdentity bob: %v", err)
	}

	got, err := st.ListIdentities(ctx, alice)
	if err != nil {
		t.Fatalf("ListIdentities alice: %v", err)
	}
	if len(got) != 2 || got[0].Address != "one@example.org" || got[1].Address != "two@example.org" {
		t.Fatalf("alice identities = %+v, want one then two", got)
	}
}

// TestSaveIdentityUpdateScopedToUser proves one user cannot rewrite another's
// identity by presenting its id.
func TestSaveIdentityUpdateScopedToUser(t *testing.T) {
	st := testStore(t)
	ctx := t.Context()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	alice, err := st.EnsureUser(ctx, "identities-owner@example.org")
	if err != nil {
		t.Fatalf("EnsureUser alice: %v", err)
	}
	bob, err := st.EnsureUser(ctx, "identities-thief@example.org")
	if err != nil {
		t.Fatalf("EnsureUser bob: %v", err)
	}

	owned, err := st.SaveIdentity(ctx, Identity{UserID: alice, Address: "owned@example.org"})
	if err != nil {
		t.Fatalf("SaveIdentity: %v", err)
	}

	if _, err := st.SaveIdentity(ctx, Identity{ID: owned.ID, UserID: bob, Address: "hijacked@example.org"}); err == nil {
		t.Fatal("cross-user update succeeded, want an error")
	}
	got, err := st.ListIdentities(ctx, alice)
	if err != nil {
		t.Fatalf("ListIdentities: %v", err)
	}
	if len(got) != 1 || got[0].Address != "owned@example.org" {
		t.Fatalf("alice identity changed: %+v", got)
	}
}

// TestDeleteIdentityScopedToUser proves delete removes only the owner's row and
// tolerates an already-absent one.
func TestDeleteIdentityScopedToUser(t *testing.T) {
	st := testStore(t)
	ctx := t.Context()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	alice, err := st.EnsureUser(ctx, "identities-delete@example.org")
	if err != nil {
		t.Fatalf("EnsureUser alice: %v", err)
	}
	bob, err := st.EnsureUser(ctx, "identities-other@example.org")
	if err != nil {
		t.Fatalf("EnsureUser bob: %v", err)
	}
	owned, err := st.SaveIdentity(ctx, Identity{UserID: alice, Address: "gone@example.org"})
	if err != nil {
		t.Fatalf("SaveIdentity: %v", err)
	}

	if err := st.DeleteIdentity(ctx, bob, owned.ID); err != nil {
		t.Fatalf("DeleteIdentity by non-owner: %v", err)
	}
	if got, _ := st.ListIdentities(ctx, alice); len(got) != 1 {
		t.Fatalf("non-owner delete removed the row: %+v", got)
	}
	if err := st.DeleteIdentity(ctx, alice, owned.ID); err != nil {
		t.Fatalf("DeleteIdentity by owner: %v", err)
	}
	if got, _ := st.ListIdentities(ctx, alice); len(got) != 0 {
		t.Fatalf("owner delete left rows: %+v", got)
	}
	// Deleting an already-absent row is a no-op, not an error.
	if err := st.DeleteIdentity(ctx, alice, owned.ID); err != nil {
		t.Fatalf("second DeleteIdentity: %v", err)
	}
}

// TestSaveIdentityRejectsDuplicateAddress proves the (user_id, address) unique
// key keeps one address per user.
func TestSaveIdentityRejectsDuplicateAddress(t *testing.T) {
	st := testStore(t)
	ctx := t.Context()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	userID, err := st.EnsureUser(ctx, "identities-dup@example.org")
	if err != nil {
		t.Fatalf("EnsureUser: %v", err)
	}
	if _, err := st.SaveIdentity(ctx, Identity{UserID: userID, Address: "dup@example.org"}); err != nil {
		t.Fatalf("SaveIdentity first: %v", err)
	}
	if _, err := st.SaveIdentity(ctx, Identity{UserID: userID, Address: "dup@example.org"}); err == nil {
		t.Fatal("duplicate address accepted, want a unique-violation error")
	}
}

// TestSaveIdentityRejectsUnknownUser proves the foreign key keeps identities
// attached to a real user.
func TestSaveIdentityRejectsUnknownUser(t *testing.T) {
	st := testStore(t)
	ctx := t.Context()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := st.SaveIdentity(context.Background(), Identity{UserID: 1 << 40, Address: "ghost@example.org"}); err == nil {
		t.Fatal("identity for an unknown user accepted, want a foreign-key error")
	}
}
