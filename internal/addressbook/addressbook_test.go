package addressbook

import (
	"context"
	"encoding/base64"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	vcard "github.com/emersion/go-vcard"
	gowebdav "github.com/emersion/go-webdav"
	gocarddav "github.com/emersion/go-webdav/carddav"

	"git.assilvestrar.club/lourenco/squaresphere/internal/dav"
)

// fakeBackend is an in-memory CardDAV backend served through the library's own
// server handler, so the client wrapper is exercised against real DAV
// request/response XML rather than a mock of the wrapper's methods.
type fakeBackend struct {
	mu      sync.Mutex
	objects map[string]vcard.Card
	// principalErr, when set, makes user-principal discovery fail so the
	// endpoint-path fallback is exercised.
	principalErr error
	// queryPaths records the address book path of every REPORT so a test can
	// prove which book a List resolved.
	queryPaths []string
	// deleteErr, when set, is returned by every DeleteAddressObject, so a test
	// can prove a genuine delete failure still surfaces.
	deleteErr error
}

func newFakeBackend() *fakeBackend {
	return &fakeBackend{objects: make(map[string]vcard.Card)}
}

func (b *fakeBackend) CurrentUserPrincipal(context.Context) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.principalErr != nil {
		return "", b.principalErr
	}
	return "/test/", nil
}

// setPrincipalErr arms or clears the discovery failure. Guarded because a
// request in flight may be reading it.
func (b *fakeBackend) setPrincipalErr(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.principalErr = err
}

func (*fakeBackend) AddressBookHomeSetPath(context.Context) (string, error) {
	return "/test/contacts/", nil
}

func (*fakeBackend) ListAddressBooks(context.Context) ([]gocarddav.AddressBook, error) {
	return []gocarddav.AddressBook{{
		Path: "/test/contacts/book",
		Name: "Test book",
		SupportedAddressData: []gocarddav.AddressDataType{
			{ContentType: vcard.MIMEType, Version: "4.0"},
		},
	}}, nil
}

func (b *fakeBackend) GetAddressBook(_ context.Context, path string) (*gocarddav.AddressBook, error) {
	books, _ := b.ListAddressBooks(context.Background())
	for i := range books {
		if books[i].Path == path {
			return &books[i], nil
		}
	}
	return nil, gowebdav.NewHTTPError(http.StatusNotFound, errors.New("no such address book"))
}

func (*fakeBackend) CreateAddressBook(context.Context, *gocarddav.AddressBook) error { return nil }
func (*fakeBackend) DeleteAddressBook(context.Context, string) error                 { return nil }

func (b *fakeBackend) GetAddressObject(_ context.Context, path string, _ *gocarddav.AddressDataRequest) (*gocarddav.AddressObject, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	card, ok := b.objects[path]
	if !ok {
		return nil, gowebdav.NewHTTPError(http.StatusNotFound, errors.New("no such contact"))
	}
	return &gocarddav.AddressObject{Path: path, ETag: etag(card), Card: card}, nil
}

func (b *fakeBackend) ListAddressObjects(ctx context.Context, path string, req *gocarddav.AddressDataRequest) ([]gocarddav.AddressObject, error) {
	return b.QueryAddressObjects(ctx, path, &gocarddav.AddressBookQuery{DataRequest: *req})
}

func (b *fakeBackend) QueryAddressObjects(_ context.Context, path string, _ *gocarddav.AddressBookQuery) ([]gocarddav.AddressObject, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.queryPaths = append(b.queryPaths, path)
	var out []gocarddav.AddressObject
	for objectPath, card := range b.objects {
		out = append(out, gocarddav.AddressObject{Path: objectPath, ETag: etag(card), Card: card})
	}
	return out, nil
}

// lastQueryPath returns the address book path of the most recent REPORT, or ""
// when no query has run.
func (b *fakeBackend) lastQueryPath() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.queryPaths) == 0 {
		return ""
	}
	return b.queryPaths[len(b.queryPaths)-1]
}

func (b *fakeBackend) PutAddressObject(_ context.Context, path string, card vcard.Card, _ *gocarddav.PutAddressObjectOptions) (*gocarddav.AddressObject, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.objects[path] = card
	return &gocarddav.AddressObject{Path: path, ETag: etag(card), Card: card}, nil
}

func (b *fakeBackend) DeleteAddressObject(_ context.Context, path string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.deleteErr != nil {
		return b.deleteErr
	}
	if _, ok := b.objects[path]; !ok {
		// Radicale answers 404 for a DELETE of a resource it does not have.
		return gowebdav.NewHTTPError(http.StatusNotFound, errors.New("no such contact"))
	}
	delete(b.objects, path)
	return nil
}

// setDeleteErr arms or clears a forced delete failure. Guarded because a
// request in flight may be reading it.
func (b *fakeBackend) setDeleteErr(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.deleteErr = err
}

// etag derives a stable, content-dependent ETag for the fake server.
func etag(card vcard.Card) string {
	return `"` + card.Value(vcard.FieldUID) + `"`
}

// fakeServer starts an httptest server for the backend and returns the server
// plus a recorder of the requests it received.
type fakeServer struct {
	*httptest.Server
	mu    sync.Mutex
	hits  int
	auths []string
}

