// Render cache: a bounded, version-keyed memo of sanitized message bodies so a
// repeated open does not re-sanitize the same message.
package sanitize

import (
	"container/list"
	"sync"
)

// SanitizeVersion identifies the sanitization policy generation that produced a
// cached render: policy.go's element/attribute/URL allowlist, css.go's inline
// style allowlist, and remote.go's image rewrite. It is the "sanitization
// policy version" the render cache is keyed by. Bump it whenever any of those
// change so a body from an older policy is never served from the cache.
const SanitizeVersion = 1

// RenderEntry is one cached render: the sanitized body, whether remote images
// were blocked for it (RenderBody's two results), and whether the raw part said
// it styles itself for the dark scheme.
//
// SelfDark rides on the entry because the detector scans the whole raw part, and
// that scan used to run again on every open of a message the cache had already
// rendered — the per-open work ticket 12 removed. It is decided once, on the miss
// that produced the entry, by the same render path that produced the body.
type RenderEntry struct {
	Body     string
	Blocked  bool
	SelfDark bool
}

// selfDarkScan is the seam the render path reaches the dark detector through, so
// an in-package test can count the scans a cache hit does — none — rather than
// infer them from a cache-hit proxy (ticket 12). It is a variable for that test
// alone; production never replaces it.
var selfDarkScan = SelfDarkStyling

// NewRenderEntry builds the cache entry for an already-rendered body: doc is the
// raw part the body was rendered from, and it is what the dark detector reads.
func NewRenderEntry(doc, body string, blocked bool) RenderEntry {
	return RenderEntry{Body: body, Blocked: blocked, SelfDark: selfDarkScan(doc)}
}

// defaultRenderCacheEntries bounds a cache given a non-positive entry count.
const defaultRenderCacheEntries = 256

// defaultRenderCacheBytes bounds a cache given a non-positive byte budget. The
// entry bound alone does not bound memory: a sanitized body is capped only by the
// 1 MiB MIME part cap, and the frame document wrapping it holds the same text
// again, so 256 entries could hold a quarter of a gigabyte of RSS. 64 MiB is far
// more than a warm reader population needs while staying a fixed cost.
const defaultRenderCacheBytes = 64 << 20

// RenderCache is a bounded, concurrency-safe, least-recently-used cache of
// sanitized message bodies. Every entry is stamped with the SanitizeVersion
// that produced it: when the version changes a stale entry is treated as a miss
// and dropped, so a policy bump invalidates cached renders without a full
// flush.
//
// Two bounds hold it: maxEntries caps how many renders it holds and maxBytes
// caps the body text they add up to. The eviction policy is least-recently-used
// for both — the recency list is walked from the back, dropping entries until
// both bounds are satisfied — so a burst of large messages evicts the least
// recently read ones rather than the biggest. Only the body string is counted;
// the key and the two flags are a few dozen bytes against a body of up to a
// mebibyte. One entry is always kept, even when it alone exceeds maxBytes: the
// MIME part cap already bounds a single body, and evicting the entry just
// inserted would make every open a miss.
//
// The zero value is not usable; construct one with NewRenderCache.
type RenderCache struct {
	mu       sync.Mutex
	version  int
	max      int
	maxBytes int
	bytes    int
	order    *list.List
	entries  map[string]*list.Element
}

// renderCacheEntry is one node of the recency list.
type renderCacheEntry struct {
	key     string
	version int
	value   RenderEntry
}

// NewRenderCache returns a cache holding at most maxEntries renders and at most
// maxBytes of body text. A non-positive bound selects its default
// (defaultRenderCacheEntries, defaultRenderCacheBytes).
func NewRenderCache(maxEntries, maxBytes int) *RenderCache {
	if maxEntries <= 0 {
		maxEntries = defaultRenderCacheEntries
	}
	if maxBytes <= 0 {
		maxBytes = defaultRenderCacheBytes
	}
	return &RenderCache{
		version:  SanitizeVersion,
		max:      maxEntries,
		maxBytes: maxBytes,
		order:    list.New(),
		entries:  make(map[string]*list.Element),
	}
}

