package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	ical "github.com/emersion/go-ical"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/calendar"
	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
	"git.assilvestrar.club/lourenco/squaresphere/internal/uerr"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// invitationUser is the attendee-side session: the account address is the
// attendee the invitations are addressed to.
func invitationUser() *AuthUser {
	return &AuthUser{ID: 9, Username: "bob@example.net", Password: "s3cret", CSRFToken: "csrf-1"}
}

// organizerUser is the organizer-side session.
func organizerUser() *AuthUser {
	return &AuthUser{ID: 9, Username: "alice@example.org", Password: "s3cret", CSRFToken: "csrf-1"}
}

// invitationServer wires the real templates over the calendar, sender, identity
// and message seams.
func invitationServerFor(t *testing.T, fc *fakeCalendar, sender Sender, ids IdentityStore, src MessageSource) *Server {
	t.Helper()
	return invitationServerForLogger(t, fc, sender, ids, src, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

// invitationServerForLogger is invitationServerFor with a caller-supplied
// logger, so a test can assert a diagnostic was logged.
func invitationServerForLogger(t *testing.T, fc *fakeCalendar, sender Sender, ids IdentityStore, src MessageSource, logger *slog.Logger) *Server {
	t.Helper()
	ren, err := web.New(squaresphere.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	opts := []Option{WithCalendar(&fakeCalendarFactory{store: fc}), WithMessageSource(src)}
	if sender != nil {
		opts = append(opts, WithSender(sender))
	}
	if ids != nil {
		opts = append(opts, WithIdentities(ids))
	}
	return New(logger, ren, nil, opts...)
}

// calendarPart encodes an iTIP event as the calendar part a message carries.
func calendarPart(t *testing.T, method string, event calendar.Event) mailparse.CalendarPart {
	t.Helper()
	data, err := calendar.EncodeITIP([]calendar.Event{event}, method, time.Now().UTC())
	if err != nil {
		t.Fatalf("EncodeITIP: %v", err)
	}
	return mailparse.CalendarPart{Method: method, Component: "vevent", Data: data}
}

// invitationMessageSource returns a source that opens a message carrying one
// iMIP part.
func invitationMessageSource(part mailparse.CalendarPart) *fakeMessageSource {
	return &fakeMessageSource{opened: &OpenedMessage{UID: 1, Message: &mailparse.Message{
		Header:    mailparse.Header{Subject: "Invitation: Project sync"},
		Plain:     "Invitation",
		Calendars: []mailparse.CalendarPart{part},
	}}}
}

// renderInvitationMessage drives handleMailMessage as user and returns the
// fragment body.
func renderInvitationMessage(t *testing.T, s *Server, user *AuthUser, target string) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil).
		WithContext(context.WithValue(t.Context(), authUserKey{}, user))
	rec := httptest.NewRecorder()
	s.handleMailMessage(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("handleMailMessage(%s) status = %d, want 200", target, rec.Code)
	}
	return rec.Body.String()
}

// requestEvent is a group-scheduled event the organizer sent to bob.
func requestEvent(uid, summary string, sequence int, attendees ...calendar.Attendee) calendar.Event {
	start := time.Date(2026, time.June, 1, 15, 0, 0, 0, time.UTC)
	return calendar.Event{
		UID:       uid,
		Summary:   summary,
		Start:     start,
		End:       start.Add(30 * time.Minute),
		Sequence:  sequence,
		Organizer: &calendar.Organizer{Address: "alice@example.org", CN: "Alice"},
		Attendees: attendees,
	}
}

// TestInvitationRequestRendersPromptAndWritesNothing proves a REQUEST renders
// the RSVP controls and mutates neither the calendar nor the mail on arrival.
func TestInvitationRequestRendersPromptAndWritesNothing(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	sender := &recordingSender{}
	part := calendarPart(t, calendar.MethodRequest, requestEvent("invite-1@example.test", "Project sync", 0,
		calendar.Attendee{Address: "bob@example.net", CN: "Bob", RSVP: true}))
	s := invitationServerFor(t, fc, sender, nil, invitationMessageSource(part))

	body := renderInvitationMessage(t, s, invitationUser(), "/mail/message?folder=INBOX&page=1&uid=1")

	for _, want := range []string{
		`data-invite-intent="request"`,
		"Project sync",
		"Alice &lt;alice@example.org&gt;",
		`class="message-invite-accept">Accept</button>`,
		"Tentative",
		"Decline",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("REQUEST banner missing %q:\n%s", want, body)
		}
	}
	if len(fc.put) != 0 {
		t.Errorf("REQUEST arrival wrote %d objects, want none", len(fc.put))
	}
	if len(sender.msgs) != 0 {
		t.Errorf("REQUEST arrival sent %d messages, want none", len(sender.msgs))
	}
}

// TestInvitationAcceptSendsReplyAndStoresEvent proves the Accept choice sends a
// method=REPLY with PARTSTAT=ACCEPTED to the organizer and stores the event.
func TestInvitationAcceptSendsReplyAndStoresEvent(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	sender := &recordingSender{}
	part := calendarPart(t, calendar.MethodRequest, requestEvent("invite-1@example.test", "Project sync", 0,
		calendar.Attendee{Address: "bob@example.net", CN: "Bob", RSVP: true}))
	s := invitationServerFor(t, fc, sender, nil, invitationMessageSource(part))

	rec := calendarRequest(t, http.MethodPost, "/mail/invitation?folder=INBOX&page=1&uid=1", url.Values{
		"csrf_token": {"csrf-1"},
		"intent":     {"accept"},
	}, invitationUser(), s.handleMailInvitation)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Your response was sent") {
		t.Errorf("accept did not report success:\n%s", rec.Body.String())
	}
	if len(sender.msgs) != 1 {
		t.Fatalf("sent %d messages, want 1 REPLY", len(sender.msgs))
	}
	msg := sender.msgs[0]
	if msg.From != "bob@example.net" {
		t.Errorf("envelope From = %q, want the attendee identity", msg.From)
	}
	if got := msg.Recipients; len(got) != 1 || got[0] != "alice@example.org" {
		t.Errorf("recipients = %v, want [alice@example.org]", got)
	}
	method, vevent, _ := sentCalendar(t, msg.Data)
	if method != calendar.MethodReply {
		t.Errorf("METHOD = %q, want REPLY", method)
	}
	if got := attendeeAddresses(vevent); len(got) != 1 || got[0] != "bob@example.net" {
		t.Errorf("REPLY ATTENDEEs = %v, want only the replying attendee", got)
	}
	att := vevent.Props.Get(ical.PropAttendee)
	if got := att.Params.Get(ical.ParamParticipationStatus); got != "ACCEPTED" {
		t.Errorf("REPLY PARTSTAT = %q, want ACCEPTED", got)
	}
	if org := vevent.Props.Get(ical.PropOrganizer); org == nil || org.Value != "mailto:alice@example.org" {
		t.Errorf("REPLY ORGANIZER = %v, want alice", org)
	}
	if prop := vevent.Props.Get("X-WEBMAIL-CANCEL-PENDING"); prop != nil {
		t.Errorf("REPLY leaked the pending-CANCEL ledger: %v", prop)
	}

	if len(fc.put) != 1 {
		t.Fatalf("stored %d objects, want 1", len(fc.put))
	}
	stored := findEvent(t, fc.put[0].cal, "")
	if got := stored.Props.Get(ical.PropAttendee).Params.Get(ical.ParamParticipationStatus); got != "ACCEPTED" {
		t.Errorf("stored PARTSTAT = %q, want ACCEPTED", got)
	}
}

