package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/png"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// TestServiceWorkerServedAtRootScope proves the worker is fetchable at /sw.js
// without a session and with the headers a root-scope registration needs.
func TestServiceWorkerServedAtRootScope(t *testing.T) {
	rec := get(t, "/sw.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/javascript") {
		t.Errorf("Content-Type = %q, want text/javascript", ct)
	}
	if got := rec.Header().Get("Service-Worker-Allowed"); got != "/" {
		t.Errorf("Service-Worker-Allowed = %q, want /", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("Cache-Control = %q, want no-cache so a worker update is picked up", got)
	}
	body := rec.Body.String()
	for _, want := range []string{"install", "activate"} {
		if !strings.Contains(body, want) {
			t.Errorf("worker missing %q handler:\n%s", want, body)
		}
	}
}

// TestManifestServedAndValid proves the manifest is served with its content
// type, parses, and points at icons that actually exist.
func TestManifestServedAndValid(t *testing.T) {
	rec := get(t, "/manifest.webmanifest")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/manifest+json" {
		t.Errorf("Content-Type = %q, want application/manifest+json", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("Cache-Control = %q, want no-cache", cc)
	}

	var m struct {
		Name            string `json:"name"`
		ShortName       string `json:"short_name"`
		StartURL        string `json:"start_url"`
		Scope           string `json:"scope"`
		Display         string `json:"display"`
		ThemeColor      string `json:"theme_color"`
		BackgroundColor string `json:"background_color"`
		Icons           []struct {
			Src     string `json:"src"`
			Sizes   string `json:"sizes"`
			Type    string `json:"type"`
			Purpose string `json:"purpose"`
		} `json:"icons"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("manifest is not valid JSON: %v\n%s", err, rec.Body.String())
	}
	if m.Name == "" || m.ShortName == "" {
		t.Errorf("manifest name/short_name empty: %+v", m)
	}
	if m.StartURL != "/mail" {
		t.Errorf("start_url = %q, want /mail", m.StartURL)
	}
	if m.Scope != "/" {
		t.Errorf("scope = %q, want /", m.Scope)
	}
	if m.Display != "standalone" {
		t.Errorf("display = %q, want standalone", m.Display)
	}
	if m.ThemeColor == "" {
		t.Error("theme_color is empty")
	}
	if m.BackgroundColor == "" {
		t.Error("background_color is empty")
	}

	var have192, have512, haveMaskable bool
	for _, icon := range m.Icons {
		if icon.Src == "" {
			t.Errorf("icon with empty src: %+v", icon)
			continue
		}
		// Every declared icon must be servable at the declared size, or the
		// install prompt rejects the manifest.
		rec := get(t, icon.Src)
		if rec.Code != http.StatusOK {
			t.Errorf("icon %s -> status %d, want 200", icon.Src, rec.Code)
			continue
		}
		if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
			t.Errorf("icon %s Content-Type = %q, want image/png", icon.Src, ct)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
		if err != nil {
			t.Errorf("icon %s is not a decodable PNG: %v", icon.Src, err)
			continue
		}
		if got := fmt.Sprintf("%dx%d", cfg.Width, cfg.Height); got != icon.Sizes {
			t.Errorf("icon %s is %s, manifest declares %s", icon.Src, got, icon.Sizes)
		}
		switch icon.Sizes {
		case "192x192":
			have192 = true
		case "512x512":
			have512 = true
			if strings.Contains(icon.Purpose, "maskable") {
				haveMaskable = true
			}
		}
	}
	if !have192 || !have512 {
		t.Errorf("manifest needs a 192x192 and a 512x512 icon (have192=%v have512=%v)", have192, have512)
	}
	if !haveMaskable {
		t.Error("manifest needs a maskable 512x512 icon")
	}
}

// TestBaseIncludesPWAAssets proves the layout links the manifest and loads the
// registration script.
func TestBaseIncludesPWAAssets(t *testing.T) {
	rec := get(t, "/login")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`rel="manifest"`,
		`href="/manifest.webmanifest"`,
		`name="theme-color"`,
		`src="/static/pwa.js"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("layout missing %q:\n%s", want, body)
		}
	}
}

