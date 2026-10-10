package addressbook

import (
	"slices"
	"sync"
	"time"
)

// defaultCacheTTL is how long a fetched contact list is reused. It is short
// enough that an edit made elsewhere on the user's other clients shows up
// quickly, and long enough that a burst of autocomplete keystrokes costs one
// WebDAV request. A create/update/delete made through this process invalidates
// the entry immediately.
const defaultCacheTTL = 30 * time.Second

// cache is the Factory's shared read cache plus the discovered address book
// paths, both keyed by username and both expiring after ttl.
type cache struct {
	ttl time.Duration

	mu       sync.Mutex
	contacts map[string]cacheEntry
	paths    map[string]pathEntry
}

// cacheEntry is one user's cached contact list and the instant it goes stale.
type cacheEntry struct {
	contacts []Contact
	expires  time.Time
}

// pathEntry is one user's discovered address book path and the instant it goes
// stale.
type pathEntry struct {
	path    string
	expires time.Time
}

// newCache returns an empty cache with the given TTL.
func newCache(ttl time.Duration) *cache {
	return &cache{
		ttl:      ttl,
		contacts: make(map[string]cacheEntry),
		paths:    make(map[string]pathEntry),
	}
}

// contactsFor returns the cached list when fresh, as a copy, so a caller
// cannot mutate the cache. An expired entry is pruned so the map stays bounded
// rather than accumulating one entry per user forever.
func (c *cache) contactsFor(username string) ([]Contact, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.contacts[username]
	if !ok {
		return nil, false
	}
	if time.Now().After(entry.expires) {
		delete(c.contacts, username)
		return nil, false
	}
	return slices.Clone(entry.contacts), true
}

// storeContacts records the user's freshly fetched contact list.
func (c *cache) storeContacts(username string, contacts []Contact) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.contacts[username] = cacheEntry{
		contacts: slices.Clone(contacts),
		expires:  time.Now().Add(c.ttl),
	}
}

// invalidate drops the user's cached list after a write.
func (c *cache) invalidate(username string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.contacts, username)
}

// path returns the discovered address book path for the user. An expired entry
// is pruned so the map stays bounded rather than accumulating one entry per
// user forever; the next resolution re-runs discovery.
func (c *cache) path(username string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.paths[username]
	if !ok {
		return "", false
	}
	if time.Now().After(entry.expires) {
		delete(c.paths, username)
		return "", false
	}
	return entry.path, true
}

// storePath records the discovered address book path for the user.
func (c *cache) storePath(username, path string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.paths[username] = pathEntry{path: path, expires: time.Now().Add(c.ttl)}
}
