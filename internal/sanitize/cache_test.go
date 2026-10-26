package sanitize

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

// TestRenderCacheMissThenHit pins the basic contract: a miss sanitizes and
// caches, a hit returns the cached body and blocked flag unchanged, and a
// second Render under the same key never re-sanitizes.
func TestRenderCacheMissThenHit(t *testing.T) {
	c := NewRenderCache(4)
	const hostile = `<img src="https://evil.example/pixel.png">`

	if _, ok := c.Get("m1"); ok {
		t.Fatal("Get on an empty cache reported a hit")
	}

	body, blocked := c.Render("m1", hostile, nil, RemoteAsk, nil)
	if !blocked {
		t.Fatal("remote image under RemoteAsk was not reported blocked")
	}
	if !strings.Contains(body, BlockedPlaceholder) {
		t.Fatalf("body does not carry the blocked placeholder:\n%s", body)
	}
	if got := c.Len(); got != 1 {
		t.Fatalf("Len after one Render = %d, want 1", got)
	}

	entry, ok := c.Get("m1")
	if !ok {
		t.Fatal("Get after Render missed")
	}
	if entry.Body != body || entry.Blocked != blocked {
		t.Errorf("cached entry = %+v, want {%q %v}", entry, body, blocked)
	}

	// Different input under the same key must return the cached body: proof
	// the hit did not re-sanitize.
	body2, blocked2 := c.Render("m1", `<p>different</p>`, nil, RemoteAsk, nil)
	if body2 != body || blocked2 != blocked {
		t.Errorf("Render re-sanitized on a hit: got (%q, %v), want (%q, %v)", body2, blocked2, body, blocked)
	}
}

// TestRenderCacheHitAvoidsReSanitize stores a sentinel entry and proves Render
// returns it rather than sanitizing the hostile document it is handed.
func TestRenderCacheHitAvoidsReSanitize(t *testing.T) {
	c := NewRenderCache(2)
	c.Put("k", RenderEntry{Body: "<p>cached</p>", Blocked: true})

	body, blocked := c.Render("k", `<script>alert(1)</script>`, nil, RemoteAsk, nil)

	if body != "<p>cached</p>" || !blocked {
		t.Errorf("Render = (%q, %v), want (%q, true)", body, blocked, "<p>cached</p>")
	}
}

// TestRenderCacheEvictsLeastRecentlyUsed pins the eviction rule: once the bound
// is reached the least-recently-used entry leaves, and a Get counts as use.
func TestRenderCacheEvictsLeastRecentlyUsed(t *testing.T) {
	c := NewRenderCache(2)
	c.Put("a", RenderEntry{Body: "A"})
	c.Put("b", RenderEntry{Body: "B"})

	if _, ok := c.Get("a"); !ok {
		t.Fatal("Get(a) missed before eviction")
	}

	c.Put("c", RenderEntry{Body: "C"})

	if _, ok := c.Get("b"); ok {
		t.Error("b was not evicted: least-recently-used entry survived")
	}
	if _, ok := c.Get("a"); !ok {
		t.Error("a was evicted despite being used most recently")
	}
	if _, ok := c.Get("c"); !ok {
		t.Error("c is missing after Put")
	}
	if got := c.Len(); got != 2 {
		t.Errorf("Len = %d, want 2", got)
	}
}

// TestRenderCacheBoundHoldsManyKeys proves the cache never grows past its bound.
func TestRenderCacheBoundHoldsManyKeys(t *testing.T) {
	const bound = 8
	c := NewRenderCache(bound)
	for i := range 100 {
		c.Put(fmt.Sprintf("k%d", i), RenderEntry{Body: fmt.Sprintf("v%d", i)})
	}
	if got := c.Len(); got != bound {
		t.Errorf("Len = %d, want %d", got, bound)
	}
}

