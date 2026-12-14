package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/calendar"
	"git.assilvestrar.club/lourenco/squaresphere/internal/push"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// fakeReminderSource returns the alarms a test schedules.
type fakeReminderSource struct {
	due  []DueReminder
	err  error
	user string
	pass string
}

func (f *fakeReminderSource) RemindersDue(_ context.Context, username, password string, _, _ time.Time) ([]DueReminder, error) {
	f.user, f.pass = username, password
	return f.due, f.err
}

// fakePushSender records every delivery and returns the configured verdict:
// an endpoint named in goneEndpoint gets ErrGone (the push service's durable
// answer), everything else delivers.
type fakePushSender struct {
	sent         []push.Subscription
	bodies       []reminderPayload
	goneEndpoint string
	goneCalls    int
	failures     int // transient failures to return before delivering
}

func (f *fakePushSender) Send(_ context.Context, sub push.Subscription, body []byte) error {
	if sub.Endpoint == f.goneEndpoint {
		f.goneCalls++
		return fmt.Errorf("%w: 410", push.ErrGone)
	}
	if f.failures > 0 {
		f.failures--
		return fmt.Errorf("%w: transient", push.ErrDelivery)
	}
	f.sent = append(f.sent, sub)
	var payload reminderPayload
	_ = json.Unmarshal(body, &payload)
	f.bodies = append(f.bodies, payload)
	return nil
}

// fakePushStore records the store operations the sweep and endpoints drive.
type fakePushStore struct {
	subs         []push.Subscription
	users        []int64
	subCalls     int
	delCalls     []int64
	touchIDs     []int64
	unsubbed     []string
	subscribed   push.Subscription
	subscribeErr error
}

func (f *fakePushStore) Subscriptions(context.Context, int64) ([]push.Subscription, error) {
	f.subCalls++
	return f.subs, nil
}

func (f *fakePushStore) Users(context.Context) ([]int64, error) { return f.users, nil }

func (f *fakePushStore) Subscribe(_ context.Context, userID int64, sub push.Subscription) error {
	if f.subscribeErr != nil {
		return f.subscribeErr
	}
	f.subscribed = sub
	f.subscribed.UserID = userID
	return nil
}

func (f *fakePushStore) Unsubscribe(_ context.Context, _ int64, endpoint string) error {
	f.unsubbed = append(f.unsubbed, endpoint)
	return nil
}

func (f *fakePushStore) Touch(_ context.Context, id int64) error {
	f.touchIDs = append(f.touchIDs, id)
	return nil
}

func (f *fakePushStore) Delete(_ context.Context, id int64) error {
	f.delCalls = append(f.delCalls, id)
	return nil
}

// reminderSweepFixture builds the sweeper over fakes and a vault the test can
// seal with, mirroring the login fixture's vault.
type reminderSweepFixture struct {
	store    *fakePushStore
	source   *fakeReminderSource
	sender   *fakePushSender
	sweeper  *ReminderSweeper
	lastSkip bool
}

func newReminderFixture(t *testing.T, due []DueReminder) *reminderSweepFixture {
	t.Helper()
	source := &fakeReminderSource{due: due}
	sender := &fakePushSender{}
	store := &fakePushStore{
		users: []int64{7},
		subs: []push.Subscription{{
			ID: 3, UserID: 7,
			Endpoint: "https://push.example.org/s/1",
			P256dh:   "k", Auth: "a",
		}},
	}
	// The sweep decrypts the session password with the test vault; the
	// reminder fixture seals a password the fakeVault can open (the login
	// fixture's vault opens anything with the test key).
	s := NewReminderSweeper(PushConfig{
		Sender:     sender,
		Store:      store,
		Vault:      fakeVault{},
		Users:      &fakeUserStore{username: "alice@example.org"},
		Calendars:  source,
		SessionSrc: fakeSessionSource{pw: []byte("sealed")},
		Enabled:    true,
	}, discardLogger(), time.Minute)
	s.lastSweep = time.Now().Add(-time.Minute) // the window is (lastSweep, now]
	fix := &reminderSweepFixture{store: store, source: source, sender: sender, sweeper: s}
	return fix
}

// fakeSessionSource yields one sealed session for the test user, so the sweep
// has credentials to decrypt. The fakeVault ignores the ciphertext's content,
// so the sealed bytes' value is irrelevant; the session must exist.
type fakeSessionSource struct {
	pw   []byte
	none bool
}

