// Package addressbook implements Squaresphere's address book as a CardDAV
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
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	vcard "github.com/emersion/go-vcard"
	gowebdav "github.com/emersion/go-webdav"
	gocarddav "github.com/emersion/go-webdav/carddav"

	"git.assilvestrar.club/lourenco/squaresphere/internal/dav"
)

// defaultTimeout bounds a single CardDAV request so a slow or unreachable
// server cannot hold a Squaresphere request open indefinitely.
const defaultTimeout = 15 * time.Second

// defaultAddressBookName is the collection name created when the user has no
// address book yet. It matches Radicale's own default collection name.
const defaultAddressBookName = "contacts"

// Phone is one vCard TEL: the number as the card spells it, and the TYPE
// parameters it carries (`cell`, `work`, …). A form has one line per number and
// no TYPE control, so a value the card already held keeps its types and a new
// one is written without any — `voice` is the RFC 6350 default.
type Phone struct {
	Number string
	Types  []string
}

// Address is one vCard ADR entry the contact form shows. A contact carries an
// ordered list of them and the first is the card's preferred address. Types
// carries the ADR's own TYPE parameters (`home`, `work`, …) so an edit keeps
// them; PostOfficeBox and Extended are carried through untouched, because the
// form has no row for either and an edit must neither show nor drop them.
type Address struct {
	POBox      string
	Extended   string
	Street     string
	Locality   string
	Region     string
	PostalCode string
	Country    string
	Types      []string
}

// IsEmpty reports whether the form's five address rows are all blank.
func (a Address) IsEmpty() bool {
	return a.Street == "" && a.Locality == "" && a.Region == "" &&
		a.PostalCode == "" && a.Country == ""
}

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
	Title        string
	Phones       []Phone
	Addresses    []Address
	Note         string

	// raw is the card exactly as the server returned it, kept so an update can
	// rewrite the properties the model owns and leave every other property —
	// N, BDAY, URL, CATEGORIES, PHOTO, any X-* — as the card had it. The
	// address book has no local store: the bytes on the server are the contact,
	// so a write that rebuilt the card from the model would narrow it to what
	// this struct happens to name.
	raw vcard.Card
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
	endpoint        string
	addressBookName string
	client          *http.Client
	discovery       *http.Client
	cache           *cache
	logger          *slog.Logger
}

