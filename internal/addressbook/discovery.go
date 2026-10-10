package addressbook

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	gowebdav "github.com/emersion/go-webdav"
)

// This file implements RFC 6764 CardDAV bootstrapping the way go-webdav v0.7
// does not: it probes /.well-known/carddav with a method-preserving PROPFIND,
// then resolves principal -> addressbook-home-set -> address book. When the
// server omits addressbook-home-set (Radicale), it falls back to enumerating
// the principal's children. Discovery is done over raw HTTP because it needs
// (a) a redirect handler that keeps PROPFIND (net/http downgrades non-GET/HEAD
// methods to GET on 301/302/303) and (b) tolerance for a 404 home-set, neither
// of which the library client offers.

// CadDAV PROPFIND bodies. addressbook and its properties live in the CardDAV
// namespace; the rest are DAV.
var (
	propfindCurrentUserPrincipal = []byte(`<?xml version="1.0" encoding="utf-8"?>
<d:propfind xmlns:d="DAV:"><d:prop><d:current-user-principal/></d:prop></d:propfind>`)

	propfindAddressBookHomeSet = []byte(`<?xml version="1.0" encoding="utf-8"?>
<d:propfind xmlns:d="DAV:" xmlns:card="urn:ietf:params:xml:ns:carddav"><d:prop><card:addressbook-home-set/></d:prop></d:propfind>`)

	propfindResourceType = []byte(`<?xml version="1.0" encoding="utf-8"?>
<d:propfind xmlns:d="DAV:"><d:prop><d:resourcetype/></d:prop></d:propfind>`)
)

// errNoAddressBook reports that discovery completed but found no address book
// the user can write to. It is distinct from a transport error so the caller
// can say why the configured path is being used instead.
var errNoAddressBook = errors.New("carddav: discovery found no address book")

// wellKnownPath is the RFC 6764 CardDAV bootstrapping path on the configured
// host.
const wellKnownPath = "/.well-known/carddav"

// maxRedirects bounds a discovery redirect chain so a redirect loop cannot spin
// forever.
const maxRedirects = 5

// discoveryClient performs the raw PROPFINDs of CardDAV bootstrapping. http
// carries the user's basic auth and must not follow redirects itself: propFind
// captures each Location and re-issues the request, preserving PROPFIND.
type discoveryClient struct {
	http       gowebdav.HTTPClient
	wellKnown  *url.URL
	configured *url.URL
	bookName   string
}

// ensureAddressBook walks .well-known -> principal -> home set -> address book
// and returns the first address book's path. When the user has no address book
// it creates one with an Extended MKCOL (RFC 5689). It returns
// errNoAddressBook only when bootstrapping cannot reach a principal at all.
func (d *discoveryClient) ensureAddressBook(ctx context.Context) (string, error) {
	// RFC 6764 step 1: the configured host's .well-known/carddav. When it is
	// absent the configured URL is the context instead.
	principal := d.currentUserPrincipal(ctx, d.wellKnown)
	if principal == "" {
		principal = d.currentUserPrincipal(ctx, d.configured)
	}
	if principal == "" {
		return "", errNoAddressBook
	}

	// Standard servers name the address book home in the principal's
	// addressbook-home-set. Radicale returns 404 for that property, so when it
	// is absent the principal's own children are enumerated (home set = the
	// principal itself).
	home := d.addressBookHomeSet(ctx, principal)
	if home == "" {
		home = principal
	}
	if books := d.addressBooks(ctx, home); len(books) > 0 {
		return books[0], nil
	}
	return d.createAddressBook(ctx, home)
}

// createAddressBook creates an address book under parent and returns its path.
// A collection that already exists is handled idempotently by re-discovering
// rather than reported as a failure.
func (d *discoveryClient) createAddressBook(ctx context.Context, parent string) (string, error) {
	path := joinCollectionPath(parent, d.bookName)
	status, err := d.mkcol(ctx, d.resolve(path), extendedMKCOLBody(d.bookName))
	if err != nil {
		return "", err
	}
	switch {
	case status == http.StatusCreated:
		// Use the server's own view of the new collection when it enumerates.
		if books := d.addressBooks(ctx, parent); len(books) > 0 {
			return books[0], nil
		}
		return path, nil
	case status == http.StatusMethodNotAllowed || isRedirect(status):
		// MKCOL on an existing resource answers 405; Radicale/nginx may
		// redirect a slashless path. Either way the collection should now be
		// discoverable.
		if books := d.addressBooks(ctx, parent); len(books) > 0 {
			return books[0], nil
		}
		return "", fmt.Errorf("carddav: address book %q already exists but was not discovered", path)
	default:
		return "", fmt.Errorf("carddav: create address book %q: %s", path, http.StatusText(status))
	}
}