// TestInvitationReplyRequiresConfirmation proves a REPLY renders a confirmation
// and mutates the stored event only when the organizer confirms.
func TestInvitationReplyRequiresConfirmation(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		scheduledEventICSWithAttendees("e-uid", "Project sync", start, start.Add(time.Hour),
			"bob@example.net", "carol@example.org"))}
	part := calendarPart(t, calendar.MethodReply, requestEvent("e-uid", "Project sync", 0,
		calendar.Attendee{Address: "bob@example.net", CN: "Bob", PartStat: "ACCEPTED"}))
	s := invitationServerFor(t, fc, nil, nil, invitationMessageSource(part))

	body := renderInvitationMessage(t, s, organizerUser(), "/mail/message?folder=INBOX&page=1&uid=1")
	for _, want := range []string{`data-invite-intent="reply"`, "Apply response", "ACCEPTED", "bob@example.net"} {
		if !strings.Contains(body, want) {
			t.Errorf("REPLY banner missing %q:\n%s", want, body)
		}
	}
	if len(fc.put) != 0 {
		t.Fatalf("REPLY render wrote %d objects, want none before confirmation", len(fc.put))
	}

	rec := calendarRequest(t, http.MethodPost, "/mail/invitation?folder=INBOX&page=1&uid=1", url.Values{
		"csrf_token": {"csrf-1"},
		"intent":     {"apply"},
	}, organizerUser(), s.handleMailInvitation)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "response was applied") {
		t.Errorf("apply did not report success:\n%s", rec.Body.String())
	}
	if len(fc.put) != 1 {
		t.Fatalf("stored %d objects, want 1 after confirmation", len(fc.put))
	}
	stored := fc.put[0].cal
	bob := propertyForAttendee(t, stored, "bob@example.net")
	if got := bob.Params.Get(ical.ParamParticipationStatus); got != "ACCEPTED" {
		t.Errorf("bob PARTSTAT = %q, want ACCEPTED", got)
	}
	carol := propertyForAttendee(t, stored, "carol@example.org")
	if got := carol.Params.Get(ical.ParamParticipationStatus); got != "NEEDS-ACTION" {
		t.Errorf("carol PARTSTAT = %q, want NEEDS-ACTION (only the addressed attendee changes)", got)
	}
}

// TestInvitationReplyOlderSequenceIgnored proves a reply for an older revision
// does not mutate the stored event.
func TestInvitationReplyOlderSequenceIgnored(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		icsEvent("e-uid", "Project sync", start, start.Add(time.Hour),
			"ORGANIZER;CN=Alice:mailto:alice@example.org\r\n"+
				"ATTENDEE;CN=Bob;PARTSTAT=NEEDS-ACTION:mailto:bob@example.net\r\n"+
				"SEQUENCE:2\r\n"))}
	part := calendarPart(t, calendar.MethodReply, requestEvent("e-uid", "Project sync", 0,
		calendar.Attendee{Address: "bob@example.net", CN: "Bob", PartStat: "ACCEPTED"}))
	s := invitationServerFor(t, fc, nil, nil, invitationMessageSource(part))

	rec := calendarRequest(t, http.MethodPost, "/mail/invitation?folder=INBOX&page=1&uid=1", url.Values{
		"csrf_token": {"csrf-1"},
		"intent":     {"apply"},
	}, organizerUser(), s.handleMailInvitation)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(fc.put) != 0 {
		t.Errorf("older reply wrote %d objects, want none", len(fc.put))
	}
	if !strings.Contains(rec.Body.String(), "older revision") {
		t.Errorf("older reply did not report being ignored:\n%s", rec.Body.String())
	}
}

// TestInvitationCancelBelowStoredSequenceIgnored proves a CANCEL older than the
// stored revision is ignored rather than removing the event.
func TestInvitationCancelBelowStoredSequenceIgnored(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		icsEvent("e-uid", "Project sync", start, start.Add(time.Hour),
			"ORGANIZER;CN=Alice:mailto:alice@example.org\r\n"+
				"ATTENDEE;CN=Bob;PARTSTAT=ACCEPTED:mailto:bob@example.net\r\n"+
				"SEQUENCE:2\r\n"))}
	part := calendarPart(t, calendar.MethodCancel, requestEvent("e-uid", "Project sync", 1,
		calendar.Attendee{Address: "bob@example.net", CN: "Bob", PartStat: "ACCEPTED"}))
	s := invitationServerFor(t, fc, nil, nil, invitationMessageSource(part))

	body := renderInvitationMessage(t, s, invitationUser(), "/mail/message?folder=INBOX&page=1&uid=1")
	if !strings.Contains(body, `data-invite-intent="cancel"`) || !strings.Contains(body, "Remove from calendar") {
		t.Errorf("CANCEL banner missing its remove control:\n%s", body)
	}

	rec := calendarRequest(t, http.MethodPost, "/mail/invitation?folder=INBOX&page=1&uid=1", url.Values{
		"csrf_token": {"csrf-1"},
		"intent":     {"remove"},
	}, invitationUser(), s.handleMailInvitation)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(fc.deleted) != 0 {
		t.Errorf("older cancellation deleted %v, want nothing", fc.deleted)
	}
	if !strings.Contains(rec.Body.String(), "older revision") {
		t.Errorf("older cancellation did not report being ignored:\n%s", rec.Body.String())
	}
}

// TestInvitationCancelRemovesStoredEvent proves a CANCEL at or above the stored
// revision removes the user's copy.
func TestInvitationCancelRemovesStoredEvent(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		icsEvent("e-uid", "Project sync", start, start.Add(time.Hour),
			"ORGANIZER;CN=Alice:mailto:alice@example.org\r\n"+
				"ATTENDEE;CN=Bob;PARTSTAT=ACCEPTED:mailto:bob@example.net\r\n"+
				"SEQUENCE:1\r\n"))}
	part := calendarPart(t, calendar.MethodCancel, requestEvent("e-uid", "Project sync", 2,
		calendar.Attendee{Address: "bob@example.net", CN: "Bob", PartStat: "ACCEPTED"}))
	s := invitationServerFor(t, fc, nil, nil, invitationMessageSource(part))

	rec := calendarRequest(t, http.MethodPost, "/mail/invitation?folder=INBOX&page=1&uid=1", url.Values{
		"csrf_token": {"csrf-1"},
		"intent":     {"remove"},
	}, invitationUser(), s.handleMailInvitation)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(fc.deleted) != 1 || fc.deleted[0] != "/cal/work/e.ics" {
		t.Errorf("deleted = %v, want the stored resource", fc.deleted)
	}
}

