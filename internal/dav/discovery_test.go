package dav

import (
	"encoding/xml"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// fakeDAV is a scripted DAV server. Routes are keyed on "METHOD path"; a
// missing route answers 404. It records every request line so a test can prove
// that PROPFIND survived a redirect (net/http would otherwise rewrite it).
type fakeDAV struct {
	routes map[string]http.HandlerFunc
	seen   []string
}

func newFakeDAV(routes map[string]http.HandlerFunc) (*fakeDAV, *httptest.Server) {
	f := &fakeDAV{routes: routes}
	srv := httptest.NewServer(f)
	return f, srv
}

func (f *fakeDAV) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.seen = append(f.seen, r.Method+" "+r.URL.Path)
	h, ok := f.routes[r.Method+" "+r.URL.Path]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	h(w, r)
}

func (f *fakeDAV) saw(r *testing.T, line string) {
	r.Helper()
	for _, s := range f.seen {
		if s == line {
			return
		}
	}
	r.Errorf("server never saw %q; it saw %v", line, f.seen)
}

// testCollection is the CardDAV shape discovery is exercised with.
func testCollection() Collection {
	return Collection{
		HomeSetProp:    "addressbook-home-set",
		HomeSetNS:      "urn:ietf:params:xml:ns:carddav",
		ResourceMarker: "addressbook",
		MKCOLBody:      func(string) []byte { return []byte(`<mkcol/>`) },
	}
}

func newDiscoverer(t *testing.T, srv *httptest.Server, configured string) Discoverer {
	t.Helper()
	wellKnown, err := url.Parse(srv.URL + "/.well-known/carddav")
	if err != nil {
		t.Fatal(err)
	}
	conf, err := url.Parse(configured)
	if err != nil {
		t.Fatal(err)
	}
	return Discoverer{
		// Redirects are followed by hand: the Discoverer must see each 3xx.
		HTTP:       &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		WellKnown:  wellKnown,
		Configured: conf,
		Collection: testCollection(),
		Name:       "contacts",
	}
}

// --- multistatus builders -------------------------------------------------

func multiStatus(inner string) string {
	return `<?xml version="1.0" encoding="utf-8"?><d:multistatus xmlns:d="DAV:" ` +
		`xmlns:card="urn:ietf:params:xml:ns:carddav">` + inner + `</d:multistatus>`
}

func principalAndHome(href, principal, home string) string {
	return `<d:response><d:href>` + href + `</d:href><d:propstat><d:prop>` +
		`<d:current-user-principal><d:href>` + principal + `</d:href></d:current-user-principal>` +
		`<card:addressbook-home-set><d:href>` + home + `</d:href></card:addressbook-home-set>` +
		`</d:prop></d:propstat></d:response>`
}

func collectionAt(href string) string {
	return `<d:response><d:href>` + href + `</d:href><d:propstat><d:prop>` +
		`<d:resourcetype><d:collection/><card:addressbook/></d:resourcetype>` +
		`</d:prop></d:propstat></d:response>`
}

func propfind(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

func redirect(to string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", to)
		w.WriteHeader(http.StatusMovedPermanently)
	}
}

// multiStatusHandler answers a PROPFIND with a real 207. Discovery rejects any
// other status, so a fixture that forgets the status is a fixture bug.
func multiStatusHandler(body func(*http.Request) string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", `text/xml; charset="utf-8"`)
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(body(r)))
	}
}

// stubClient is a gowebdav.HTTPClient returning crafted responses, so paths a
// real *http.Client cannot produce stay reachable and tested: net/http parses
// the Location header itself before any CheckRedirect hook runs, so a malformed
// Location never reaches the Discoverer through a real client.
type stubClient struct {
	do func(*http.Request) (*http.Response, error)
}

func (s stubClient) Do(r *http.Request) (*http.Response, error) { return s.do(r) }

func stubResponse(status int, location string) *http.Response {
	h := http.Header{}
	if location != "" {
		h.Set("Location", location)
	}
	return &http.Response{StatusCode: status, Header: h, Body: http.NoBody}
}

// --- discovery walks ------------------------------------------------------

