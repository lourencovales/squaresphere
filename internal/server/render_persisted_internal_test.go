package server

import (
	"context"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/cache"
	"git.assilvestrar.club/lourenco/squaresphere/internal/sanitize"
)

// fakeRenderStore is the persisted render-cache seam stand-in: it records the
// keys read and written and returns canned entries.
type fakeRenderStore struct {
	entries map[cache.RenderKey]cache.RenderEntry
	gets    []cache.RenderKey
	puts    []cache.RenderKey
	err     error
}

func newFakeRenderStore() *fakeRenderStore {
	return &fakeRenderStore{entries: make(map[cache.RenderKey]cache.RenderEntry)}
}

func (f *fakeRenderStore) Get(_ context.Context, key cache.RenderKey) (cache.RenderEntry, bool, error) {
	f.gets = append(f.gets, key)
	if f.err != nil {
		return cache.RenderEntry{}, false, f.err
	}
	e, ok := f.entries[key]
	return e, ok, nil
}

func (f *fakeRenderStore) Put(_ context.Context, key cache.RenderKey, e cache.RenderEntry) error {
	f.puts = append(f.puts, key)
	if f.err != nil {
		return f.err
	}
	f.entries[key] = e
	return nil
}

// TestMessageViewConsultsPersistedCacheOnColdL1 proves the persisted cache is
// the second level: with an empty in-memory cache a seeded persisted entry is
// served instead of the message's real body, and it is promoted into the
// in-memory cache so the next open never touches the persisted store again.
func TestMessageViewConsultsPersistedCacheOnColdL1(t *testing.T) {
	const real = `<p>the real body</p>`
	const sentinel = `<p>persisted sentinel</p>`
	const folder = "INBOX"
	const uid = uint32(1)
	const origin = "http://example.com"

	user := remoteUser(sanitize.RemoteAsk)
	store := newFakeRenderStore()
	store.entries[renderCacheKeyPersisted(user.ID, folder, uid, sanitize.RemoteAsk)] =
		cache.RenderEntry{Body: sentinel, Blocked: true}

	s := remoteServer(t, htmlOnlySource(real), nil, WithRenderStore(store))

	first := s.messageViewPolicy(t.Context(), user, folder, 1, uid, "", darkMailDefault, sanitize.RemoteAsk, origin)
	if !strings.Contains(first.SRCDoc, "persisted sentinel") {
		t.Errorf("cold L1 did not read the persisted render:\n%s", first.SRCDoc)
	}
	if strings.Contains(first.SRCDoc, "the real body") {
		t.Errorf("deep cache miss re-sanitized despite a persisted hit:\n%s", first.SRCDoc)
	}
	if len(store.gets) != 1 {
		t.Fatalf("persisted Get calls = %d, want 1", len(store.gets))
	}
	if len(store.puts) != 0 {
		t.Errorf("a persisted hit wrote back %d rows, want 0", len(store.puts))
	}

	// The hit is promoted into L1: the second open is served from memory and
	// never asks the persisted store again.
	second := s.messageViewPolicy(t.Context(), user, folder, 1, uid, "", darkMailDefault, sanitize.RemoteAsk, origin)
	if !strings.Contains(second.SRCDoc, "persisted sentinel") {
		t.Errorf("promoted L1 entry was not served:\n%s", second.SRCDoc)
	}
	if len(store.gets) != 1 {
		t.Errorf("persisted Get calls after promotion = %d, want 1", len(store.gets))
	}
	if _, ok := s.renders.Get(renderCacheKey(user.ID, folder, uid, 0, sanitize.RemoteAsk, origin)); !ok {
		t.Error("persisted hit was not promoted into the in-memory cache")
	}
}

// TestMessageViewPersistsRenderOnDeepMiss proves a cold L1 and L2 sanitize once
// and write the result to both levels, so a later open after a restart is a
// persisted hit.
func TestMessageViewPersistsRenderOnDeepMiss(t *testing.T) {
	const body = `<p>fresh</p>`
	const folder = "INBOX"
	const uid = uint32(1)

	user := remoteUser(sanitize.RemoteAsk)
	store := newFakeRenderStore()
	s := remoteServer(t, htmlOnlySource(body), nil, WithRenderStore(store))

	view := s.messageViewPolicy(t.Context(), user, folder, 1, uid, "", darkMailDefault, sanitize.RemoteAsk, "http://example.com")
	if !strings.Contains(view.SRCDoc, "fresh") {
		t.Fatalf("deep miss did not render the body:\n%s", view.SRCDoc)
	}
	key := renderCacheKeyPersisted(user.ID, folder, uid, sanitize.RemoteAsk)
	if len(store.puts) != 1 || store.puts[0] != key {
		t.Fatalf("persisted Put keys = %v, want [%v]", store.puts, key)
	}
	if _, ok := store.entries[key]; !ok {
		t.Error("deep-miss render was not written to the persisted store")
	}
}

// TestRenderCacheKeyPersistedMapsImagesAllowed pins the blueprint 5.5
// images_allowed dimension: only RemoteAllow permits remote images, so ask and
// never share the blocked slot while allow gets its own.
func TestRenderCacheKeyPersistedMapsImagesAllowed(t *testing.T) {
	tests := []struct {
		policy sanitize.RemotePolicy
		want   bool
	}{
		{sanitize.RemoteAsk, false},
		{sanitize.RemoteNever, false},
		{sanitize.RemoteAllow, true},
	}
	for _, tt := range tests {
		key := renderCacheKeyPersisted(7, "INBOX", 1, tt.policy)
		if key.ImagesAllowed != tt.want {
			t.Errorf("policy %q: ImagesAllowed = %v, want %v", tt.policy, key.ImagesAllowed, tt.want)
		}
		if key.SanitizeVersion != sanitize.SanitizeVersion {
			t.Errorf("policy %q: SanitizeVersion = %d, want %d", tt.policy, key.SanitizeVersion, sanitize.SanitizeVersion)
		}
	}
	if renderCacheKeyPersisted(7, "INBOX", 1, sanitize.RemoteAsk) == renderCacheKeyPersisted(8, "INBOX", 1, sanitize.RemoteAsk) {
		t.Error("persisted key ignored the user id")
	}
	if renderCacheKeyPersisted(7, "INBOX", 1, sanitize.RemoteAsk) == renderCacheKeyPersisted(7, "INBOX", 2, sanitize.RemoteAsk) {
		t.Error("persisted key ignored the UID")
	}
}
