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
// paths, both keyed by username.
type cache struct {
	ttl time.Duration

	mu       sync.Mutex
	contacts map[string]cacheEntry
	paths    map[string]string
}

// cacheEntry is one user's cached contact list and the instant it goes stale.
type cacheEntry struct {
	contacts []Contact
	expires  time.Time
}

// newCache returns an empty cache with the given TTL.
func newCache(ttl time.Duration) *cache {
	return &cache{
		ttl:      ttl,
		contacts: make(map[string]cacheEntry),
		paths:    make(map[string]string),
	}
}

// contactsFor returns the cached list when fresh, as a copy, so a caller
// cannot mutate the cache.
func (c *cache) contactsFor(username string) ([]Contact, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.contacts[username]
	if !ok || time.Now().After(entry.expires) {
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

// path returns the discovered address book path for the user.
func (c *cache) path(username string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := c.paths[username]
	return p, ok
}

// storePath records the discovered address book path for the user.
func (c *cache) storePath(username, path string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.paths[username] = path
}