func (f fakeSessionSource) LatestSessionPerUser(_ context.Context, userIDs []int64) (map[int64]push.SealedSession, error) {
	out := make(map[int64]push.SealedSession, len(userIDs))
	if f.none {
		return out, nil
	}
	for _, id := range userIDs {
		out[id] = push.SealedSession{ID: "session-1", EncryptedPassword: f.pw, KeyID: "test-key"}
	}
	return out, nil
}

// mustRenderer builds the real templates, the way every page test does.
func mustRenderer(t *testing.T) *web.Renderer {
	t.Helper()
	ren, err := web.New(squaresphere.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	return ren
}

// pushRequest builds an authenticated POST with the given form, exactly as an
// in-app submission arrives (the auth user attached, the form parsed by the
// handler).
func pushRequest(t *testing.T, s *Server, target string, form url.Values) *http.Request {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = req.WithContext(context.WithValue(req.Context(), authUserKey{}, &AuthUser{
		ID: 7, Username: "alice@example.org", Password: "s3cret", CSRFToken: "csrf-1",
	}))
	return req
}

// TestReminderSweepDeliversDueAlarms proves the sweep's core contract: an
// alarm due in (lastSweep, now] is delivered to every subscription the user
// holds, with the event summary in the payload and the subscription stamped
// as used.
func TestReminderSweepDeliversDueAlarms(t *testing.T) {
	due := time.Now()
	fix := newReminderFixture(t, []DueReminder{{Summary: "Standup", FireTime: due}})
	fix.sweeper.sweepOnce(t.Context())

	if len(fix.sender.sent) != 1 {
		t.Fatalf("deliveries = %d, want 1", len(fix.sender.sent))
	}
	if fix.sender.sent[0].Endpoint != "https://push.example.org/s/1" {
		t.Errorf("delivered to %q, want the user's subscription", fix.sender.sent[0].Endpoint)
	}
	if got := fix.sender.bodies[0].Body; got != "Standup" {
		t.Errorf("payload body = %q, want the event summary", got)
	}
	if _, err := time.Parse(time.RFC3339, fix.sender.bodies[0].FiresAtISO); err != nil {
		t.Errorf("payload start is not RFC 3339: %v", err)
	}
	if len(fix.store.touchIDs) != 1 || fix.store.touchIDs[0] != 3 {
		t.Errorf("touched = %v, want the delivered subscription's id", fix.store.touchIDs)
	}
	if len(fix.store.delCalls) != 0 {
		t.Errorf("prunes = %v, want none while delivery succeeds", fix.store.delCalls)
	}
}

// TestReminderSweepPrunesGoneEndpoints proves the sweep's one durable verdict:
// an endpoint the push service reports gone (404/410) is deleted, and the
// remaining subscriptions still get their delivery.
func TestReminderSweepPrunesGoneEndpoints(t *testing.T) {
	due := time.Now()
	fix := newReminderFixture(t, []DueReminder{{Summary: "Standup", FireTime: due}})
	fix.store.subs = append(fix.store.subs, push.Subscription{
		ID: 4, UserID: 7, Endpoint: "https://push.example.org/s/2", P256dh: "k2", Auth: "a2",
	})
	fix.sender.goneEndpoint = "https://push.example.org/s/1"
	fix.sweeper.sweepOnce(t.Context())

	if len(fix.store.delCalls) != 1 || fix.store.delCalls[0] != 3 {
		t.Errorf("prunes = %v, want the gone endpoint's row (id 3)", fix.store.delCalls)
	}
	if len(fix.sender.sent) != 1 {
		t.Errorf("deliveries = %d, want 1: the surviving subscription still gets the alarm", len(fix.sender.sent))
	}
	if fix.sender.sent[0].Endpoint != "https://push.example.org/s/2" {
		t.Errorf("surviving delivery went to %q, want the unpruned subscription", fix.sender.sent[0].Endpoint)
	}
}

// TestReminderSweepPrunesGoneEndpointOncePerSubscription proves the gone
// verdict stops that subscription's remaining alarms: a gone endpoint is sent
// to once, deleted once, and the other subscription still gets every alarm.
func TestReminderSweepPrunesGoneEndpointOncePerSubscription(t *testing.T) {
	due := []DueReminder{
		{Summary: "One", FireTime: time.Now()},
		{Summary: "Two", FireTime: time.Now()},
		{Summary: "Three", FireTime: time.Now()},
	}
	fix := newReminderFixture(t, due)
	fix.store.subs = append(fix.store.subs, push.Subscription{
		ID: 4, UserID: 7, Endpoint: "https://push.example.org/s/2", P256dh: "k2", Auth: "a2",
	})
	fix.sender.goneEndpoint = fix.store.subs[0].Endpoint
	fix.sweeper.sweepOnce(t.Context())

	if fix.sender.goneCalls != 1 {
		t.Errorf("sends to the gone endpoint = %d, want 1 (pruned on the first gone verdict)", fix.sender.goneCalls)
	}
	if len(fix.store.delCalls) != 1 || fix.store.delCalls[0] != 3 {
		t.Errorf("prunes = %v, want one delete of the gone row (id 3)", fix.store.delCalls)
	}
	if len(fix.sender.sent) != len(due) {
		t.Errorf("deliveries to the surviving subscription = %d, want %d", len(fix.sender.sent), len(due))
	}
}

// TestReminderSweepSkipsUsersWithoutSessions proves the credential path: a
// user with subscriptions but no session row cannot be reached, so the sweep
// skips them rather than failing it.
func TestReminderSweepSkipsUsersWithoutSessions(t *testing.T) {
	fix := newReminderFixture(t, []DueReminder{{Summary: "Standup", FireTime: time.Now()}})
	fix.sweeper.cfg.SessionSrc = fakeSessionSource{none: true}
	fix.sweeper.sweepOnce(t.Context())

	if len(fix.sender.sent) != 0 {
		t.Errorf("deliveries = %d, want 0 without a session to authenticate with", len(fix.sender.sent))
	}
	if fix.source.user != "" {
		t.Errorf("the calendar source was consulted with %q/%q, want no consultation", fix.source.user, fix.source.pass)
	}
}

// TestReminderSweepUntouchedWhenNothingDue proves the sweep's cost when
// nothing is due: no subscription listing, no calendar consultation beyond
// the window query, no deliveries.
func TestReminderSweepUntouchedWhenNothingDue(t *testing.T) {
	fix := newReminderFixture(t, nil)
	fix.sweeper.sweepOnce(t.Context())

	if len(fix.sender.sent) != 0 {
		t.Errorf("deliveries = %d, want 0 when nothing is due", len(fix.sender.sent))
	}
	if fix.store.subCalls != 0 {
		t.Errorf("subscription listings = %d, want 0: no reason to ask", fix.store.subCalls)
	}
}

// TestPushSubscribeStoresSubscription proves the endpoint's happy path: the
// browser's subscription object, form-encoded, is stored under the session's
// user with the endpoint validated.
func TestPushSubscribeStoresSubscription(t *testing.T) {
	store := &fakePushStore{}
	s := New(discardLogger(), mustRenderer(t), nil, WithPush(store, nil, "test-public-key"))

	rec := httptest.NewRecorder()
	s.handlePushSubscribe(rec, pushRequest(t, s, "/push/subscribe", url.Values{
		"csrf_token":  {"csrf-1"},
		"endpoint":    {"https://push.example.org/s/1"},
		"keys_p256dh": {"k"},
		"keys_auth":   {"a"},
	}))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (body: %s)", rec.Code, rec.Body.String())
	}
	if store.subscribed.Endpoint != "https://push.example.org/s/1" {
		t.Errorf("stored endpoint = %q, want the subscription's", store.subscribed.Endpoint)
	}
	if store.subscribed.UserID != 7 {
		t.Errorf("stored user = %d, want the session's", store.subscribed.UserID)
	}
}

