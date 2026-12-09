package server_test

import (
	"compress/gzip"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/server"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// immutable is the Cache-Control a content-addressed URL answers with.
const immutable = "public, max-age=31536000, immutable"

// request runs one request through the real handler over static.
func request(t *testing.T, static fs.FS, method, target string, header map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	ren, err := web.New(squaresphere.Templates())
	if err != nil {
		t.Fatalf("parse embedded templates: %v", err)
	}
	req := httptest.NewRequest(method, target, nil)
	for name, value := range header {
		req.Header.Set(name, value)
	}
	rec := httptest.NewRecorder()
	server.New(discardLogger(), ren, static).Handler().ServeHTTP(rec, req)
	return rec
}

// TestStaticAssetsCarryContentValidators proves a static asset answers with a
// content-derived ETag and a revalidating Cache-Control, and that a second
// conditional request for the same URL costs a 304 instead of the body. Finding
// 16: with no validator at all, every navigation re-downloaded the stylesheet.
func TestStaticAssetsCarryContentValidators(t *testing.T) {
	rec := get(t, "/static/app.css")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("no ETag on /static/app.css: a repeat visit cannot revalidate")
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("Cache-Control = %q, want no-cache (store, then always revalidate)", got)
	}
	if got := rec.Header().Get("Vary"); !strings.Contains(got, "Accept-Encoding") {
		t.Errorf("Vary = %q, want Accept-Encoding", got)
	}
	first := rec.Body.Len()
	if first == 0 {
		t.Fatal("the first response carried no body")
	}

	again := request(t, squaresphere.Static(), http.MethodGet, "/static/app.css", map[string]string{"If-None-Match": etag})
	if again.Code != http.StatusNotModified {
		t.Fatalf("conditional status = %d, want 304", again.Code)
	}
	if again.Body.Len() != 0 {
		t.Errorf("304 carried %d body bytes, want none", again.Body.Len())
	}
	if got := again.Header().Get("ETag"); got != etag {
		t.Errorf("304 ETag = %q, want %q", got, etag)
	}
}

// TestStaticAssetETagFollowsContent proves the validator is the file's hash, not
// a constant or a hand-written version: changing the bytes changes the ETag.
func TestStaticAssetETagFollowsContent(t *testing.T) {
	one := request(t, fstest.MapFS{"app.css": {Data: []byte("body{color:red}")}}, http.MethodGet, "/static/app.css", nil)
	two := request(t, fstest.MapFS{"app.css": {Data: []byte("body{color:blue}")}}, http.MethodGet, "/static/app.css", nil)
	if one.Code != http.StatusOK || two.Code != http.StatusOK {
		t.Fatalf("status = %d and %d, want 200", one.Code, two.Code)
	}
	a, b := one.Header().Get("ETag"), two.Header().Get("ETag")
	if a == "" || b == "" {
		t.Fatalf("missing ETag: %q and %q", a, b)
	}
	if a == b {
		t.Errorf("ETag %q is unchanged by a content change, so a browser would serve a stale stylesheet", a)
	}
}

// TestStaticAssetsAreCompressedWhenAccepted proves a text asset is gzipped for a
// client that asks for it, with its own strong validator, and the gzip body is
// exactly the file. No compression middleware exists in this server and no
// reverse proxy compression is documented, so the handler does it.
func TestStaticAssetsAreCompressedWhenAccepted(t *testing.T) {
	source := strings.Repeat("body{color:red}\n", 200)
	static := fstest.MapFS{"app.css": {Data: []byte(source)}}

	plain := request(t, static, http.MethodGet, "/static/app.css", nil)
	packed := request(t, static, http.MethodGet, "/static/app.css", map[string]string{"Accept-Encoding": "gzip"})
	if packed.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", packed.Code)
	}
	if got := packed.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	zr, err := gzip.NewReader(packed.Body)
	if err != nil {
		t.Fatalf("gzip body does not decode: %v", err)
	}
	got, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("read gzip body: %v", err)
	}
	if string(got) != plain.Body.String() {
		t.Errorf("decompressed body differs from the identity response (%d vs %d bytes)", len(got), plain.Body.Len())
	}
	if plain.Header().Get("ETag") == packed.Header().Get("ETag") {
		t.Error("the gzip and identity representations share an ETag; a strong validator must differ per encoding")
	}

	// The gzip representation must also revalidate.
	again := request(t, static, http.MethodGet, "/static/app.css", map[string]string{
		"Accept-Encoding": "gzip",
		"If-None-Match":   packed.Header().Get("ETag"),
	})
	if again.Code != http.StatusNotModified {
		t.Errorf("conditional gzip status = %d, want 304", again.Code)
	}
}

// TestRootAssetsCarryValidators proves the worker and the manifest — served at
// the origin root, outside /static/ — keep their revalidating Cache-Control and
// now carry the same validator, so a repeat visit costs a 304.
func TestRootAssetsCarryValidators(t *testing.T) {
	for _, target := range []string{"/sw.js", "/manifest.webmanifest"} {
		rec := get(t, target)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d, want 200", target, rec.Code)
		}
		if rec.Header().Get("ETag") == "" {
			t.Errorf("%s has no ETag", target)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
			t.Errorf("%s Cache-Control = %q, want no-cache", target, got)
		}
	}
}

// assetURLIn returns the URL the layout emitted for one asset name. The URL is
// read out of the rendered page rather than rebuilt here: the point of the
// change is that the template and the handler share one hash, which a test
// computing its own would not observe.
func assetURLIn(t *testing.T, page, name string) string {
	t.Helper()
	m := regexp.MustCompile(`(?:href|src)="(/static/[0-9a-f]{32}/` + regexp.QuoteMeta(name) + `)"`).FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("the layout does not reference %s through a content-hashed URL:\n%s", name, page)
	}
	return m[1]
}

