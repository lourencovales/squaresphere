package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/webmail"
	"git.assilvestrar.club/lourenco/webmail/internal/addressbook"
	"git.assilvestrar.club/lourenco/webmail/internal/session"
	"git.assilvestrar.club/lourenco/webmail/internal/store"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
)

// recordingRegistrar is the routeRegistrar the completeness assertion drives:
// it keeps every pattern the server registers, so the test can count the
// mutating routes the router really mounted.
type recordingRegistrar struct{ patterns []string }

func (r *recordingRegistrar) Handle(pattern string, _ http.Handler) {
	r.patterns = append(r.patterns, pattern)
}

func (r *recordingRegistrar) HandleFunc(pattern string, _ func(http.ResponseWriter, *http.Request)) {
	r.patterns = append(r.patterns, pattern)
}

// csrfProbe is one mounted store behind the routes this file guards. Every call
// the handler makes reaches count, so a row can assert the guard fired before
// the store was touched at all.
type csrfProbe struct {
	mu    sync.Mutex
	calls int
}

func (p *csrfProbe) record() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
}

func (p *csrfProbe) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

// csrfSessionStore counts the session deletions the logout route makes, so its
// row can assert a wrong token deletes nothing.
type csrfSessionStore struct {
	*fakeSessionStore
	csrfProbe
}

func (f *csrfSessionStore) Delete(ctx context.Context, id string) error {
	f.record()
	return f.fakeSessionStore.Delete(ctx, id)
}

// csrfContacts is a ContactStore that records every call.
type csrfContacts struct{ csrfProbe }

func (f *csrfContacts) List(context.Context) ([]addressbook.Contact, error) {
	f.record()
	return nil, nil
}

func (f *csrfContacts) Get(context.Context, string) (addressbook.Contact, error) {
	f.record()
	return addressbook.Contact{}, errors.New("no contact")
}

func (f *csrfContacts) Create(_ context.Context, c addressbook.Contact) (addressbook.Contact, error) {
	f.record()
	return c, nil
}

func (f *csrfContacts) Update(_ context.Context, c addressbook.Contact) (addressbook.Contact, error) {
	f.record()
	return c, nil
}

func (f *csrfContacts) Delete(context.Context, string) error {
	f.record()
	return nil
}

type csrfContactsFactory struct{ store *csrfContacts }

func (f csrfContactsFactory) ForUser(string, string) ContactStore { return f.store }

// csrfIdentities is an IdentityStore that records every call.
type csrfIdentities struct{ csrfProbe }

func (f *csrfIdentities) ListIdentities(context.Context, int64) ([]store.Identity, error) {
	f.record()
	return nil, nil
}

func (f *csrfIdentities) SaveIdentity(_ context.Context, id store.Identity) (store.Identity, error) {
	f.record()
	return id, nil
}

func (f *csrfIdentities) DeleteIdentity(context.Context, int64, int64) error {
	f.record()
	return nil
}

// csrfCalendarPrefs is a CalendarPrefStore that records every call.
type csrfCalendarPrefs struct{ csrfProbe }

func (f *csrfCalendarPrefs) GetCalendarPrefs(context.Context, int64) ([]store.CalendarPref, error) {
	f.record()
	return nil, nil
}

func (f *csrfCalendarPrefs) SaveCalendarPrefs(context.Context, int64, []store.CalendarPref) error {
	f.record()
	return nil
}

// csrfFilters is a FilterStore that records every call.
type csrfFilters struct{ csrfProbe }

func (f *csrfFilters) Load(context.Context, string, string, string) (FilterSnapshot, error) {
	f.record()
	return FilterSnapshot{}, nil
}

func (f *csrfFilters) Save(context.Context, string, string, string, string) (string, error) {
	f.record()
	return "", nil
}

func (f *csrfFilters) Check(context.Context, string, string, string) (string, error) {
	f.record()
	return "", nil
}

func (f *csrfFilters) Activate(context.Context, string, string, string) error {
	f.record()
	return nil
}

func (f *csrfFilters) Delete(context.Context, string, string, string) error {
	f.record()
	return nil
}

// csrfDrafts is a DraftStore that records every call, so the discard route's
// inline refusal (which renders a message instead of a 403) is still proven not
// to delete the draft with a wrong token.
type csrfDrafts struct{ csrfProbe }