// TestPushSubscribeRejectsWrongCSRF proves the mutation is CSRF-guarded: a
// request without the session's token is refused before the store is touched.
func TestPushSubscribeRejectsWrongCSRF(t *testing.T) {
	store := &fakePushStore{}
	s := New(discardLogger(), mustRenderer(t), nil, WithPush(store, nil, "test-public-key"))

	rec := httptest.NewRecorder()
	s.handlePushSubscribe(rec, pushRequest(t, s, "/push/subscribe", url.Values{
		"csrf_token":  {"wrong"},
		"endpoint":    {"https://push.example.org/s/1"},
		"keys_p256dh": {"k"},
		"keys_auth":   {"a"},
	}))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if store.subscribed.Endpoint != "" {
		t.Errorf("a request without CSRF stored a subscription: %+v", store.subscribed)
	}
}

// TestPushSubscribeRefusesPlainHTTPEndpoint proves the RFC 8030 constraint:
// a push service is an HTTPS origin, and an endpoint without it is refused.
func TestPushSubscribeRefusesPlainHTTPEndpoint(t *testing.T) {
	store := &fakePushStore{}
	s := New(discardLogger(), mustRenderer(t), nil, WithPush(store, nil, "test-public-key"))

	rec := httptest.NewRecorder()
	s.handlePushSubscribe(rec, pushRequest(t, s, "/push/subscribe", url.Values{
		"csrf_token":  {"csrf-1"},
		"endpoint":    {"http://push.example.org/s/1"},
		"keys_p256dh": {"k"},
		"keys_auth":   {"a"},
	}))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if store.subscribed.Endpoint != "" {
		t.Errorf("a plain-HTTP endpoint was stored: %+v", store.subscribed)
	}
}