func TestEnsureDiscoversExistingCollection(t *testing.T) {
	f, srv := newFakeDAV(map[string]http.HandlerFunc{
		"PROPFIND /.well-known/carddav": redirect("/radicale/user/"),
		"PROPFIND /radicale/user/": multiStatusHandler(func(r *http.Request) string {
			if r.Header.Get("Depth") == "1" {
				return multiStatus(collectionAt("/radicale/user/contacts/"))
			}
			return multiStatus(principalAndHome("/radicale/user/", "/radicale/user/", "/radicale/user/"))
		}),
	})
	defer srv.Close()

	d := newDiscoverer(t, srv, srv.URL+"/radicale/")
	got, err := d.Ensure(t.Context())
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if want := "/radicale/user/contacts/"; got != want {
		t.Errorf("Ensure = %q, want %q", got, want)
	}
	// The load-bearing behaviour: PROPFIND is re-issued, not downgraded to GET.
	f.saw(t, "PROPFIND /.well-known/carddav")
	f.saw(t, "PROPFIND /radicale/user/")
}

func TestEnsureUsesConfiguredWhenWellKnownUnreachable(t *testing.T) {
	_, srv := newFakeDAV(map[string]http.HandlerFunc{
		// No /.well-known route: it answers 404.
		"PROPFIND /radicale/": multiStatusHandler(func(r *http.Request) string {
			if r.Header.Get("Depth") == "1" {
				return multiStatus(collectionAt("/radicale/contacts/"))
			}
			return multiStatus(principalAndHome("/radicale/", "/radicale/", "/radicale/"))
		}),
	})
	defer srv.Close()

	d := newDiscoverer(t, srv, srv.URL+"/radicale/")
	got, err := d.Ensure(t.Context())
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if want := "/radicale/contacts/"; got != want {
		t.Errorf("Ensure = %q, want %q", got, want)
	}
}

func TestHomeSetFallsBackToPrincipalWhenPropertyAbsent(t *testing.T) {
	_, srv := newFakeDAV(map[string]http.HandlerFunc{
		"PROPFIND /.well-known/carddav": redirect("/radicale/user/"),
		"PROPFIND /radicale/user/": propfind(http.StatusMultiStatus, multiStatus(
			`<d:response><d:href>/radicale/user/</d:href><d:propstat><d:prop>`+
				`<d:current-user-principal><d:href>/radicale/user/</d:href></d:current-user-principal>`+
				`</d:prop></d:propstat></d:response>`)),
	})
	defer srv.Close()

	d := newDiscoverer(t, srv, srv.URL+"/radicale/")
	got, err := d.HomeSet(t.Context())
	if err != nil {
		t.Fatalf("HomeSet: %v", err)
	}
	if want := "/radicale/user/"; got != want {
		t.Errorf("HomeSet = %q, want the principal itself %q", got, want)
	}
}

func TestHomeSetErrNoCollectionWhenNoPrincipal(t *testing.T) {
	_, srv := newFakeDAV(nil) // every route 404s
	defer srv.Close()

	d := newDiscoverer(t, srv, srv.URL+"/radicale/")
	if _, err := d.HomeSet(t.Context()); !errors.Is(err, ErrNoCollection) {
		t.Fatalf("HomeSet error = %v, want ErrNoCollection", err)
	}
}

func TestEnsureCreatesCollectionWhenNoneExist(t *testing.T) {
	created := false
	_, srv := newFakeDAV(map[string]http.HandlerFunc{
		"PROPFIND /.well-known/carddav": redirect("/radicale/user/"),
		"PROPFIND /radicale/user/": multiStatusHandler(func(r *http.Request) string {
			if r.Header.Get("Depth") == "1" && created {
				return multiStatus(collectionAt("/radicale/user/contacts/"))
			}
			if r.Header.Get("Depth") == "1" {
				return multiStatus("")
			}
			return multiStatus(principalAndHome("/radicale/user/", "/radicale/user/", "/radicale/user/"))
		}),
		"MKCOL /radicale/user/contacts/": func(w http.ResponseWriter, _ *http.Request) {
			created = true
			w.WriteHeader(http.StatusCreated)
		},
	})
	defer srv.Close()

	d := newDiscoverer(t, srv, srv.URL+"/radicale/")
	got, err := d.Ensure(t.Context())
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	// The server's own view of the new collection is preferred when it enumerates.
	if want := "/radicale/user/contacts/"; got != want {
		t.Errorf("Ensure = %q, want %q", got, want)
	}
}