func (f *csrfDrafts) SaveDraft(context.Context, string, string, []byte) error {
	f.record()
	return nil
}

func (f *csrfDrafts) LoadDraft(context.Context, string, string) ([]byte, error) {
	f.record()
	return nil, nil
}

func (f *csrfDrafts) DiscardDraft(context.Context, string, string) error {
	f.record()
	return nil
}

// csrfRoute is one row of the mutating-route table: the pattern the router
// registers, a request that satisfies the handler's form parsing, and — where
// this file mounts the store the route writes through — the probe that must see
// a call only when the CSRF token is valid.
type csrfRoute struct {
	// pattern is the registered pattern, exactly as routes.go registers it.
	pattern string
	// path is the request path; a wildcard pattern gets a concrete value.
	path string
	// form is the posted body. The test sets csrf_token on every row.
	form url.Values
	// multipart marks the two compose routes, which parse a multipart body
	// before their guard and so cannot be driven with an urlencoded one.
	multipart bool
	// exempt names why a route takes no session CSRF token at all; such a row
	// is counted but not driven.
	exempt string
	// wantWrong is the status a wrong token must produce. Zero means 403, which
	// is what every guarded route but one answers: the logout route refuses by
	// redirecting to the login page and deleting nothing.
	wantWrong int
	// probe is the store behind the route. Nil means this file mounts no store
	// for it: the row still asserts the refusal, and the handler's own test is
	// where its write assertion lives.
	probe *csrfProbe
}

// csrfRoutes lists every POST pattern the server registers. The count assertion
// in TestMutatingRoutesRefuseAWrongCSRFToken fails unless this table covers the
// router exactly, so a mutating route added without a row fails the test and is
// named in the failure.
func csrfRoutes(f csrfFakes) []csrfRoute {
	return []csrfRoute{
		{pattern: "POST /login", path: "/login", exempt: "the login it performs has no session yet, so its form is guarded by the double-submit CSRF cookie instead"},

		{pattern: "POST /mail/message/images", path: "/mail/message/images?folder=INBOX&uid=1", form: url.Values{"folder": {"INBOX"}, "uid": {"1"}}},
		{pattern: "POST /mail/message/delete", path: "/mail/message/delete", form: url.Values{"folder": {"INBOX"}, "uid": {"1"}}},
		{pattern: "POST /mail/message/flag", path: "/mail/message/flag", form: url.Values{"folder": {"INBOX"}, "uid": {"1"}, "flagged": {"1"}}},
		{pattern: "POST /mail/bulk/flag", path: "/mail/bulk/flag", form: url.Values{"folder": {"INBOX"}, "uids": {"1"}, "flagged": {"1"}}},
		{pattern: "POST /mail/bulk/delete", path: "/mail/bulk/delete", form: url.Values{"folder": {"INBOX"}, "uids": {"1"}}},
		{pattern: "POST /mail/bulk/move", path: "/mail/bulk/move", form: url.Values{"folder": {"INBOX"}, "uids": {"1"}, "to": {"Archive"}}},
		{pattern: "POST /mail/attention", path: "/mail/attention", form: url.Values{"folder": {"INBOX"}, "uids": {"1"}, "intent": {"later"}}},
		{pattern: "POST /undo/{id}", path: "/undo/1"},
		{pattern: "POST /mail/invitation", path: "/mail/invitation?folder=INBOX&page=1&uid=1", form: url.Values{"intent": {"accept"}}},
		{pattern: "POST /compose/draft", path: "/compose/draft", multipart: true},
		// The discard route refuses a wrong token by re-rendering the draft region
		// with an expired-session message rather than answering 403; the probe
		// is what proves the draft was not deleted.
		{pattern: "POST /compose/draft/discard", path: "/compose/draft/discard", wantWrong: http.StatusOK, probe: &f.drafts.csrfProbe},
		{pattern: "POST /logout", path: "/logout", wantWrong: http.StatusSeeOther, probe: &f.sessions.csrfProbe},
		{pattern: "POST /compose/send", path: "/compose/send", multipart: true},
		{pattern: "POST /settings", path: "/settings"},
		{pattern: "POST /settings/identities", path: "/settings/identities"},
		{pattern: "POST /settings/identities/delete", path: "/settings/identities/delete", form: url.Values{"identity_id": {"1"}}, probe: &f.identities.csrfProbe},
		{pattern: "POST /contacts/save", path: "/contacts/save"},
		{pattern: "POST /contacts/delete", path: "/contacts/delete", form: url.Values{"path": {"/book/alice.vcf"}}, probe: &f.contacts.csrfProbe},
		{pattern: "POST /calendar/save", path: "/calendar/save", form: url.Values{"calendar": {"/cal/work"}, "title": {"Sync"}, "from": {"2026-05-01T09:00"}, "to": {"2026-05-01T10:00"}}},
		{pattern: "POST /calendar/delete", path: "/calendar/delete", form: url.Values{"path": {"/cal/work/e.ics"}}},
		{pattern: "POST /calendar/visibility", path: "/calendar/visibility", form: url.Values{"calendar_path": {"/cal/work"}, "visible": {"1"}}, probe: &f.prefs.csrfProbe},
		{pattern: "POST /filters/save", path: "/filters/save", form: url.Values{"name": {"work"}, "content": {"keep;"}}},
		{pattern: "POST /filters/check", path: "/filters/check", form: url.Values{"name": {"work"}, "content": {"keep;"}}, probe: &f.filters.csrfProbe},
		{pattern: "POST /filters/activate", path: "/filters/activate", form: url.Values{"name": {"work"}}, probe: &f.filters.csrfProbe},
		{pattern: "POST /filters/delete", path: "/filters/delete", form: url.Values{"name": {"work"}}, probe: &f.filters.csrfProbe},
		{pattern: "POST /filters/build", path: "/filters/build", form: url.Values{"builder_action": {"add"}}, probe: &f.filters.csrfProbe},
	}
}