// TestPushSubscribeWithoutPushSaysSo proves the feature-off path: a server
// built without push answers the subscribe route with the feature-off notice
// rather than a confusing 404.
func TestPushSubscribeWithoutPushSaysSo(t *testing.T) {
	s := New(discardLogger(), mustRenderer(t), nil)

	rec := httptest.NewRecorder()
	s.handlePushSubscribe(rec, pushRequest(t, s, "/push/subscribe", url.Values{
		"csrf_token": {"csrf-1"},
		"endpoint":   {"https://push.example.org/s/1"},
	}))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "not available") {
		t.Errorf("body does not say push is unavailable:\n%s", rec.Body.String())
	}
}

// TestPushSubscribeRefusesNonPublicEndpoint proves the endpoint validation
// refuses a non-public IP literal before it is stored: the server would
// otherwise POST to internal services from the reminder sweep.
func TestPushSubscribeRefusesNonPublicEndpoint(t *testing.T) {
	store := &fakePushStore{}
	s := New(discardLogger(), mustRenderer(t), nil, WithPush(store, nil, "test-public-key"))

	rec := httptest.NewRecorder()
	s.handlePushSubscribe(rec, pushRequest(t, s, "/push/subscribe", url.Values{
		"csrf_token":  {"csrf-1"},
		"endpoint":    {"https://127.0.0.1/send/1"},
		"keys_p256dh": {"k"},
		"keys_auth":   {"a"},
	}))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if store.subscribed.Endpoint != "" {
		t.Errorf("a non-public endpoint was stored: %+v", store.subscribed)
	}
}

// TestPushSubscribeRefusesEndpointWithCredentials proves a URL carrying
// userinfo is refused: the host a browser would visit could differ from the
// host the server connects to.
func TestPushSubscribeRefusesEndpointWithCredentials(t *testing.T) {
	store := &fakePushStore{}
	s := New(discardLogger(), mustRenderer(t), nil, WithPush(store, nil, "test-public-key"))

	rec := httptest.NewRecorder()
	s.handlePushSubscribe(rec, pushRequest(t, s, "/push/subscribe", url.Values{
		"csrf_token":  {"csrf-1"},
		"endpoint":    {"https://user:pass@push.example.org/s/1"},
		"keys_p256dh": {"k"},
		"keys_auth":   {"a"},
	}))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if store.subscribed.Endpoint != "" {
		t.Errorf("an endpoint with credentials was stored: %+v", store.subscribed)
	}
}

// TestPushSubscribeCapsSubscriptionsPerUser proves the per-user cap: a new
// endpoint past the cap is refused while renewing one already held still
// succeeds.
func TestPushSubscribeCapsSubscriptionsPerUser(t *testing.T) {
	store := &fakePushStore{}
	for i := range maxPushSubscriptionsPerUser {
		store.subs = append(store.subs, push.Subscription{
			Endpoint: fmt.Sprintf("https://push.example.org/s/%d", i),
		})
	}
	s := New(discardLogger(), mustRenderer(t), nil, WithPush(store, nil, "test-public-key"))

	rec := httptest.NewRecorder()
	s.handlePushSubscribe(rec, pushRequest(t, s, "/push/subscribe", url.Values{
		"csrf_token":  {"csrf-1"},
		"endpoint":    {"https://push.example.org/s/new"},
		"keys_p256dh": {"k"},
		"keys_auth":   {"a"},
	}))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("new endpoint past the cap: status = %d, want 400", rec.Code)
	}
	if store.subscribed.Endpoint != "" {
		t.Errorf("a new endpoint past the cap was stored: %+v", store.subscribed)
	}

	rec = httptest.NewRecorder()
	s.handlePushSubscribe(rec, pushRequest(t, s, "/push/subscribe", url.Values{
		"csrf_token":  {"csrf-1"},
		"endpoint":    {"https://push.example.org/s/0"},
		"keys_p256dh": {"k2"},
		"keys_auth":   {"a2"},
	}))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("renewing an existing endpoint at the cap: status = %d, want 204", rec.Code)
	}
	if store.subscribed.Endpoint != "https://push.example.org/s/0" {
		t.Errorf("renewal stored endpoint = %q, want the renewed one", store.subscribed.Endpoint)
	}
}

