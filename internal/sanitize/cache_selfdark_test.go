package sanitize

import "testing"

// TestRenderCacheScansForDarkStylingOnce pins ticket 12's claim as a call count on
// the detector itself, not as a cache-hit proxy: the render that produces an entry
// scans the raw part exactly once, and every later Render of the same key scans it
// zero times, because the answer rides on the cached entry.
func TestRenderCacheScansForDarkStylingOnce(t *testing.T) {
	restore := selfDarkScan
	t.Cleanup(func() { selfDarkScan = restore })

	c := NewRenderCache(4, 0)
	const dark = `<style>@media (prefers-color-scheme: dark){body{background:#111}}</style><p>hi</p>`
	const light = `<p>hi</p>`

	scans := 0
	selfDarkScan = func(doc string) bool {
		scans++
		return restore(doc)
	}

	if entry := c.Render("m1", dark, nil, RemoteAsk, nil); !entry.SelfDark {
		t.Error("SelfDark = false, want the raw part's dark media query recorded on the entry")
	}
	if scans != 1 {
		t.Fatalf("scans after the first render = %d, want exactly 1", scans)
	}

	for range 5 {
		if entry := c.Render("m1", dark, nil, RemoteAsk, nil); !entry.SelfDark {
			t.Error("SelfDark = false on a cache hit, want the answer the miss recorded")
		}
	}
	if scans != 1 {
		t.Fatalf("scans after five cache hits = %d, want the miss's 1 and no rescans", scans)
	}

	// A distinct message is a distinct miss and scans once more.
	if entry := c.Render("m2", light, nil, RemoteAsk, nil); entry.SelfDark {
		t.Error("SelfDark = true for a body with no dark signal")
	}
	if scans != 2 {
		t.Fatalf("scans after a second message = %d, want 2", scans)
	}
}

// TestNewRenderEntryRecordsTheDarkAnswer proves the entry constructor is the one
// place the answer is decided, so the paths that build an entry from an
// already-rendered body (the persisted cache's hit) record it too rather than
// leaving a false answer on the entry.
func TestNewRenderEntryRecordsTheDarkAnswer(t *testing.T) {
	dark := NewRenderEntry(`<meta name="color-scheme" content="light dark">`, "<p>body</p>", false)
	if !dark.SelfDark {
		t.Error("SelfDark = false, want the color-scheme meta tag detected")
	}
	if dark.Body != "<p>body</p>" || dark.Blocked {
		t.Errorf("entry = %+v, want the rendered body and no blocked flag", dark)
	}
	if plain := NewRenderEntry("<p>body</p>", "<p>body</p>", true); plain.SelfDark {
		t.Error("SelfDark = true for a body with no dark signal")
	}
}