// TestInvitationCorrelatesIdentitiesNotHeaders proves the banner is driven by
// the cal-addresses against the user's send-as identities, never the RFC 5322
// From header.
func TestInvitationCorrelatesIdentitiesNotHeaders(t *testing.T) {
	t.Run("attendee identity wins over a spoofed From", func(t *testing.T) {
		fc := newFakeCalendar()
		fc.calendars = []calendar.Calendar{workCalendar()}
		ids := &fakeIdentityStore{rows: []store.Identity{{ID: 1, UserID: 9, Address: "alias@example.net"}}}
		part := calendarPart(t, calendar.MethodRequest, requestEvent("invite-1@example.test", "Project sync", 0,
			calendar.Attendee{Address: "alias@example.net", RSVP: true}))
		// The user's account is bob@example.net but the invitation is addressed
		// to their alias identity, and the From header impersonates bob.
		src := invitationMessageSource(part)
		src.opened.Message.Header.From = []mailparse.Address{{Mailbox: "bob", Host: "example.net"}}
		s := invitationServerFor(t, fc, nil, ids, src)

		body := renderInvitationMessage(t, s, invitationUser(), "/mail/message?folder=INBOX&page=1&uid=1")
		if !strings.Contains(body, `data-invite-intent="request"`) {
			t.Errorf("identity-addressed invitation did not render its prompt:\n%s", body)
		}
	})

	t.Run("spoofed From alone does not create a prompt", func(t *testing.T) {
		fc := newFakeCalendar()
		fc.calendars = []calendar.Calendar{workCalendar()}
		part := calendarPart(t, calendar.MethodRequest, requestEvent("invite-2@example.test", "Project sync", 0,
			calendar.Attendee{Address: "someone-else@example.net", RSVP: true}))
		src := invitationMessageSource(part)
		src.opened.Message.Header.From = []mailparse.Address{{Mailbox: "bob", Host: "example.net"}}
		s := invitationServerFor(t, fc, nil, nil, src)

		body := renderInvitationMessage(t, s, invitationUser(), "/mail/message?folder=INBOX&page=1&uid=1")
		if strings.Contains(body, `data-invite-intent=`) {
			t.Errorf("a spoofed From produced an invitation prompt:\n%s", body)
		}
	})
}

// TestInvitationRequiresCSRF proves the RSVP endpoint refuses a bad token.
func TestInvitationRequiresCSRF(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	part := calendarPart(t, calendar.MethodRequest, requestEvent("invite-1@example.test", "Project sync", 0,
		calendar.Attendee{Address: "bob@example.net", RSVP: true}))
	s := invitationServerFor(t, fc, nil, nil, invitationMessageSource(part))

	rec := calendarRequest(t, http.MethodPost, "/mail/invitation?folder=INBOX&page=1&uid=1", url.Values{
		"csrf_token": {"wrong"},
		"intent":     {"accept"},
	}, invitationUser(), s.handleMailInvitation)

	if rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403 for a bad CSRF token", rec.Code)
	}
	if len(fc.put) != 0 {
		t.Errorf("bad CSRF token wrote %d objects, want none", len(fc.put))
	}
}

// TestInvitationNewerRequestRefreshesStoredCopy proves accepting a reschedule
// rebuilds the user's stored copy from the invitation: the new time and
// SEQUENCE land on the stored resource, which keeps its path.
func TestInvitationNewerRequestRefreshesStoredCopy(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	uid := "invite-refresh@example.test"

	seq0 := requestEvent(uid, "Project sync", 0,
		calendar.Attendee{Address: "bob@example.net", CN: "Bob", RSVP: true})
	seq1 := requestEvent(uid, "Project sync", 1,
		calendar.Attendee{Address: "bob@example.net", CN: "Bob", RSVP: true})
	seq1.Start = seq0.Start.Add(2 * time.Hour)
	seq1.End = seq0.End.Add(2 * time.Hour)

	accept := func(part mailparse.CalendarPart) {
		t.Helper()
		s := invitationServerFor(t, fc, &recordingSender{}, nil, invitationMessageSource(part))
		rec := calendarRequest(t, http.MethodPost, "/mail/invitation?folder=INBOX&page=1&uid=1", url.Values{
			"csrf_token": {"csrf-1"},
			"intent":     {"accept"},
		}, invitationUser(), s.handleMailInvitation)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
		}
	}

	accept(calendarPart(t, calendar.MethodRequest, seq0))
	if len(fc.put) != 1 {
		t.Fatalf("first accept stored %d objects, want 1", len(fc.put))
	}
	firstPath := fc.put[0].path
	first := parsedStoredEvent(t, fc.put[0].cal)
	if !first.Start.Equal(seq0.Start) || first.Sequence != 0 {
		t.Fatalf("first stored copy = start %s seq %d, want %s seq 0", first.Start, first.Sequence, seq0.Start)
	}

	accept(calendarPart(t, calendar.MethodRequest, seq1))
	if len(fc.put) != 2 {
		t.Fatalf("second accept stored %d objects, want 2 (one per response)", len(fc.put))
	}
	if got := fc.put[1].path; got != firstPath {
		t.Errorf("stored path = %q, want the original %q (the collection must not move)", got, firstPath)
	}
	if got := len(fc.objects["/cal/work"]); got != 1 {
		t.Errorf("stored %d resources for one UID, want 1 (no duplicate)", got)
	}
	updated := parsedStoredEvent(t, fc.put[1].cal)
	if !updated.Start.Equal(seq1.Start) {
		t.Errorf("stored start = %s, want the reschedule's %s", updated.Start, seq1.Start)
	}
	if updated.Sequence != 1 {
		t.Errorf("stored SEQUENCE = %d, want 1 from the reschedule", updated.Sequence)
	}
	if got := propertyForAttendee(t, fc.put[1].cal, "bob@example.net").Params.Get(ical.ParamParticipationStatus); got != "ACCEPTED" {
		t.Errorf("stored PARTSTAT = %q, want ACCEPTED", got)
	}
}

// TestInvitationReplyWithMultipleAttendeesLogsAndAppliesFirst proves a
// non-conformant REPLY carrying more than one ATTENDEE is logged, not failed,
// and still applies the first attendee (RFC 5546 §3.2.3).
func TestInvitationReplyWithMultipleAttendeesLogsAndAppliesFirst(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		scheduledEventICSWithAttendees("e-uid", "Project sync", start, start.Add(time.Hour),
			"bob@example.net", "carol@example.org"))}
	part := calendarPart(t, calendar.MethodReply, requestEvent("e-uid", "Project sync", 0,
		calendar.Attendee{Address: "bob@example.net", CN: "Bob", PartStat: "ACCEPTED"},
		calendar.Attendee{Address: "carol@example.org", CN: "Carol", PartStat: "DECLINED"}))
	var logs bytes.Buffer
	s := invitationServerForLogger(t, fc, nil, nil, invitationMessageSource(part),
		slog.New(slog.NewTextHandler(&logs, nil)))

	rec := calendarRequest(t, http.MethodPost, "/mail/invitation?folder=INBOX&page=1&uid=1", url.Values{
		"csrf_token": {"csrf-1"},
		"intent":     {"apply"},
	}, organizerUser(), s.handleMailInvitation)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(logs.String(), "more than one attendee") {
		t.Errorf("multiple-attendee reply was not logged:\n%s", logs.String())
	}
	if len(fc.put) != 1 {
		t.Fatalf("stored %d objects, want 1 (the reply still applies)", len(fc.put))
	}
	stored := fc.put[0].cal
	if got := propertyForAttendee(t, stored, "bob@example.net").Params.Get(ical.ParamParticipationStatus); got != "ACCEPTED" {
		t.Errorf("bob PARTSTAT = %q, want ACCEPTED (the first attendee)", got)
	}
	if got := propertyForAttendee(t, stored, "carol@example.org").Params.Get(ical.ParamParticipationStatus); got != "NEEDS-ACTION" {
		t.Errorf("carol PARTSTAT = %q, want NEEDS-ACTION (only the first attendee applies)", got)
	}
}