// The valid session every request in this file carries: its CSRF token is what
// csrfTestToken names, so a row's "valid" body is the token requireAuth loaded.
const (
	csrfTestSessionID = "csrf-route-session"
	csrfTestToken     = "csrf-route-token"
)

// csrfFakes holds the counting stores the router is built over. The same
// instances back the server and the table's probes, so a probe cannot watch a
// store the server is not using.
type csrfFakes struct {
	sessions   *csrfSessionStore
	contacts   *csrfContacts
	identities *csrfIdentities
	prefs      *csrfCalendarPrefs
	filters    *csrfFilters
	drafts     *csrfDrafts
}

// csrfTestServer builds the real templates and the real router over the counting
// stores, with one valid session whose CSRF token is csrfTestToken.
func csrfTestServer(t *testing.T, f csrfFakes) *Server {
	t.Helper()
	ren, err := web.New(webmail.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	if _, err := f.sessions.Create(t.Context(), session.Session{
		ID:                csrfTestSessionID,
		UserID:            1,
		EncryptedPassword: []byte("enc:s3cret"),
		KeyID:             "test-key",
		CSRFToken:         csrfTestToken,
		CreatedAt:         time.Now(),
		LastSeen:          time.Now(),
		ExpiresAt:         time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatalf("seed session: %v", err)
	}
	s := New(slog.New(slog.NewTextHandler(io.Discard, nil)), ren, nil,
		WithAuth(AuthConfig{
			Sessions:   f.sessions,
			Vault:      fakeVault{},
			Users:      &fakeUserStore{username: "alice@example.org"},
			Failures:   &fakeFailureCounter{},
			CookieName: "webmail_session",
			TTL:        time.Hour,
			RateWindow: time.Hour,
		}),
		WithContacts(csrfContactsFactory{store: f.contacts}),
		WithIdentities(f.identities),
		WithCalendar(&fakeCalendarFactory{store: newFakeCalendar()}),
		WithCalendarPrefs(f.prefs),
		WithFilters(f.filters),
		WithDraftStore(f.drafts),
	)
	return s
}

// TestMutatingRoutesRefuseAWrongCSRFToken drives every mutating route through the
// real router with a valid session and a wrong CSRF token, and asserts the route
// refuses with 403 without touching its store; then it drives the same routes
// with the valid token to prove the refusal is the token's doing and not a
// blanket refusal. Completeness is asserted against the routes the server
// actually registered, obtained by registering them through a recording
// routeRegistrar, so a mutating route added without a row fails here.
func TestMutatingRoutesRefuseAWrongCSRFToken(t *testing.T) {
	f := csrfFakes{
		sessions:   &csrfSessionStore{fakeSessionStore: newFakeSessionStore()},
		contacts:   &csrfContacts{},
		identities: &csrfIdentities{},
		prefs:      &csrfCalendarPrefs{},
		filters:    &csrfFilters{},
		drafts:     &csrfDrafts{},
	}
	s := csrfTestServer(t, f)
	routes := csrfRoutes(f)

	// The patterns the router actually registered: the same function New ran,
	// driven once more into a recorder. Nothing is read from routes.go's source.
	rec := &recordingRegistrar{}
	s.registerRoutes(rec, nil)

	var registered []string
	for _, pattern := range rec.patterns {
		if strings.HasPrefix(pattern, "POST ") {
			registered = append(registered, pattern)
		}
	}
	if len(registered) == 0 {
		t.Fatal("the router registered no POST patterns; the count assertion cannot check anything")
	}
	slices.Sort(registered)
	rowed := make(map[string]bool, len(routes))
	for _, row := range routes {
		if rowed[row.pattern] {
			t.Errorf("%s appears twice in the table", row.pattern)
		}
		rowed[row.pattern] = true
		if !slices.Contains(registered, row.pattern) {
			t.Errorf("the table has a row for %s, which the router does not register", row.pattern)
		}
	}
	for _, pattern := range registered {
		if !rowed[pattern] {
			t.Errorf("the router registers %s and no table row covers it; add a row so a vanished CSRF guard fails here", pattern)
		}
	}
	if len(routes) != len(registered) {
		t.Fatalf("the table has %d rows and the router registered %d POST patterns", len(routes), len(registered))
	}

	for _, row := range routes {
		if row.exempt != "" {
			t.Logf("%s is exempt: %s", row.pattern, row.exempt)
			continue
		}
		t.Run(row.pattern, func(t *testing.T) {
			// Each request starts from a live session, so no row depends on the
			// order the table happens to list them in.
			seed(t, f.sessions)
			before := delta(row.probe)
			want := row.wantWrong
			if want == 0 {
				want = http.StatusForbidden
			}
			if got := csrfPost(t, s, row, "wrong-token"); got != want {
				t.Errorf("%s: a wrong CSRF token got status %d, want %d; the guard is missing or runs after the work", row.pattern, got, want)
			}
			if got := delta(row.probe) - before; got != 0 {
				t.Errorf("%s: the store was touched %d times despite the wrong token", row.pattern, got)
			}

			seed(t, f.sessions)
			before = delta(row.probe)
			if got := csrfPost(t, s, row, csrfTestToken); got == http.StatusForbidden {
				t.Errorf("%s: the valid CSRF token was refused too, so the refusal above proves nothing", row.pattern)
			}
			if row.probe != nil && delta(row.probe) == before {
				t.Errorf("%s: the valid token did not reach the store; the route is not wired to the probe", row.pattern)
			}
		})
	}
}

// seed makes the valid session live again, for the row that logs out.
func seed(t *testing.T, sessions *csrfSessionStore) {
	t.Helper()
	if _, err := sessions.Create(t.Context(), session.Session{
		ID:                csrfTestSessionID,
		UserID:            1,
		EncryptedPassword: []byte("enc:s3cret"),
		KeyID:             "test-key",
		CSRFToken:         csrfTestToken,
		CreatedAt:         time.Now(),
		LastSeen:          time.Now(),
		ExpiresAt:         time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatalf("re-seed session: %v", err)
	}
}

// delta is probe's recorded call count, or zero for a row without a probe.
func delta(probe *csrfProbe) int {
	if probe == nil {
		return 0
	}
	return probe.count()
}

// csrfPost sends row's request through the real router with token as its
// csrf_token and returns the response status.
func csrfPost(t *testing.T, s *Server, row csrfRoute, token string) int {
	t.Helper()
	var (
		body        io.Reader
		contentType string
	)
	if row.multipart {
		fields := map[string]string{"csrf_token": token}
		buf, ct := composeMultipart(t, fields, nil)
		body, contentType = buf, ct
	} else {
		form := url.Values{}
		for key, values := range row.form {
			form[key] = slices.Clone(values)
		}
		form.Set("csrf_token", token)
		body, contentType = strings.NewReader(form.Encode()), "application/x-www-form-urlencoded"
	}
	req := httptest.NewRequest(http.MethodPost, row.path, body)
	req.Header.Set("Content-Type", contentType)
	req.AddCookie(&http.Cookie{Name: "webmail_session", Value: csrfTestSessionID})
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec.Code
}
