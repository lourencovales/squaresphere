package server_test

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

// themeColourMeta is one <meta name="theme-color"> element: its content and the
// optional media attribute that scopes it to one colour scheme.
type themeColourMeta struct {
	content string
	media   string
}

// themeColourMetas returns the theme-color metas of a document in source order.
func themeColourMetas(t *testing.T, body string) []themeColourMeta {
	t.Helper()
	re := regexp.MustCompile(`<meta name="theme-color" content="([^"]+)"(?: media="([^"]*)")?>`)
	var metas []themeColourMeta
	for _, m := range re.FindAllStringSubmatch(body, -1) {
		metas = append(metas, themeColourMeta{content: m[1], media: m[2]})
	}
	return metas
}

// chromeColours derives the expected browser-chrome colours from the served
// stylesheet: the tab strip, the PWA title bar, the splash and the icon must
// carry the same --bg and surface/text tokens the app paints with. Reading them
// from app.css is the point — a palette change that forgets the chrome then
// fails here instead of drifting, the same rule TestDesignMDMatchesAppCSS
// applies to the design document.
func chromeColours(t *testing.T) (lightBG, darkBG, darkSurface, darkText string) {
	t.Helper()
	rec := get(t, "/static/app.css")
	if rec.Code != 200 {
		t.Fatalf("GET /static/app.css = %d, want 200", rec.Code)
	}
	palettes := colourPalettes(t, rec.Body.String())
	byName := make(map[string]map[string]string, len(palettes))
	for _, p := range palettes {
		byName[p.name] = p.props
	}
	light, dark := byName["light"], byName["dark"]
	for _, want := range []struct {
		palette string
		props   map[string]string
		token   string
		into    *string
	}{
		{"light", light, "--bg", &lightBG},
		{"dark", dark, "--bg", &darkBG},
		{"dark", dark, "--surface", &darkSurface},
		{"dark", dark, "--text", &darkText},
	} {
		value, ok := want.props[want.token]
		if !ok {
			t.Fatalf("the %s palette does not declare %s", want.palette, want.token)
		}
		*want.into = value
	}
	return lightBG, darkBG, darkSurface, darkText
}

// TestChromeThemeColourFollowsThePalette proves both documents carry a dark
// default and a light override, in that order. The un-scoped meta comes first so
// a browser that ignores the media attribute still gets the dark-normative
// value; the light one wins only where the media query matches.
func TestChromeThemeColourFollowsThePalette(t *testing.T) {
	lightBG, darkBG, _, _ := chromeColours(t)

	for _, doc := range []struct{ name, path string }{
		{"the layout", "/login"},
		{"the offline document", "/static/offline.html"},
	} {
		rec := get(t, doc.path)
		if rec.Code != 200 {
			t.Fatalf("%s: GET %s = %d, want 200", doc.name, doc.path, rec.Code)
		}
		metas := themeColourMetas(t, rec.Body.String())
		if len(metas) != 2 {
			t.Errorf("%s declares %d theme-color metas, want 2:\n%+v", doc.name, len(metas), metas)
			continue
		}
		if metas[0].media != "" || !strings.EqualFold(metas[0].content, darkBG) {
			t.Errorf("%s first theme-color = %q media=%q, want the un-scoped dark %s", doc.name, metas[0].content, metas[0].media, darkBG)
		}
		if metas[1].media != "(prefers-color-scheme: light)" || !strings.EqualFold(metas[1].content, lightBG) {
			t.Errorf("%s second theme-color = %q media=%q, want the light %s scoped to prefers-color-scheme: light", doc.name, metas[1].content, metas[1].media, lightBG)
		}
	}
}

// TestManifestChromeMatchesDarkWorkspace proves the manifest carries the dark
// workspace for both its colours. A manifest takes one value and cannot follow
// prefers-color-scheme, so the dark-normative choice is recorded in the
// changelog rather than encoded here.
func TestManifestChromeMatchesDarkWorkspace(t *testing.T) {
	_, darkBG, _, _ := chromeColours(t)

	rec := get(t, "/manifest.webmanifest")
	if rec.Code != 200 {
		t.Fatalf("GET /manifest.webmanifest = %d, want 200", rec.Code)
	}
	var m struct {
		ThemeColor      string `json:"theme_color"`
		BackgroundColor string `json:"background_color"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("manifest is not valid JSON: %v", err)
	}
	if !strings.EqualFold(m.ThemeColor, darkBG) {
		t.Errorf("manifest theme_color = %q, want the dark --bg %s", m.ThemeColor, darkBG)
	}
	if !strings.EqualFold(m.BackgroundColor, darkBG) {
		t.Errorf("manifest background_color = %q, want the dark --bg %s", m.BackgroundColor, darkBG)
	}
}

// TestNoLegacyBrowserChromeColour proves the pre-everforest placeholder blue is
// gone from every served document that paints browser chrome, so the tab strip
// and the splash cannot disagree with the palette.
func TestNoLegacyBrowserChromeColour(t *testing.T) {
	const legacy = "#2b6cb0"
	for _, path := range []string{"/login", "/static/offline.html", "/manifest.webmanifest"} {
		rec := get(t, path)
		if rec.Code != 200 {
			t.Fatalf("GET %s = %d, want 200", path, rec.Code)
		}
		if body := strings.ToLower(rec.Body.String()); strings.Contains(body, legacy) {
			t.Errorf("%s still names the legacy chrome colour %s", path, legacy)
		}
	}
}