// TestRenderCachePutReplacesAnExistingEntry pins replacement: a second Put under
// the same key updates the stored value in place rather than adding a second
// entry. It is deterministic on purpose — only the concurrent test reached this
// path, and only when a particular interleaving happened, which made the
// package's coverage vary between otherwise identical runs.
func TestRenderCachePutReplacesAnExistingEntry(t *testing.T) {
	c := NewRenderCache(4)
	c.Put("m", RenderEntry{Body: "first"})
	c.Put("m", RenderEntry{Body: "second", Blocked: true})

	got, ok := c.Get("m")
	if !ok {
		t.Fatal("Get(m) missed after a replacing Put")
	}
	if got.Body != "second" || !got.Blocked {
		t.Errorf("Get(m) = %+v, want the replacement entry", got)
	}
	if n := c.Len(); n != 1 {
		t.Errorf("Len = %d, want 1: a replacing Put must not duplicate the key", n)
	}
}

// TestRenderCacheVersionBumpInvalidates pins policy-version invalidation: an
// entry stored under one SanitizeVersion is a miss once the version changes.
func TestRenderCacheVersionBumpInvalidates(t *testing.T) {
	c := NewRenderCache(4)
	c.Put("m", RenderEntry{Body: "old"})
	if _, ok := c.Get("m"); !ok {
		t.Fatal("entry missing before the policy bump")
	}

	c.version++ // simulate a sanitization policy bump

	if _, ok := c.Get("m"); ok {
		t.Fatal("stale entry survived a policy version bump")
	}
	if got := c.Len(); got != 0 {
		t.Errorf("Len after invalidating Get = %d, want 0", got)
	}
}

// TestRenderCacheKeySeparatesPolicy pins the key composition: the same message
// under different remote-content policies must not collide, and different
// messages under the same policy must not collide.
func TestRenderCacheKeySeparatesPolicy(t *testing.T) {
	same := RenderCacheKey("m", RemoteAsk)
	if same != RenderCacheKey("m", RemoteAsk) {
		t.Error("RenderCacheKey is not stable for identical inputs")
	}
	if same == RenderCacheKey("m", RemoteAllow) {
		t.Error("RenderCacheKey collides across remote-content policies")
	}
	if same == RenderCacheKey("n", RemoteAsk) {
		t.Error("RenderCacheKey collides across message identities")
	}
}

// TestRenderCacheKeyWithOriginSeparatesOrigin pins the origin component: the
// same message under the same policy but a different frame origin must not
// collide, because the CSP baked into the rendered document differs.
func TestRenderCacheKeyWithOriginSeparatesOrigin(t *testing.T) {
	same := RenderCacheKeyWithOrigin("m", RemoteAsk, "http://a.test")
	if same != RenderCacheKeyWithOrigin("m", RemoteAsk, "http://a.test") {
		t.Error("RenderCacheKeyWithOrigin is not stable for identical inputs")
	}
	if same == RenderCacheKeyWithOrigin("m", RemoteAsk, "https://b.test") {
		t.Error("RenderCacheKeyWithOrigin collides across frame origins")
	}
	if same == RenderCacheKeyWithOrigin("m", RemoteAllow, "http://a.test") {
		t.Error("RenderCacheKeyWithOrigin collides across remote-content policies")
	}
}

// TestRenderCacheConcurrent exercises the cache from many goroutines so the
// race detector can flag an unsynchronized map or list.
func TestRenderCacheConcurrent(t *testing.T) {
	const bound = 16
	c := NewRenderCache(bound)
	var wg sync.WaitGroup
	for i := range 64 {
		wg.Go(func() {
			key := fmt.Sprintf("k%d", i%8)
			c.Render(key, `<img src="https://evil.example/x.png">`, nil, RemoteAsk, nil)
			c.Get(key)
		})
	}
	wg.Wait()
	if got := c.Len(); got > bound {
		t.Errorf("Len = %d, exceeds bound %d", got, bound)
	}
}