// TestInvitationGroupAttendeeSkipped proves findAttendee matches individual
// mailboxes only: a CUTYPE=GROUP entry carrying the user's address is not an
// invitation for them (design §5.2).
func TestInvitationGroupAttendeeSkipped(t *testing.T) {
	t.Run("a lone group entry renders no prompt", func(t *testing.T) {
		fc := newFakeCalendar()
		fc.calendars = []calendar.Calendar{workCalendar()}
		part := calendarPart(t, calendar.MethodRequest, requestEvent("group-1@example.test", "Team sync", 0,
			calendar.Attendee{Address: "bob@example.net", CN: "Bob", CUTYPE: "GROUP", RSVP: true}))
		s := invitationServerFor(t, fc, nil, nil, invitationMessageSource(part))

		body := renderInvitationMessage(t, s, invitationUser(), "/mail/message?folder=INBOX&page=1&uid=1")
		if strings.Contains(body, `data-invite-intent="request"`) {
			t.Errorf("a CUTYPE=GROUP attendee produced an RSVP prompt:\n%s", body)
		}
	})

	t.Run("an individual entry after a group is still matched", func(t *testing.T) {
		fc := newFakeCalendar()
		fc.calendars = []calendar.Calendar{workCalendar()}
		part := calendarPart(t, calendar.MethodRequest, requestEvent("group-2@example.test", "Team sync", 0,
			calendar.Attendee{Address: "bob@example.net", CN: "Group", CUTYPE: "GROUP", RSVP: true},
			calendar.Attendee{Address: "bob@example.net", CN: "Bob", CUTYPE: "INDIVIDUAL", RSVP: true}))
		s := invitationServerFor(t, fc, nil, nil, invitationMessageSource(part))

		body := renderInvitationMessage(t, s, invitationUser(), "/mail/message?folder=INBOX&page=1&uid=1")
		if !strings.Contains(body, `data-invite-intent="request"`) {
			t.Errorf("the individual attendee was not matched:\n%s", body)
		}
	})
}

// TestStoreAttendeeResponseKeepsReplyLedger proves that recording an attendee's
// own response onto an already-stored resource rebuilds it without destroying
// the stored per-attendee reply ledger, so a later out-of-order REPLY is still
// rejected. This is the one model-rebuilding write that does not go through
// putEventsPendingCancels.
func TestStoreAttendeeResponseKeepsReplyLedger(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		icsEvent("keep-ledger-uid", "Project sync", start, start.Add(time.Hour),
			"ATTENDEE;CN=Bob;PARTSTAT=NEEDS-ACTION:mailto:bob@example.net\r\n"))}
	// Record the reply ledger on the stored body, as a prior applied REPLY would.
	applied := time.Date(2026, time.June, 1, 12, 0, 0, 0, time.UTC)
	calendar.SetAttendeeResponseRevision(fc.objects["/cal/work"][0].Data, "keep-ledger-uid", "bob@example.net", 2, applied)

	s := invitationServerFor(t, fc, nil, nil, nil)
	// A well-formed iTIP REQUEST carries DTSTAMP (RFC 5546 §3.2.2), and the replay
	// gate needs the incoming revision to be stamped to supersede the stored one.
	master := requestEvent("keep-ledger-uid", "Project sync", 0, calendar.Attendee{Address: "bob@example.net", RSVP: true})
	master.DTStamp = time.Now().UTC().Add(time.Minute)
	inv := &invitation{
		method:   calendar.MethodRequest,
		master:   master,
		attendee: &calendar.Attendee{Address: "bob@example.net"},
	}
	if err := s.storeAttendeeResponse(t.Context(), invitationUser(), inv, "ACCEPTED"); err != nil {
		t.Fatalf("storeAttendeeResponse error = %v", err)
	}
	if len(fc.put) != 1 {
		t.Fatalf("wrote %d objects, want 1", len(fc.put))
	}
	seq, got, ok := calendar.AttendeeResponseRevision(fc.put[0].cal, "keep-ledger-uid", "bob@example.net")
	if !ok || seq != 2 || !got.Equal(applied) {
		t.Fatalf("reply ledger after the accept = (%d, %s, %v), want (2, %s, true)", seq, got, ok, applied)
	}
}

// TestCalendarUIDComponent pins the UID validation that guards the DAV resource
// path: a sentinel-free, well-formed UID passes through escaped, while a
// separator, a leading dot, an empty value or a control character is refused so
// a sender-controlled UID can never shape the path.
func TestCalendarUIDComponent(t *testing.T) {
	tests := []struct {
		name string
		uid  string
		want string
		ok   bool
	}{
		{name: "normal", uid: "e-uid@example.org", want: "e-uid@example.org", ok: true},
		{name: "escaped space", uid: "e uid", want: "e%20uid", ok: true},
		{name: "traversal", uid: "../../victim", ok: false},
		{name: "slash", uid: "a/b", ok: false},
		{name: "backslash", uid: `..\x`, ok: false},
		{name: "leading dot", uid: ".hidden", ok: false},
		{name: "empty", uid: "", ok: false},
		{name: "control", uid: "abc\x00def", ok: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := calendarUIDComponent(tt.uid)
			if tt.ok {
				if err != nil || got != tt.want {
					t.Fatalf("calendarUIDComponent(%q) = (%q, %v), want (%q, nil)", tt.uid, got, err, tt.want)
				}
				return
			}
			if !errors.Is(err, errCalendarWrite) || got != "" {
				t.Fatalf("calendarUIDComponent(%q) = (%q, %v), want (\"\", errCalendarWrite)", tt.uid, got, err)
			}
		})
	}
}

// TestStoreAttendeeResponseRefusesHostileUID proves the create path refuses a
// sender-controlled UID that could shape the resource path, rather than
// escaping a separator into it.
func TestStoreAttendeeResponseRefusesHostileUID(t *testing.T) {
	for _, uid := range []string{"../../victim", "a/b", `..\x`, ".hidden"} {
		t.Run(uid, func(t *testing.T) {
			fc := newFakeCalendar()
			fc.calendars = []calendar.Calendar{workCalendar()}
			s := invitationServerFor(t, fc, nil, nil, nil)
			inv := &invitation{
				method:   calendar.MethodRequest,
				master:   requestEvent(uid, "Project sync", 0, calendar.Attendee{Address: "bob@example.net", RSVP: true}),
				attendee: &calendar.Attendee{Address: "bob@example.net"},
			}
			err := s.storeAttendeeResponse(t.Context(), invitationUser(), inv, "ACCEPTED")
			if !errors.Is(err, errCalendarWrite) {
				t.Fatalf("storeAttendeeResponse(uid=%q) error = %v, want errCalendarWrite", uid, err)
			}
			if len(fc.put) != 0 {
				t.Errorf("uid=%q wrote %d objects, want 0", uid, len(fc.put))
			}
		})
	}
}