// TestHashedAssetURLIsImmutable proves the content-addressed URL exists, answers
// the immutable Cache-Control a versioned URL is allowed to claim, and keeps the
// gzip negotiation and Vary the versionless path has. The URL is the one the
// layout emitted, so a template that built its own version could not pass.
func TestHashedAssetURLIsImmutable(t *testing.T) {
	static := squaresphere.Static()
	url := assetURLIn(t, request(t, static, http.MethodGet, "/login", nil).Body.String(), "app.css")

	rec := request(t, static, http.MethodGet, url, map[string]string{"Accept-Encoding": "gzip"})
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s status = %d, want 200", url, rec.Code)
	}
	if got := rec.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Errorf("Cache-Control = %q, want public, max-age=31536000, immutable", got)
	}
	if got := rec.Header().Get("Vary"); !strings.Contains(got, "Accept-Encoding") {
		t.Errorf("Vary = %q, want Accept-Encoding", got)
	}
	if got := rec.Header().Get("ETag"); got == "" {
		t.Error("the hashed URL carries no ETag")
	}
	if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
		t.Errorf("Content-Encoding = %q, want gzip: a hashed URL must still negotiate encoding", got)
	}
	if !strings.HasSuffix(url, "/app.css") {
		t.Errorf("URL %q does not end in the file it names", url)
	}
}

// TestAssetURLChangesWithContent proves the version segment is the file's own
// hash, not a constant: the same page rendered over a changed copy of the
// stylesheet emits a different URL. The real file is never touched.
func TestAssetURLChangesWithContent(t *testing.T) {
	red := fstest.MapFS{"app.css": {Data: []byte("body{color:red}")}}
	blue := fstest.MapFS{"app.css": {Data: []byte("body{color:blue}")}}
	one := assetURLIn(t, request(t, red, http.MethodGet, "/login", nil).Body.String(), "app.css")
	two := assetURLIn(t, request(t, blue, http.MethodGet, "/login", nil).Body.String(), "app.css")
	if one == two {
		t.Fatalf("both stylesheets render as %q, so an immutable URL would pin the old bytes", one)
	}
}

// TestStaleHashedAssetURLRedirects proves a URL left over from an earlier build
// is not a 404: it is sent to the URL that names the current bytes, so a page
// rendered before a restart still styles after one round trip.
func TestStaleHashedAssetURLRedirects(t *testing.T) {
	static := fstest.MapFS{"app.css": {Data: []byte("body{color:red}")}}
	current := assetURLIn(t, request(t, static, http.MethodGet, "/login", nil).Body.String(), "app.css")
	stale := strings.Replace(current, current[len("/static/"):strings.LastIndex(current, "/")], strings.Repeat("0", 32), 1)

	rec := request(t, static, http.MethodGet, stale, nil)
	if rec.Code != http.StatusFound {
		t.Fatalf("GET %s status = %d, want 302 to the current URL", stale, rec.Code)
	}
	if got := rec.Header().Get("Location"); got != current {
		t.Errorf("Location = %q, want %q", got, current)
	}
	// The target is built from the server's own content hash plus the cleaned
	// request path suffix and always starts with the literal /static/, so it can
	// never name a scheme, a host or a protocol-relative //host: the open-redirect
	// shape semgrep flags here is not reachable from this construction.
	loc := rec.Header().Get("Location")
	if !strings.HasPrefix(loc, "/static/") || strings.HasPrefix(loc, "//") {
		t.Errorf("Location = %q, want a same-origin /static/ path", loc)
	}
	for _, smuggled := range []string{"%2f%2f", "%5c", "@"} {
		target := strings.Replace(stale, "/app.css", "/"+smuggled+"evil.example/app.css", 1)
		attempt := request(t, static, http.MethodGet, target, nil)
		if got := attempt.Header().Get("Location"); attempt.Code/100 == 3 && (!strings.HasPrefix(got, "/static/") || strings.HasPrefix(got, "//")) {
			t.Errorf("GET %s redirected off-origin to %q", target, got)
		}
	}
}

// TestVersionedRouteIgnoresADirectoryName proves the version segment is only
// read when it is a hash: a real asset directory (static/icons/) still serves.
func TestVersionedRouteIgnoresADirectoryName(t *testing.T) {
	static := fstest.MapFS{
		"icons/icon-192.png": {Data: []byte("png")},
		"app.css":            {Data: []byte("body{color:red}")},
	}
	rec := request(t, static, http.MethodGet, "/static/icons/icon-192.png", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 for a directory path", rec.Code)
	}
	url := assetURLIn(t, request(t, static, http.MethodGet, "/login", nil).Body.String(), "icons/icon-192.png")
	hashed := request(t, static, http.MethodGet, url, nil)
	if hashed.Code != http.StatusOK {
		t.Fatalf("GET %s status = %d, want 200", url, hashed.Code)
	}
	if got := hashed.Header().Get("Cache-Control"); got != immutable {
		t.Errorf("Cache-Control = %q, want immutable", got)
	}
}

// TestHashedURLOfAMissingFileIs404 proves a hashed URL does not launder a
// missing file into a redirect chain: an unreadable name answers 404 at once.
func TestHashedURLOfAMissingFileIs404(t *testing.T) {
	static := fstest.MapFS{"app.css": {Data: []byte("body{color:red}")}}
	rec := request(t, static, http.MethodGet, "/static/"+strings.Repeat("a", 32)+"/missing.js", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}
