package addressbook

import (
	"bytes"
	"context"
	"encoding/xml"
	"net/url"

	"git.assilvestrar.club/lourenco/webmail/internal/dav"
)

// This file configures the shared RFC 6764 CardDAV bootstrapping (internal/dav):
// a method-preserving PROPFIND at /.well-known/carddav, then principal ->
// addressbook-home-set -> address book, falling back to enumerating the
// principal's children when the server omits the home set (Radicale). Discovery
// creates a missing address book with an Extended MKCOL (RFC 5689).

// errNoAddressBook reports that discovery completed but reached no principal.
var errNoAddressBook = dav.ErrNoCollection

// wellKnownPath is the RFC 6764 CardDAV bootstrapping path on the configured
// host.
const wellKnownPath = "/.well-known/carddav"

// cardDAVCollection is the CardDAV shape of a discoverable collection.
var cardDAVCollection = dav.Collection{
	HomeSetProp:    "addressbook-home-set",
	HomeSetNS:      "urn:ietf:params:xml:ns:carddav",
	ResourceMarker: "addressbook",
	MKCOLBody:      extendedMKCOLBody,
}

// discoverer builds the shared discoverer for the user's CardDAV endpoint.
func (c *client) discoverer() dav.Discoverer {
	configured, _ := url.Parse(c.factory.endpoint)
	d := dav.Discoverer{
		HTTP:       c.auth,
		Configured: configured,
		Collection: cardDAVCollection,
		Name:       c.factory.addressBookName,
	}
	if configured != nil {
		d.WellKnown = configured.ResolveReference(&url.URL{Path: wellKnownPath})
	}
	return d
}

// discover runs RFC 6764 bootstrapping and creates an address book when the
// user has none.
func (c *client) discover(ctx context.Context) (string, error) {
	return c.discoverer().Ensure(ctx)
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