func TestCreateReturnsPathWhenServerDoesNotEnumerate(t *testing.T) {
	_, srv := newFakeDAV(map[string]http.HandlerFunc{
		"PROPFIND /.well-known/carddav": redirect("/radicale/user/"),
		"PROPFIND /radicale/user/": multiStatusHandler(func(r *http.Request) string {
			if r.Header.Get("Depth") == "1" {
				return multiStatus("")
			}
			return multiStatus(principalAndHome("/radicale/user/", "/radicale/user/", "/radicale/user/"))
		}),
		"MKCOL /radicale/user/contacts/": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusCreated)
		},
	})
	defer srv.Close()

	d := newDiscoverer(t, srv, srv.URL+"/radicale/")
	got, err := d.Create(t.Context(), "/radicale/user/")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if want := "/radicale/user/contacts/"; got != want {
		t.Errorf("Create = %q, want the constructed path %q", got, want)
	}
}

func TestCreateTreatsExistingCollectionAsIdempotent(t *testing.T) {
	_, srv := newFakeDAV(map[string]http.HandlerFunc{
		"PROPFIND /radicale/user/": multiStatusHandler(func(r *http.Request) string {
			if r.Header.Get("Depth") == "1" {
				return multiStatus(collectionAt("/radicale/user/contacts/"))
			}
			return multiStatus(principalAndHome("/radicale/user/", "/radicale/user/", "/radicale/user/"))
		}),
		// MKCOL on an existing resource answers 405.
		"MKCOL /radicale/user/contacts/": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusMethodNotAllowed)
		},
	})
	defer srv.Close()

	d := newDiscoverer(t, srv, srv.URL+"/radicale/")
	got, err := d.Create(t.Context(), "/radicale/user/")
	if err != nil {
		t.Fatalf("Create on an existing collection must not fail: %v", err)
	}
	if want := "/radicale/user/contacts/"; got != want {
		t.Errorf("Create = %q, want %q", got, want)
	}
}

func TestCreateErrorsWhenExistingCollectionIsNotDiscoverable(t *testing.T) {
	_, srv := newFakeDAV(map[string]http.HandlerFunc{
		"PROPFIND /radicale/user/": propfind(http.StatusMultiStatus, multiStatus("")),
		"MKCOL /radicale/user/contacts/": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusMethodNotAllowed)
		},
	})
	defer srv.Close()

	d := newDiscoverer(t, srv, srv.URL+"/radicale/")
	_, err := d.Create(t.Context(), "/radicale/user/")
	if err == nil {
		t.Fatal("Create must fail when the collection exists but cannot be found")
	}
	if !strings.Contains(err.Error(), "already exists but was not discovered") {
		t.Errorf("error = %v, want the not-discovered message", err)
	}
}

func TestCreateErrorsOnUnexpectedStatus(t *testing.T) {
	_, srv := newFakeDAV(map[string]http.HandlerFunc{
		"MKCOL /radicale/user/contacts/": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		},
	})
	defer srv.Close()

	d := newDiscoverer(t, srv, srv.URL+"/radicale/")
	_, err := d.Create(t.Context(), "/radicale/user/")
	if err == nil {
		t.Fatal("Create must fail on a 403")
	}
	if !strings.Contains(err.Error(), "Forbidden") {
		t.Errorf("error = %v, want it to name the status", err)
	}
}

// --- the redirect and failure paths --------------------------------------

// TestPropFindRefusesCrossOriginRedirect is the T11 mitigation: discovery
// replays basic auth on re-issue, so a redirect off the configured origin could
// hand the user's credentials to an arbitrary host. Tested directly because it
// is the SSRF boundary.
func TestPropFindRefusesCrossOriginRedirect(t *testing.T) {
	_, srv := newFakeDAV(map[string]http.HandlerFunc{
		"PROPFIND /.well-known/carddav": redirect("http://evil.example/steal"),
	})
	defer srv.Close()

	d := newDiscoverer(t, srv, srv.URL+"/radicale/")
	err := d.propFindAt(t, d.WellKnown)
	if err == nil {
		t.Fatal("a cross-origin redirect must be refused")
	}
	if !strings.Contains(err.Error(), "refusing cross-origin redirect") {
		t.Errorf("error = %v, want the cross-origin refusal", err)
	}
}

func TestPropFindRedirectWithoutLocation(t *testing.T) {
	_, srv := newFakeDAV(map[string]http.HandlerFunc{
		"PROPFIND /.well-known/carddav": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusFound)
		},
	})
	defer srv.Close()

	d := newDiscoverer(t, srv, srv.URL+"/radicale/")
	err := d.propFindAt(t, d.WellKnown)
	if err == nil || !strings.Contains(err.Error(), "redirect without Location") {
		t.Fatalf("error = %v, want the missing-Location error", err)
	}
}

