// Package dav implements the RFC 6764 collection bootstrapping shared by the
// Squaresphere's CardDAV (address book) and CalDAV (calendar) clients. It probes
// /.well-known/<service> with a method-preserving PROPFIND, then resolves
// principal -> home set -> collection, creating a missing collection with an
// Extended MKCOL (RFC 5689).
//
// Discovery runs over raw HTTP because it needs (a) a redirect handler that
// keeps PROPFIND (net/http downgrades non-GET/HEAD methods to GET on
// 301/302/303) and (b) tolerance for a 404 home set (Radicale), neither of
// which the go-webdav v0.8 clients offer.
package dav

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

// maxRedirects bounds a discovery redirect chain so a redirect loop cannot spin
// forever.
const maxRedirects = 5

// ErrNoCollection reports that discovery completed but reached no principal.
// It is distinct from a transport error so the caller can fall back to the
// configured path and say why.
var ErrNoCollection = errors.New("dav: discovery found no collection")

// Collection describes the kind of collection discovery looks for. The three
// protocol-specific names differ between CardDAV and CalDAV; everything else
// about bootstrapping is identical.
type Collection struct {
	// HomeSetProp is the local XML name of the property that names the home
	// collection, e.g. "addressbook-home-set" or "calendar-home-set".
	HomeSetProp string
	// HomeSetNS is the XML namespace of HomeSetProp, used when building the
	// PROPFIND body.
	HomeSetNS string
	// ResourceMarker is the element name that marks a collection of this kind
	// in its DAV resourcetype, e.g. "addressbook" or "calendar".
	ResourceMarker string
	// MKCOLBody builds the Extended MKCOL (RFC 5689) body that creates a
	// collection with the given display name.
	MKCOLBody func(displayName string) []byte
}

// Discoverer performs the raw PROPFINDs of RFC 6764 bootstrapping. HTTP
// carries the user's basic auth and must not follow redirects itself: propFind
// captures each Location and re-issues the request, preserving PROPFIND.
type Discoverer struct {
	HTTP       gowebdav.HTTPClient
	WellKnown  *url.URL
	Configured *url.URL
	Collection Collection
	// Name is the collection name created when the user has none.
	Name string
}

// Ensure walks .well-known -> principal -> home set -> collection and returns
// the first collection's path. When the user has no collection it creates one
// with an Extended MKCOL (RFC 5689). It returns ErrNoCollection only when
// bootstrapping cannot reach a principal at all.
func (d Discoverer) Ensure(ctx context.Context) (string, error) {
	home, err := d.HomeSet(ctx)
	if err != nil {
		return "", err
	}
	if collections := d.Collections(ctx, home); len(collections) > 0 {
		return collections[0], nil
	}
	return d.Create(ctx, home)
}

// HomeSet resolves the collection home set, falling back to the principal
// itself when the server does not expose the property (Radicale answers 404).
func (d Discoverer) HomeSet(ctx context.Context) (string, error) {
	// RFC 6764 step 1: the configured host's .well-known/<service>. When it is
	// absent the configured URL is the context instead.
	principal := d.currentUserPrincipal(ctx, d.WellKnown)
	if principal == "" {
		principal = d.currentUserPrincipal(ctx, d.Configured)
	}
	if principal == "" {
		return "", ErrNoCollection
	}
	if home := d.homeSet(ctx, principal); home != "" {
		return home, nil
	}
	// The home set is the principal itself when the server omits the property.
	return principal, nil
}

// Create creates a collection under parent and returns its path. A collection
// that already exists is handled idempotently by re-discovering rather than
// reported as a failure.
func (d Discoverer) Create(ctx context.Context, parent string) (string, error) {
	path := JoinCollectionPath(parent, d.Name)
	status, err := d.mkcol(ctx, d.resolve(path), d.Collection.MKCOLBody(d.Name))
	if err != nil {
		return "", err
	}
	switch {
	case status == http.StatusCreated:
		// Use the server's own view of the new collection when it enumerates.
		if collections := d.Collections(ctx, parent); len(collections) > 0 {
			return collections[0], nil
		}
		return path, nil
	case status == http.StatusMethodNotAllowed || isRedirect(status):
		// MKCOL on an existing resource answers 405; Radicale/nginx may
		// redirect a slashless path. Either way the collection should now be
		// discoverable.
		if collections := d.Collections(ctx, parent); len(collections) > 0 {
			return collections[0], nil
		}
		return "", fmt.Errorf("dav: collection %q already exists but was not discovered", path)
	default:
		return "", fmt.Errorf("dav: create collection %q: %s", path, http.StatusText(status))
	}
}

