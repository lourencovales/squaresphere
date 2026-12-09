package addressbook

import (
	"bytes"
	"encoding/base64"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/dav"
)

// davRecorder records every request a test DAV server handled, so a test can
// assert which method reached a path (notably that a redirect kept PROPFIND)
// and that an Extended MKCOL carried an address book resourcetype.
type davRecorder struct {
	mu       sync.Mutex
	requests []davRequest
}

type davRequest struct {
	method string
	path   string
	depth  string
	auth   string
	body   string
}

func (r *davRecorder) record(req *http.Request, body []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.requests = append(r.requests, davRequest{
		method: req.Method,
		path:   req.URL.Path,
		depth:  req.Header.Get("Depth"),
		auth:   req.Header.Get("Authorization"),
		body:   string(body),
	})
}

func (r *davRecorder) authFor(path string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, req := range r.requests {
		if req.path == path {
			return req.auth
		}
	}
	return ""
}

func (r *davRecorder) methodFor(path string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, req := range r.requests {
		if req.path == path {
			return req.method
		}
	}
	return ""
}

func (r *davRecorder) bodyFor(method, path string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, req := range r.requests {
		if req.path == path && req.method == method {
			return req.body
		}
	}
	return ""
}

// startDAVServer starts an httptest server that records each request before
// passing it to handler.
func startDAVServer(t *testing.T, handler http.HandlerFunc) (*httptest.Server, *davRecorder) {
	t.Helper()
	rec := &davRecorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		rec.record(r, body)
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, rec
}

// writeMultiStatus writes a DAV multistatus response with the given body.
func writeMultiStatus(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", `application/xml; charset="utf-8"`)
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = io.WriteString(w, body)
}

const (
	principalMultistatus = `<?xml version="1.0" encoding="utf-8"?>
<d:multistatus xmlns:d="DAV:">
  <d:response>
    <d:href>/dav/</d:href>
    <d:propstat>
      <d:prop>
        <d:current-user-principal><d:href>/dav/users/alice/</d:href></d:current-user-principal>
      </d:prop>
      <d:status>HTTP/1.1 200 OK</d:status>
    </d:propstat>
  </d:response>
</d:multistatus>`

	homeSetMultistatus = `<?xml version="1.0" encoding="utf-8"?>
<d:multistatus xmlns:d="DAV:" xmlns:card="urn:ietf:params:xml:ns:carddav">
  <d:response>
    <d:href>/dav/users/alice/</d:href>
    <d:propstat>
      <d:prop>
        <card:addressbook-home-set><d:href>/dav/addressbooks/alice/</d:href></card:addressbook-home-set>
      </d:prop>
      <d:status>HTTP/1.1 200 OK</d:status>
    </d:propstat>
  </d:response>
</d:multistatus>`

	booksMultistatus = `<?xml version="1.0" encoding="utf-8"?>
<d:multistatus xmlns:d="DAV:" xmlns:card="urn:ietf:params:xml:ns:carddav">
  <d:response>
    <d:href>/dav/addressbooks/alice/</d:href>
    <d:propstat>
      <d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop>
      <d:status>HTTP/1.1 200 OK</d:status>
    </d:propstat>
  </d:response>
  <d:response>
    <d:href>/dav/addressbooks/alice/default/</d:href>
    <d:propstat>
      <d:prop><d:resourcetype><d:collection/><card:addressbook/></d:resourcetype></d:prop>
      <d:status>HTTP/1.1 200 OK</d:status>
    </d:propstat>
  </d:response>
</d:multistatus>`

	// radicalePrincipalMultistatus answers current-user-principal for a
	// Radicale-style deployment rooted at /radicale/.
	radicalePrincipalMultistatus = `<?xml version="1.0" encoding="utf-8"?>
<d:multistatus xmlns:d="DAV:">
  <d:response>
    <d:href>/radicale/</d:href>
    <d:propstat>
      <d:prop>
        <d:current-user-principal><d:href>/radicale/test1/</d:href></d:current-user-principal>
      </d:prop>
      <d:status>HTTP/1.1 200 OK</d:status>
    </d:propstat>
  </d:response>
</d:multistatus>`
)

// radicaleChildrenMultistatus enumerates the principal's children: always the
// principal itself, plus the given address book when book is non-empty.
func radicaleChildrenMultistatus(book string) string {
	bookResponse := ""
	if book != "" {
		bookResponse = `
  <d:response>
    <d:href>` + book + `</d:href>
    <d:propstat>
      <d:prop><d:resourcetype><d:collection/><card:addressbook/></d:resourcetype></d:prop>
      <d:status>HTTP/1.1 200 OK</d:status>
    </d:propstat>
  </d:response>`
	}
	return `<?xml version="1.0" encoding="utf-8"?>
<d:multistatus xmlns:d="DAV:" xmlns:card="urn:ietf:params:xml:ns:carddav">
  <d:response>
    <d:href>/radicale/test1/</d:href>
    <d:propstat>
      <d:prop><d:resourcetype><d:collection/><d:principal/></d:resourcetype></d:prop>
      <d:status>HTTP/1.1 200 OK</d:status>
    </d:propstat>
  </d:response>` + bookResponse + `
</d:multistatus>`
}