// TestInvitationRefusesToDuplicateStoredResource proves the create-at-\n// calendars[0] fallback is refused (and logged) when a stored copy already
// exists but the rebuilt invitation no longer names the user, so no second
// resource with the same UID is written.
func TestInvitationRefusesToDuplicateStoredResource(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		icsEvent("dup-uid", "Project sync", start, start.Add(time.Hour),
			"ATTENDEE;CN=Bob;PARTSTAT=NEEDS-ACTION:mailto:bob@example.net\r\n"))}
	var logs bytes.Buffer
	s := invitationServerForLogger(t, fc, nil, nil, invitationMessageSource(
		calendarPart(t, calendar.MethodRequest, requestEvent("dup-uid", "Project sync", 0,
			calendar.Attendee{Address: "carol@example.net", RSVP: true}))),
		slog.New(slog.NewTextHandler(&logs, nil)))

	// The stored copy exists for this UID but names bob, while the invitation
	// names carol: the write must not fall through to a second resource.
	// The incoming REQUEST is stamped so it is not refused as a stale replay
	// before the duplicate check runs.
	master := requestEvent("dup-uid", "Project sync", 0, calendar.Attendee{Address: "carol@example.net", RSVP: true})
	master.DTStamp = time.Now().UTC().Add(time.Minute)
	inv := &invitation{
		method:   calendar.MethodRequest,
		master:   master,
		attendee: &calendar.Attendee{Address: "bob@example.net"},
	}
	err := s.storeAttendeeResponse(t.Context(), invitationUser(), inv, "ACCEPTED")
	if !errors.Is(err, errCalendarWrite) {
		t.Errorf("storeAttendeeResponse error = %v, want errCalendarWrite", err)
	}
	if len(fc.put) != 0 {
		t.Errorf("wrote %d objects, want none (a duplicate resource must be refused)", len(fc.put))
	}
	if !strings.Contains(logs.String(), "duplicate") {
		t.Errorf("duplicate-risk branch was not logged:\n%s", logs.String())
	}
}

// parsedStoredEvent decodes a stored resource and returns its single VEVENT.
func parsedStoredEvent(t *testing.T, cal *ical.Calendar) calendar.Event {
	t.Helper()
	events, err := calendar.ParseCalendar(cal, "")
	if err != nil {
		t.Fatalf("parse stored calendar: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("stored calendar carries %d VEVENTs, want 1", len(events))
	}
	return events[0]
}

// propertyForAttendee returns the ATTENDEE property with the given bare
// mailto: address.
func propertyForAttendee(t *testing.T, cal *ical.Calendar, address string) *ical.Prop {
	t.Helper()
	vevent := findEvent(t, cal, "")
	for _, prop := range vevent.Props.Values(ical.PropAttendee) {
		if strings.EqualFold(strings.TrimPrefix(prop.Value, "mailto:"), address) {
			return &prop
		}
	}
	t.Fatalf("no ATTENDEE %q in the encoded calendar", address)
	return nil
}

// calendarPartAt encodes an iTIP part with an explicit DTSTAMP, so a test can
// control the equal-SEQUENCE revision tie-break.
func calendarPartAt(t *testing.T, method string, event calendar.Event, stamp time.Time) mailparse.CalendarPart {
	t.Helper()
	data, err := calendar.EncodeITIP([]calendar.Event{event}, method, stamp)
	if err != nil {
		t.Fatalf("EncodeITIP: %v", err)
	}
	return mailparse.CalendarPart{Method: method, Component: "vevent", Data: data}
}

// icsEventStamped builds a one-resource VCALENDAR with an explicit DTSTAMP, so a
// test can set the stored revision the tie-break compares against.
func icsEventStamped(uid, summary string, start, end time.Time, stamp, extra string) string {
	return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//test//EN\r\n" +
		"BEGIN:VEVENT\r\n" +
		"UID:" + uid + "\r\n" +
		"DTSTAMP:" + stamp + "\r\n" +
		"DTSTART:" + start.UTC().Format("20060102T150405Z") + "\r\n" +
		"DTEND:" + end.UTC().Format("20060102T150405Z") + "\r\n" +
		"SUMMARY:" + summary + "\r\n" +
		extra +
		"END:VEVENT\r\nEND:VCALENDAR\r\n"
}

// TestInvitationReplyRecordsAppliedRevision proves an applied reply records its
// revision on the attendee's line (RFC 5546 §2.1.5), which is what rejects a
// later out-of-order reply from that attendee (see
// TestInvitationReplyRecordsRevisionPerAttendee).
func TestInvitationReplyRecordsAppliedRevision(t *testing.T) {
	start := withinWindow(1, 9)
	storedICS := func(stamp string) string {
		return icsEventStamped("e-uid", "Project sync", start, start.Add(time.Hour), stamp,
			"ORGANIZER;CN=Alice:mailto:alice@example.org\r\n"+
				"ATTENDEE;CN=Bob;PARTSTAT=NEEDS-ACTION:mailto:bob@example.net\r\n"+
				"SEQUENCE:2\r\n")
	}
	stampAt := func(s string) time.Time {
		t.Helper()
		ts, err := time.Parse("20060102T150405Z", s)
		if err != nil {
			t.Fatalf("parse stamp %q: %v", s, err)
		}
		return ts
	}

	t.Run("a newer stamp is applied and recorded", func(t *testing.T) {
		fc := newFakeCalendar()
		fc.calendars = []calendar.Calendar{workCalendar()}
		fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics", storedICS("20260601T110000Z"))}
		part := calendarPartAt(t, calendar.MethodReply, requestEvent("e-uid", "Project sync", 2,
			calendar.Attendee{Address: "bob@example.net", CN: "Bob", PartStat: "ACCEPTED"}),
			stampAt("20260601T120000Z"))
		s := invitationServerFor(t, fc, nil, nil, invitationMessageSource(part))

		rec := calendarRequest(t, http.MethodPost, "/mail/invitation?folder=INBOX&page=1&uid=1", url.Values{
			"csrf_token": {"csrf-1"},
			"intent":     {"apply"},
		}, organizerUser(), s.handleMailInvitation)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
		}
		if len(fc.put) != 1 {
			t.Fatalf("newer reply wrote %d objects, want 1", len(fc.put))
		}
		if got := propertyForAttendee(t, fc.put[0].cal, "bob@example.net").Params.Get(ical.ParamParticipationStatus); got != "ACCEPTED" {
			t.Errorf("stored PARTSTAT = %q, want ACCEPTED", got)
		}
		if got := propertyForAttendee(t, fc.put[0].cal, "bob@example.net").Params.Get("X-WEBMAIL-RESP-DTSTAMP"); got != "20260601T120000Z" {
			t.Errorf("recorded response DTSTAMP = %q, want 20260601T120000Z", got)
		}
		if got := propertyForAttendee(t, fc.put[0].cal, "bob@example.net").Params.Get("X-WEBMAIL-RESP-SEQ"); got != "2" {
			t.Errorf("recorded response SEQUENCE = %q, want 2", got)
		}
	})
}

