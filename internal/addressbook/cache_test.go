package addressbook

import (
	"testing"
	"time"
)

// TestContactsForPrunesExpiredEntry proves a stale contact list is removed from
// the map when it is read, so the cache does not accumulate one entry per user
// forever.
func TestContactsForPrunesExpiredEntry(t *testing.T) {
	c := newCache(time.Minute)
	c.contacts["alice"] = cacheEntry{
		contacts: []Contact{{Path: "/book/alice.vcf"}},
		expires:  time.Now().Add(-time.Second),
	}

	if _, ok := c.contactsFor("alice"); ok {
		t.Fatal("contactsFor returned an expired entry")
	}
	if _, ok := c.contacts["alice"]; ok {
		t.Error("expired contact entry was not pruned")
	}
}

// TestContactsForKeepsFreshEntry guards against over-pruning: a fresh entry is
// still served and retained.
func TestContactsForKeepsFreshEntry(t *testing.T) {
	c := newCache(time.Minute)
	c.storeContacts("alice", []Contact{{Path: "/book/alice.vcf"}})

	contacts, ok := c.contactsFor("alice")
	if !ok || len(contacts) != 1 {
		t.Fatalf("contactsFor = (%v, %v), want the stored list", contacts, ok)
	}
	if _, ok := c.contacts["alice"]; !ok {
		t.Error("fresh contact entry was pruned")
	}
}

// TestPathPrunesExpiredEntry proves a stale discovered path is removed from the
// map when it is read, so the cache stays bounded.
func TestPathPrunesExpiredEntry(t *testing.T) {
	c := newCache(time.Minute)
	c.paths["alice"] = pathEntry{path: "/book", expires: time.Now().Add(-time.Second)}

	if _, ok := c.path("alice"); ok {
		t.Fatal("path returned an expired entry")
	}
	if _, ok := c.paths["alice"]; ok {
		t.Error("expired path entry was not pruned")
	}
}

// TestStorePathSetsExpiry proves a stored path is not cached forever: it carries
// an expiry so a later read can prune it.
func TestStorePathSetsExpiry(t *testing.T) {
	c := newCache(time.Minute)
	c.storePath("alice", "/book")

	entry, ok := c.paths["alice"]
	if !ok {
		t.Fatal("storePath did not record the path")
	}
	if !entry.expires.After(time.Now()) {
		t.Errorf("stored path already expired: %v", entry.expires)
	}
	if path, ok := c.path("alice"); !ok || path != "/book" {
		t.Errorf("path = (%q, %v), want (/book, true)", path, ok)
	}
}
