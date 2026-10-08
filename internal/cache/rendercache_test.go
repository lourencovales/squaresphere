package cache

import (
	"testing"
)

// TestRenderRepositoryRoundTrip proves a render stored for one message is read
// back with the same body and blocked flag.
func TestRenderRepositoryRoundTrip(t *testing.T) {
	pool := testPool(t)
	userID := createUser(t, pool, "render-roundtrip")
	if _, err := pool.Exec(t.Context(),
		`INSERT INTO mailbox_index (user_id, mailbox, uidvalidity, uidnext, exists_count)
		 VALUES ($1, 'INBOX', 11, 2, 1)`, userID); err != nil {
		t.Fatalf("insert mailbox index: %v", err)
	}
	repo := NewRenderRepository(pool)
	key := RenderKey{UserID: userID, Mailbox: "INBOX", UID: 1, SanitizeVersion: 3, ImagesAllowed: false}
	want := RenderEntry{Body: "<p>sanitized</p>", Blocked: true}

	if _, ok, err := repo.Get(t.Context(), key); err != nil {
		t.Fatalf("Get before Put: %v", err)
	} else if ok {
		t.Fatal("Get on an empty cache reported a hit")
	}
	if err := repo.Put(t.Context(), key, want); err != nil {
		t.Fatalf("Put: %v", err)
	}
	got, ok, err := repo.Get(t.Context(), key)
	if err != nil {
		t.Fatalf("Get after Put: %v", err)
	}
	if !ok {
		t.Fatal("Get after Put missed")
	}
	if got != want {
		t.Errorf("Get = %+v, want %+v", got, want)
	}
}

// TestRenderRepositoryVersionInvalidation proves a sanitize_version bump is a
// miss: the row written by the old policy is never served, and a write under
// the new version replaces it as the live entry.
func TestRenderRepositoryVersionInvalidation(t *testing.T) {
	pool := testPool(t)
	userID := createUser(t, pool, "render-version")
	if _, err := pool.Exec(t.Context(),
		`INSERT INTO mailbox_index (user_id, mailbox, uidvalidity, uidnext, exists_count)
		 VALUES ($1, 'INBOX', 7, 2, 1)`, userID); err != nil {
		t.Fatalf("insert mailbox index: %v", err)
	}
	repo := NewRenderRepository(pool)

	old := RenderKey{UserID: userID, Mailbox: "INBOX", UID: 1, SanitizeVersion: 1}
	if err := repo.Put(t.Context(), old, RenderEntry{Body: "<p>old policy</p>"}); err != nil {
		t.Fatalf("Put old version: %v", err)
	}
	if _, ok, err := repo.Get(t.Context(), old); err != nil || !ok {
		t.Fatalf("Get old version = (ok %v, err %v), want a hit", ok, err)
	}

	// The same message under a bumped version must miss, proving the stale row
	// is not served.
	bumped := old
	bumped.SanitizeVersion = 2
	if _, ok, err := repo.Get(t.Context(), bumped); err != nil {
		t.Fatalf("Get bumped version: %v", err)
	} else if ok {
		t.Fatal("a sanitize_version bump served a stale row")
	}

	// Writing under the new version makes it the live entry.
	if err := repo.Put(t.Context(), bumped, RenderEntry{Body: "<p>new policy</p>"}); err != nil {
		t.Fatalf("Put bumped version: %v", err)
	}
	got, ok, err := repo.Get(t.Context(), bumped)
	if err != nil || !ok {
		t.Fatalf("Get bumped version after Put = (ok %v, err %v), want a hit", ok, err)
	}
	if got.Body != "<p>new policy</p>" {
		t.Errorf("bumped body = %q, want %q", got.Body, "<p>new policy</p>")
	}
}

// TestRenderRepositoryKeysByUserUIDAndImages proves the key scopes to the user,
// the UID, and the remote-image decision, so a render for one never serves
// another.
func TestRenderRepositoryKeysByUserUIDAndImages(t *testing.T) {
	pool := testPool(t)
	userA := createUser(t, pool, "render-key-a")
	userB := createUser(t, pool, "render-key-b")
	for _, u := range []struct {
		id   int64
		name string
	}{{userA, "render-key-a"}, {userB, "render-key-b"}} {
		if _, err := pool.Exec(t.Context(),
			`INSERT INTO mailbox_index (user_id, mailbox, uidvalidity, uidnext, exists_count)
			 VALUES ($1, 'INBOX', 5, 3, 2)`, u.id); err != nil {
			t.Fatalf("insert mailbox index for %s: %v", u.name, err)
		}
	}
	repo := NewRenderRepository(pool)

	base := RenderKey{UserID: userA, Mailbox: "INBOX", UID: 1, SanitizeVersion: 1}
	if err := repo.Put(t.Context(), base, RenderEntry{Body: "<p>a/uid1/blocked</p>"}); err != nil {
		t.Fatalf("Put: %v", err)
	}

	// A different user must miss.
	otherUser := base
	otherUser.UserID = userB
	if _, ok, err := repo.Get(t.Context(), otherUser); err != nil {
		t.Fatalf("Get other user: %v", err)
	} else if ok {
		t.Error("render for user A was served for user B")
	}
	// A different UID must miss.
	otherUID := base
	otherUID.UID = 2
	if _, ok, err := repo.Get(t.Context(), otherUID); err != nil {
		t.Fatalf("Get other UID: %v", err)
	} else if ok {
		t.Error("render for UID 1 was served for UID 2")
	}
	// images_allowed is a distinct slot: the blocked body is not served with
	// images allowed.
	allowed := base
	allowed.ImagesAllowed = true
	if _, ok, err := repo.Get(t.Context(), allowed); err != nil {
		t.Fatalf("Get images-allowed key: %v", err)
	} else if ok {
		t.Error("blocked render was served for the images-allowed key")
	}
}

// TestRenderRepositoryMissesWithoutMailboxIndex proves an unsynced mailbox has
// no trusted UIDVALIDITY, so reads miss and writes do not persist a body under
// a guessed key.
func TestRenderRepositoryMissesWithoutMailboxIndex(t *testing.T) {
	pool := testPool(t)
	userID := createUser(t, pool, "render-unsynced")
	repo := NewRenderRepository(pool)
	key := RenderKey{UserID: userID, Mailbox: "INBOX", UID: 1, SanitizeVersion: 1}

	if err := repo.Put(t.Context(), key, RenderEntry{Body: "<p>x</p>"}); err != nil {
		t.Fatalf("Put on an unsynced mailbox: %v", err)
	}
	if _, ok, err := repo.Get(t.Context(), key); err != nil {
		t.Fatalf("Get on an unsynced mailbox: %v", err)
	} else if ok {
		t.Fatal("a render was read without a mailbox index row")
	}
}