func TestPropFindStopsOnRedirectLoop(t *testing.T) {
	_, srv := newFakeDAV(map[string]http.HandlerFunc{
		"PROPFIND /.well-known/carddav": redirect("/loop"),
		"PROPFIND /loop":                redirect("/loop"),
	})
	defer srv.Close()

	d := newDiscoverer(t, srv, srv.URL+"/radicale/")
	err := d.propFindAt(t, d.WellKnown)
	if err == nil || !strings.Contains(err.Error(), "too many redirects") {
		t.Fatalf("error = %v, want the redirect bound to fire", err)
	}
}

func TestPropFindRejectsBadLocation(t *testing.T) {
	wellKnown, err := url.Parse("https://dav.example/.well-known/carddav")
	if err != nil {
		t.Fatal(err)
	}
	d := Discoverer{
		HTTP: stubClient{do: func(*http.Request) (*http.Response, error) {
			return stubResponse(http.StatusMovedPermanently, "://not-a-url"), nil
		}},
		WellKnown:  wellKnown,
		Collection: testCollection(),
	}
	err = d.propFindAt(t, wellKnown)
	if err == nil || !strings.Contains(err.Error(), "bad Location") {
		t.Fatalf("error = %v, want the bad-Location error", err)
	}
}

func TestPropFindRejectsNonMultiStatus(t *testing.T) {
	_, srv := newFakeDAV(map[string]http.HandlerFunc{
		"PROPFIND /.well-known/carddav": propfind(http.StatusOK, "not a multistatus"),
	})
	defer srv.Close()

	d := newDiscoverer(t, srv, srv.URL+"/radicale/")
	err := d.propFindAt(t, d.WellKnown)
	if err == nil || !strings.Contains(err.Error(), "200 OK") {
		t.Fatalf("error = %v, want the status named", err)
	}
}

func TestPropFindRejectsUndecodableBody(t *testing.T) {
	_, srv := newFakeDAV(map[string]http.HandlerFunc{
		"PROPFIND /.well-known/carddav": propfind(http.StatusMultiStatus, "<d:multistatus><unclosed>"),
	})
	defer srv.Close()

	d := newDiscoverer(t, srv, srv.URL+"/radicale/")
	err := d.propFindAt(t, d.WellKnown)
	if err == nil || !strings.Contains(err.Error(), "decode PROPFIND") {
		t.Fatalf("error = %v, want the decode error", err)
	}
}

func TestPropFindReportsTransportError(t *testing.T) {
	wellKnown, err := url.Parse("https://dav.example/.well-known/carddav")
	if err != nil {
		t.Fatal(err)
	}
	d := Discoverer{
		HTTP: stubClient{do: func(*http.Request) (*http.Response, error) {
			return nil, errors.New("connection refused")
		}},
		WellKnown: wellKnown,
	}
	if err := d.propFindAt(t, wellKnown); err == nil {
		t.Fatal("a transport failure must surface as an error")
	}
}

// propFindAt is a small test seam: it issues one Depth 0 PROPFIND at u and
// returns the error, so the redirect/failure paths can be driven directly.
func (d Discoverer) propFindAt(t *testing.T, u *url.URL) error {
	t.Helper()
	_, err := d.propFind(t.Context(), u, "0", propfindCurrentUserPrincipal)
	return err
}

// --- nil / empty guards ---------------------------------------------------

func TestCollectionsAndResolveGuards(t *testing.T) {
	d := Discoverer{Collection: testCollection()}
	if got := d.Collections(t.Context(), "/radicale/"); got != nil {
		t.Errorf("Collections with no WellKnown = %v, want nil", got)
	}
	if got := d.resolve(""); got != nil {
		t.Errorf("resolve(\"\") = %v, want nil", got)
	}
	if got := d.resolve("/x"); got != nil {
		t.Errorf("resolve with no WellKnown = %v, want nil", got)
	}
	if d.currentUserPrincipal(t.Context(), nil) != "" {
		t.Error("currentUserPrincipal(nil) must be empty")
	}

	mk := Discoverer{Collection: testCollection()}
	if _, err := mk.mkcol(t.Context(), nil, nil); err == nil {
		t.Error("mkcol(nil) must fail rather than panic")
	}
}