// mkcol issues an Extended MKCOL (RFC 5689) at u and returns its status. It
// does not follow redirects: a redirect is treated by the caller as "already
// exists".
func (d *discoveryClient) mkcol(ctx context.Context, u *url.URL, body []byte) (int, error) {
	if u == nil {
		return 0, errors.New("carddav: no collection to create an address book under")
	}
	req, err := http.NewRequestWithContext(ctx, "MKCOL", u.String(), bytes.NewReader(body))
	if err != nil {
		return 0, fmt.Errorf("carddav: build MKCOL: %w", err)
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	resp, err := d.http.Do(req)
	if err != nil {
		return 0, fmt.Errorf("carddav: MKCOL %s: %w", u.Redacted(), err)
	}
	resp.Body.Close()
	return resp.StatusCode, nil
}

// joinCollectionPath appends a collection name to a parent collection path,
// keeping a single slash between them and a trailing slash.
func joinCollectionPath(parent, name string) string {
	return strings.TrimSuffix(parent, "/") + "/" + url.PathEscape(name) + "/"
}

// extendedMKCOLBody is the RFC 5689 body that creates an address book
// collection: a collection whose resourcetype also carries card:addressbook.
func extendedMKCOLBody(displayName string) []byte {
	var b bytes.Buffer
	b.WriteString(xml.Header)
	b.WriteString(`<d:mkcol xmlns:d="DAV:" xmlns:card="urn:ietf:params:xml:ns:carddav">`)
	b.WriteString(`<d:set><d:prop><d:resourcetype><d:collection/><card:addressbook/></d:resourcetype><d:displayname>`)
	_ = xml.EscapeText(&b, []byte(displayName))
	b.WriteString(`</d:displayname></d:prop></d:set></d:mkcol>`)
	return b.Bytes()
}

// currentUserPrincipal resolves current-user-principal from base. It returns ""
// when base is unreachable, does not answer PROPFIND, or does not carry the
// property; every such case is a bootstrap failure the caller falls back from,
// not an error.
func (d *discoveryClient) currentUserPrincipal(ctx context.Context, base *url.URL) string {
	if base == nil {
		return ""
	}
	ms, err := d.propFind(ctx, base, "0", propfindCurrentUserPrincipal)
	if err != nil {
		return ""
	}
	for i := range ms.Responses {
		if principal := ms.Responses[i].currentUserPrincipal(); principal != "" {
			return principal
		}
	}
	return ""
}

// addressBookHomeSet resolves addressbook-home-set from the principal. It
// returns "" when the property is absent (Radicale answers 404) or the request
// fails.
func (d *discoveryClient) addressBookHomeSet(ctx context.Context, principal string) string {
	base := d.resolve(principal)
	if base == nil {
		return ""
	}
	ms, err := d.propFind(ctx, base, "0", propfindAddressBookHomeSet)
	if err != nil {
		return ""
	}
	for i := range ms.Responses {
		if home := ms.Responses[i].addressBookHomeSet(); home != "" {
			return home
		}
	}
	return ""
}

// addressBooks enumerates the address books directly under collection and
// returns their paths. It is used both for a standard server's home set and,
// where the home set is absent, for the principal's children.
func (d *discoveryClient) addressBooks(ctx context.Context, collection string) []string {
	base := d.resolve(collection)
	if base == nil {
		return nil
	}
	ms, err := d.propFind(ctx, base, "1", propfindResourceType)
	if err != nil {
		return nil
	}
	var books []string
	for i := range ms.Responses {
		if !ms.Responses[i].isAddressBook() {
			continue
		}
		if path := hrefPath(ms.Responses[i].Href); path != "" {
			books = append(books, path)
		}
	}
	return books
}

// resolve turns a discovered path into an absolute URL on the configured host.
func (d *discoveryClient) resolve(path string) *url.URL {
	if path == "" || d.wellKnown == nil {
		return nil
	}
	ref, err := url.Parse(path)
	if err != nil {
		return nil
	}
	return d.wellKnown.ResolveReference(ref)
}

// propFind issues a PROPFIND at u with the given Depth and returns the decoded
// multistatus. Redirects are followed by hand: each 3xx Location is captured
// and the same PROPFIND, body and method, is re-issued at it. This is required
// because /.well-known/carddav answers with a redirect and net/http would
// otherwise rewrite the PROPFIND into a GET it cannot answer.
func (d *discoveryClient) propFind(ctx context.Context, u *url.URL, depth string, body []byte) (*davMultiStatus, error) {
	originScheme, originHost := u.Scheme, u.Host
	for range maxRedirects {
		req, err := http.NewRequestWithContext(ctx, "PROPFIND", u.String(), bytes.NewReader(body))
		if err != nil {
			return nil, fmt.Errorf("carddav: build PROPFIND: %w", err)
		}
		req.Header.Set("Depth", depth)
		req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)

		resp, err := d.http.Do(req)
		if err != nil {
			return nil, fmt.Errorf("carddav: PROPFIND %s: %w", u.Redacted(), err)
		}
		if isRedirect(resp.StatusCode) {
			location := resp.Header.Get("Location")
			resp.Body.Close()
			if location == "" {
				return nil, fmt.Errorf("carddav: PROPFIND %s: %d redirect without Location", u.Redacted(), resp.StatusCode)
			}
			next, err := u.Parse(location)
			if err != nil {
				return nil, fmt.Errorf("carddav: PROPFIND %s: bad Location %q: %w", u.Redacted(), location, err)
			}
			// Basic auth is replayed on re-issue, so never follow a redirect off the
			// configured origin (RFC 6764 discovery is same-origin).
			if next.Scheme != originScheme || next.Host != originHost {
				return nil, fmt.Errorf("carddav: PROPFIND %s: refusing cross-origin redirect to %s", u.Redacted(), next.Redacted())
			}
			u = next
			continue
		}
		if resp.StatusCode != http.StatusMultiStatus {
			resp.Body.Close()
			return nil, fmt.Errorf("carddav: PROPFIND %s: %s", u.Redacted(), resp.Status)
		}
		var ms davMultiStatus
		decodeErr := xml.NewDecoder(resp.Body).Decode(&ms)
		resp.Body.Close()
		if decodeErr != nil {
			return nil, fmt.Errorf("carddav: decode PROPFIND %s: %w", u.Redacted(), decodeErr)
		}
		return &ms, nil
	}
	return nil, fmt.Errorf("carddav: PROPFIND %s: too many redirects", u.Redacted())
}