// Collections enumerates the collections of this kind directly under parent and
// returns their paths. It is used both for a standard server's home set and,
// where the home set is absent, for the principal's children.
func (d Discoverer) Collections(ctx context.Context, parent string) []string {
	base := d.resolve(parent)
	if base == nil {
		return nil
	}
	ms, err := d.propFind(ctx, base, "1", propfindResourceType)
	if err != nil {
		return nil
	}
	var collections []string
	for i := range ms.Responses {
		if !ms.Responses[i].isCollection(d.Collection.ResourceMarker) {
			continue
		}
		if path := hrefPath(ms.Responses[i].Href); path != "" {
			collections = append(collections, path)
		}
	}
	return collections
}

// currentUserPrincipal resolves current-user-principal from base. It returns ""
// when base is unreachable, does not answer PROPFIND, or does not carry the
// property; every such case is a bootstrap failure the caller falls back from,
// not an error.
func (d Discoverer) currentUserPrincipal(ctx context.Context, base *url.URL) string {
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

// homeSet resolves the collection home set from the principal. It returns ""
// when the property is absent (Radicale answers 404) or the request fails.
func (d Discoverer) homeSet(ctx context.Context, principal string) string {
	base := d.resolve(principal)
	if base == nil {
		return ""
	}
	body := propfindHomeSet(d.Collection.HomeSetNS, d.Collection.HomeSetProp)
	ms, err := d.propFind(ctx, base, "0", body)
	if err != nil {
		return ""
	}
	for i := range ms.Responses {
		if home := ms.Responses[i].homeSet(d.Collection.HomeSetProp); home != "" {
			return home
		}
	}
	return ""
}

// resolve turns a discovered path into an absolute URL on the configured host.
func (d Discoverer) resolve(path string) *url.URL {
	if path == "" || d.WellKnown == nil {
		return nil
	}
	ref, err := url.Parse(path)
	if err != nil {
		return nil
	}
	return d.WellKnown.ResolveReference(ref)
}

// mkcol issues an Extended MKCOL (RFC 5689) at u and returns its status. It
// does not follow redirects: a redirect is treated by the caller as "already
// exists".
func (d Discoverer) mkcol(ctx context.Context, u *url.URL, body []byte) (int, error) {
	if u == nil {
		return 0, errors.New("dav: no collection to create the resource under")
	}
	req, err := http.NewRequestWithContext(ctx, "MKCOL", u.String(), bytes.NewReader(body))
	if err != nil {
		return 0, fmt.Errorf("dav: build MKCOL: %w", err)
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	resp, err := d.HTTP.Do(req)
	if err != nil {
		return 0, fmt.Errorf("dav: MKCOL %s: %w", u.Redacted(), err)
	}
	resp.Body.Close()
	return resp.StatusCode, nil
}

// propFind issues a PROPFIND at u with the given Depth and returns the decoded
// multistatus. Redirects are followed by hand: each 3xx Location is captured
// and the same PROPFIND, body and method, is re-issued at it. This is required
// because /.well-known/<service> answers with a redirect and net/http would
// otherwise rewrite the PROPFIND into a GET it cannot answer.
func (d Discoverer) propFind(ctx context.Context, u *url.URL, depth string, body []byte) (*davMultiStatus, error) {
	originScheme, originHost := u.Scheme, u.Host
	for range maxRedirects {
		req, err := http.NewRequestWithContext(ctx, "PROPFIND", u.String(), bytes.NewReader(body))
		if err != nil {
			return nil, fmt.Errorf("dav: build PROPFIND: %w", err)
		}
		req.Header.Set("Depth", depth)
		req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)

		resp, err := d.HTTP.Do(req)
		if err != nil {
			return nil, fmt.Errorf("dav: PROPFIND %s: %w", u.Redacted(), err)
		}
		if isRedirect(resp.StatusCode) {
			location := resp.Header.Get("Location")
			resp.Body.Close()
			if location == "" {
				return nil, fmt.Errorf("dav: PROPFIND %s: %d redirect without Location", u.Redacted(), resp.StatusCode)
			}
			next, err := u.Parse(location)
			if err != nil {
				return nil, fmt.Errorf("dav: PROPFIND %s: bad Location %q: %w", u.Redacted(), location, err)
			}
			// Basic auth is replayed on re-issue, so never follow a redirect off the
			// configured origin (RFC 6764 discovery is same-origin).
			if next.Scheme != originScheme || next.Host != originHost {
				return nil, fmt.Errorf("dav: PROPFIND %s: refusing cross-origin redirect to %s", u.Redacted(), next.Redacted())
			}
			u = next
			continue
		}
		if resp.StatusCode != http.StatusMultiStatus {
			resp.Body.Close()
			return nil, fmt.Errorf("dav: PROPFIND %s: %s", u.Redacted(), resp.Status)
		}
		var ms davMultiStatus
		decodeErr := xml.NewDecoder(resp.Body).Decode(&ms)
		resp.Body.Close()
		if decodeErr != nil {
			return nil, fmt.Errorf("dav: decode PROPFIND %s: %w", u.Redacted(), decodeErr)
		}
		return &ms, nil
	}
	return nil, fmt.Errorf("dav: PROPFIND %s: too many redirects", u.Redacted())
}

// JoinCollectionPath appends a collection name to a parent collection path,
// keeping a single slash between them and a trailing slash.
func JoinCollectionPath(parent, name string) string {
	return strings.TrimSuffix(parent, "/") + "/" + url.PathEscape(name) + "/"
}

// propfindCurrentUserPrincipal and propfindResourceType are the DAV-only
// PROPFIND bodies discovery needs.
var (
	propfindCurrentUserPrincipal = []byte(`<?xml version="1.0" encoding="utf-8"?>
<d:propfind xmlns:d="DAV:"><d:prop><d:current-user-principal/></d:prop></d:propfind>`)

	propfindResourceType = []byte(`<?xml version="1.0" encoding="utf-8"?>
<d:propfind xmlns:d="DAV:"><d:prop><d:resourcetype/></d:prop></d:propfind>`)
)

// propfindHomeSet builds the PROPFIND body that requests the home-set property
// in its protocol namespace.
func propfindHomeSet(namespace, prop string) []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?>
<d:propfind xmlns:d="DAV:" xmlns:x="` + namespace + `"><d:prop><x:` + prop + `/></d:prop></d:propfind>`)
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
	ResourceType         davResourceType `xml:"resourcetype"`
	// HomeSets collects the requested home-set property, whose name differs by
	// protocol. The `,any` wildcard catches whatever element the request asked
	// for; the two named DAV properties above are matched first.
	HomeSets []davHomeSet `xml:",any"`
}

type davHref struct {
	Href string `xml:"href"`
}

// davHomeSet captures a home-set property element and its body, so the href
// can be extracted by local name regardless of the protocol namespace.
type davHomeSet struct {
	XMLName  xml.Name
	InnerXML string `xml:",innerxml"`
}

// davResourceType captures the raw resourcetype body because an empty
// <card:addressbook/> (or <cal:calendar/>) element carries its meaning in its
// presence, which is awkward to model with a value struct.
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

// homeSet returns the response's home-set path for the given local property
// name, or "".
func (r *davResponse) homeSet(prop string) string {
	for i := range r.Propstats {
		for _, hs := range r.Propstats[i].Prop.HomeSets {
			if hs.XMLName.Local != prop {
				continue
			}
			var ref struct {
				Path string `xml:",chardata"`
			}
			if err := xml.Unmarshal([]byte(hs.InnerXML), &ref); err != nil {
				continue
			}
			if ref.Path != "" {
				return hrefPath(ref.Path)
			}
		}
	}
	return ""
}

// isCollection reports whether the response's resourcetype includes the
// protocol's collection marker (the CardDAV addressbook or CalDAV calendar
// element).
func (r *davResponse) isCollection(marker string) bool {
	for i := range r.Propstats {
		if strings.Contains(r.Propstats[i].Prop.ResourceType.InnerXML, marker) {
			return true
		}
	}
	return false
}