// TestDiscoveryUsesAddressBookHomeSet exercises the standard RFC 6764/6352
// chain on a server that exposes addressbook-home-set, and proves the
// .well-known redirect re-issued the PROPFIND rather than letting Go downgrade
// it to GET.
func TestDiscoveryUsesAddressBookHomeSet(t *testing.T) {
	srv, rec := startDAVServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/.well-known/carddav":
			http.Redirect(w, r, "/dav/", http.StatusFound)
		case r.URL.Path == "/dav/":
			writeMultiStatus(w, principalMultistatus)
		case r.URL.Path == "/dav/users/alice/":
			writeMultiStatus(w, homeSetMultistatus)
		case r.URL.Path == "/dav/addressbooks/alice/":
			writeMultiStatus(w, booksMultistatus)
		default:
			http.NotFound(w, r)
		}
	})

	store := NewFactory(srv.URL).ForUser("alice", "s3cret").(*client)
	book, err := store.addressBook(t.Context())
	if err != nil {
		t.Fatalf("addressBook: %v", err)
	}
	if book != "/dav/addressbooks/alice/default/" {
		t.Fatalf("addressBook = %q, want /dav/addressbooks/alice/default/", book)
	}
	if got := rec.methodFor("/dav/"); got != "PROPFIND" {
		t.Errorf("follow-up request after .well-known redirect used %q, want PROPFIND", got)
	}

	// Discovery must authenticate with the session's mail credentials over
	// basic auth, exactly like the CRUD client.
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("alice:s3cret"))
	if got := rec.authFor("/dav/"); got != wantAuth {
		t.Errorf("discovery Authorization = %q, want %q", got, wantAuth)
	}
}

// TestDiscoveryFallsBackToPrincipalChildrenWhenHomeSetMissing exercises the
// Radicale shape: the principal answers 404 for addressbook-home-set, so the
// address book is found by enumerating the principal's children at Depth: 1.
func TestDiscoveryFallsBackToPrincipalChildrenWhenHomeSetMissing(t *testing.T) {
	srv, _ := startDAVServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/.well-known/carddav":
			http.Redirect(w, r, "/radicale/", http.StatusFound)
		case r.URL.Path == "/radicale/":
			writeMultiStatus(w, radicalePrincipalMultistatus)
		case r.URL.Path == "/radicale/test1/" && r.Header.Get("Depth") == "0":
			// Radicale does not expose addressbook-home-set at the principal.
			http.NotFound(w, r)
		case r.URL.Path == "/radicale/test1/" && r.Header.Get("Depth") == "1":
			writeMultiStatus(w, radicaleChildrenMultistatus("/radicale/test1/contacts/"))
		default:
			http.NotFound(w, r)
		}
	})

	store := NewFactory(srv.URL).ForUser("test1", "s3cret").(*client)
	book, err := store.addressBook(t.Context())
	if err != nil {
		t.Fatalf("addressBook: %v", err)
	}
	if book != "/radicale/test1/contacts/" {
		t.Fatalf("addressBook = %q, want /radicale/test1/contacts/", book)
	}
}

// TestDiscoveryCreatesAddressBookWhenMissing proves that when no address book
// collection exists, discovery creates one with an Extended MKCOL carrying the
// collection + addressbook resourcetype, then uses it.
func TestDiscoveryCreatesAddressBookWhenMissing(t *testing.T) {
	var created bool
	srv, rec := startDAVServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/.well-known/carddav":
			http.Redirect(w, r, "/radicale/", http.StatusFound)
		case r.URL.Path == "/radicale/":
			writeMultiStatus(w, radicalePrincipalMultistatus)
		case r.URL.Path == "/radicale/test1/" && r.Header.Get("Depth") == "0":
			http.NotFound(w, r)
		case r.URL.Path == "/radicale/test1/" && r.Header.Get("Depth") == "1":
			book := ""
			if created {
				book = "/radicale/test1/contacts/"
			}
			writeMultiStatus(w, radicaleChildrenMultistatus(book))
		case r.URL.Path == "/radicale/test1/contacts/" && r.Method == "MKCOL":
			created = true
			w.WriteHeader(http.StatusCreated)
		default:
			http.NotFound(w, r)
		}
	})

	store := NewFactory(srv.URL).ForUser("test1", "s3cret").(*client)
	book, err := store.addressBook(t.Context())
	if err != nil {
		t.Fatalf("addressBook: %v", err)
	}
	if book != "/radicale/test1/contacts/" {
		t.Fatalf("addressBook = %q, want /radicale/test1/contacts/", book)
	}
	body := rec.bodyFor("MKCOL", "/radicale/test1/contacts/")
	if !strings.Contains(body, "addressbook") || !strings.Contains(body, "collection") {
		t.Errorf("Extended MKCOL body lacks addressbook/collection resourcetype: %s", body)
	}
	if !strings.Contains(body, "<d:displayname>contacts</d:displayname>") {
		t.Errorf("Extended MKCOL body lacks displayname: %s", body)
	}
}