func TestResolveRejectsUnparseablePath(t *testing.T) {
	wellKnown, err := url.Parse("https://dav.example/radicale/")
	if err != nil {
		t.Fatal(err)
	}
	d := Discoverer{WellKnown: wellKnown}
	if got := d.resolve("http://[::1"); got != nil {
		t.Errorf("resolve of an unparsable path = %v, want nil", got)
	}
}

// --- pure helpers ---------------------------------------------------------

func TestJoinCollectionPath(t *testing.T) {
	for _, tc := range []struct{ parent, name, want string }{
		{"/radicale/user/", "contacts", "/radicale/user/contacts/"},
		{"/radicale/user", "contacts", "/radicale/user/contacts/"},
		{"/", "contacts", "/contacts/"},
		{"/radicale/user/", "two words", "/radicale/user/two%20words/"},
	} {
		if got := JoinCollectionPath(tc.parent, tc.name); got != tc.want {
			t.Errorf("JoinCollectionPath(%q, %q) = %q, want %q", tc.parent, tc.name, got, tc.want)
		}
	}
}

func TestIsRedirect(t *testing.T) {
	for _, code := range []int{301, 302, 303, 307, 308} {
		if !isRedirect(code) {
			t.Errorf("isRedirect(%d) = false, want true", code)
		}
	}
	for _, code := range []int{200, 207, 404, 405, 500} {
		if isRedirect(code) {
			t.Errorf("isRedirect(%d) = true, want false", code)
		}
	}
}

func TestHrefPath(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"", ""},
		{"/radicale/user/", "/radicale/user/"},
		{"https://dav.example/radicale/user/", "/radicale/user/"},
	} {
		if got := hrefPath(tc.in); got != tc.want {
			t.Errorf("hrefPath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestPropfindHomeSetCarriesNamespace(t *testing.T) {
	body := string(propfindHomeSet("urn:ietf:params:xml:ns:caldav", "calendar-home-set"))
	for _, want := range []string{"urn:ietf:params:xml:ns:caldav", "calendar-home-set"} {
		if !strings.Contains(body, want) {
			t.Errorf("propfindHomeSet body %q does not mention %q", body, want)
		}
	}
}

func TestDavResponseHelpers(t *testing.T) {
	var ms davMultiStatus
	body := `<?xml version="1.0"?><d:multistatus xmlns:d="DAV:" xmlns:card="urn:ietf:params:xml:ns:carddav">` +
		`<d:response><d:href>https://dav.example/radicale/user/</d:href>` +
		`<d:propstat><d:prop>` +
		`<d:current-user-principal><d:href>/radicale/user/</d:href></d:current-user-principal>` +
		`<card:addressbook-home-set><d:href>/radicale/user/</d:href></card:addressbook-home-set>` +
		`<d:resourcetype><d:collection/><card:addressbook/></d:resourcetype>` +
		`</d:prop></d:propstat></d:response></d:multistatus>`
	if err := xml.Unmarshal([]byte(body), &ms); err != nil {
		t.Fatal(err)
	}
	if len(ms.Responses) != 1 {
		t.Fatalf("decoded %d responses, want 1", len(ms.Responses))
	}
	r := &ms.Responses[0]
	if got := r.currentUserPrincipal(); got != "/radicale/user/" {
		t.Errorf("currentUserPrincipal = %q", got)
	}
	if got := r.homeSet("addressbook-home-set"); got != "/radicale/user/" {
		t.Errorf("homeSet = %q", got)
	}
	if got := r.homeSet("calendar-home-set"); got != "" {
		t.Errorf("homeSet for an absent property = %q, want empty", got)
	}
	if !r.isCollection("addressbook") {
		t.Error("isCollection(addressbook) = false, want true")
	}
	if r.isCollection("calendar") {
		t.Error("isCollection(calendar) = true, want false")
	}
}

func TestHomeSetSkipsUndecodableProperty(t *testing.T) {
	r := davResponse{Propstats: []davPropstat{{Prop: davProps{HomeSets: []davHomeSet{
		{XMLName: xml.Name{Local: "addressbook-home-set"}, InnerXML: "<d:href>&nope;</d:href>"},
	}}}}}
	if got := r.homeSet("addressbook-home-set"); got != "" {
		t.Errorf("homeSet with an undecodable body = %q, want empty", got)
	}
}