func startFakeServer(t *testing.T, backend *fakeBackend) *fakeServer {
	t.Helper()
	handler := &gocarddav.Handler{Backend: backend}
	fs := &fakeServer{}
	fs.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fs.mu.Lock()
		fs.hits++
		fs.auths = append(fs.auths, r.Header.Get("Authorization"))
		fs.mu.Unlock()
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(fs.Close)
	return fs
}

func (fs *fakeServer) requestCount() int {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	return fs.hits
}

func (fs *fakeServer) lastAuth() string {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if len(fs.auths) == 0 {
		return ""
	}
	return fs.auths[len(fs.auths)-1]
}

// seed stores a contact directly in the backend, as if another client had
// created it.
func (b *fakeBackend) seed(t *testing.T, path string, card vcard.Card) {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.objects[path] = card
}

func (b *fakeBackend) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.objects)
}

func TestFactoryListDiscoversContactsWithBasicAuth(t *testing.T) {
	backend := newFakeBackend()
	card := vcard.Card{}
	card.SetValue(vcard.FieldVersion, "4.0")
	card.SetValue(vcard.FieldUID, "uid-1")
	card.SetValue(vcard.FieldFormattedName, "Alice Gopher")
	card.SetValue(vcard.FieldEmail, "alice@example.test")
	card.SetValue(vcard.FieldOrganization, "Gophers Inc")
	card.AddValue(vcard.FieldEmail, "alice@work.test")
	backend.seed(t, "/test/contacts/book/uid-1.vcf", card)

	fs := startFakeServer(t, backend)
	store := NewFactory(fs.URL).ForUser("alice", "s3cret")

	contacts, err := store.List(t.Context())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(contacts) != 1 {
		t.Fatalf("List returned %d contacts, want 1", len(contacts))
	}
	got := contacts[0]
	if got.Path != "/test/contacts/book/uid-1.vcf" {
		t.Errorf("Path = %q", got.Path)
	}
	if got.DisplayName != "Alice Gopher" {
		t.Errorf("DisplayName = %q", got.DisplayName)
	}
	if got.Organization != "Gophers Inc" {
		t.Errorf("Organization = %q", got.Organization)
	}
	wantEmails := []string{"alice@example.test", "alice@work.test"}
	if strings.Join(got.Emails, ",") != strings.Join(wantEmails, ",") {
		t.Errorf("Emails = %v, want %v", got.Emails, wantEmails)
	}

	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("alice:s3cret"))
	if auth := fs.lastAuth(); auth != wantAuth {
		t.Errorf("Authorization = %q, want %q", auth, wantAuth)
	}
}

func TestListReusesTheReadCache(t *testing.T) {
	backend := newFakeBackend()
	card := vcard.Card{}
	card.SetValue(vcard.FieldVersion, "4.0")
	card.SetValue(vcard.FieldUID, "uid-1")
	card.SetValue(vcard.FieldFormattedName, "Alice")
	backend.seed(t, "/test/contacts/book/uid-1.vcf", card)

	fs := startFakeServer(t, backend)
	store := NewFactory(fs.URL).ForUser("alice", "s3cret")

	if _, err := store.List(t.Context()); err != nil {
		t.Fatalf("first List: %v", err)
	}
	afterFirst := fs.requestCount()
	if afterFirst == 0 {
		t.Fatal("first List made no requests")
	}

	if _, err := store.List(t.Context()); err != nil {
		t.Fatalf("second List: %v", err)
	}
	if got := fs.requestCount(); got != afterFirst {
		t.Errorf("second List made %d extra requests, want a cache hit", got-afterFirst)
	}
}

