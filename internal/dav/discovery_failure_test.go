package dav

import (
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// failingClient returns the given error for every request.
func failingClient(err error) stubClient {
	return stubClient{do: func(*http.Request) (*http.Response, error) { return nil, err }}
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func xmlResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": {"text/xml; charset=utf-8"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

// TestEnsureReturnsErrNoCollectionWhenNoPrincipal covers Ensure's error
// propagation: with no principal anywhere, bootstrapping cannot proceed.
func TestEnsureReturnsErrNoCollectionWhenNoPrincipal(t *testing.T) {
	wellKnown := mustURL(t, "https://dav.example/radicale/")
	d := Discoverer{
		HTTP: stubClient{do: func(*http.Request) (*http.Response, error) {
			return stubResponse(http.StatusNotFound, ""), nil
		}},
		WellKnown:  wellKnown,
		Configured: wellKnown,
		Collection: testCollection(),
	}
	if _, err := d.Ensure(t.Context()); !errors.Is(err, ErrNoCollection) {
		t.Fatalf("Ensure error = %v, want ErrNoCollection", err)
	}
}

// TestCreateTreatsRedirectAsAlreadyExisting covers the 3xx arm: Radicale and
// nginx may redirect a slashless MKCOL path, which means the collection is
// there rather than that creation failed.
func TestCreateTreatsRedirectAsAlreadyExisting(t *testing.T) {
	wellKnown := mustURL(t, "https://dav.example/radicale/")
	d := Discoverer{
		HTTP: stubClient{do: func(r *http.Request) (*http.Response, error) {
			if r.Method == "MKCOL" {
				return stubResponse(http.StatusMovedPermanently, "/radicale/user/contacts/"), nil
			}
			return xmlResponse(http.StatusMultiStatus, multiStatus(collectionAt("/radicale/user/contacts/"))), nil
		}},
		WellKnown:  wellKnown,
		Collection: testCollection(),
		Name:       "contacts",
	}
	got, err := d.Create(t.Context(), "/radicale/user/")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if want := "/radicale/user/contacts/"; got != want {
		t.Errorf("Create = %q, want %q", got, want)
	}
}

func TestCollectionsReturnsNilWhenPropFindFails(t *testing.T) {
	d := Discoverer{
		HTTP:       failingClient(errors.New("connection refused")),
		WellKnown:  mustURL(t, "https://dav.example/radicale/"),
		Collection: testCollection(),
	}
	if got := d.Collections(t.Context(), "/radicale/user/"); got != nil {
		t.Errorf("Collections with a failing PROPFIND = %v, want nil", got)
	}
}

func TestPrincipalAndHomeSetAreEmptyWhenPropFindFails(t *testing.T) {
	wellKnown := mustURL(t, "https://dav.example/radicale/")
	d := Discoverer{
		HTTP:       failingClient(errors.New("connection refused")),
		WellKnown:  wellKnown,
		Collection: testCollection(),
	}
	if got := d.currentUserPrincipal(t.Context(), wellKnown); got != "" {
		t.Errorf("currentUserPrincipal with a failing PROPFIND = %q, want empty", got)
	}
	if got := d.homeSet(t.Context(), "/radicale/user/"); got != "" {
		t.Errorf("homeSet with a failing PROPFIND = %q, want empty", got)
	}
}

func TestMkcolReportsTransportError(t *testing.T) {
	d := Discoverer{
		HTTP:       failingClient(errors.New("connection refused")),
		WellKnown:  mustURL(t, "https://dav.example/radicale/"),
		Collection: testCollection(),
	}
	if _, err := d.mkcol(t.Context(), mustURL(t, "https://dav.example/radicale/user/contacts/"), []byte("<mkcol/>")); err == nil {
		t.Fatal("mkcol must report a transport error")
	}
}

func TestHrefPathRejectsUnparsableHref(t *testing.T) {
	if got := hrefPath("://not-a-url"); got != "" {
		t.Errorf("hrefPath of an unparsable href = %q, want empty", got)
	}
}

func TestResponseCurrentUserPrincipalEmptyWhenHrefMissing(t *testing.T) {
	r := davResponse{Propstats: []davPropstat{{Prop: davProps{CurrentUserPrincipal: davHref{}}}}}
	if got := r.currentUserPrincipal(); got != "" {
		t.Errorf("currentUserPrincipal with no href = %q, want empty", got)
	}
}

// TestCollectionsSkipsResponsesWithNoHref covers the guard that keeps an empty
// href from being returned as a collection path.
func TestCollectionsSkipsResponsesWithNoHref(t *testing.T) {
	d := Discoverer{
		HTTP: stubClient{do: func(*http.Request) (*http.Response, error) {
			return xmlResponse(http.StatusMultiStatus, multiStatus(
				`<d:response><d:href></d:href><d:propstat><d:prop>`+
					`<d:resourcetype><d:collection/><card:addressbook/></d:resourcetype>`+
					`</d:prop></d:propstat></d:response>`)), nil
		}},
		WellKnown:  mustURL(t, "https://dav.example/radicale/"),
		Collection: testCollection(),
	}
	if got := d.Collections(t.Context(), "/radicale/user/"); len(got) != 0 {
		t.Errorf("Collections with an empty href = %v, want none", got)
	}
}

// TestHomeSetIgnoresAnEmptyHref covers the chardata-empty branch of the
// home-set property.
func TestHomeSetIgnoresAnEmptyHref(t *testing.T) {
	r := davResponse{Propstats: []davPropstat{{Prop: davProps{HomeSets: []davHomeSet{
		{XMLName: xml.Name{Local: "addressbook-home-set"}, InnerXML: "<d:href></d:href>"},
	}}}}}
	if got := r.homeSet("addressbook-home-set"); got != "" {
		t.Errorf("homeSet with an empty href = %q, want empty", got)
	}
}
