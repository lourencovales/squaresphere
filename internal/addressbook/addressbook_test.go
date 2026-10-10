package addressbook

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	vcard "github.com/emersion/go-vcard"
	gowebdav "github.com/emersion/go-webdav"
	gocarddav "github.com/emersion/go-webdav/carddav"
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
	delete(b.objects, path)
	return nil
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

func TestDeleteRejectsMissingPath(t *testing.T) {
	fs := startFakeServer(t, newFakeBackend())
	store := NewFactory(fs.URL).ForUser("alice", "s3cret")
	if err := store.Delete(t.Context(), ""); err == nil {
		t.Fatal("Delete: want error for a missing path, got nil")
	}
}