// Get returns the render cached under key. A stale entry, one stamped by an
// older SanitizeVersion, is reported as a miss and evicted.
func (c *RenderCache) Get(key string) (RenderEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.entries[key]
	if !ok {
		return RenderEntry{}, false
	}
	entry := el.Value.(*renderCacheEntry)
	if entry.version != c.version {
		c.remove(el)
		return RenderEntry{}, false
	}
	c.order.MoveToFront(el)
	return entry.value, true
}

// Put stores e under key, evicting least-recently-used entries until both the
// entry and byte bounds hold. The entry is stamped with the current
// SanitizeVersion.
func (c *RenderCache) Put(key string, e RenderEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.entries[key]; ok {
		entry := el.Value.(*renderCacheEntry)
		c.bytes += len(e.Body) - len(entry.value.Body)
		entry.value = e
		entry.version = c.version
		c.order.MoveToFront(el)
		c.evict()
		return
	}
	el := c.order.PushFront(&renderCacheEntry{key: key, version: c.version, value: e})
	c.entries[key] = el
	c.bytes += len(e.Body)
	c.evict()
}

// evict drops least-recently-used entries until the cache is inside both bounds,
// keeping the most recent one whatever its size. It is the whole eviction
// policy; every path that adds to the cache calls it.
func (c *RenderCache) evict() {
	for c.order.Len() > 1 && (c.order.Len() > c.max || c.bytes > c.maxBytes) {
		c.remove(c.order.Back())
	}
}

// Render returns the cached entry for key, or sanitizes doc through RenderBody,
// decides the self-dark answer once, and caches the result. A hit never
// re-sanitizes and never re-scans: the entry is returned unchanged, which is what
// makes a repeat open of a long message cheap.
func (c *RenderCache) Render(key, doc string, inlineCID map[string]string, policy RemotePolicy, part func(section string) string) RenderEntry {
	if entry, ok := c.Get(key); ok {
		return entry
	}
	body, blocked := RenderBody(doc, inlineCID, policy, part)
	entry := NewRenderEntry(doc, body, blocked)
	c.Put(key, entry)
	return entry
}

// Len reports the number of entries currently cached.
func (c *RenderCache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.order.Len()
}

// Bytes reports the body bytes currently cached.
func (c *RenderCache) Bytes() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.bytes
}

// remove drops el from both the recency list and the lookup map, keeping the
// byte total in step with the entries that remain.
func (c *RenderCache) remove(el *list.Element) {
	entry := el.Value.(*renderCacheEntry)
	c.order.Remove(el)
	delete(c.entries, entry.key)
	c.bytes -= len(entry.value.Body)
}

// RenderCacheKey builds the cache key for one message under one remote-content
// policy. The message identity must be stable and unique (for example
// user/mailbox/uidvalidity/uid); policy is included so a body rendered with
// remote images blocked is never served after the reader allows images. The
// SanitizeVersion is deliberately not part of the key: the cache stamps each
// entry with it and invalidates on a bump. When the output also depends on the
// frame origin or CSP, use RenderCacheKeyWithOrigin.
func RenderCacheKey(messageID string, policy RemotePolicy) string {
	return messageID + "\x00" + string(policy)
}

// RenderCacheKeyWithOrigin builds the cache key for one message under one
// remote-content policy and one frame origin. origin is the request scheme+host
// baked into the message-scope CSP (MessageScopeCSP), so a body rendered for one
// origin is never served to a request from another. It composes RenderCacheKey
// with the origin so the version-stamped entry keying stays in one place.
func RenderCacheKeyWithOrigin(messageID string, policy RemotePolicy, origin string) string {
	return RenderCacheKey(messageID, policy) + "\x00" + origin
}
