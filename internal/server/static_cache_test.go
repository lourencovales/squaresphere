package server_test

import (
	"compress/gzip"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"git.assilvestrar.club/lourenco/webmail"
	"git.assilvestrar.club/lourenco/webmail/internal/server"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
)

// request runs one request through the real handler over static.
func request(t *testing.T, static fs.FS, method, target string, header map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	ren, err := web.New(webmail.Templates())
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

	again := request(t, webmail.Static(), http.MethodGet, "/static/app.css", map[string]string{"If-None-Match": etag})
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
