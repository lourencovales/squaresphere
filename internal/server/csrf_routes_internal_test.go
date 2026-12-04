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
	"git.assilvestrar.club/lourenco/webmail/internal/calendar"
	"git.assilvestrar.club/lourenco/webmail/internal/mailbox"
	"git.assilvestrar.club/lourenco/webmail/internal/session"
	"git.assilvestrar.club/lourenco/webmail/internal/smtp"
	"git.assilvestrar.club/lourenco/webmail/internal/store"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
	"github.com/emersion/go-ical"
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

func (f *csrfCalendarPrefs) SaveCalendarPref(context.Context, int64, store.CalendarPref) error {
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

func (f *csrfDrafts) SaveDraft(context.Context, int64, string, string, []byte) error {
	f.record()
	return nil
}

func (f *csrfDrafts) LoadDraft(context.Context, string, string) ([]byte, error) {
	f.record()
	return nil, nil
}

func (f *csrfDrafts) DiscardDraft(context.Context, int64, string, string) error {
	f.record()
	return nil
}

// The wrappers below put a csrfProbe in front of a fake another test owns, so a
// row can watch a seam the handlers reach for their work without this file
// re-implementing each fake. They delegate every call unchanged.

// csrfCalendar is a CalendarStore that records every call: the calendar routes
// write through it and re-read it to re-render the agenda.
type csrfCalendar struct {
	cal *fakeCalendar
	csrfProbe
}

func (f *csrfCalendar) ListCalendars(ctx context.Context) ([]calendar.Calendar, error) {
	f.record()
	return f.cal.ListCalendars(ctx)
}

func (f *csrfCalendar) QueryObjects(ctx context.Context, path string, from, to time.Time) ([]calendar.Object, error) {
	f.record()
	return f.cal.QueryObjects(ctx, path, from, to)
}

func (f *csrfCalendar) GetObject(ctx context.Context, path string) (calendar.Object, error) {
	f.record()
	return f.cal.GetObject(ctx, path)
}

func (f *csrfCalendar) PutObject(ctx context.Context, path string, cal *ical.Calendar) (calendar.Object, error) {
	f.record()
	return f.cal.PutObject(ctx, path, cal)
}

func (f *csrfCalendar) DeleteObject(ctx context.Context, path string) error {
	f.record()
	return f.cal.DeleteObject(ctx, path)
}

// csrfActions is a MessageActions that records every call.
type csrfActions struct {
	actions *fakeMessageActions
	csrfProbe
}

func (f *csrfActions) DeleteMessage(ctx context.Context, q MessageOpenQuery) error {
	f.record()
	return f.actions.DeleteMessage(ctx, q)
}

func (f *csrfActions) SetFlagged(ctx context.Context, q MessageOpenQuery, flagged bool) error {
	f.record()
	return f.actions.SetFlagged(ctx, q, flagged)
}

// csrfBulk is a BulkActions that records every call.
type csrfBulk struct {
	bulk *fakeBulkActions
	csrfProbe
}

func (f *csrfBulk) SetFlaggedMany(ctx context.Context, q BulkQuery, flagged bool) (int, error) {
	f.record()
	return f.bulk.SetFlaggedMany(ctx, q, flagged)
}

func (f *csrfBulk) DeleteMany(ctx context.Context, q BulkQuery) (mailbox.DeleteResult, error) {
	f.record()
	return f.bulk.DeleteMany(ctx, q)
}

func (f *csrfBulk) MoveMany(ctx context.Context, q BulkQuery, dest string) (mailbox.MoveResult, error) {
	f.record()
	return f.bulk.MoveMany(ctx, q, dest)
}

// csrfAttention is an AttentionFolderCreator that records every call.
type csrfAttention struct {
	attention *fakeAttentionFolders
	csrfProbe
}

func (f *csrfAttention) EnsureFolder(ctx context.Context, username, password, name string) error {
	f.record()
	return f.attention.EnsureFolder(ctx, username, password, name)
}

// csrfOpener is a MessageSource that records every call: the two routes that
// open a message do their work through it.
type csrfOpener struct {
	source *fakeMessageSource
	csrfProbe
}

func (f *csrfOpener) OpenMessage(ctx context.Context, q MessageOpenQuery) (*OpenedMessage, error) {
	f.record()
	return f.source.OpenMessage(ctx, q)
}

// csrfSender is a Sender that records every call.
type csrfSender struct {
	sender *fakeSender
	csrfProbe
}

func (f *csrfSender) Send(ctx context.Context, username, password string, msg *smtp.Message) error {
	f.record()
	return f.sender.Send(ctx, username, password, msg)
}

// csrfSettings is a SettingsStore that records every save. It deliberately does
// not record the load: requireAuth reads the preferences on every authenticated
// request, before any handler and so before any guard, and a probe that counted
// that read would report the middleware's call as work the wrong token did.
type csrfSettings struct {
	settings *fakeSettingsStore
	csrfProbe
}

func (f *csrfSettings) GetUserSettings(ctx context.Context, userID int64) (store.UserSettings, error) {
	return f.settings.GetUserSettings(ctx, userID)
}

func (f *csrfSettings) SaveUserSettings(ctx context.Context, st store.UserSettings) error {
	f.record()
	return f.settings.SaveUserSettings(ctx, st)
}

// csrfRoute is one row of the mutating-route table: the pattern the router
// registers, a request that satisfies the handler's form parsing, and the seams
// behind it, which may be called only when the CSRF token is valid.
type csrfRoute struct {
	// pattern is the registered pattern, exactly as routes.go registers it.
	pattern string
	// path is the request path; a wildcard pattern gets a concrete value.
	path string
	// form is the posted body. The test sets csrf_token on every row.
	form url.Values
	// fields is the posted body of a multipart row, besides csrf_token. The two
	// compose routes parse their body before their guard, so they cannot be
	// driven with an urlencoded one.
	fields map[string]string
	// multipart marks the two compose routes.
	multipart bool
	// exempt names why a route takes no session CSRF token at all; such a row
	// is counted but not driven.
	exempt string
	// wantWrong is the status a wrong token must produce. Zero means 403, which
	// is what every guarded route but one answers: the logout route refuses by
	// redirecting to the login page and deleting nothing.
	wantWrong int
	// probes are the seams the handler reaches for its work, in the order it
	// reaches them. Every driven row names at least one: the row asserts the
	// refusal status AND that no probe was called, so a guard that runs after
	// the work is caught here instead of passing on the status alone. A probe
	// counts reads as well as writes where the handler's work for that route is
	// a read, so the assertion is "the guard ran before anything was touched".
	probes []*csrfProbe
	// prepare arms state the request itself consumes and returns the path to
	// post, so a row whose subject is claimed by one attempt can be attempted
	// twice. Nil leaves path as it is.
	prepare func(t *testing.T) string
}

// csrfRoutes lists every POST pattern the server registers. The count assertion
// in TestMutatingRoutesRefuseAWrongCSRFToken fails unless this table covers the
// router exactly, so a mutating route added without a row fails the test and is
// named in the failure. undoPath arms the undo row's entry.
func csrfRoutes(f csrfFakes, undoPath func(t *testing.T) string) []csrfRoute {
	return []csrfRoute{
		{pattern: "POST /login", path: "/login", exempt: "the login it performs has no session yet, so its form is guarded by the double-submit CSRF cookie instead"},

		// Loading images runs no store write: its work is re-opening the message, so
		// the probe watches that read. A guard placed after it would still show up.
		{pattern: "POST /mail/message/images", path: "/mail/message/images?folder=INBOX&uid=1", form: url.Values{"folder": {"INBOX"}, "uid": {"1"}}, probes: []*csrfProbe{&f.opener.csrfProbe}},
		{pattern: "POST /mail/message/delete", path: "/mail/message/delete?folder=INBOX&uid=1", probes: []*csrfProbe{&f.actions.csrfProbe}},
		{pattern: "POST /mail/message/flag", path: "/mail/message/flag?folder=INBOX&uid=1", form: url.Values{"flagged": {"1"}}, probes: []*csrfProbe{&f.actions.csrfProbe}},
		{pattern: "POST /mail/bulk/flag", path: "/mail/bulk/flag", form: url.Values{"folder": {"INBOX"}, "uid": {"1"}, "flagged": {"1"}}, probes: []*csrfProbe{&f.bulk.csrfProbe}},
		{pattern: "POST /mail/bulk/delete", path: "/mail/bulk/delete", form: url.Values{"folder": {"INBOX"}, "uid": {"1"}}, probes: []*csrfProbe{&f.bulk.csrfProbe}},
		{pattern: "POST /mail/bulk/move", path: "/mail/bulk/move", form: url.Values{"folder": {"INBOX"}, "uid": {"1"}, "dest": {"INBOX.Archive"}}, probes: []*csrfProbe{&f.bulk.csrfProbe}},
		// The attention route creates its folder first and moves afterwards, so both
		// seams are probed: a guard dropped between them fails here.
		{pattern: "POST /mail/attention", path: "/mail/attention", form: url.Values{"folder": {"INBOX"}, "uid": {"1"}, "which": {"reply-later"}}, probes: []*csrfProbe{&f.attention.csrfProbe, &f.bulk.csrfProbe}},
		// The undo id is unguessable and claimed by the attempt that carries it, so
		// the row pushes a fresh entry with the path it posts; the probe counts the
		// command running, which a guard placed after the claim would let through.
		{pattern: "POST /undo/{id}", prepare: undoPath, probes: []*csrfProbe{f.undo}},
		{pattern: "POST /mail/invitation", path: "/mail/invitation?folder=INBOX&page=1&uid=1", form: url.Values{"intent": {"accept"}}, probes: []*csrfProbe{&f.opener.csrfProbe}},
		{pattern: "POST /compose/draft", path: "/compose/draft", multipart: true, fields: map[string]string{"to": "bob@example.org", "subject": "Hi", "body": "text"}, probes: []*csrfProbe{&f.drafts.csrfProbe}},
		// The discard route refuses a wrong token by re-rendering the draft region
		// with an expired-session message rather than answering 403; the probe
		// is what proves the draft was not deleted.
		{pattern: "POST /compose/draft/discard", path: "/compose/draft/discard", wantWrong: http.StatusOK, probes: []*csrfProbe{&f.drafts.csrfProbe}},
		{pattern: "POST /logout", path: "/logout", wantWrong: http.StatusSeeOther, probes: []*csrfProbe{&f.sessions.csrfProbe}},
		{pattern: "POST /compose/send", path: "/compose/send", multipart: true, fields: map[string]string{"to": "bob@example.org", "subject": "Hi", "body": "text"}, probes: []*csrfProbe{&f.sender.csrfProbe}},
		{pattern: "POST /settings", path: "/settings", form: url.Values{"page_size": {"50"}, "body_preference": {"plain"}, "remote_policy": {"ask"}, "timezone": {"UTC"}, "list_density": {"auto"}}, probes: []*csrfProbe{&f.settings.csrfProbe}},
		{pattern: "POST /settings/identities", path: "/settings/identities", form: url.Values{"address": {"alice@example.org"}}, probes: []*csrfProbe{&f.identities.csrfProbe}},
		{pattern: "POST /settings/identities/delete", path: "/settings/identities/delete", form: url.Values{"identity_id": {"1"}}, probes: []*csrfProbe{&f.identities.csrfProbe}},
		{pattern: "POST /contacts/save", path: "/contacts/save", form: url.Values{"display_name": {"Alice"}}, probes: []*csrfProbe{&f.contacts.csrfProbe}},
		{pattern: "POST /contacts/delete", path: "/contacts/delete", form: url.Values{"path": {"/book/alice.vcf"}}, probes: []*csrfProbe{&f.contacts.csrfProbe}},
		{pattern: "POST /calendar/save", path: "/calendar/save", form: url.Values{"calendar": {"/cal/work"}, "title": {"Sync"}, "from": {"2026-05-01T09:00"}, "to": {"2026-05-01T10:00"}}, probes: []*csrfProbe{&f.calendar.csrfProbe}},
		{pattern: "POST /calendar/delete", path: "/calendar/delete", form: url.Values{"path": {"/cal/work/e.ics"}}, probes: []*csrfProbe{&f.calendar.csrfProbe}},
		{pattern: "POST /calendar/visibility", path: "/calendar/visibility", form: url.Values{"calendar_path": {"/cal/work"}, "visible": {"1"}}, probes: []*csrfProbe{&f.prefs.csrfProbe}},
		{pattern: "POST /filters/save", path: "/filters/save", form: url.Values{"name": {"work"}, "content": {"keep;"}}, probes: []*csrfProbe{&f.filters.csrfProbe}},
		{pattern: "POST /filters/check", path: "/filters/check", form: url.Values{"name": {"work"}, "content": {"keep;"}}, probes: []*csrfProbe{&f.filters.csrfProbe}},
		{pattern: "POST /filters/activate", path: "/filters/activate", form: url.Values{"name": {"work"}}, probes: []*csrfProbe{&f.filters.csrfProbe}},
		{pattern: "POST /filters/delete", path: "/filters/delete", form: url.Values{"name": {"work"}}, probes: []*csrfProbe{&f.filters.csrfProbe}},
		{pattern: "POST /filters/build", path: "/filters/build", form: url.Values{"builder_action": {"add"}}, probes: []*csrfProbe{&f.filters.csrfProbe}},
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
	calendar   *csrfCalendar
	actions    *csrfActions
	bulk       *csrfBulk
	attention  *csrfAttention
	opener     *csrfOpener
	sender     *csrfSender
	settings   *csrfSettings
	// undo counts the undo commands that ran. The server's stack is the only
	// place an undo id lives, so the command itself is the observable.
	undo *csrfProbe
}

// newCSRFFakes builds every counting seam with an empty in-memory calendar whose
// one collection and one event are the ones the calendar rows name.
func newCSRFFakes(t *testing.T) csrfFakes {
	t.Helper()
	cal := newFakeCalendar()
	cal.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	cal.objects["/cal/work"] = []calendar.Object{
		mustObject(t, "/cal/work/e.ics", icsEvent("e-uid", "Standup", start, start.Add(time.Hour), "")),
	}
	return csrfFakes{
		sessions:   &csrfSessionStore{fakeSessionStore: newFakeSessionStore()},
		contacts:   &csrfContacts{},
		identities: &csrfIdentities{},
		prefs:      &csrfCalendarPrefs{},
		filters:    &csrfFilters{},
		drafts:     &csrfDrafts{},
		calendar:   &csrfCalendar{cal: cal},
		actions:    &csrfActions{actions: &fakeMessageActions{}},
		bulk:       &csrfBulk{bulk: &fakeBulkActions{}},
		attention:  &csrfAttention{attention: &fakeAttentionFolders{}},
		opener:     &csrfOpener{source: &fakeMessageSource{}},
		sender:     &csrfSender{sender: &fakeSender{}},
		settings:   &csrfSettings{settings: &fakeSettingsStore{}},
		undo:       &csrfProbe{},
	}
}

// pushUndo arms the undo row: it pushes one entry owned by the test's user and
// returns the path that claims it, so the row is driven with a live id rather
// than one the stack would refuse. The entry's command is what the probe counts.
func (f csrfFakes) pushUndo(s *Server) func(t *testing.T) string {
	return func(*testing.T) string {
		entry := s.undo.Push(1, "Moved back to INBOX", func(context.Context) error {
			f.undo.record()
			return nil
		})
		return "/undo/" + entry.ID
	}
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
		WithCalendar(&fakeCalendarFactory{store: f.calendar}),
		WithCalendarPrefs(f.prefs),
		WithFilters(f.filters),
		WithDraftStore(f.drafts),
		WithMessageActions(f.actions),
		WithBulkActions(f.bulk),
		WithMoveProbe(&fakeMoveProbe{available: true}),
		WithAttentionFolders(f.attention),
		WithMessageSource(f.opener),
		WithSender(f.sender),
		WithSettings(f.settings),
		WithFolders(moveFolders()),
	)
	return s
}

// TestMutatingRoutesRefuseAWrongCSRFToken drives every mutating route through the
// real router with a valid session and a wrong CSRF token, and asserts the route
// refuses with 403 without touching any store behind it; then it drives the same
// routes with the valid token to prove the refusal is the token's doing and not a
// blanket refusal. Completeness is asserted against the routes the server
// actually registered, obtained by registering them through a recording
// routeRegistrar, so a mutating route added without a row fails here.
func TestMutatingRoutesRefuseAWrongCSRFToken(t *testing.T) {
	f := newCSRFFakes(t)
	s := csrfTestServer(t, f)
	routes := csrfRoutes(f, f.pushUndo(s))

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
		// A driven row that watches nothing would pass on the refusal status alone,
		// and a guard that ran after the work would escape it. Every row the table
		// drives names the seam the handler works through.
		if len(row.probes) == 0 {
			t.Errorf("%s is driven with no probe: the row pins the refusal status only, so a guard that runs after the work would escape it", row.pattern)
		}
		t.Run(row.pattern, func(t *testing.T) {
			// Each request starts from a live session, so no row depends on the
			// order the table happens to list them in.
			seed(t, f.sessions)
			before := touched(row.probes)
			want := row.wantWrong
			if want == 0 {
				want = http.StatusForbidden
			}
			if got := csrfPost(t, s, row, row.postPath(t), "wrong-token"); got != want {
				t.Errorf("%s: a wrong CSRF token got status %d, want %d; the guard is missing or runs after the work", row.pattern, got, want)
			}
			if got := touched(row.probes) - before; got != 0 {
				t.Errorf("%s: a store behind the route was touched %d times despite the wrong token; the guard runs after the work", row.pattern, got)
			}

			seed(t, f.sessions)
			before = touched(row.probes)
			if got := csrfPost(t, s, row, row.postPath(t), csrfTestToken); got == http.StatusForbidden {
				t.Errorf("%s: the valid CSRF token was refused too, so the refusal above proves nothing", row.pattern)
			}
			if touched(row.probes) == before {
				t.Errorf("%s: the valid token reached no store behind the route, so the row proves nothing about the work being guarded", row.pattern)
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

// touched is the total number of calls every probe on the row has recorded, so
// a row that probes two seams fails if either one moved.
func touched(probes []*csrfProbe) int {
	total := 0
	for _, probe := range probes {
		total += probe.count()
	}
	return total
}

// postPath is the path to post for one attempt: the row's own, or the one its
// prepare step armed.
func (row csrfRoute) postPath(t *testing.T) string {
	t.Helper()
	if row.prepare == nil {
		return row.path
	}
	return row.prepare(t)
}

// csrfPost sends row's request through the real router with token as its
// csrf_token and returns the response status.
func csrfPost(t *testing.T, s *Server, row csrfRoute, path, token string) int {
	t.Helper()
	var (
		body        io.Reader
		contentType string
	)
	if row.multipart {
		fields := make(map[string]string, len(row.fields)+1)
		for name, value := range row.fields {
			fields[name] = value
		}
		fields["csrf_token"] = token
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
	req := httptest.NewRequest(http.MethodPost, path, body)
	req.Header.Set("Content-Type", contentType)
	req.AddCookie(&http.Cookie{Name: "__Host-webmail_session", Value: csrfTestSessionID})
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec.Code
}