// TestCSPAllowsWorkerAndManifest proves the app-global policy names the worker
// and manifest sources rather than relying on default-src alone.
func TestCSPAllowsWorkerAndManifest(t *testing.T) {
	rec := get(t, "/login")
	csp := rec.Header().Get("Content-Security-Policy")
	for _, want := range []string{"worker-src 'self'", "manifest-src 'self'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP missing %q:\n%s", want, csp)
		}
	}
}

// TestRegistrationScriptIsFeatureDetected proves the registration script does
// not assume service-worker support.
func TestRegistrationScriptIsFeatureDetected(t *testing.T) {
	rec := get(t, "/static/pwa.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "serviceWorker") || !strings.Contains(body, "/sw.js") {
		t.Errorf("pwa.js does not register /sw.js:\n%s", body)
	}
	if !strings.Contains(body, "catch") {
		t.Errorf("pwa.js does not tolerate a registration failure:\n%s", body)
	}
}

// TestServiceWorkerShellAssetsAreServable proves every path the worker precaches
// is actually served: cache.addAll rejects the whole shell if one entry 404s, so
// a typo here would silently disable offline support.
func TestServiceWorkerShellAssetsAreServable(t *testing.T) {
	rec := get(t, "/sw.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	start := strings.Index(body, "const SHELL_ASSETS = [")
	if start < 0 {
		t.Fatal("sw.js has no SHELL_ASSETS precache list")
	}
	list := body[start:]
	if end := strings.Index(list, "];"); end >= 0 {
		list = list[:end]
	}
	matches := regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(list, -1)
	if len(matches) < 5 {
		t.Fatalf("precache list has %d entries, want the shell", len(matches))
	}
	for _, match := range matches {
		path := match[1]
		if rec := get(t, path); rec.Code != http.StatusOK {
			t.Errorf("precached asset %s -> status %d, want 200 (cache.addAll would fail the install)", path, rec.Code)
		}
	}
}

// TestOfflineFallbackIsPublic proves the fallback document the worker serves for
// an uncached navigation is reachable without a session.
func TestOfflineFallbackIsPublic(t *testing.T) {
	rec := get(t, "/static/offline.html")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("Content-Type = %q, want text/html", ct)
	}
	if !strings.Contains(rec.Body.String(), "offline") {
		t.Errorf("offline fallback does not say it is offline:\n%s", rec.Body.String())
	}
}

// TestPwaScriptRendersOfflineBanner proves the client script still registers the
// worker and wires the offline banner to the online/offline events.
func TestPwaScriptRendersOfflineBanner(t *testing.T) {
	rec := get(t, "/static/pwa.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"offline-banner", `"online"`, `"offline"`, "navigator.onLine", "/sw.js"} {
		if !strings.Contains(body, want) {
			t.Errorf("pwa.js missing %q:\n%s", want, body)
		}
	}
}

// TestServiceWorkerPurgesPageCacheOnSessionEnd proves the rendered-mail cache is
// separate from the public shell and is dropped when the session ends, so a
// second user on the same browser profile cannot be served the first user's
// mail (ticket-02 review P1).
func TestServiceWorkerPurgesPageCacheOnSessionEnd(t *testing.T) {
	rec := get(t, "/sw.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`const PAGES_CACHE = "webmail-pages-`, // a cache distinct from the shell
		`"session-ended"`,                     // the purge trigger
		"caches.delete(PAGES_CACHE)",          // the purge itself
		"purgePages",                          // used on a bounced navigation too
	} {
		if !strings.Contains(body, want) {
			t.Errorf("sw.js missing %q:\n%s", want, body)
		}
	}
	// The shell must not be the same cache the pages live in.
	if strings.Contains(body, `const PAGES_CACHE = "webmail-shell-`) {
		t.Error("the page cache reuses the shell cache name")
	}
	// Both the navigation path and the htmx-fragment path must notice an expired
	// session, or a fragment fetch can leave the previous session's pages cached.
	if got := strings.Count(body, "isLoginResponse(response)"); got < 2 {
		t.Errorf("isLoginResponse(response) appears %d times, want it on both the navigation and the fragment path", got)
	}
	if got := strings.Count(body, "purgePages("); got < 2 {
		t.Errorf("purgePages( appears %d times, want the session-end signal and the bounced-request paths", got)
	}
}

// TestServiceWorkerBoundsPageCacheAge proves a cached page cannot be served
// offline forever: it is stamped with when it was stored, the offline fallback
// refuses one older than the cap, and refusal drops the stale entry and falls
// through to the offline document. This bounds the boundary-6 residual — a
// session that ends server-side (idle TTL) with no navigation the worker can
// observe — which the worker cannot close from the client because it cannot
// read the HttpOnly cookie or verify a session offline.
func TestServiceWorkerBoundsPageCacheAge(t *testing.T) {
	rec := get(t, "/sw.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"const PAGE_CACHE_MAX_AGE_MS = 12 * 60 * 60 * 1000", // aligned to the default 12h idle TTL
		`"X-Webmail-Cached-At"`,                             // the time a page was stored
		"CACHED_AT_HEADER",                                  // one spelling for the stamp and the check
		"stampCachedAt(",                                    // the page is stamped when stored
		"if (!isPageExpired(cached))",                       // an expired page is not served
		"Date.now() -",                                      // the age comparison
		"await pages.delete(request)",                       // the stale entry is dropped
	} {
		if !strings.Contains(body, want) {
			t.Errorf("sw.js missing %q:\n%s", want, body)
		}
	}

	// The age check must sit inside the offline fallback, ordered before the drop
	// and the offline document, so expiry falls through to offline.html and then
	// the plain 503 rather than serving the stale page.
	ageCheck := strings.Index(body, "if (!isPageExpired(cached))")
	dropStale := strings.Index(body, "await pages.delete(request)")
	offlineDoc := strings.Index(body, "caches.match(OFFLINE_URL)")
	plain503 := strings.Index(body, `plainResponse(503, "Offline")`)
	if ageCheck < 0 || dropStale < 0 || offlineDoc < 0 || plain503 < 0 {
		t.Fatalf("sw.js is missing part of the aged offline fallback (check=%d drop=%d offline=%d 503=%d):\n%s",
			ageCheck, dropStale, offlineDoc, plain503, body)
	}
	if !(ageCheck < dropStale && dropStale < offlineDoc && offlineDoc < plain503) {
		t.Errorf("offline fallback order wrong: ageCheck=%d dropStale=%d offlineDoc=%d plain503=%d; want age check, then drop, then offline.html, then 503",
			ageCheck, dropStale, offlineDoc, plain503)
	}

	// Only the page cache is aged; the public shell path must not be stamped.
	if !strings.Contains(body, "cacheName === PAGES_CACHE ? stampCachedAt(response.clone()) : response.clone()") {
		t.Errorf("sw.js must stamp the page cache only, leaving the shell cache-first path untouched:\n%s", body)
	}
}

// TestPwaScriptSignalsSessionBoundaries proves the client tells the worker when a
// session starts or ends, since both logout and sign-in are htmx POSTs the
// worker never sees as a navigation.
func TestPwaScriptSignalsSessionBoundaries(t *testing.T) {
	rec := get(t, "/static/pwa.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"session-ended", "/logout", "/login", "postMessage", `"submit"`} {
		if !strings.Contains(body, want) {
			t.Errorf("pwa.js missing %q:\n%s", want, body)
		}
	}
}

// TestServiceWorkerSchedulesBackgroundAlarms proves the worker can take the
// page's pending-alarm list, raise the notification, refresh the schedule when
// it restarts or a periodic sync fires, and focus the app on click (ticket 03).
func TestServiceWorkerSchedulesBackgroundAlarms(t *testing.T) {
	rec := get(t, "/sw.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`"schedule-alarms"`,
		`"request-alarms"`,
		"showNotification",
		`"notificationclick"`,
		`"periodicsync"`,
		"clearAlarms()",
		`tag: "webmail-alarm-" + key`, // per-alarm tag, so due alarms do not collapse
	} {
		if !strings.Contains(body, want) {
			t.Errorf("sw.js missing %q:\n%s", want, body)
		}
	}
}

// TestCalendarAlarmsHandOffToWorker proves the alarm script posts the schedule
// to a controlling worker, answers the worker's refresh request, and keeps the
// open-tab fallback for browsers without one.
func TestCalendarAlarmsHandOffToWorker(t *testing.T) {
	rec := get(t, "/static/calendar-alarms.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`"schedule-alarms"`,
		`"request-alarms"`,
		"postMessage",
		"new Notification(", // the no-worker fallback must survive
		"Number.isFinite",   // and its timer path
	} {
		if !strings.Contains(body, want) {
			t.Errorf("calendar-alarms.js missing %q:\n%s", want, body)
		}
	}
}
