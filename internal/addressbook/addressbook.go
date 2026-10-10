// Package addressbook implements the webmail's address book as a CardDAV
// client. CardDAV is the source of truth: contacts live on the server (Radicale
// behind nginx, per ticket 15) and nothing is stored locally. A short-lived
// in-memory read cache fronts List so compose autocomplete can reuse a recent
// fetch instead of issuing a WebDAV request per keystroke.
//
// Every request authenticates with the session's mail username/password from
// the password vault, so the address book needs no second credential. The
// credentials are held only inside the per-user HTTP client and are never
// logged.
package addressbook

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	vcard "github.com/emersion/go-vcard"
	gowebdav "github.com/emersion/go-webdav"
	gocarddav "github.com/emersion/go-webdav/carddav"
)

// defaultTimeout bounds a single CardDAV request so a slow or unreachable
// server cannot hold a webmail request open indefinitely.
const defaultTimeout = 15 * time.Second

// Contact is one address book entry as the UI reads and writes it. Path is the
// CardDAV resource path and is the stable identity; it is empty for a contact
// that has not been created yet. UID is the vCard UID and is preserved across
// edits.
type Contact struct {
	Path         string
	ETag         string
	UID          string
	DisplayName  string
	Emails       []string
	Organization string
}

// Store is a per-user address book client.
type Store interface {
	// List returns every contact in the user's first address book.
	List(ctx context.Context) ([]Contact, error)
	// Get returns one contact by its CardDAV resource path.
	Get(ctx context.Context, path string) (Contact, error)
	// Create writes contact as a new resource and returns it with the assigned
	// path, ETag and UID.
	Create(ctx context.Context, contact Contact) (Contact, error)
	// Update overwrites the resource named by contact.Path.
	Update(ctx context.Context, contact Contact) (Contact, error)
	// Delete removes the resource named by path.
	Delete(ctx context.Context, path string) error
}

// Factory builds per-user Stores from the session's mail credentials. It owns
// the shared read cache and the discovered address book paths, so a contact
// fetched for one request is reused by the next.
type Factory struct {
	endpoint string
	client   *http.Client
	cache    *cache
}

// NewFactory returns a Factory for the CardDAV endpoint. endpoint is the URL
// from config.carddav.url; the user's address book is discovered from it unless
// the endpoint already names a collection.
func NewFactory(endpoint string) *Factory {
	return &Factory{
		endpoint: endpoint,
		client:   &http.Client{Timeout: defaultTimeout},
		cache:    newCache(defaultCacheTTL),
	}
}

// ForUser returns a Store authenticated with username and password. The
// password is used only for the duration of the returned Store's requests.
func (f *Factory) ForUser(username, password string) Store {
	c := &client{factory: f, username: username}
	c.dav, c.initErr = gocarddav.NewClient(
		gowebdav.HTTPClientWithBasicAuth(f.client, username, password),
		f.endpoint,
	)
	return c
}

// client is one user's Store.
type client struct {
	factory  *Factory
	username string
	dav      *gocarddav.Client

	// initErr is the client-construction failure (a malformed endpoint),
	// surfaced on first use instead of from ForUser, which has no error return.
	initErr error
}

// List returns the user's contacts, serving a fresh cache entry when one
// exists.
func (c *client) List(ctx context.Context) ([]Contact, error) {
	if contacts, ok := c.factory.cache.contactsFor(c.username); ok {
		return contacts, nil
	}
	book, err := c.addressBook(ctx)
	if err != nil {
		return nil, err
	}
	// An anyof filter with no property filters matches every resource, which
	// is the standard way to fetch a whole address book.
	objects, err := c.dav.QueryAddressBook(ctx, book, &gocarddav.AddressBookQuery{
		DataRequest: gocarddav.AddressDataRequest{AllProp: true},
		FilterTest:  gocarddav.FilterAnyOf,
	})
	if err != nil {
		return nil, fmt.Errorf("carddav: list contacts: %w", err)
	}
	contacts := make([]Contact, 0, len(objects))
	for i := range objects {
		contacts = append(contacts, contactFromObject(&objects[i]))
	}
	c.factory.cache.storeContacts(c.username, contacts)
	return contacts, nil
}

// Get returns one contact by its resource path. It is not cached: an edit form
// must reflect the server's current copy.
func (c *client) Get(ctx context.Context, path string) (Contact, error) {
	if c.initErr != nil {
		return Contact{}, c.initErr
	}
	if path == "" {
		return Contact{}, errors.New("carddav: contact path must not be empty")
	}
	object, err := c.dav.GetAddressObject(ctx, path)
	if err != nil {
		return Contact{}, fmt.Errorf("carddav: get contact: %w", err)
	}
	return contactFromObject(object), nil
}

// Create writes a new contact. A UID is generated when the contact carries
// none, and the resource path is derived from it.
func (c *client) Create(ctx context.Context, contact Contact) (Contact, error) {
	book, err := c.addressBook(ctx)
	if err != nil {
		return Contact{}, err
	}
	uid := contact.UID
	if uid == "" {
		uid = newUID()
	}
	resource := strings.TrimSuffix(book, "/") + "/" + url.PathEscape(uid) + ".vcf"
	object, err := c.dav.PutAddressObject(ctx, resource, cardFromContact(contact, uid))
	if err != nil {
		return Contact{}, fmt.Errorf("carddav: create contact: %w", err)
	}
	c.factory.cache.invalidate(c.username)
	return c.mergeWrite(contact, uid, resource, object), nil
}

