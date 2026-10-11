package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	ical "github.com/emersion/go-ical"

	"git.assilvestrar.club/lourenco/webmail"
	"git.assilvestrar.club/lourenco/webmail/internal/calendar"
	"git.assilvestrar.club/lourenco/webmail/internal/mailparse"
	"git.assilvestrar.club/lourenco/webmail/internal/store"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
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
	ren, err := web.New(webmail.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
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