// isRedirect reports whether code is a redirect net/http would follow.
func isRedirect(code int) bool {
	switch code {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return true
	}
	return false
}

// hrefPath normalizes a DAV href (an absolute path or a full URL) to its path.
func hrefPath(href string) string {
	if href == "" {
		return ""
	}
	u, err := url.Parse(href)
	if err != nil {
		return ""
	}
	return u.Path
}

// The DAV multistatus subset discovery reads. encoding/xml matches on local
// names, so explicit namespace prefixes are unnecessary here.
type davMultiStatus struct {
	Responses []davResponse `xml:"response"`
}

type davResponse struct {
	Href      string        `xml:"href"`
	Propstats []davPropstat `xml:"propstat"`
}

type davPropstat struct {
	Prop davProps `xml:"prop"`
}

type davProps struct {
	CurrentUserPrincipal davHref         `xml:"current-user-principal"`
	AddressBookHomeSet   davHref         `xml:"addressbook-home-set"`
	ResourceType         davResourceType `xml:"resourcetype"`
}

type davHref struct {
	Href string `xml:"href"`
}

// davResourceType captures the raw resourcetype body because an empty
// <card:addressbook/> element carries its meaning in its presence, which is
// awkward to model with a value struct.
type davResourceType struct {
	InnerXML string `xml:",innerxml"`
}

// currentUserPrincipal returns the response's current-user-principal path, or "".
func (r *davResponse) currentUserPrincipal() string {
	for i := range r.Propstats {
		if href := r.Propstats[i].Prop.CurrentUserPrincipal.Href; href != "" {
			return hrefPath(href)
		}
	}
	return ""
}

// addressBookHomeSet returns the response's addressbook-home-set path, or "".
func (r *davResponse) addressBookHomeSet() string {
	for i := range r.Propstats {
		if href := r.Propstats[i].Prop.AddressBookHomeSet.Href; href != "" {
			return hrefPath(href)
		}
	}
	return ""
}

// isAddressBook reports whether the response's resourcetype includes the
// CardDAV addressbook element.
func (r *davResponse) isAddressBook() bool {
	for i := range r.Propstats {
		if strings.Contains(r.Propstats[i].Prop.ResourceType.InnerXML, "addressbook") {
			return true
		}
	}
	return false
}