// NewFactory returns a Factory for the CardDAV endpoint. endpoint is the URL
// from config.carddav.url; it may be a host/base URL or a collection URL. The
// user's address book is discovered from it, and created (Extended MKCOL) when
// the user has none.
func NewFactory(endpoint string) *Factory {
	return &Factory{
		endpoint:        endpoint,
		addressBookName: defaultAddressBookName,
		client:          &http.Client{Timeout: defaultTimeout},
		// discovery re-issues PROPFIND across redirects itself, so it must see
		// the 3xx rather than let net/http follow it and downgrade the method.
		discovery: &http.Client{
			Timeout: defaultTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		cache:  newCache(defaultCacheTTL),
		logger: slog.Default(),
	}
}

// WithLogger sets the logger that reports an observable discovery fallback. A
// nil logger keeps the default.
func (f *Factory) WithLogger(logger *slog.Logger) *Factory {
	if logger != nil {
		f.logger = logger
	}
	return f
}

// WithAddressBookName sets the collection name created when the user has no
// address book. An empty name keeps the default.
func (f *Factory) WithAddressBookName(name string) *Factory {
	if name != "" {
		f.addressBookName = name
	}
	return f
}

// ForUser returns a Store authenticated with username and password. The
// password is used only for the duration of the returned Store's requests.
func (f *Factory) ForUser(username, password string) Store {
	c := &client{factory: f, username: username}
	// CRUD keeps the shared client's redirect handling; discovery uses its own
	// method-preserving client. Both carry the same basic-auth credentials.
	c.dav, c.initErr = gocarddav.NewClient(
		dav.NewStatusRecorder(gowebdav.HTTPClientWithBasicAuth(f.client, username, password)),
		f.endpoint,
	)
	c.auth = gowebdav.HTTPClientWithBasicAuth(f.discovery, username, password)
	return c
}

// client is one user's Store.
type client struct {
	factory  *Factory
	username string
	dav      *gocarddav.Client

	// auth is the per-user basic-auth transport for raw discovery PROPFINDs and
	// the MKCOL that creates a missing address book. It carries the password,
	// which the client never stores or logs.
	auth gowebdav.HTTPClient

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
	if err := c.checkResourcePath(ctx, path); err != nil {
		return Contact{}, err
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
	object, err := c.dav.PutAddressObject(ctx, resource, cardFromContact(contact, contact.raw, uid), nil)
	if err != nil {
		return Contact{}, fmt.Errorf("carddav: create contact: %w", err)
	}
	c.factory.cache.invalidate(c.username)
	return c.mergeWrite(contact, uid, resource, object), nil
}

// Update overwrites the contact named by contact.Path, preserving its UID.
func (c *client) Update(ctx context.Context, contact Contact) (Contact, error) {
	if err := c.checkResourcePath(ctx, contact.Path); err != nil {
		return Contact{}, err
	}
	uid, base := contact.UID, contact.raw
	if uid == "" || base == nil {
		// The caller carried neither the UID nor the card (a form-built
		// contact does neither), so read the resource back: the UID must not be
		// silently re-keyed, and the write has to start from the card the
		// server holds or it would drop everything the model does not name.
		existing, err := c.Get(ctx, contact.Path)
		if err != nil {
			return Contact{}, err
		}
		if uid == "" {
			uid = existing.UID
		}
		if base == nil {
			base = existing.raw
		}
	}
	object, err := c.dav.PutAddressObject(ctx, contact.Path, cardFromContact(contact, base, uid), nil)
	if err != nil {
		return Contact{}, fmt.Errorf("carddav: update contact: %w", err)
	}
	c.factory.cache.invalidate(c.username)
	return c.mergeWrite(contact, uid, contact.Path, object), nil
}

// Delete removes the contact at path. A resource the server no longer has is
// already in the state the user asked for, so a 404 settles as success (see
// dav.DeleteResource); every other failure still surfaces, because there the
// contact may well still exist.
func (c *client) Delete(ctx context.Context, path string) error {
	if c.initErr != nil {
		return c.initErr
	}
	if err := c.checkResourcePath(ctx, path); err != nil {
		return err
	}
	if err := dav.DeleteResource(ctx, c.dav, path); err != nil {
		return fmt.Errorf("carddav: delete contact: %w", err)
	}
	c.factory.cache.invalidate(c.username)
	return nil
}

// checkResourcePath rejects a resource path that does not live inside the
// user's own address book. go-webdav resolves a leading-slash path against the
// configured DAV host, so without this check a path taken from a request could
// address any card on the shared server (see dav.ValidateResourcePath).
func (c *client) checkResourcePath(ctx context.Context, path string) error {
	if path == "" {
		return errors.New("carddav: contact path must not be empty")
	}
	book, err := c.addressBook(ctx)
	if err != nil {
		return err
	}
	if err := dav.ValidateResourcePath([]string{book}, path); err != nil {
		return fmt.Errorf("carddav: %w", err)
	}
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
// successful discovery. When the user has no address book, discovery creates
// one; when discovery cannot run at all (no principal, or creation refused),
// the configured endpoint path is used as an observable fallback — a
// deployment that points carddav.url directly at a collection still works, but
// the fallback is logged rather than silently serving an empty book. A failed
// discovery is not cached: the failure may be transient, and caching the
// fallback would pin the address book to the wrong path for the cache's
// lifetime instead of retrying discovery on the next request.
func (c *client) addressBook(ctx context.Context) (string, error) {
	if c.initErr != nil {
		return "", c.initErr
	}
	if book, ok := c.factory.cache.path(c.username); ok {
		return book, nil
	}
	book, err := c.discover(ctx)
	if err != nil {
		fallback := dav.EndpointPath(c.factory.endpoint)
		c.factory.logger.WarnContext(ctx,
			"carddav: discovery did not yield an address book; falling back to the configured path",
			"error", err,
			"endpoint", dav.RedactedURL(c.factory.endpoint),
			"fallback_path", fallback,
		)
		return fallback, nil
	}
	c.factory.cache.storePath(c.username, book)
	return book, nil
}

// newUID returns a random vCard UID.
func newUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand.Read never fails on a healthy host; a UID from the clock
		// keeps a contact creatable rather than failing the whole request.
		return fmt.Sprintf("squaresphere-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:]) + "@squaresphere"
}

// cardFromContact builds the card to write. It starts from base — the card the
// server currently holds, or nil for a new contact — and replaces only the
// properties the model owns, deleting their stored instances before re-adding
// them. Everything else (N, BDAY, URL, IMPP, CATEGORIES, PHOTO, X-*) survives the
// write untouched: a CardDAV PUT is a whole-resource replacement, so rebuilding
// the card from the model would make every edit a narrowing of the contact.
func cardFromContact(contact Contact, base vcard.Card, uid string) vcard.Card {
	card := cloneCard(base)
	card.SetValue(vcard.FieldVersion, "4.0")
	card.SetValue(vcard.FieldUID, uid)

	for _, name := range []string{
		vcard.FieldFormattedName,
		vcard.FieldEmail,
		vcard.FieldOrganization,
		vcard.FieldTitle,
		vcard.FieldTelephone,
		vcard.FieldNote,
	} {
		delete(card, name)
	}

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
	if title := strings.TrimSpace(contact.Title); title != "" {
		card.SetValue(vcard.FieldTitle, title)
	}
	if note := strings.TrimSpace(contact.Note); note != "" {
		card.SetValue(vcard.FieldNote, note)
	}
	// A TEL field the model took is consumed, so two numbers that are equal but
	// carry different TYPEs keep their own: the form hands the numbers back in
	// order and each one inherits its own position's parameters.
	used := make([]bool, len(base[vcard.FieldTelephone]))
	for _, phone := range contact.Phones {
		number := strings.TrimSpace(phone.Number)
		if number == "" {
			continue
		}
		// Types the model carries win; otherwise the number inherits the
		// parameters the card already gave its TEL, so a form that shows no TYPE
		// at all still round-trips what it read.
		params := phoneParams(base, number, used)
		if len(phone.Types) > 0 {
			params = vcard.Params{vcard.ParamType: slices.Clone(phone.Types)}
		}
		card.Add(vcard.FieldTelephone, &vcard.Field{Value: number, Params: params})
	}
	writeAddresses(card, contact.Addresses)
	return card
}

// writeAddresses writes one ADR per modelled address, in the model's order. Each
// entry takes the components the form shows from the model and keeps the
// parameters and the two components it does not show — the PO box and the
// extended address — from the card field in the same position, so a kept address
// is neither re-styled nor narrowed. An added entry is appended without
// parameters and a removed one takes its ADR with it; a contact with no address
// writes no ADR at all, so a blank row set cannot invent one.
func writeAddresses(card vcard.Card, addresses []Address) {
	existing := card.Addresses()
	fields := make([]*vcard.Field, 0, len(addresses))
	for i, address := range addresses {
		if address.IsEmpty() {
			continue
		}
		field := &vcard.Field{
			Value: strings.Join([]string{
				address.POBox,
				address.Extended,
				address.Street,
				address.Locality,
				address.Region,
				address.PostalCode,
				address.Country,
			}, ";"),
		}
		if i < len(existing) {
			field.Group = existing[i].Group
			field.Params = maps.Clone(existing[i].Params)
			if address.POBox == "" {
				field.Value = strings.Replace(field.Value, address.POBox+";", existing[i].PostOfficeBox+";", 1)
			}
			if address.Extended == "" {
				field.Value = strings.Replace(field.Value, ";"+address.Extended+";", ";"+existing[i].ExtendedAddress+";", 1)
			}
		}
		if len(address.Types) > 0 {
			field.Params = vcard.Params{vcard.ParamType: slices.Clone(address.Types)}
		}
		fields = append(fields, field)
	}
	if len(fields) == 0 {
		delete(card, vcard.FieldAddress)
		return
	}
	card[vcard.FieldAddress] = fields
}

// phoneParams returns a copy of the parameters of the first TEL field the model
// has not taken yet whose number matches, and marks it taken, so an unchanged
// number keeps its TYPE and a repeated number keeps its own rather than the
// first copy's. An edited or new number gets none.
func phoneParams(base vcard.Card, number string, used []bool) vcard.Params {
	if base == nil {
		return nil
	}
	for i, field := range base[vcard.FieldTelephone] {
		if used[i] || field == nil || strings.TrimSpace(field.Value) != number {
			continue
		}
		used[i] = true
		return maps.Clone(field.Params)
	}
	return nil
}

// cloneCard copies a card deeply enough that rewriting a property cannot reach
// the card the copy was taken from: the field list and every field's parameters
// are new, values are strings.
func cloneCard(card vcard.Card) vcard.Card {
	clone := make(vcard.Card, len(card))
	for name, fields := range card {
		copied := make([]*vcard.Field, len(fields))
		for i, field := range fields {
			if field == nil {
				continue
			}
			copied[i] = &vcard.Field{Group: field.Group, Value: field.Value, Params: maps.Clone(field.Params)}
		}
		clone[name] = copied
	}
	return clone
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
		Title:        card.Value(vcard.FieldTitle),
		Emails:       card.Values(vcard.FieldEmail),
		Note:         card.Value(vcard.FieldNote),
		raw:          card,
	}
	if contact.DisplayName == "" {
		if name := card.Name(); name != nil {
			contact.DisplayName = strings.TrimSpace(name.GivenName + " " + name.FamilyName)
		}
	}
	for _, field := range card[vcard.FieldTelephone] {
		if field == nil {
			continue
		}
		contact.Phones = append(contact.Phones, Phone{Number: field.Value, Types: field.Params.Types()})
	}
	for _, address := range card.Addresses() {
		contact.Addresses = append(contact.Addresses, Address{
			POBox:      address.PostOfficeBox,
			Extended:   address.ExtendedAddress,
			Street:     address.StreetAddress,
			Locality:   address.Locality,
			Region:     address.Region,
			PostalCode: address.PostalCode,
			Country:    address.Country,
			Types:      address.Params.Types(),
		})
	}
	return contact
}