// TestDiscoveryTreatsExistingCollectionAsIdempotent proves a slow MKCOL race
// (405 already exists) is handled by re-discovering rather than failing.
func TestDiscoveryTreatsExistingCollectionAsIdempotent(t *testing.T) {
	srv, _ := startDAVServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/.well-known/carddav":
			http.Redirect(w, r, "/radicale/", http.StatusFound)
		case r.URL.Path == "/radicale/":
			writeMultiStatus(w, radicalePrincipalMultistatus)
		case r.URL.Path == "/radicale/test1/" && r.Header.Get("Depth") == "0":
			http.NotFound(w, r)
		case r.URL.Path == "/radicale/test1/" && r.Header.Get("Depth") == "1":
			// The book exists but was not listed on the first enumeration.
			writeMultiStatus(w, radicaleChildrenMultistatus("/radicale/test1/contacts/"))
		case r.URL.Path == "/radicale/test1/contacts/" && r.Method == "MKCOL":
			w.WriteHeader(http.StatusMethodNotAllowed)
		default:
			http.NotFound(w, r)
		}
	})

	store := NewFactory(srv.URL).ForUser("test1", "s3cret").(*client)
	book, err := store.addressBook(t.Context())
	if err != nil {
		t.Fatalf("addressBook: %v", err)
	}
	if book != "/radicale/test1/contacts/" {
		t.Fatalf("addressBook = %q, want /radicale/test1/contacts/", book)
	}
}

// TestDiscoveryFallsBackObservablyWhenMKCOLRefused proves a server that
// refuses to create the collection surfaces the fallback: the configured path
// is used and a warning is logged rather than silently serving an empty book.
func TestDiscoveryFallsBackObservablyWhenMKCOLRefused(t *testing.T) {
	srv, _ := startDAVServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/.well-known/carddav":
			http.Redirect(w, r, "/radicale/", http.StatusFound)
		case r.URL.Path == "/radicale/":
			writeMultiStatus(w, radicalePrincipalMultistatus)
		case r.URL.Path == "/radicale/test1/" && r.Header.Get("Depth") == "0":
			http.NotFound(w, r)
		case r.URL.Path == "/radicale/test1/" && r.Header.Get("Depth") == "1":
			writeMultiStatus(w, radicaleChildrenMultistatus(""))
		case r.URL.Path == "/radicale/test1/contacts/" && r.Method == "MKCOL":
			http.Error(w, "read-only", http.StatusForbidden)
		default:
			http.NotFound(w, r)
		}
	})

	var logs bytes.Buffer
	factory := NewFactory(srv.URL).WithLogger(slog.New(slog.NewTextHandler(&logs, nil)))
	store := factory.ForUser("test1", "s3cret").(*client)

	book, err := store.addressBook(t.Context())
	if err != nil {
		t.Fatalf("addressBook: %v", err)
	}
	if book != "/" {
		t.Fatalf("addressBook = %q, want the configured-path fallback /", book)
	}
	if !strings.Contains(logs.String(), "falling back") {
		t.Errorf("fallback was not logged: %s", logs.String())
	}
}

// TestJoinCollectionPath covers the path joining used for the created
// collection: a trailing slash is inserted, an existing one is not doubled.
// TestDiscoveryRefusesCrossOriginRedirect proves the .well-known redirect is not
// followed off the configured origin, so basic auth is never replayed elsewhere.
// Discovery falls back to the configured path (nil error), but the other host
// must never be contacted.
func TestDiscoveryRefusesCrossOriginRedirect(t *testing.T) {
	var otherHits atomic.Int64
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		otherHits.Add(1)
		writeMultiStatus(w, principalMultistatus)
	}))
	defer other.Close()

	srv, _ := startDAVServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/carddav" {
			http.Redirect(w, r, other.URL+"/dav/", http.StatusFound)
			return
		}
		http.NotFound(w, r)
	})

	store := NewFactory(srv.URL).ForUser("alice", "s3cret").(*client)
	if _, err := store.addressBook(t.Context()); err != nil {
		t.Fatalf("addressBook: %v", err)
	}
	if n := otherHits.Load(); n != 0 {
		t.Errorf("cross-origin host was contacted %d time(s); basic auth must not be replayed off-origin", n)
	}
}

func TestJoinCollectionPath(t *testing.T) {
	for _, tc := range []struct {
		parent, name, want string
	}{
		{"/radicale/test1/", "contacts", "/radicale/test1/contacts/"},
		{"/radicale/test1", "contacts", "/radicale/test1/contacts/"},
		{"/dav/addressbooks/alice/", "work", "/dav/addressbooks/alice/work/"},
	} {
		if got := dav.JoinCollectionPath(tc.parent, tc.name); got != tc.want {
			t.Errorf("joinCollectionPath(%q, %q) = %q, want %q", tc.parent, tc.name, got, tc.want)
		}
	}
}