// TestInvitationCancelEqualSequenceTieBreaksOnDTStamp proves the CANCEL gate
// uses the same tie-break: at equal SEQUENCE an older-stamped CANCEL leaves the
// event, a newer-stamped one removes it.
func TestInvitationCancelEqualSequenceTieBreaksOnDTStamp(t *testing.T) {
	start := withinWindow(1, 9)
	seed := func(fc *fakeCalendar, stamp string) {
		fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
			icsEventStamped("e-uid", "Project sync", start, start.Add(time.Hour), stamp,
				"ORGANIZER;CN=Alice:mailto:alice@example.org\r\n"+
					"ATTENDEE;CN=Bob;PARTSTAT=ACCEPTED:mailto:bob@example.net\r\n"+
					"SEQUENCE:2\r\n"))}
	}
	post := func(t *testing.T, fc *fakeCalendar, stamp string) *httptest.ResponseRecorder {
		t.Helper()
		ts, err := time.Parse("20060102T150405Z", stamp)
		if err != nil {
			t.Fatalf("parse stamp %q: %v", stamp, err)
		}
		part := calendarPartAt(t, calendar.MethodCancel, requestEvent("e-uid", "Project sync", 2,
			calendar.Attendee{Address: "bob@example.net", CN: "Bob", PartStat: "ACCEPTED"}), ts)
		s := invitationServerFor(t, fc, nil, nil, invitationMessageSource(part))
		return calendarRequest(t, http.MethodPost, "/mail/invitation?folder=INBOX&page=1&uid=1", url.Values{
			"csrf_token": {"csrf-1"},
			"intent":     {"remove"},
		}, invitationUser(), s.handleMailInvitation)
	}

	t.Run("an older stamp is ignored", func(t *testing.T) {
		fc := newFakeCalendar()
		fc.calendars = []calendar.Calendar{workCalendar()}
		seed(fc, "20260601T120000Z")
		rec := post(t, fc, "20260601T110000Z")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if len(fc.deleted) != 0 {
			t.Errorf("equal-sequence older cancellation deleted %v, want nothing", fc.deleted)
		}
		if !strings.Contains(rec.Body.String(), "older revision") {
			t.Errorf("older cancellation did not report being ignored:\n%s", rec.Body.String())
		}
	})

	t.Run("a newer stamp removes the event", func(t *testing.T) {
		fc := newFakeCalendar()
		fc.calendars = []calendar.Calendar{workCalendar()}
		seed(fc, "20260601T110000Z")
		rec := post(t, fc, "20260601T120000Z")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if len(fc.deleted) != 1 || fc.deleted[0] != "/cal/work/e.ics" {
			t.Errorf("deleted = %v, want the stored resource", fc.deleted)
		}
	})
}

// TestInvitationStaleRequestIgnored proves a re-delivered REQUEST older than the
// stored revision neither rewrites the user's copy nor sends a REPLY: the
// attendee-side gate matches the REPLY/CANCEL staleness gates.
func TestInvitationStaleRequestIgnored(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		icsEventStamped("e-uid", "Project sync", start, start.Add(time.Hour), "20260601T120000Z",
			"ORGANIZER;CN=Alice:mailto:alice@example.org\r\n"+
				"ATTENDEE;CN=Bob;PARTSTAT=ACCEPTED:mailto:bob@example.net\r\n"+
				"SEQUENCE:2\r\n"))}
	sender := &recordingSender{}
	part := calendarPart(t, calendar.MethodRequest, requestEvent("e-uid", "Project sync", 1,
		calendar.Attendee{Address: "bob@example.net", CN: "Bob", RSVP: true}))
	s := invitationServerFor(t, fc, sender, nil, invitationMessageSource(part))

	rec := calendarRequest(t, http.MethodPost, "/mail/invitation?folder=INBOX&page=1&uid=1", url.Values{
		"csrf_token": {"csrf-1"},
		"intent":     {"accept"},
	}, invitationUser(), s.handleMailInvitation)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	if len(fc.put) != 0 {
		t.Errorf("stale request wrote %d objects, want none", len(fc.put))
	}
	if len(sender.msgs) != 0 {
		t.Errorf("stale request sent %d replies, want none", len(sender.msgs))
	}
	if !strings.Contains(rec.Body.String(), "older revision") {
		t.Errorf("stale request did not report being ignored:\n%s", rec.Body.String())
	}
}

// TestInvitationReplayWithoutDTStampIgnored proves a re-delivered REQUEST that
// carries the stored SEQUENCE but no DTSTAMP cannot overwrite the stored copy
// (T8): with no stamp there is no revision evidence that the re-delivery is
// newer, so it is refused. A stamped equal-SEQUENCE re-delivery still applies on
// a later DTSTAMP, and an unstamped stored copy still proves nothing and so
// still accepts the message.
func TestInvitationReplayWithoutDTStampIgnored(t *testing.T) {
	start := withinWindow(1, 9)
	// requestICS builds the resource by hand so a test can omit DTSTAMP, which
	// calendar.EncodeITIP never does: RFC 5546 §3.2.2 requires the property.
	requestICS := func(seq int, stamp string) string {
		var b strings.Builder
		b.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//test//EN\r\nMETHOD:REQUEST\r\nBEGIN:VEVENT\r\n")
		b.WriteString("UID:e-uid\r\n")
		if stamp != "" {
			b.WriteString("DTSTAMP:" + stamp + "\r\n")
		}
		fmt.Fprintf(&b, "DTSTART:%s\r\n", start.UTC().Format("20060102T150405Z"))
		fmt.Fprintf(&b, "DTEND:%s\r\n", start.Add(time.Hour).UTC().Format("20060102T150405Z"))
		b.WriteString("SUMMARY:Project sync\r\nORGANIZER;CN=Alice:mailto:alice@example.org\r\n")
		b.WriteString("ATTENDEE;CN=Bob;RSVP=TRUE:mailto:bob@example.net\r\n")
		fmt.Fprintf(&b, "SEQUENCE:%d\r\n", seq)
		b.WriteString("END:VEVENT\r\nEND:VCALENDAR\r\n")
		return b.String()
	}
	seed := func(t *testing.T, stored string) *fakeCalendar {
		t.Helper()
		fc := newFakeCalendar()
		fc.calendars = []calendar.Calendar{workCalendar()}
		fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics", stored)}
		return fc
	}
	accept := func(t *testing.T, fc *fakeCalendar, incoming string) *httptest.ResponseRecorder {
		t.Helper()
		part := mailparse.CalendarPart{Method: calendar.MethodRequest, Component: "vevent", Data: []byte(incoming)}
		s := invitationServerFor(t, fc, &recordingSender{}, nil, invitationMessageSource(part))
		return calendarRequest(t, http.MethodPost, "/mail/invitation?folder=INBOX&page=1&uid=1", url.Values{
			"csrf_token": {"csrf-1"},
			"intent":     {"accept"},
		}, invitationUser(), s.handleMailInvitation)
	}

	t.Run("an equal-sequence replay with no DTSTAMP is refused", func(t *testing.T) {
		fc := seed(t, requestICS(2, "20260601T120000Z"))
		rec := accept(t, fc, requestICS(2, ""))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if len(fc.put) != 0 {
			t.Errorf("stored %d objects, want none (a replay must not overwrite the stored copy)", len(fc.put))
		}
		if !strings.Contains(rec.Body.String(), "older revision") {
			t.Errorf("unstamped replay did not report being ignored:\n%s", rec.Body.String())
		}
	})

	t.Run("a stamped equal-sequence replay with a later DTSTAMP applies", func(t *testing.T) {
		fc := seed(t, requestICS(2, "20260601T110000Z"))
		rec := accept(t, fc, requestICS(2, "20260601T120000Z"))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if len(fc.put) != 1 {
			t.Errorf("stored %d objects, want 1 (a later DTSTAMP supersedes the stored revision)", len(fc.put))
		}
	})

	t.Run("an unstamped stored copy cannot prove staleness", func(t *testing.T) {
		fc := seed(t, requestICS(2, ""))
		rec := accept(t, fc, requestICS(2, ""))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if len(fc.put) != 1 {
			t.Errorf("stored %d objects, want 1 (a missing stored stamp proves nothing)", len(fc.put))
		}
	})
}