// Update overwrites the contact named by contact.Path, preserving its UID.
func (c *client) Update(ctx context.Context, contact Contact) (Contact, error) {
	if contact.Path == "" {
		return Contact{}, errors.New("carddav: update needs a resource path")
	}
	uid := contact.UID
	if uid == "" {
		// The caller did not carry the UID through; read it back so an edit
		// does not silently re-key the contact.
		existing, err := c.Get(ctx, contact.Path)
		if err != nil {
			return Contact{}, err
		}
		uid = existing.UID
	}
	object, err := c.dav.PutAddressObject(ctx, contact.Path, cardFromContact(contact, uid))
	if err != nil {
		return Contact{}, fmt.Errorf("carddav: update contact: %w", err)
	}
	c.factory.cache.invalidate(c.username)
	return c.mergeWrite(contact, uid, contact.Path, object), nil
}

// Delete removes the contact at path.
func (c *client) Delete(ctx context.Context, path string) error {
	if c.initErr != nil {
		return c.initErr
	}
	if path == "" {
		return errors.New("carddav: delete needs a resource path")
	}
	if err := c.dav.RemoveAll(ctx, path); err != nil {
		return fmt.Errorf("carddav: delete contact: %w", err)
	}
	c.factory.cache.invalidate(c.username)
	return nil
}

// mergeWrite fills the stored path and ETag onto a contact after a write. The
// server's Location header wins when present, so the returned path is the
// canonical resource path.
func (c *client) mergeWrite(contact Contact, uid, fallbackPath string, object *gocarddav.AddressObject) Contact {
	written := contact
	written.UID = uid
	written.Path = object.Path
	if written.Path == "" {
		written.Path = fallbackPath
	}
	written.ETag = object.ETag
	return written
}

// addressBook resolves the resource path of the user's address book, caching a
// successful discovery. Discovery can find no book, or the server may not
// expose principal discovery at all, so the configured endpoint is used as a
// fallback — a deployment that points carddav.url directly at a collection
// still works. A failed discovery is not cached: the failure may be transient,
// and caching the fallback would pin the address book to the wrong path for the
// cache's lifetime instead of retrying discovery on the next request.
func (c *client) addressBook(ctx context.Context) (string, error) {
	if c.initErr != nil {
		return "", c.initErr
	}
	if book, ok := c.factory.cache.path(c.username); ok {
		return book, nil
	}
	book, err := c.discover(ctx)
	if err != nil {
		// The endpoint path is the fallback: a deployment that points
		// carddav.url straight at a collection, or a server without principal
		// discovery, is queried directly. The path is returned but not cached,
		// so the next request retries discovery rather than reusing the
		// fallback for the process lifetime.
		return endpointPath(c.factory.endpoint), nil
	}
	c.factory.cache.storePath(c.username, book)
	return book, nil
}

// endpointPath returns the path component of a CardDAV endpoint URL, or "/"
// when it is empty.
func endpointPath(endpoint string) string {
	u, err := url.Parse(endpoint)
	if err != nil || u.Path == "" {
		return "/"
	}
	return u.Path
}

// discover walks CardDAV's principal -> home set -> address books chain and
// returns the first address book's path.
func (c *client) discover(ctx context.Context) (string, error) {
	principal, err := c.dav.FindCurrentUserPrincipal(ctx)
	if err != nil {
		return "", err
	}
	home, err := c.dav.FindAddressBookHomeSet(ctx, principal)
	if err != nil {
		return "", err
	}
	books, err := c.dav.FindAddressBooks(ctx, home)
	if err != nil {
		return "", err
	}
	if len(books) == 0 {
		return "", errors.New("carddav: no address books")
	}
	return books[0].Path, nil
}

// newUID returns a random vCard UID.
func newUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand.Read never fails on a healthy host; a UID from the clock
		// keeps a contact creatable rather than failing the whole request.
		return fmt.Sprintf("webmail-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:]) + "@webmail"
}

// cardFromContact builds the vCard for a contact. Only the fields the UI
// exposes are written; unrelated properties are left alone on update because
// the webmail owns the whole resource.
func cardFromContact(contact Contact, uid string) vcard.Card {
	card := vcard.Card{}
	card.SetValue(vcard.FieldVersion, "4.0")
	card.SetValue(vcard.FieldUID, uid)
	if name := strings.TrimSpace(contact.DisplayName); name != "" {
		card.SetValue(vcard.FieldFormattedName, name)
	}
	for _, email := range contact.Emails {
		if email = strings.TrimSpace(email); email != "" {
			card.AddValue(vcard.FieldEmail, email)
		}
	}
	if org := strings.TrimSpace(contact.Organization); org != "" {
		card.SetValue(vcard.FieldOrganization, org)
	}
	return card
}

// contactFromObject maps a CardDAV object onto the UI's contact model.
func contactFromObject(object *gocarddav.AddressObject) Contact {
	card := object.Card
	contact := Contact{
		Path:         object.Path,
		ETag:         object.ETag,
		UID:          card.Value(vcard.FieldUID),
		DisplayName:  card.Value(vcard.FieldFormattedName),
		Organization: card.Value(vcard.FieldOrganization),
		Emails:       card.Values(vcard.FieldEmail),
	}
	if contact.DisplayName == "" {
		if name := card.Name(); name != nil {
			contact.DisplayName = strings.TrimSpace(name.GivenName + " " + name.FamilyName)
		}
	}
	return contact
}
