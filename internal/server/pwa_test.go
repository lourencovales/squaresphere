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
	} {
		if !strings.Contains(body, want) {
			t.Errorf("layout missing %q:\n%s", want, body)
		}
	}
	if ref := assetRef("src", "pwa.js"); !ref.MatchString(body) {
		t.Errorf("layout missing %v:\n%s", ref, body)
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

// TestServiceWorkerCachesNoAuthenticatedPages proves the worker stores no
// navigation response. A rendered page carries message text and a CSRF token
// minted for one session, so caching one leaves the previous user's mail in
// Cache Storage after a server-side session end (finding 15).
//
// The assertion is structural — it reads the shipped sw.js — because there is no
// JavaScript engine in `go test`. What it cannot prove is which caches exist at
// runtime in a real browser; see docs/security/threat-model.md for the manual
// check that covers it.
func TestServiceWorkerCachesNoAuthenticatedPages(t *testing.T) {
	rec := get(t, "/sw.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()

	for _, unwanted := range []string{
		`const PAGES_CACHE`, // no cache for rendered pages
		"putIfCacheable",    // the old store-any-response helper
		"stampCachedAt",     // and its age stamp
		"PAGE_CACHE_MAX_AGE_MS",
	} {
		if strings.Contains(body, unwanted) {
			t.Errorf("sw.js still contains %q, so a navigation response can be stored:\n%s", unwanted, body)
		}
	}

	// The one cache.put must sit on the static-asset path, guarded by
	// isCacheableAsset; a put reachable from the navigation path would store an
	// authenticated page.
	puts := strings.Count(body, "cache.put(")
	if puts != 1 {
		t.Errorf("sw.js calls cache.put %d times, want exactly the one on the static-asset path", puts)
	}
	if !strings.Contains(body, "if (isCacheableAsset(response))") {
		t.Error("the asset cache.put is not guarded by isCacheableAsset")
	}

	// Navigations still fall back to the public offline document, and only to it.
	offlineDoc := strings.Index(body, "caches.match(OFFLINE_URL)")
	plain503 := strings.Index(body, `plainResponse(503, "Offline")`)
	if offlineDoc < 0 || plain503 < 0 || offlineDoc > plain503 {
		t.Fatalf("offline fallback missing or out of order (offline=%d 503=%d):\n%s", offlineDoc, plain503, body)
	}
	if !strings.Contains(body, `const OFFLINE_URL = "/static/offline.html"`) {
		t.Error("the offline fallback is not the public offline document")
	}
}

// TestServiceWorkerPurgesLegacyPageCaches proves a browser that stored pages
// under the previous contract drops them: the worker deletes any
// squaresphere-pages-* cache (the renamed install also purges the webmail-* caches a pre-rename browser still holds) on activate (so an upgrade cleans up without a
// navigation) and on every session-end signal.
func TestServiceWorkerPurgesLegacyPageCaches(t *testing.T) {
	rec := get(t, "/sw.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`const PAGE_CACHE_PREFIX = "squaresphere-pages-`,
		// The pre-rename webmail-* caches a renamed install still holds are
		// claimed by both purge paths (ADR-0034).
		`const LEGACY_PREFIXES = ["webmail-"]`,
		`LEGACY_PREFIXES.some(function (legacy) { return name.startsWith(legacy); })`,
		`"session-ended"`,
		"purgeSessionCaches()",
		`if (name.startsWith(PAGE_CACHE_PREFIX))`,
		"caches.delete(name)",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("sw.js missing %q:\n%s", want, body)
		}
	}
	// Activate and the message handler must both purge; one of them alone leaves
	// an upgrading browser holding the old pages until the other fires.
	if got := strings.Count(body, "purgeSessionCaches()"); got < 3 {
		t.Errorf("purgeSessionCaches() appears %d times, want its definition plus the activate and session-end call sites", got)
	}
	// A bounced navigation still drops the legacy cache on contact.
	if !strings.Contains(body, "if (response.redirected || isLoginResponse(response))") {
		t.Errorf("the navigation path no longer notices an ended session:\n%s", body)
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
	for _, want := range []string{
		"session-ended", "/logout", "/login", "postMessage", `"submit"`,
		// The sign-in form on screen is the other demonstrable session end: it is
		// what a bounced request or a sign-out leaves behind, and it can arrive as
		// an htmx swap with no navigation for the worker to see.
		`form[action="/login"]`,
		`"htmx:afterSwap"`,
		"signalIfLoginFormShown",
	} {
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
		`tag: "squaresphere-alarm-" + key`, // per-alarm tag, so due alarms do not collapse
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