// TestInvitationReplyRecordsRevisionPerAttendee proves a reply is judged against
// the replying attendee's own last response, not a shared stamp: a delayed first
// reply from bob is applied even after carol replied later, while bob's own
// out-of-order re-reply is ignored.
func TestInvitationReplyRecordsRevisionPerAttendee(t *testing.T) {
	seed := func(t *testing.T) *fakeCalendar {
		t.Helper()
		fc := newFakeCalendar()
		fc.calendars = []calendar.Calendar{workCalendar()}
		start := withinWindow(1, 9)
		fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
			icsEventStamped("e-uid", "Project sync", start, start.Add(time.Hour), "20260601T100000Z",
				"ORGANIZER;CN=Alice:mailto:alice@example.org\r\n"+
					"ATTENDEE;CN=Bob;PARTSTAT=NEEDS-ACTION:mailto:bob@example.net\r\n"+
					"ATTENDEE;CN=Carol;PARTSTAT=NEEDS-ACTION:mailto:carol@example.org\r\n"+
					"SEQUENCE:2\r\n"))}
		return fc
	}
	post := func(t *testing.T, fc *fakeCalendar, reply calendar.Attendee, stamp string) *httptest.ResponseRecorder {
		t.Helper()
		ts, err := time.Parse("20060102T150405Z", stamp)
		if err != nil {
			t.Fatalf("parse stamp %q: %v", stamp, err)
		}
		part := calendarPartAt(t, calendar.MethodReply, requestEvent("e-uid", "Project sync", 2, reply), ts)
		s := invitationServerFor(t, fc, nil, nil, invitationMessageSource(part))
		return calendarRequest(t, http.MethodPost, "/mail/invitation?folder=INBOX&page=1&uid=1", url.Values{
			"csrf_token": {"csrf-1"},
			"intent":     {"apply"},
		}, organizerUser(), s.handleMailInvitation)
	}
	partStatOf := func(t *testing.T, fc *fakeCalendar, address string) string {
		t.Helper()
		if len(fc.put) == 0 {
			t.Fatal("no calendar write to inspect")
		}
		return propertyForAttendee(t, fc.put[len(fc.put)-1].cal, address).Params.Get(ical.ParamParticipationStatus)
	}

	t.Run("a delayed first reply is not suppressed by another attendee", func(t *testing.T) {
		fc := seed(t)
		if rec := post(t, fc, calendar.Attendee{Address: "carol@example.org", CN: "Carol", PartStat: "ACCEPTED"}, "20260601T120500Z"); rec.Code != http.StatusOK {
			t.Fatalf("carol status = %d, want 200", rec.Code)
		}
		if rec := post(t, fc, calendar.Attendee{Address: "bob@example.net", CN: "Bob", PartStat: "ACCEPTED"}, "20260601T120000Z"); rec.Code != http.StatusOK {
			t.Fatalf("bob status = %d, want 200", rec.Code)
		}
		if got := partStatOf(t, fc, "bob@example.net"); got != "ACCEPTED" {
			t.Errorf("bob PARTSTAT = %q, want ACCEPTED (a delayed first reply must apply)", got)
		}
	})

	t.Run("an attendee's own out-of-order re-reply is ignored", func(t *testing.T) {
		fc := seed(t)
		post(t, fc, calendar.Attendee{Address: "bob@example.net", CN: "Bob", PartStat: "ACCEPTED"}, "20260601T120000Z")
		if got := partStatOf(t, fc, "bob@example.net"); got != "ACCEPTED" {
			t.Fatalf("bob PARTSTAT after first reply = %q, want ACCEPTED", got)
		}
		rec := post(t, fc, calendar.Attendee{Address: "bob@example.net", CN: "Bob", PartStat: "DECLINED"}, "20260601T110000Z")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "older revision") {
			t.Errorf("out-of-order re-reply did not report being ignored:\n%s", rec.Body.String())
		}
		if got := partStatOf(t, fc, "bob@example.net"); got != "ACCEPTED" {
			t.Errorf("bob PARTSTAT = %q, want ACCEPTED (the stale DECLINED must not apply)", got)
		}
	})
}

// TestStaleRevision pins the event-level staleness rule used by the REQUEST and
// CANCEL gates: SEQUENCE decides, and at equal SEQUENCE the DTSTAMP tie-break
// needs evidence on both sides, except that a stamped stored copy beats an
// incoming revision that carries no stamp at all (T8's replayed REQUEST).
func TestStaleRevision(t *testing.T) {
	stamp := func(s string) time.Time {
		t.Helper()
		ts, err := time.Parse("20060102T150405Z", s)
		if err != nil {
			t.Fatalf("parse stamp %q: %v", s, err)
		}
		return ts
	}
	tests := []struct {
		name             string
		stored, incoming calendar.Event
		want             bool
	}{
		{"higher stored sequence is stale", calendar.Event{Sequence: 2}, calendar.Event{Sequence: 1}, true},
		{"lower stored sequence is not stale", calendar.Event{Sequence: 1}, calendar.Event{Sequence: 2}, false},
		{"higher incoming sequence is not stale without a stamp", calendar.Event{Sequence: 1, DTStamp: stamp("20260601T120000Z")}, calendar.Event{Sequence: 2}, false},
		{"equal sequence, later stored stamp is stale", calendar.Event{Sequence: 2, DTStamp: stamp("20260601T120000Z")}, calendar.Event{Sequence: 2, DTStamp: stamp("20260601T110000Z")}, true},
		{"equal sequence, later incoming stamp is not stale", calendar.Event{Sequence: 2, DTStamp: stamp("20260601T110000Z")}, calendar.Event{Sequence: 2, DTStamp: stamp("20260601T120000Z")}, false},
		{"equal sequence, missing incoming stamp is stale against a stamped stored copy", calendar.Event{Sequence: 2, DTStamp: stamp("20260601T120000Z")}, calendar.Event{Sequence: 2}, true},
		{"equal sequence, no stamp on either side cannot prove staleness", calendar.Event{Sequence: 2}, calendar.Event{Sequence: 2}, false},
		{"equal sequence, missing stored stamp cannot prove staleness", calendar.Event{Sequence: 2}, calendar.Event{Sequence: 2, DTStamp: stamp("20260601T120000Z")}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := staleRevision(tt.stored, tt.incoming); got != tt.want {
				t.Errorf("staleRevision() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestInvitationReplyFromNonGuestReportsGuestList proves the guest-list check
// precedes the revision gate, so a stranger's stale reply is reported as not on
// the guest list rather than as an old revision.
func TestInvitationReplyFromNonGuestReportsGuestList(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		icsEventStamped("e-uid", "Project sync", start, start.Add(time.Hour), "20260601T120000Z",
			"ORGANIZER;CN=Alice:mailto:alice@example.org\r\n"+
				"ATTENDEE;CN=Bob;PARTSTAT=NEEDS-ACTION:mailto:bob@example.net\r\n"+
				"SEQUENCE:2\r\n"))}
	// An older revision (seq 1) from carol, who is not on the guest list.
	part := calendarPart(t, calendar.MethodReply, requestEvent("e-uid", "Project sync", 1,
		calendar.Attendee{Address: "carol@example.org", CN: "Carol", PartStat: "ACCEPTED"}))
	s := invitationServerFor(t, fc, nil, nil, invitationMessageSource(part))

	rec := calendarRequest(t, http.MethodPost, "/mail/invitation?folder=INBOX&page=1&uid=1", url.Values{
		"csrf_token": {"csrf-1"},
		"intent":     {"apply"},
	}, organizerUser(), s.handleMailInvitation)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(fc.put) != 0 {
		t.Errorf("non-guest reply wrote %d objects, want none", len(fc.put))
	}
	if !strings.Contains(rec.Body.String(), "not on the guest list") {
		t.Errorf("non-guest reply did not report the guest list:\n%s", rec.Body.String())
	}
}

// TestCalendarEditKeepsReplyLedgerRejectsSupersededReply proves a whole-event
// edit rebuilds the resource from the model without destroying the stored
// per-attendee reply ledger, so a REPLY for a superseded revision is still
// rejected after the edit rather than overwriting the newer decision.
func TestCalendarEditKeepsReplyLedgerRejectsSupersededReply(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		icsEventStamped("e-uid", "Project sync", start, start.Add(time.Hour), "20260601T120000Z",
			"ORGANIZER;CN=Alice:mailto:alice@example.org\r\n"+
				"ATTENDEE;CN=Bob;PARTSTAT=ACCEPTED:mailto:bob@example.net\r\n"+
				"SEQUENCE:2\r\n"))}
	// Record the reply ledger on the stored body, as a prior applied REPLY would.
	applied := time.Date(2026, time.June, 1, 12, 0, 0, 0, time.UTC)
	calendar.SetAttendeeResponseRevision(fc.objects["/cal/work"][0].Data, "e-uid", "bob@example.net", 2, applied)

	s := invitationServerFor(t, fc, nil, nil, nil)
	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
		"uid":        {"e-uid"},
		"calendar":   {"/cal/work"},
		"title":      {"Project sync (edited)"},
		"from":       {start.Format("2006-01-02T15:04")},
		"to":         {start.Add(time.Hour).Format("2006-01-02T15:04")},
		"timezone":   {"UTC"},
	}, organizerUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Event saved.") {
		t.Fatalf("edit failed: code=%d\n%s", rec.Code, rec.Body.String())
	}
	if len(fc.put) != 1 {
		t.Fatalf("edit wrote %d objects, want 1", len(fc.put))
	}
	seq, got, ok := calendar.AttendeeResponseRevision(fc.put[0].cal, "e-uid", "bob@example.net")
	if !ok || seq != 2 || !got.Equal(applied) {
		t.Fatalf("reply ledger after the edit = (%d, %s, %v), want (2, %s, true)", seq, got, ok, applied)
	}

	// A REPLY with the same SEQUENCE but an older stamp is superseded and must
	// be rejected rather than overwriting the newer recorded decision.
	part := calendarPartAt(t, calendar.MethodReply, requestEvent("e-uid", "Project sync", 2,
		calendar.Attendee{Address: "bob@example.net", CN: "Bob", PartStat: "DECLINED"}),
		applied.Add(-time.Hour))
	apply := invitationServerFor(t, fc, nil, nil, invitationMessageSource(part))
	replyRec := calendarRequest(t, http.MethodPost, "/mail/invitation?folder=INBOX&page=1&uid=1", url.Values{
		"csrf_token": {"csrf-1"},
		"intent":     {"apply"},
	}, organizerUser(), apply.handleMailInvitation)
	if replyRec.Code != http.StatusOK {
		t.Fatalf("reply status = %d, want 200\n%s", replyRec.Code, replyRec.Body.String())
	}
	if !strings.Contains(replyRec.Body.String(), "older revision") {
		t.Errorf("superseded reply was not rejected:\n%s", replyRec.Body.String())
	}
	if len(fc.put) != 1 {
		t.Errorf("superseded reply wrote the resource: %d puts", len(fc.put))
	}
	if got := propertyForAttendee(t, fc.objects["/cal/work"][0].Data, "bob@example.net").Params.Get(ical.ParamParticipationStatus); got != "ACCEPTED" {
		t.Errorf("superseded reply changed the stored PARTSTAT to %q, want ACCEPTED", got)
	}
}

