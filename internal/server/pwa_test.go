package server_test

import (
	"encoding/json"
	"net/http"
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

	var m struct {
		Name       string `json:"name"`
		ShortName  string `json:"short_name"`
		StartURL   string `json:"start_url"`
		Scope      string `json:"scope"`
		Display    string `json:"display"`
		ThemeColor string `json:"theme_color"`
		Icons      []struct {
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

	var have192, have512, haveMaskable bool
	for _, icon := range m.Icons {
		if icon.Src == "" {
			t.Errorf("icon with empty src: %+v", icon)
			continue
		}
		// Every declared icon must be servable, or the install prompt fails.
		if rec := get(t, icon.Src); rec.Code != http.StatusOK {
			t.Errorf("icon %s -> status %d, want 200", icon.Src, rec.Code)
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