// TestPushSubscribeEndpointTakenIsConflict proves a store refusal to hand
// another account's endpoint over becomes a 409 rather than a 500.
func TestPushSubscribeEndpointTakenIsConflict(t *testing.T) {
	store := &fakePushStore{subscribeErr: push.ErrEndpointTaken}
	s := New(discardLogger(), mustRenderer(t), nil, WithPush(store, nil, "test-public-key"))

	rec := httptest.NewRecorder()
	s.handlePushSubscribe(rec, pushRequest(t, s, "/push/subscribe", url.Values{
		"csrf_token":  {"csrf-1"},
		"endpoint":    {"https://push.example.org/s/1"},
		"keys_p256dh": {"k"},
		"keys_auth":   {"a"},
	}))
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", rec.Code)
	}
}

// TestPushSubscribeTruncatesUserAgentOnRuneBoundary proves the stored user
// agent is capped without splitting a multi-byte character into invalid
// UTF-8.
func TestPushSubscribeTruncatesUserAgentOnRuneBoundary(t *testing.T) {
	store := &fakePushStore{}
	s := New(discardLogger(), mustRenderer(t), nil, WithPush(store, nil, "test-public-key"))
	req := pushRequest(t, s, "/push/subscribe", url.Values{
		"csrf_token":  {"csrf-1"},
		"endpoint":    {"https://push.example.org/s/1"},
		"keys_p256dh": {"k"},
		"keys_auth":   {"a"},
	})
	req.Header.Set("User-Agent", strings.Repeat("€", 200)) // 600 bytes, 3-byte runes

	rec := httptest.NewRecorder()
	s.handlePushSubscribe(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if !utf8.ValidString(store.subscribed.UserAgent) {
		t.Errorf("stored user agent is not valid UTF-8: %q", store.subscribed.UserAgent)
	}
	if len(store.subscribed.UserAgent) > 512 {
		t.Errorf("stored user agent is %d bytes, want at most 512", len(store.subscribed.UserAgent))
	}
}

// TestPushUnsubscribeRemovesEndpoint proves the unsubscribe path removes the
// endpoint the request names, for the session's user.
func TestPushUnsubscribeRemovesEndpoint(t *testing.T) {
	store := &fakePushStore{}
	s := New(discardLogger(), mustRenderer(t), nil, WithPush(store, nil, "test-public-key"))

	rec := httptest.NewRecorder()
	s.handlePushUnsubscribe(rec, pushRequest(t, s, "/push/unsubscribe", url.Values{
		"csrf_token": {"csrf-1"},
		"endpoint":   {"https://push.example.org/s/1"},
	}))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if len(store.unsubbed) != 1 || store.unsubbed[0] != "https://push.example.org/s/1" {
		t.Errorf("unsubscribed = %v, want the named endpoint", store.unsubbed)
	}
}

// TestReminderAdapterWindow proves the sweep window's semantics at the seam
// that owns them: the calendar adapter resolves each VALARM's fire instant and
// returns only the ones inside (from, to] — an alarm at from was the previous
// sweep's business and is excluded; at to it is due now and is included.
func TestReminderAdapterWindow(t *testing.T) {
	base := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	ics := icsEvent("uid-alarm", "Standup", base, base.Add(time.Hour),
		"BEGIN:VALARM\r\nACTION:DISPLAY\r\nTRIGGER:-PT15M\r\nDESCRIPTION:Standup\r\nEND:VALARM\r\n")
	// The alarm fires 15 minutes before the event starts.
	fire := base.Add(-15 * time.Minute)

	cal := newFakeCalendar()
	cal.calendars = []calendar.Calendar{{Path: "/cal/work", Name: "Work"}}
	cal.objects["/cal/work"] = []calendar.Object{
		mustObject(t, "/cal/work/e.ics", ics),
	}
	adapter := calendarReminders{forUser: func(string, string) calendar.Store { return cal }}

	// from is after the fire time: excluded.
	due, err := adapter.RemindersDue(t.Context(), "u", "p", fire.Add(time.Second), fire.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("RemindersDue: %v", err)
	}
	if len(due) != 0 {
		t.Errorf("an alarm at the excluded edge came back due: %+v", due)
	}

	// to is exactly the fire time: included (the (from, to] interval).
	due, err = adapter.RemindersDue(t.Context(), "u", "p", fire.Add(-time.Minute), fire)
	if err != nil {
		t.Fatalf("RemindersDue: %v", err)
	}
	if len(due) != 1 || due[0].Summary != "Standup" || !due[0].FireTime.Equal(fire) {
		t.Errorf("due = %+v, want the Standup alarm at its fire instant", due)
	}
}