// TestInvitationFailureNeverRendersAnInternalError is ticket 08's reproduction.
// invitationFailure maps an internal invitation error onto the sentence the
// message view's banner shows, and its default branch used to return
// err.Error(): a cause nobody wrote a sentence for therefore reached the page
// with its own developer wording, and any sender-chosen value quoted inside it.
// The mapper must render only text uerr.WithMessage vouched for, and the
// taxonomy's generic sentence otherwise.
func TestInvitationFailureNeverRendersAnInternalError(t *testing.T) {
	// The address parser's wording, which is what a reply that cannot be
	// prepared carries out of net/mail. The banner must never show it.
	const parserText = `mail: invalid address "Bob <bob@example.org"`

	tests := []struct {
		name string
		err  error
		want string
	}{
		{
			name: "a reply that could not be prepared",
			err:  uerr.WithMessage(errors.New(parserText), "The response email could not be prepared."),
			want: "The response email could not be prepared.",
		},
		{
			name: "a cause nobody vouched for",
			err:  errors.New(parserText),
			want: uerr.DefaultMessage,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := invitationFailure(tt.err)
			if got != tt.want {
				t.Errorf("invitationFailure = %q, want %q", got, tt.want)
			}
			for _, leak := range []string{parserText, "mail:"} {
				if strings.Contains(got, leak) {
					t.Errorf("invitationFailure leaked the cause's own text %q: %q", leak, got)
				}
			}
		})
	}
}

// TestInvitationAcceptWithUnusableOrganizerKeepsTheBannerClean drives an RSVP
// accept over a message whose ORGANIZER address no mail client could use and
// asserts the banner still carries a sentence rather than an address the sender
// chose. An accept on such a message succeeds today — the reply is written with
// the address verbatim — so this guards the rendered text on the branch the
// ticket names without depending on which internal step fails.
func TestInvitationAcceptWithUnusableOrganizerKeepsTheBannerClean(t *testing.T) {
	const organizer = "alice example.org"
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	part := calendarPart(t, calendar.MethodRequest, requestEvent("invite-1@example.test", "Project sync", 0,
		calendar.Attendee{Address: "bob@example.net", CN: "Bob", RSVP: true}))
	part.Data = bytes.Replace(part.Data, []byte("mailto:alice@example.org"), []byte(organizer), 1)
	s := invitationServerFor(t, fc, &recordingSender{}, nil, invitationMessageSource(part))

	rec := calendarRequest(t, http.MethodPost, "/mail/invitation?folder=INBOX&page=1&uid=1", url.Values{
		"csrf_token": {"csrf-1"},
		"intent":     {"accept"},
	}, invitationUser(), s.handleMailInvitation)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `class="message-invite-notice" role="status"`) {
		t.Errorf("the accept reported no notice:\n%s", body)
	}
	for _, leak := range []string{"mail:", "calendar:", "server:"} {
		if strings.Contains(body, leak) {
			t.Errorf("the banner leaked internal error text %q:\n%s", leak, body)
		}
	}
}

// TestFindAttendeeMatchesAcrossEAIWireForms proves the iMIP reply match works
// across internationalized wire forms: an attendee stored with an A-label
// domain is found by a reply carrying the same mailbox in U-label form, and
// the reverse.
func TestFindAttendeeMatchesAcrossEAIWireForms(t *testing.T) {
	attendees := []calendar.Attendee{
		{Address: "alice@xn--bcher-kva.example", PartStat: "NEEDS-ACTION"},
	}

	if findAttendee(attendees, map[string]bool{normalizeAddress("alice@bücher.example"): true}) == nil {
		t.Error("a U-label reply did not match an A-label attendee: the two wire forms are one mailbox")
	}
	other := []calendar.Attendee{{Address: "alice@bücher.example"}}
	if findAttendee(other, map[string]bool{normalizeAddress("ALICE@xn--bcher-kva.example"): true}) == nil {
		t.Error("an A-label reply did not match a U-label attendee")
	}
}
