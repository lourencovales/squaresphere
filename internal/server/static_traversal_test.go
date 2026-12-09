package server_test

// This file pins the /static/ path handling against traversal, answering the
// semgrep filepath-clean-misuse finding at routes.go's path.Clean with evidence
// rather than a fix. Two layers make traversal impossible and each is tested
// separately:
//
//   - path.Clean on the request path reduces it to a clean, absolute path, and an
//     absolute clean never keeps a ".." segment, so the name handed to the asset
//     FS is always relative to the asset root;
//   - the read goes through io/fs, whose every stdlib implementation (embed.FS in
//     production, fstest.MapFS and os.DirFS in tests) refuses a name that is not
//     fs.ValidPath, so even a name that did contain ".." could not be opened.

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere"
)

// resolveCanonical runs one GET and follows at most one same-origin redirect.
// net/http's ServeMux canonicalises an unclean path (a 307 to the cleaned path)
// before the /static/ handler sees it, so a traversal target arrives either
// already cleaned or percent-encoded; the test asserts what the browser ends up
// with.
func resolveCanonical(t *testing.T, static fs.FS, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := request(t, static, http.MethodGet, target, nil)
	if rec.Code/100 != 3 {
		return rec
	}
	loc := rec.Header().Get("Location")
	if !strings.HasPrefix(loc, "/") || strings.HasPrefix(loc, "//") {
		t.Fatalf("GET %s redirected off-origin to %q", target, loc)
	}
	return request(t, static, http.MethodGet, loc, nil)
}

// TestStaticAssetsRefuseTraversal proves no request to /static/ can name a file
// outside the embedded tree: every spelling of a traversal -- plain, percent-
// encoded, double-encoded, backslashed, with a NUL byte, behind a well-formed
// version segment -- ends in 404, never a 200 and never a directory listing.
func TestStaticAssetsRefuseTraversal(t *testing.T) {
	targets := []string{
		"/static/../../../../etc/passwd",
		"/static/%2e%2e%2f%2e%2e%2fetc/passwd",
		"/static/%2E%2E/%2E%2E/etc/passwd",
		"/static/..%2f..%2fetc/passwd",
		"/static/%252e%252e%252fetc/passwd",
		`/static/..\..\etc\passwd`,
		"/static/00000000000000000000000000000000/../../etc/passwd",
		"/static/00000000000000000000000000000000/..%2f..%2fetc/passwd",
		"/static/%00app.css",
		"/static//etc/passwd",
	}
	for _, target := range targets {
		rec := resolveCanonical(t, squaresphere.Static(), target)
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s status = %d, want 404", target, rec.Code)
		}
		if body := rec.Body.String(); strings.Contains(body, "root:") {
			t.Errorf("GET %s served the contents of /etc/passwd: %q", target, body)
		}
	}
}

// unvalidatedFS is an fs.FS that maps names literally instead of refusing one
// that is not fs.ValidPath: it stands in for a backend whose lookup resolves
// "..", which the stdlib FS types all refuse before any read happens. It exists
// so the clean in serveStatic can be shown to be load-bearing on its own.
type unvalidatedFS map[string]string

var _ fs.ReadFileFS = unvalidatedFS{}

func (f unvalidatedFS) Open(name string) (fs.File, error) {
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
}

func (f unvalidatedFS) ReadFile(name string) ([]byte, error) {
	content, ok := f[name]
	if !ok {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	return []byte(content), nil
}

// TestStaticAssetsCleanBeforeTheLookup proves the path clean, not the FS's own
// name validation, is what stops a traversal: the key is reached only if the
// request name keeps its ".." segments. The version-segment spelling matters --
// a ".." prefix is refused by serveStatic's own guard, while ".." behind a
// well-formed hash is not, so the clean is the only layer covering it.
func TestStaticAssetsCleanBeforeTheLookup(t *testing.T) {
	const secret = "outside-the-asset-root"
	static := unvalidatedFS{
		"app.css":               "body{color:red}",
		"../../secret.txt":      secret,
		"../../../etc/passwd":   "root:x:0:0:root:/root:/bin/sh\n",
		"x/../../secret.txt":    secret,
		"x/../../../etc/passwd": "root:x:0:0:root:/root:/bin/sh\n",
		"00000000000000000000000000000000/../../secret.txt": secret,
	}
	for _, target := range []string{
		"/static/%2e%2e%2f..%2fsecret.txt",
		"/static/x/..%2f..%2fsecret.txt",
		"/static/x/..%2f..%2f..%2fetc/passwd",
		"/static/00000000000000000000000000000000/..%2f..%2fsecret.txt",
		"/static/00000000000000000000000000000000/..%2f..%2f..%2fetc/passwd",
	} {
		rec := resolveCanonical(t, static, target)
		if rec.Code == http.StatusOK {
			t.Errorf("GET %s status = 200, want a refusal", target)
		}
		for _, leaked := range []string{secret, "root:"} {
			if strings.Contains(rec.Body.String(), leaked) {
				t.Errorf("GET %s served a file outside the asset root: %q", target, rec.Body.String())
			}
		}
	}

	served := request(t, static, http.MethodGet, "/static/app.css", nil)
	if served.Code != http.StatusOK || served.Body.String() != "body{color:red}" {
		t.Fatalf("GET /static/app.css = %d %q, want 200 with the asset", served.Code, served.Body.String())
	}
}

// TestStaticAssetsServeUnderAPlainDirectory keeps the two tests above honest
// about a directory-backed FS, which the compatibility tests build from
// testdata: os.DirFS enforces fs.ValidPath itself, and the clean means it is
// never asked to resolve a "..".
func TestStaticAssetsServeUnderAPlainDirectory(t *testing.T) {
	root := t.TempDir()
	staticDir := filepath.Join(root, "static")
	if err := os.MkdirAll(staticDir, 0o755); err != nil {
		t.Fatalf("make static dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(staticDir, "app.css"), []byte("body{color:red}"), 0o644); err != nil {
		t.Fatalf("write asset: %v", err)
	}
	const secret = "outside-the-asset-root"
	if err := os.WriteFile(filepath.Join(root, "secret.txt"), []byte(secret), 0o644); err != nil {
		t.Fatalf("write sibling: %v", err)
	}
	static := os.DirFS(staticDir)

	for _, target := range []string{"/static/%2e%2e/secret.txt", "/static/..%2fsecret.txt"} {
		rec := resolveCanonical(t, static, target)
		if rec.Code == http.StatusOK || strings.Contains(rec.Body.String(), secret) {
			t.Errorf("GET %s reached outside the asset root: %d %q", target, rec.Code, rec.Body.String())
		}
	}
	served := request(t, static, http.MethodGet, "/static/app.css", nil)
	if served.Code != http.StatusOK {
		t.Fatalf("GET /static/app.css status = %d, want 200", served.Code)
	}
}