func TestCreateUpdateDeleteRoundTrip(t *testing.T) {
	backend := newFakeBackend()
	fs := startFakeServer(t, backend)
	store := NewFactory(fs.URL).ForUser("alice", "s3cret")
	ctx := t.Context()

	created, err := store.Create(ctx, Contact{
		DisplayName:  "Bob Builder",
		Emails:       []string{"bob@example.test"},
		Organization: "Builders",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.Path == "" || created.UID == "" {
		t.Fatalf("Create returned no path/uid: %+v", created)
	}
	if backend.count() != 1 {
		t.Fatalf("backend holds %d objects, want 1", backend.count())
	}

	// The create invalidated the read cache, so List observes the new contact.
	contacts, err := store.List(ctx)
	if err != nil {
		t.Fatalf("List after create: %v", err)
	}
	if len(contacts) != 1 || contacts[0].DisplayName != "Bob Builder" {
		t.Fatalf("List after create = %+v", contacts)
	}

	updated, err := store.Update(ctx, Contact{
		Path:         created.Path,
		UID:          created.UID,
		DisplayName:  "Robert Builder",
		Emails:       []string{"robert@example.test"},
		Organization: "Builders",
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Path != created.Path {
		t.Errorf("Update path = %q, want %q", updated.Path, created.Path)
	}
	fetched, err := store.Get(ctx, created.Path)
	if err != nil {
		t.Fatalf("Get after update: %v", err)
	}
	if fetched.DisplayName != "Robert Builder" {
		t.Errorf("DisplayName after update = %q", fetched.DisplayName)
	}
	if len(fetched.Emails) != 1 || fetched.Emails[0] != "robert@example.test" {
		t.Errorf("Emails after update = %v", fetched.Emails)
	}

	if err := store.Delete(ctx, created.Path); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if backend.count() != 0 {
		t.Errorf("backend holds %d objects after delete, want 0", backend.count())
	}
	contacts, err = store.List(ctx)
	if err != nil {
		t.Fatalf("List after delete: %v", err)
	}
	if len(contacts) != 0 {
		t.Errorf("List after delete = %+v, want empty", contacts)
	}
}

func TestUpdateWithoutUIDPreservesTheStoredUID(t *testing.T) {
	backend := newFakeBackend()
	card := vcard.Card{}
	card.SetValue(vcard.FieldVersion, "4.0")
	card.SetValue(vcard.FieldUID, "keep-me")
	card.SetValue(vcard.FieldFormattedName, "Old Name")
	backend.seed(t, "/test/contacts/book/keep-me.vcf", card)

	fs := startFakeServer(t, backend)
	store := NewFactory(fs.URL).ForUser("alice", "s3cret")

	updated, err := store.Update(t.Context(), Contact{
		Path:        "/test/contacts/book/keep-me.vcf",
		DisplayName: "New Name",
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.UID != "keep-me" {
		t.Errorf("UID = %q, want keep-me", updated.UID)
	}
	stored := backend.objects["/test/contacts/book/keep-me.vcf"]
	if got := stored.Value(vcard.FieldUID); got != "keep-me" {
		t.Errorf("stored UID = %q, want keep-me", got)
	}
}

func TestListFallsBackToEndpointWhenDiscoveryFails(t *testing.T) {
	backend := newFakeBackend()
	backend.setPrincipalErr(errors.New("no principal discovery"))
	card := vcard.Card{}
	card.SetValue(vcard.FieldVersion, "4.0")
	card.SetValue(vcard.FieldUID, "uid-1")
	card.SetValue(vcard.FieldFormattedName, "Alice")
	backend.seed(t, "/test/contacts/book/uid-1.vcf", card)

	fs := startFakeServer(t, backend)
	store := NewFactory(fs.URL).ForUser("alice", "s3cret")

	contacts, err := store.List(t.Context())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(contacts) != 1 {
		t.Fatalf("List returned %d contacts, want 1", len(contacts))
	}
}

// TestListRetriesDiscoveryAfterTransientFailure proves a discovery failure does
// not pin the fallback path in the cache: the fallback is served for that call
// but left uncached, so once discovery recovers the next List resolves and
// queries the real address book rather than the endpoint fallback.
func TestListRetriesDiscoveryAfterTransientFailure(t *testing.T) {
	backend := newFakeBackend()
	backend.setPrincipalErr(errors.New("temporary discovery failure"))
	card := vcard.Card{}
	card.SetValue(vcard.FieldVersion, "4.0")
	card.SetValue(vcard.FieldUID, "uid-1")
	card.SetValue(vcard.FieldFormattedName, "Alice")
	backend.seed(t, "/test/contacts/book/uid-1.vcf", card)

	fs := startFakeServer(t, backend)
	factory := NewFactory(fs.URL)
	store := factory.ForUser("alice", "s3cret")

	if _, err := store.List(t.Context()); err != nil {
		t.Fatalf("List with discovery down: %v", err)
	}
	if _, ok := factory.cache.path("alice"); ok {
		t.Fatal("a failed discovery cached the fallback path")
	}

	// Discovery recovers. The read cache is dropped so the next List resolves
	// the address book again; a cached fallback would query the endpoint path
	// rather than the discovered book.
	backend.setPrincipalErr(nil)
	factory.cache.invalidate("alice")
	if _, err := store.List(t.Context()); err != nil {
		t.Fatalf("List after recovery: %v", err)
	}
	if got := backend.lastQueryPath(); got != "/test/contacts/book" {
		t.Errorf("List after recovery queried %q, want the discovered book /test/contacts/book", got)
	}
}

func TestUpdateRejectsMissingPath(t *testing.T) {
	fs := startFakeServer(t, newFakeBackend())
	store := NewFactory(fs.URL).ForUser("alice", "s3cret")
	if _, err := store.Update(t.Context(), Contact{DisplayName: "No path"}); err == nil {
		t.Fatal("Update: want error for a missing path, got nil")
	}
}

// TestDeleteOfAlreadyGoneContactSucceeds covers the phantom row: the app lists
// a contact whose DAV object a 404 says is gone, so the user's Delete reaches
// the server for a resource that is not there. The intent — the record should
// not exist — is already satisfied, so Delete succeeds, the read cache that
// served the row is dropped, and the next List no longer shows it.
func TestDeleteOfAlreadyGoneContactSucceeds(t *testing.T) {
	backend := newFakeBackend()
	fs := startFakeServer(t, backend)
	store := NewFactory(fs.URL).ForUser("alice", "s3cret")
	ctx := t.Context()

	const path = "/test/contacts/book/uid-ghost.vcf"
	backend.seed(t, path, roundTripCard())
	// Warm the read cache: the stale row the user sees comes from here.
	contacts, err := store.List(ctx)
	if err != nil {
		t.Fatalf("List before delete: %v", err)
	}
	if len(contacts) != 1 {
		t.Fatalf("List before delete = %+v, want one contact", contacts)
	}

	// The object vanishes behind the app's back, as the 404 wGET/DELETE showed.
	backend.mu.Lock()
	delete(backend.objects, path)
	backend.mu.Unlock()

	if err := store.Delete(ctx, path); err != nil {
		t.Fatalf("Delete of an already-gone contact = %v, want nil", err)
	}
	contacts, err = store.List(ctx)
	if err != nil {
		t.Fatalf("List after delete: %v", err)
	}
	if len(contacts) != 0 {
		t.Errorf("List after delete = %+v, want the row gone", contacts)
	}
}

// TestDeleteOfForbiddenContactIsStillAnError draws the line the fix must not
// cross: only a not-found means "already gone". A permission failure leaves the
// record in place, so it stays an error.
func TestDeleteOfForbiddenContactIsStillAnError(t *testing.T) {
	backend := newFakeBackend()
	fs := startFakeServer(t, backend)
	store := NewFactory(fs.URL).ForUser("alice", "s3cret")
	ctx := t.Context()

	const path = "/test/contacts/book/uid-1.vcf"
	backend.seed(t, path, roundTripCard())
	backend.setDeleteErr(gowebdav.NewHTTPError(http.StatusForbidden, errors.New("read only")))

	if err := store.Delete(ctx, path); err == nil {
		t.Fatal("Delete of a forbidden contact = nil, want an error")
	}
	if backend.count() != 1 {
		t.Errorf("backend holds %d objects, want the contact still there", backend.count())
	}
}

func TestDeleteRejectsMissingPath(t *testing.T) {
	fs := startFakeServer(t, newFakeBackend())
	store := NewFactory(fs.URL).ForUser("alice", "s3cret")
	if err := store.Delete(t.Context(), ""); err == nil {
		t.Fatal("Delete: want error for a missing path, got nil")
	}
}

// roundTripCard seeds every property the round-trip tests need: the tier-1 PIM
// fields the model owns, and the properties it deliberately does not (BDAY, URL,
// IMPP, CATEGORIES, X-*, N).
func roundTripCard() vcard.Card {
	cellParams := vcard.Params{vcard.ParamType: []string{"cell"}}
	card := vcard.Card{}
	card.SetValue(vcard.FieldVersion, "4.0")
	card.SetValue(vcard.FieldUID, "uid-pim")
	card.SetValue(vcard.FieldFormattedName, "Alice Gopher")
	card.SetName(&vcard.Name{FamilyName: "Gopher", GivenName: "Alice"})
	card.SetValue(vcard.FieldEmail, "alice@example.test")
	card.SetValue(vcard.FieldOrganization, "Gophers Inc")
	card.SetValue(vcard.FieldTitle, "Burrow Engineer")
	card.Add(vcard.FieldTelephone, &vcard.Field{Value: "+1 555 0100", Params: cellParams})
	card.AddValue(vcard.FieldTelephone, "+1 555 0101")
	address := vcard.Address{
		PostOfficeBox:   "Box 7",
		ExtendedAddress: "Suite 2",
		StreetAddress:   "1 Main St",
		Locality:        "Springfield",
		Region:          "OR",
		PostalCode:      "97403",
		Country:         "USA",
	}
	// A parameter on the address itself: the form has no row for it, so it has
	// to ride through an edit from the card the write started from.
	address.Field = &vcard.Field{Params: vcard.Params{vcard.ParamType: []string{"home"}}}
	card.AddAddress(&address)
	card.SetValue(vcard.FieldNote, "Met at the conference.")
	card.SetValue(vcard.FieldBirthday, "1980-01-02")
	card.SetValue(vcard.FieldURL, "https://example.test/alice")
	card.SetValue(vcard.FieldIMPP, "xmpp:alice@example.test")
	card.SetValue(vcard.FieldCategories, "friends,work")
	card.SetValue("X-ABLABEL", "custom")
	return card
}

// assertAddressCarriedThrough proves an ADR rewrite kept the components the form
// has no row for — the PO box and the extended address — and the field's own
// parameters. The five modeled components are the form's to replace, so they are
// not compared here.
func assertAddressCarriedThrough(t *testing.T, stored, want vcard.Card) {
	t.Helper()
	got, wantAddrs := stored.Addresses(), want.Addresses()
	if len(got) != len(wantAddrs) {
		t.Fatalf("stored %d ADR field(s), want %d", len(got), len(wantAddrs))
	}
	for i := range wantAddrs {
		if got[i].PostOfficeBox != wantAddrs[i].PostOfficeBox {
			t.Errorf("ADR[%d] PO box = %q, want %q", i, got[i].PostOfficeBox, wantAddrs[i].PostOfficeBox)
		}
		if got[i].ExtendedAddress != wantAddrs[i].ExtendedAddress {
			t.Errorf("ADR[%d] extended address = %q, want %q", i, got[i].ExtendedAddress, wantAddrs[i].ExtendedAddress)
		}
		if !maps.EqualFunc(got[i].Params, wantAddrs[i].Params, slices.Equal) {
			t.Errorf("ADR[%d] params = %v, want %v", i, got[i].Params, wantAddrs[i].Params)
		}
	}
}

// assertCardProperty proves the stored card still carries exactly the fields the
// source card had for name — same count, same values, same parameters — so a
// write cannot narrow a card it did not own.
func assertCardProperty(t *testing.T, stored, want vcard.Card, name string) {
	t.Helper()
	got, wantFields := stored[name], want[name]
	if len(got) != len(wantFields) {
		t.Fatalf("%s: stored %d field(s) %v, want %d", name, len(got), got, len(wantFields))
	}
	for i := range wantFields {
		if got[i].Value != wantFields[i].Value {
			t.Errorf("%s[%d] value = %q, want %q", name, i, got[i].Value, wantFields[i].Value)
		}
		if !maps.EqualFunc(got[i].Params, wantFields[i].Params, slices.Equal) {
			t.Errorf("%s[%d] params = %v, want %v", name, i, got[i].Params, wantFields[i].Params)
		}
	}
}

// TestContactRoundTripsTheModelledProperties proves the model carries the tier-1
// PIM fields both ways: what Create writes, Get reads back unchanged, TEL TYPE
// included.
func TestContactRoundTripsTheModelledProperties(t *testing.T) {
	fs := startFakeServer(t, newFakeBackend())
	store := NewFactory(fs.URL).ForUser("alice", "s3cret")
	ctx := t.Context()

	want := Contact{
		DisplayName:  "Alice Gopher",
		Emails:       []string{"alice@example.test"},
		Organization: "Gophers Inc",
		Title:        "Burrow Engineer",
		Phones: []Phone{
			{Number: "+1 555 0100", Types: []string{"cell"}},
			{Number: "+1 555 0101"},
		},
		Addresses: []Address{{
			POBox:      "Box 7",
			Extended:   "Suite 2",
			Street:     "1 Main St",
			Locality:   "Springfield",
			Region:     "OR",
			PostalCode: "97403",
			Country:    "USA",
		}},
		Note: "Met at the conference.",
	}
	created, err := store.Create(ctx, want)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	got, err := store.Get(ctx, created.Path)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.DisplayName != want.DisplayName || got.Organization != want.Organization || got.Title != want.Title {
		t.Errorf("round trip lost a text field: %+v", got)
	}
	if got.Note != want.Note {
		t.Errorf("Note = %q, want %q", got.Note, want.Note)
	}
	if len(got.Phones) != 2 {
		t.Fatalf("Phones = %v, want two numbers", got.Phones)
	}
	for i, phone := range want.Phones {
		if got.Phones[i].Number != phone.Number {
			t.Errorf("Phones[%d].Number = %q, want %q", i, got.Phones[i].Number, phone.Number)
		}
		if !slices.Equal(got.Phones[i].Types, phone.Types) {
			t.Errorf("Phones[%d].Types = %v, want %v", i, got.Phones[i].Types, phone.Types)
		}
	}
	if !slices.EqualFunc(got.Addresses, want.Addresses, func(a, b Address) bool {
		return a.POBox == b.POBox && a.Extended == b.Extended && a.Street == b.Street &&
			a.Locality == b.Locality && a.Region == b.Region &&
			a.PostalCode == b.PostalCode && a.Country == b.Country
	}) {
		t.Errorf("Addresses = %+v, want %+v", got.Addresses, want.Addresses)
	}
}

// TestUpdatePreservesPropertiesTheModelDoesNotOwn is the gate on the write path:
// editing a modeled field must not narrow the card. Both ways an update can
// arrive are covered — a caller-built Contact with no card of its own (Update
// reads the resource back first) and a Contact that already carries the parsed
// card from Get.
func TestUpdatePreservesPropertiesTheModelDoesNotOwn(t *testing.T) {
	const path = "/test/contacts/book/uid-pim.vcf"

	for _, tc := range []struct {
		name string
		// build turns the stored contact into the edit the caller submits.
		build func(t *testing.T, store Store) Contact
	}{
		{
			name: "caller built contact",
			build: func(*testing.T, Store) Contact {
				// The form hands the addresses it showed back with the edit, so a
				// caller-built contact carries them too.
				return Contact{
					Path: path, UID: "uid-pim", DisplayName: "Alice Renamed",
					Addresses: []Address{{Street: "1 Main St", Locality: "Springfield"}},
				}
			},
		},
		{
			name: "contact read from the server",
			build: func(t *testing.T, store Store) Contact {
				read, err := store.Get(t.Context(), path)
				if err != nil {
					t.Fatalf("Get: %v", err)
				}
				read.DisplayName = "Alice Renamed"
				return read
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := newFakeBackend()
			seed := roundTripCard()
			backend.seed(t, path, seed)
			store := NewFactory(startFakeServer(t, backend).URL).ForUser("alice", "s3cret")

			contact := tc.build(t, store)
			if _, err := store.Update(t.Context(), contact); err != nil {
				t.Fatalf("Update: %v", err)
			}

			stored := backend.objects[path]
			if got := stored.Value(vcard.FieldFormattedName); got != "Alice Renamed" {
				t.Errorf("FN = %q, want the edited name", got)
			}
			if got := stored.Value(vcard.FieldUID); got != "uid-pim" {
				t.Errorf("UID = %q, want uid-pim", got)
			}
			for _, name := range []string{
				vcard.FieldName,
				vcard.FieldBirthday,
				vcard.FieldURL,
				vcard.FieldIMPP,
				vcard.FieldCategories,
				// The decoder uppercases property names, so an X- property
				// comes back spelled X-ABLABEL whichever case the card used.
				"X-ABLABEL",
			} {
				assertCardProperty(t, stored, seed, name)
			}
			// ADR is modeled, so it cannot be compared whole: the write rebuilds
			// the five components the form has rows for. The two it has no row
			// for, and the field's parameters, stay the card's.
			assertAddressCarriedThrough(t, stored, seed)
		})
	}
}

// TestUpdateKeepsThePhoneTypeOfAnUnchangedNumber proves the form path is
// lossless without per-number TYPE UI: the server hands Update numbers alone,
// and a number the card already carried keeps the TYPE the card gave it.
func TestUpdateKeepsThePhoneTypeOfAnUnchangedNumber(t *testing.T) {
	const path = "/test/contacts/book/uid-phone.vcf"
	backend := newFakeBackend()
	backend.seed(t, path, roundTripCard())
	store := NewFactory(startFakeServer(t, backend).URL).ForUser("alice", "s3cret")

	// The form supplies numbers only, and adds one the card did not have.
	if _, err := store.Update(t.Context(), Contact{
		Path:        path,
		UID:         "uid-pim",
		DisplayName: "Alice Gopher",
		Phones:      []Phone{{Number: "+1 555 0100"}, {Number: "+1 555 0199"}},
	}); err != nil {
		t.Fatalf("Update: %v", err)
	}

	tels := backend.objects[path][vcard.FieldTelephone]
	if len(tels) != 2 {
		t.Fatalf("stored %d TEL fields, want 2: %v", len(tels), tels)
	}
	if got := tels[0].Params.Types(); !slices.Equal(got, []string{"cell"}) {
		t.Errorf("kept number's TEL types = %v, want [cell]", got)
	}
	if got := tels[1].Params.Types(); len(got) != 0 {
		t.Errorf("new number's TEL types = %v, want none", got)
	}
}

// twoAddressCard is a card with two ADRs whose TYPE parameters differ, so a
// write that collapses the list to one address is visible.
func twoAddressCard() vcard.Card {
	card := vcard.Card{}
	card.SetValue(vcard.FieldVersion, "4.0")
	card.SetValue(vcard.FieldUID, "uid-two-addresses")
	card.SetValue(vcard.FieldFormattedName, "Alice Gopher")
	home := vcard.Address{
		StreetAddress: "1 Main St",
		Locality:      "Springfield",
		Region:        "OR",
		PostalCode:    "97403",
		Country:       "USA",
	}
	home.Field = &vcard.Field{Params: vcard.Params{vcard.ParamType: []string{"home"}}}
	card.AddAddress(&home)
	work := vcard.Address{
		StreetAddress: "9 Office Park",
		Locality:      "Portland",
		Region:        "OR",
		PostalCode:    "97201",
		Country:       "USA",
	}
	work.Field = &vcard.Field{Params: vcard.Params{vcard.ParamType: []string{"work"}}}
	card.AddAddress(&work)
	card.SetValue(vcard.FieldNote, "Met at the conference.")
	return card
}

// TestContactRoundTripKeepsEveryAddress proves the model carries every ADR, in
// order and with its own parameters, from the card the server holds back through
// a write. It failed while Contact held one Address: the second was gone before
// the round trip started, so an edit that only changed a note still deleted a
// colleague's home address from the server copy.
func TestContactRoundTripKeepsEveryAddress(t *testing.T) {
	card := twoAddressCard()
	object := &gocarddav.AddressObject{Path: "/test/contacts/book/uid-two.vcf", ETag: "etag", Card: card}

	contact := contactFromObject(object)
	if len(contact.Addresses) != 2 {
		t.Fatalf("Addresses = %d, want both ADRs: %+v", len(contact.Addresses), contact.Addresses)
	}
	if got := contact.Addresses[0].Street; got != "1 Main St" {
		t.Errorf("Addresses[0].Street = %q, want the first ADR", got)
	}
	if got := contact.Addresses[1].Locality; got != "Portland" {
		t.Errorf("Addresses[1].Locality = %q, want the second ADR", got)
	}
	if got := contact.Addresses[1].Types; !slices.Equal(got, []string{"work"}) {
		t.Errorf("Addresses[1].Types = %v, want [work]", got)
	}

	// An edit that touches only the note must still write both addresses.
	contact.Note = "Met at the conference again."
	stored := cardFromContact(contact, card, contact.UID)
	addresses := stored.Addresses()
	if len(addresses) != 2 {
		t.Fatalf("stored %d ADR field(s), want 2", len(addresses))
	}
	for i, want := range []struct {
		street, locality string
		types            []string
	}{
		{"1 Main St", "Springfield", []string{"home"}},
		{"9 Office Park", "Portland", []string{"work"}},
	} {
		if addresses[i].StreetAddress != want.street || addresses[i].Locality != want.locality {
			t.Errorf("ADR[%d] = %q/%q, want %q/%q", i, addresses[i].StreetAddress, addresses[i].Locality, want.street, want.locality)
		}
		if got := addresses[i].Params.Types(); !slices.Equal(got, want.types) {
			t.Errorf("ADR[%d] types = %v, want %v", i, got, want.types)
		}
	}

	// An edited entry replaces its own ADR and keeps that ADR's parameters; a
	// removed one takes its ADR with it.
	contact.Addresses = []Address{
		{Street: "1 Main St", Locality: "Springfield", Region: "OR", PostalCode: "97403", Country: "USA"},
		{Street: "5 New Road", Locality: "Bend"},
	}
	stored = cardFromContact(contact, card, contact.UID)
	addresses = stored.Addresses()
	if len(addresses) != 2 {
		t.Fatalf("stored %d ADR field(s) after the edit, want 2", len(addresses))
	}
	if addresses[1].StreetAddress != "5 New Road" {
		t.Errorf("ADR[1] street = %q, want the edited address", addresses[1].StreetAddress)
	}
	if got := addresses[0].Params.Types(); !slices.Equal(got, []string{"home"}) {
		t.Errorf("kept ADR types = %v, want [home]", got)
	}
	if got := addresses[1].Params.Types(); !slices.Equal(got, []string{"work"}) {
		t.Errorf("edited ADR types = %v, want [work]", got)
	}

	// A contact with one address writes one ADR, in the model's order.
	contact.Addresses = contact.Addresses[:1]
	stored = cardFromContact(contact, card, contact.UID)
	if got := stored.Addresses(); len(got) != 1 || got[0].Region != "OR" {
		t.Fatalf("stored %d ADR field(s) after the removal, want the survivor: %+v", len(got), got)
	}

	// A contact with no addresses writes no ADR at all, rather than an empty one.
	contact.Addresses = nil
	if got := cardFromContact(contact, card, contact.UID).Addresses(); len(got) != 0 {
		t.Errorf("stored %d ADR field(s) for a contact with no address, want 0: %+v", len(got), got)
	}
}

// TestEqualNumbersKeepTheirOwnPhoneTypes proves two TEL entries sharing a number
// but not a TYPE stay two TELs with their own parameters: the form hands the
// numbers back in order, and each entry takes the parameters of the card field
// in the same position rather than every copy inheriting the first one's.
func TestEqualNumbersKeepTheirOwnPhoneTypes(t *testing.T) {
	card := vcard.Card{}
	card.SetValue(vcard.FieldVersion, "4.0")
	card.SetValue(vcard.FieldUID, "uid-phones")
	card.SetValue(vcard.FieldFormattedName, "Alice Gopher")
	card.Add(vcard.FieldTelephone, &vcard.Field{Value: "+1 555 0100", Params: vcard.Params{vcard.ParamType: []string{"cell"}}})
	card.Add(vcard.FieldTelephone, &vcard.Field{Value: "+1 555 0100", Params: vcard.Params{vcard.ParamType: []string{"work"}}})

	contact := contactFromObject(&gocarddav.AddressObject{Path: "/test/contacts/book/uid-phones.vcf", Card: card})
	contact.Phones = []Phone{{Number: "+1 555 0100"}, {Number: "+1 555 0100"}}
	stored := cardFromContact(contact, card, contact.UID)

	tels := stored[vcard.FieldTelephone]
	if len(tels) != 2 {
		t.Fatalf("stored %d TEL field(s), want 2: %v", len(tels), tels)
	}
	if got := tels[0].Params.Types(); !slices.Equal(got, []string{"cell"}) {
		t.Errorf("TEL[0] types = %v, want [cell]", got)
	}
	if got := tels[1].Params.Types(); !slices.Equal(got, []string{"work"}) {
		t.Errorf("TEL[1] types = %v, want [work]", got)
	}
}

// TestResourcePathsOutsideTheAddressBookAreRejected covers M1 for CardDAV: a
// resource path a handler took from the request must not reach the DAV client
// unless it lives under the user's own address book, because go-webdav resolves
// a leading-slash path against the configured DAV host and would otherwise let
// an authenticated user read, overwrite or delete another principal's cards
// with their own credentials.
func TestResourcePathsOutsideTheAddressBookAreRejected(t *testing.T) {
	backend := newFakeBackend()
	fs := startFakeServer(t, backend)
	store := NewFactory(fs.URL).ForUser("alice", "s3cret")
	ctx := t.Context()

	const inside = "/test/contacts/book/uid-1.vcf"
	const outside = "/test/other/book/uid-2.vcf"
	backend.seed(t, inside, roundTripCard())
	backend.seed(t, outside, roundTripCard())

	outsidePaths := map[string]string{
		"sibling principal":         outside,
		"parent of the book":        "/test/contacts/uid-2.vcf",
		"traversal out":             "/test/contacts/book/../other/book/uid-2.vcf",
		"percent-encoded traversal": "/test/contacts/book/%2e%2e%2fother%2fbook%2fuid-2.vcf",
	}
	for name, path := range outsidePaths {
		if _, err := store.Get(ctx, path); err == nil {
			t.Errorf("%s: Get(%q) = nil error, want a rejection", name, path)
		}
		if _, err := store.Update(ctx, Contact{Path: path, DisplayName: "x"}); err == nil {
			t.Errorf("%s: Update(%q) = nil error, want a rejection", name, path)
		}
		if err := store.Delete(ctx, path); err == nil {
			t.Errorf("%s: Delete(%q) = nil error, want a rejection", name, path)
		}
	}
	if got := backend.count(); got != 2 {
		t.Errorf("backend holds %d cards, want both still there", got)
	}

	// The check must not cost the legitimate case: an in-book path still reads,
	// writes and deletes.
	if _, err := store.Get(ctx, inside); err != nil {
		t.Fatalf("Get of an in-book contact = %v, want nil", err)
	}
	if _, err := store.Update(ctx, Contact{Path: inside, DisplayName: "Alice"}); err != nil {
		t.Fatalf("Update of an in-book contact = %v, want nil", err)
	}
	if err := store.Delete(ctx, inside); err != nil {
		t.Fatalf("Delete of an in-book contact = %v, want nil", err)
	}
}

// TestHostileResourceNamesAreRejected names the exact hostile inputs the M1
// guard exists for, one row per shape, and requires the specific
// dav.ErrResourcePathOutsideCollection for every one of Get, Update and Delete.
// It is written against go-webdav v0.8's ResolveHref: a leading-slash path is
// still taken as absolute against the configured host and never re-escaped or
// normalised, so the guard — not the library — is what keeps a request-supplied
// name inside the user's own book.
func TestHostileResourceNamesAreRejected(t *testing.T) {
	backend := newFakeBackend()
	fs := startFakeServer(t, backend)
	store := NewFactory(fs.URL).ForUser("alice", "s3cret")
	ctx := t.Context()

	const inside = "/test/contacts/book/uid-1.vcf"
	backend.seed(t, inside, roundTripCard())
	backend.seed(t, "/test/other/book/uid-2.vcf", roundTripCard())
	backend.seed(t, "/test/contacts/book/nested/uid-9.vcf", roundTripCard())
	before := backend.count()

	hostile := map[string]string{
		"relative traversal":              "../other/uid-2.vcf",
		"relative encoded slash":          "..%2f",
		"percent-encoded traversal":       "%2e%2e%2f",
		"double-encoded traversal":        "%252e%252e%252f",
		"absolute URL":                    "https://evil.example/x",
		"absolute path outside the book":  "/test/other/book/uid-2.vcf",
		"scheme-relative":                 "//evil.example/x",
		"trailing dot-dot":                inside + "/..",
		"traversal out of the book":       "/test/contacts/book/../other/book/uid-2.vcf",
		"sibling principal, plain path":   "/test/contacts/uid-2.vcf",
		"home set itself, not a resource": "/test/contacts/book",
	}
	for name, path := range hostile {
		_, err := store.Get(ctx, path)
		if !errors.Is(err, dav.ErrResourcePathOutsideCollection) {
			t.Errorf("%s: Get(%q) = %v, want dav.ErrResourcePathOutsideCollection", name, path, err)
		}
		_, err = store.Update(ctx, Contact{Path: path, DisplayName: "x"})
		if !errors.Is(err, dav.ErrResourcePathOutsideCollection) {
			t.Errorf("%s: Update(%q) = %v, want dav.ErrResourcePathOutsideCollection", name, path, err)
		}
		err = store.Delete(ctx, path)
		if !errors.Is(err, dav.ErrResourcePathOutsideCollection) {
			t.Errorf("%s: Delete(%q) = %v, want dav.ErrResourcePathOutsideCollection", name, path, err)
		}
	}

	// The empty name is refused before discovery even runs; it has its own error.
	if _, err := store.Get(ctx, ""); err == nil || !strings.Contains(err.Error(), "must not be empty") {
		t.Errorf(`Get("") = %v, want a "must not be empty" rejection`, err)
	}
	if got := backend.count(); got != before {
		t.Errorf("backend holds %d cards after the hostile pass, want %d", got, before)
	}

	// A resource inside a nested collection under the book is still inside the
	// user's own book, so the guard must accept it. It is asserted against
	// ValidateResourcePath rather than through the store because the library's
	// own CardDAV handler routes a depth-2 path under a book as a non-resource
	// (403), which would test that handler rather than the guard.
	if err := dav.ValidateResourcePath([]string{"/test/contacts/book"}, "/test/contacts/book/nested/uid-9.vcf"); err != nil {
		t.Errorf("ValidateResourcePath of a nested in-book resource = %v, want nil", err)
	}

	// The guard must not become a blanket refusal: a legitimate name still
	// reads, writes and deletes through the store.
	for _, path := range []string{inside} {
		written, err := store.Update(ctx, Contact{Path: path, DisplayName: "Alice"})
		if err != nil {
			t.Fatalf("Update(%q) = %v, want nil", path, err)
		}
		if _, err := store.Get(ctx, written.Path); err != nil {
			t.Fatalf("Get(%q) = %v, want nil", written.Path, err)
		}
		if err := store.Delete(ctx, path); err != nil {
			t.Fatalf("Delete(%q) = %v, want nil", path, err)
		}
	}
}
