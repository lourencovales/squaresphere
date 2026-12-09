package server

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	ical "github.com/emersion/go-ical"
	gomessage "github.com/emersion/go-message"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/calendar"
	"git.assilvestrar.club/lourenco/squaresphere/internal/smtp"
	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// recordingSender is the Sender seam stand-in for the invitation tests: it
// records every transmitted message (an invitation sends one per attendee).
type recordingSender struct {
	msgs []*smtp.Message
	err  error
	// fail, when set, is consulted before each message so a test can fail one
	// recipient (or one attempt) without failing every send.
	fail func(msg *smtp.Message) error
}

func (r *recordingSender) Send(_ context.Context, _, _ string, msg *smtp.Message) error {
	if r.fail != nil {
		if err := r.fail(msg); err != nil {
			return err
		}
	}
	if r.err != nil {
		return r.err
	}
	r.msgs = append(r.msgs, msg)
	return nil
}

// invitationServer builds the real templates over the calendar, sender, and
// identity seams.
func invitationServer(t *testing.T, fc *fakeCalendar, sender Sender, ids IdentityStore) *Server {
	t.Helper()
	ren, err := web.New(squaresphere.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	opts := []Option{WithCalendar(&fakeCalendarFactory{store: fc})}
	if sender != nil {
		opts = append(opts, WithSender(sender))
	}
	if ids != nil {
		opts = append(opts, WithIdentities(ids))
	}
	return New(logger, ren, nil, opts...)
}

// scheduledEventICS is a stored event already carrying an organizer, an
// attendee, and SEQUENCE 0.
func scheduledEventICS(uid, summary string, start, end time.Time, extra string) string {
	return icsEvent(uid, summary, start, end,
		"ORGANIZER;CN=Alice:mailto:alice@example.org\r\n"+
			"ATTENDEE;CN=Bob;PARTSTAT=NEEDS-ACTION;RSVP=TRUE:mailto:bob@example.net\r\n"+
			"SEQUENCE:0\r\n"+extra)
}

// scheduledEventICSWithAttendees is a stored scheduled event carrying the
// given attendee addresses, so a test can remove or clear them.
func scheduledEventICSWithAttendees(uid, summary string, start, end time.Time, attendees ...string) string {
	var b strings.Builder
	b.WriteString("ORGANIZER;CN=Alice:mailto:alice@example.org\r\n")
	for i, addr := range attendees {
		fmt.Fprintf(&b, "ATTENDEE;CN=Person%d;PARTSTAT=NEEDS-ACTION;RSVP=TRUE:mailto:%s\r\n", i, addr)
	}
	b.WriteString("SEQUENCE:0\r\n")
	return icsEvent(uid, summary, start, end, b.String())
}

// sentCalendar decodes an outgoing message and returns the VCALENDAR-level
// METHOD, its VEVENT, and the Content-Type method parameter of the text/calendar
// part. It fails if the part carries a Content-Disposition.
func sentCalendar(t *testing.T, raw []byte) (string, *ical.Component, string) {
	t.Helper()
	e, err := gomessage.Read(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("read sent message: %v", err)
	}
	if got := e.Header.Get("Content-Class"); got != "urn:content-classes:calendarmessage" {
		t.Errorf("Content-Class = %q, want urn:content-classes:calendarmessage", got)
	}
	mr := e.MultipartReader()
	if mr == nil {
		t.Fatalf("sent message is not multipart:\n%s", raw)
	}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("NextPart: %v", err)
		}
		mediaType, params, err := part.Header.ContentType()
		if err != nil {
			t.Fatalf("ContentType: %v", err)
		}
		if mediaType != "text/calendar" {
			continue
		}
		if disp := part.Header.Get("Content-Disposition"); disp != "" {
			t.Errorf("text/calendar part Content-Disposition = %q, want none", disp)
		}
		body, err := io.ReadAll(part.Body)
		if err != nil {
			t.Fatalf("read calendar body: %v", err)
		}
		cal, err := ical.NewDecoder(bytes.NewReader(body)).Decode()
		if err != nil {
			t.Fatalf("decode calendar part: %v\n%s", err, body)
		}
		method, err := cal.Props.Text(ical.PropMethod)
		if err != nil {
			t.Fatalf("calendar METHOD: %v", err)
		}
		if method != params["method"] {
			t.Errorf("METHOD %q != Content-Type method %q", method, params["method"])
		}
		events := vevents(cal)
		if len(events) != 1 {
			t.Fatalf("calendar carries %d VEVENTs, want 1", len(events))
		}
		return method, events[0], params["method"]
	}
	t.Fatalf("no text/calendar part in sent message:\n%s", raw)
	return "", nil, ""
}

// attendeeAddresses returns the bare addresses of a VEVENT's ATTENDEE lines.
func attendeeAddresses(vevent *ical.Component) []string {
	var out []string
	for _, prop := range vevent.Props.Values(ical.PropAttendee) {
		out = append(out, strings.TrimPrefix(prop.Value, "mailto:"))
	}
	return out
}

func TestCalendarSaveSendsRequestPerAttendee(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	sender := &recordingSender{}
	s := invitationServer(t, fc, sender, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"calendar":   {"/cal/work"},
		"title":      {"Project sync"},
		"from":       {"2026-06-01T15:00"},
		"to":         {"2026-06-01T15:30"},
		"timezone":   {"UTC"},
		"attendees":  {"bob@example.net, carol@example.org"},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	if len(fc.put) != 1 {
		t.Fatalf("put called %d times, want 1", len(fc.put))
	}
	if len(sender.msgs) != 2 {
		t.Fatalf("sent %d messages, want 2 (one per attendee)", len(sender.msgs))
	}
	wantRecipients := map[string]string{"bob@example.net": "", "carol@example.org": ""}
	for _, msg := range sender.msgs {
		if len(msg.Recipients) != 1 {
			t.Fatalf("message has %d recipients, want 1", len(msg.Recipients))
		}
		if msg.From != "alice@example.org" {
			t.Errorf("envelope From = %q, want the organizer identity", msg.From)
		}
		if _, ok := wantRecipients[msg.Recipients[0]]; !ok {
			t.Fatalf("unexpected recipient %q", msg.Recipients[0])
		}
		delete(wantRecipients, msg.Recipients[0])
		method, vevent, _ := sentCalendar(t, msg.Data)
		if method != calendar.MethodRequest {
			t.Errorf("METHOD = %q, want REQUEST", method)
		}
		org := vevent.Props.Get(ical.PropOrganizer)
		if org == nil || org.Value != "mailto:alice@example.org" {
			t.Errorf("ORGANIZER = %v, want mailto:alice@example.org", org)
		}
		if got := attendeeAddresses(vevent); len(got) != 2 {
			t.Errorf("ATTENDEEs = %v, want both invitees", got)
		}
		if vevent.Props.Get(ical.PropSequence) != nil {
			t.Errorf("first invitation should carry no SEQUENCE, got %q",
				vevent.Props.Get(ical.PropSequence).Value)
		}
	}
	if len(wantRecipients) != 0 {
		t.Errorf("recipients not delivered: %v", wantRecipients)
	}

	stored := findEvent(t, fc.put[0].cal, "")
	if stored.Props.Get(ical.PropOrganizer) == nil {
		t.Error("stored event has no ORGANIZER")
	}
	if len(stored.Props.Values(ical.PropAttendee)) != 2 {
		t.Error("stored event does not carry both ATTENDEEs")
	}
}

func TestCalendarSaveWithoutAttendeesSendsNothing(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	sender := &recordingSender{}
	s := invitationServer(t, fc, sender, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"calendar":   {"/cal/work"},
		"title":      {"Dentist"},
		"from":       {"2026-06-01T15:00"},
		"to":         {"2026-06-01T15:30"},
		"timezone":   {"UTC"},
		"attendees":  {""},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(sender.msgs) != 0 {
		t.Fatalf("personal event sent %d messages, want none", len(sender.msgs))
	}
	if len(fc.put) != 1 {
		t.Fatalf("put called %d times, want 1", len(fc.put))
	}
	stored := findEvent(t, fc.put[0].cal, "")
	if stored.Props.Get(ical.PropOrganizer) != nil || len(stored.Props.Values(ical.PropAttendee)) != 0 {
		t.Error("personal event must carry no organizer or attendees")
	}
}

func TestCalendarEditSignificantChangeBumpsAndResends(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		scheduledEventICS("e-uid", "Project sync", start, start.Add(time.Hour), ""))}
	sender := &recordingSender{}
	s := invitationServer(t, fc, sender, nil)

	// Move the event later: a DTSTART change is significant, so SEQUENCE bumps
	// and the attendee is re-invited.
	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
		"uid":        {"e-uid"},
		"calendar":   {"/cal/work"},
		"title":      {"Project sync"},
		"from":       {start.Add(time.Hour).Format("2006-01-02T15:04")},
		"to":         {start.Add(2 * time.Hour).Format("2006-01-02T15:04")},
		"timezone":   {"UTC"},
		"attendees":  {"bob@example.net"},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	if len(sender.msgs) != 1 {
		t.Fatalf("sent %d messages, want 1", len(sender.msgs))
	}
	method, vevent, _ := sentCalendar(t, sender.msgs[0].Data)
	if method != calendar.MethodRequest {
		t.Errorf("METHOD = %q, want REQUEST", method)
	}
	seq := vevent.Props.Get(ical.PropSequence)
	if seq == nil || seq.Value != "1" {
		t.Errorf("SEQUENCE = %v, want 1", seq)
	}
	storedSeq := findEvent(t, fc.put[0].cal, "").Props.Get(ical.PropSequence)
	if storedSeq == nil || storedSeq.Value != "1" {
		t.Errorf("stored SEQUENCE = %v, want 1", storedSeq)
	}
}

func TestCalendarEditCosmeticChangeSendsNothing(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		scheduledEventICS("e-uid", "Project sync", start, start.Add(time.Hour), ""))}
	sender := &recordingSender{}
	s := invitationServer(t, fc, sender, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
		"uid":        {"e-uid"},
		"calendar":   {"/cal/work"},
		"title":      {"Project sync (renamed)"},
		"from":       {start.Format("2006-01-02T15:04")},
		"to":         {start.Add(time.Hour).Format("2006-01-02T15:04")},
		"timezone":   {"UTC"},
		"attendees":  {"bob@example.net"},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(sender.msgs) != 0 {
		t.Fatalf("cosmetic change sent %d messages, want none", len(sender.msgs))
	}
	// SEQUENCE 0 is omitted on encode, so a non-bumped event has no SEQUENCE
	// property at all (RFC 5546 §3.2.2 allows this).
	if got := findEvent(t, fc.put[0].cal, "").Props.Get(ical.PropSequence); got != nil {
		t.Errorf("stored SEQUENCE = %q, want none (no bump without mail)", got.Value)
	}
}

func TestCalendarDeleteSendsCancel(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		scheduledEventICS("e-uid", "Project sync", start, start.Add(time.Hour), ""))}
	sender := &recordingSender{}
	s := invitationServer(t, fc, sender, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/delete", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
	}, calendarUser(), s.handleCalendarDelete)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	if len(sender.msgs) != 1 {
		t.Fatalf("sent %d messages, want 1 CANCEL", len(sender.msgs))
	}
	method, vevent, _ := sentCalendar(t, sender.msgs[0].Data)
	if method != calendar.MethodCancel {
		t.Errorf("METHOD = %q, want CANCEL", method)
	}
	if status, err := vevent.Props.Text(ical.PropStatus); err != nil || status != "CANCELLED" {
		t.Errorf("STATUS = %q (err %v), want CANCELLED", status, err)
	}
	seq := vevent.Props.Get(ical.PropSequence)
	if seq == nil || seq.Value != "1" {
		t.Errorf("SEQUENCE = %v, want 1 (bumped)", seq)
	}
	if len(fc.deleted) != 1 || fc.deleted[0] != "/cal/work/e.ics" {
		t.Errorf("deleted = %v, want the event resource", fc.deleted)
	}
}

func TestCalendarDeleteWithoutAttendeesSendsNothing(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		icsEvent("e-uid", "Dentist", start, start.Add(time.Hour), ""))}
	sender := &recordingSender{}
	s := invitationServer(t, fc, sender, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/delete", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
	}, calendarUser(), s.handleCalendarDelete)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(sender.msgs) != 0 {
		t.Fatalf("personal delete sent %d messages, want none", len(sender.msgs))
	}
	if len(fc.deleted) != 1 {
		t.Errorf("deleted = %v, want the event resource", fc.deleted)
	}
}

func TestCalendarSaveSurfacesRetryableSendError(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	sender := &recordingSender{err: context.DeadlineExceeded}
	s := invitationServer(t, fc, sender, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"calendar":   {"/cal/work"},
		"title":      {"Project sync"},
		"from":       {"2026-06-01T15:00"},
		"to":         {"2026-06-01T15:30"},
		"timezone":   {"UTC"},
		"attendees":  {"bob@example.net"},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	// The DAV write must have happened before the failed send.
	if len(fc.put) != 1 {
		t.Fatalf("put called %d times, want 1 (write first, then send)", len(fc.put))
	}
	if !strings.Contains(rec.Body.String(), "invitation email could not be sent") {
		t.Errorf("response does not surface the retryable send error:\n%s", rec.Body.String())
	}
}

func TestCalendarDeleteSurfacesRetryableCancelError(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		scheduledEventICS("e-uid", "Project sync", start, start.Add(time.Hour), ""))}
	sender := &recordingSender{err: context.DeadlineExceeded}
	s := invitationServer(t, fc, sender, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/delete", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
	}, calendarUser(), s.handleCalendarDelete)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(fc.deleted) != 0 {
		t.Errorf("event deleted despite a failed cancellation: %v", fc.deleted)
	}
	if !strings.Contains(rec.Body.String(), "cancellation email could not be sent") {
		t.Errorf("response does not surface the retryable cancel error:\n%s", rec.Body.String())
	}
}

// TestCalendarSaveUsesSelectedIdentityAsOrganizer proves the organizer send-as
// identity supplies From and ORGANIZER when a stored identity is chosen.
func TestCalendarSaveUsesSelectedIdentityAsOrganizer(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	ids := &fakeIdentityStore{rows: []store.Identity{{
		ID: 1, UserID: 9, DisplayName: "Alice Alias", Address: "alias@example.org", ReplyTo: "replies@example.org",
	}}}
	sender := &recordingSender{}
	s := invitationServer(t, fc, sender, ids)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"calendar":   {"/cal/work"},
		"title":      {"Project sync"},
		"from":       {"2026-06-01T15:00"},
		"to":         {"2026-06-01T15:30"},
		"timezone":   {"UTC"},
		"attendees":  {"bob@example.net"},
		"organizer":  {"alias@example.org"},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	if len(sender.msgs) != 1 {
		t.Fatalf("sent %d messages, want 1", len(sender.msgs))
	}
	msg := sender.msgs[0]
	if msg.From != "alias@example.org" {
		t.Errorf("envelope From = %q, want the selected identity", msg.From)
	}
	_, vevent, _ := sentCalendar(t, msg.Data)
	org := vevent.Props.Get(ical.PropOrganizer)
	if org == nil || org.Value != "mailto:alias@example.org" {
		t.Errorf("ORGANIZER = %v, want mailto:alias@example.org", org)
	}
	if cn := org.Params.Get(ical.ParamCommonName); cn != "Alice Alias" {
		t.Errorf("ORGANIZER CN = %q, want Alice Alias", cn)
	}
}

// TestCalendarSaveRetryResendsCreatedInvitation proves a create whose send
// failed re-renders the written resource as an edit carrying invite_retry, and
// that resubmitting resends the stored invitation without a second write (so a
// retry cannot duplicate the event).
func TestCalendarSaveRetryResendsCreatedInvitation(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	sender := &recordingSender{err: context.DeadlineExceeded}
	s := invitationServer(t, fc, sender, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"calendar":   {"/cal/work"},
		"title":      {"Project sync"},
		"from":       {"2026-06-01T15:00"},
		"to":         {"2026-06-01T15:30"},
		"timezone":   {"UTC"},
		"attendees":  {"bob@example.net"},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(fc.put) != 1 {
		t.Fatalf("put called %d times, want 1", len(fc.put))
	}
	created := fc.put[0].path
	body := rec.Body.String()
	if !strings.Contains(body, `name="invite_retry" value="1"`) {
		t.Errorf("failed create did not re-render an invite_retry form:\n%s", body)
	}
	if !strings.Contains(body, `name="path" value="`+created+`"`) {
		t.Errorf("failed create did not re-render as an edit of %q:\n%s", created, body)
	}

	// The retry resends the stored invitation and must not write again.
	sender.err = nil
	retry := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token":   {"csrf-1"},
		"path":         {created},
		"calendar":     {"/cal/work"},
		"title":        {"Project sync"},
		"from":         {"2026-06-01T15:00"},
		"to":           {"2026-06-01T15:30"},
		"timezone":     {"UTC"},
		"attendees":    {"bob@example.net"},
		"invite_retry": {"1"},
	}, calendarUser(), s.handleCalendarSave)

	if retry.Code != http.StatusOK {
		t.Fatalf("retry status = %d, want 200", retry.Code)
	}
	if len(fc.put) != 1 {
		t.Errorf("retry wrote the resource again: put called %d times, want 1", len(fc.put))
	}
	if len(sender.msgs) != 1 {
		t.Fatalf("retry sent %d messages, want 1", len(sender.msgs))
	}
	if got := sender.msgs[0].Recipients; len(got) != 1 || got[0] != "bob@example.net" {
		t.Errorf("retry recipients = %v, want [bob@example.net]", got)
	}
	_, vevent, _ := sentCalendar(t, sender.msgs[0].Data)
	if vevent.Props.Get(ical.PropSequence) != nil {
		t.Errorf("retry should resend the stored SEQUENCE 0 (omitted), got %q",
			vevent.Props.Get(ical.PropSequence).Value)
	}
	if prop := vevent.Props.Get("X-WEBMAIL-CANCEL-PENDING"); prop != nil {
		t.Errorf("retried REQUEST leaked the pending-CANCEL ledger: %v", prop)
	}
}

// TestCalendarSaveRetryResendsUpdateInvitation proves an update retry resends
// with the stored (already bumped) SEQUENCE rather than bumping it again.
func TestCalendarSaveRetryResendsUpdateInvitation(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		scheduledEventICS("e-uid", "Project sync", start, start.Add(time.Hour), ""))}
	sender := &recordingSender{err: context.DeadlineExceeded}
	s := invitationServer(t, fc, sender, nil)

	moved := start.Add(time.Hour)
	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
		"uid":        {"e-uid"},
		"calendar":   {"/cal/work"},
		"title":      {"Project sync"},
		"from":       {moved.Format("2006-01-02T15:04")},
		"to":         {moved.Add(time.Hour).Format("2006-01-02T15:04")},
		"timezone":   {"UTC"},
		"attendees":  {"bob@example.net"},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if stored := findEvent(t, fc.put[0].cal, ""); stored.Props.Get(ical.PropSequence) == nil || stored.Props.Get(ical.PropSequence).Value != "1" {
		t.Fatalf("stored SEQUENCE = %v, want 1 after the significant edit", stored.Props.Get(ical.PropSequence))
	}

	sender.err = nil
	retry := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token":   {"csrf-1"},
		"path":         {"/cal/work/e.ics"},
		"uid":          {"e-uid"},
		"calendar":     {"/cal/work"},
		"title":        {"Project sync"},
		"from":         {moved.Format("2006-01-02T15:04")},
		"to":           {moved.Add(time.Hour).Format("2006-01-02T15:04")},
		"timezone":     {"UTC"},
		"attendees":    {"bob@example.net"},
		"invite_retry": {"1"},
	}, calendarUser(), s.handleCalendarSave)

	if retry.Code != http.StatusOK {
		t.Fatalf("retry status = %d, want 200", retry.Code)
	}
	if len(fc.put) != 1 {
		t.Errorf("retry wrote the resource again: put called %d times, want 1", len(fc.put))
	}
	if len(sender.msgs) != 1 {
		t.Fatalf("retry sent %d messages, want 1", len(sender.msgs))
	}
	_, vevent, _ := sentCalendar(t, sender.msgs[0].Data)
	if seq := vevent.Props.Get(ical.PropSequence); seq == nil || seq.Value != "1" {
		t.Errorf("retry SEQUENCE = %v, want the stored 1 (no second bump)", seq)
	}
}

// TestCalendarEditRemovingAttendeeSendsCancel proves removing one attendee
// sends that attendee a CANCEL with the bumped SEQUENCE, no STATUS, and only
// that attendee listed, while the remaining attendee gets a REQUEST.
func TestCalendarEditRemovingAttendeeSendsCancel(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		scheduledEventICSWithAttendees("e-uid", "Project sync", start, start.Add(time.Hour),
			"bob@example.net", "carol@example.org"))}
	sender := &recordingSender{}
	// Snapshot the ledger while the first (event) put is still the stored
	// resource, before the delivered CANCEL clears it; the fake stores the same
	// component pointer, so reading fc.put[0].cal afterwards would show the clear.
	var ledgerWhenSending []string
	sender.fail = func(msg *smtp.Message) error {
		if len(ledgerWhenSending) == 0 && len(msg.Recipients) == 1 && msg.Recipients[0] == "carol@example.org" {
			ledgerWhenSending = pendingAddresses(t, fc.objects["/cal/work"][0].Data, "e-uid")
		}
		return nil
	}
	s := invitationServer(t, fc, sender, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
		"uid":        {"e-uid"},
		"calendar":   {"/cal/work"},
		"title":      {"Project sync"},
		"from":       {start.Format("2006-01-02T15:04")},
		"to":         {start.Add(time.Hour).Format("2006-01-02T15:04")},
		"timezone":   {"UTC"},
		"attendees":  {"bob@example.net"},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	// The event write carries the removed attendee in its pending-CANCEL ledger,
	// which the delivered CANCEL then clears: two writes to the same resource.
	if len(fc.put) != 2 {
		t.Fatalf("put called %d times, want 2 (event write + ledger clear)", len(fc.put))
	}
	if len(ledgerWhenSending) != 1 || ledgerWhenSending[0] != "carol@example.org" {
		t.Errorf("first put pending CANCELs = %v, want [carol@example.org] (recorded before delivery)", ledgerWhenSending)
	}
	final := fc.put[len(fc.put)-1].cal
	if stored := findEvent(t, final, ""); stored.Props.Get(ical.PropSequence) == nil || stored.Props.Get(ical.PropSequence).Value != "1" {
		t.Errorf("stored SEQUENCE = %v, want 1", stored.Props.Get(ical.PropSequence))
	}
	if got := pendingAddresses(t, final, "e-uid"); len(got) != 0 {
		t.Errorf("pending CANCELs after a delivered CANCEL = %v, want none", got)
	}

	var cancels, requests []*smtp.Message
	for _, msg := range sender.msgs {
		method, _, _ := sentCalendar(t, msg.Data)
		switch method {
		case calendar.MethodCancel:
			cancels = append(cancels, msg)
		case calendar.MethodRequest:
			requests = append(requests, msg)
		}
	}
	if len(cancels) != 1 {
		t.Fatalf("sent %d CANCELs, want 1 (for the removed attendee)", len(cancels))
	}
	if len(requests) != 1 {
		t.Fatalf("sent %d REQUESTs, want 1 (for the remaining attendee)", len(requests))
	}
	if got := cancels[0].Recipients; len(got) != 1 || got[0] != "carol@example.org" {
		t.Errorf("CANCEL recipients = %v, want [carol@example.org]", got)
	}
	_, vevent, _ := sentCalendar(t, cancels[0].Data)
	if status := vevent.Props.Get(ical.PropStatus); status != nil {
		t.Errorf("removed-attendee CANCEL STATUS = %q, want omitted", status.Value)
	}
	if seq := vevent.Props.Get(ical.PropSequence); seq == nil || seq.Value != "1" {
		t.Errorf("CANCEL SEQUENCE = %v, want the bumped 1", seq)
	}
	if got := attendeeAddresses(vevent); len(got) != 1 || got[0] != "carol@example.org" {
		t.Errorf("CANCEL ATTENDEEs = %v, want [carol@example.org] only", got)
	}
	if org := vevent.Props.Get(ical.PropOrganizer); org == nil || org.Value != "mailto:alice@example.org" {
		t.Errorf("CANCEL ORGANIZER = %v, want the stored organizer", org)
	}
}

// TestCalendarUnrelatedEditPreservesOutstandingCancel proves a save that does
// not change the attendees does not destroy a removal-CANCEL ledger written by
// an earlier save whose CANCEL was never delivered: the model rebuild drops the
// property, so it must be re-applied from the stored resource (ticket 04
// review).
func TestCalendarUnrelatedEditPreservesOutstandingCancel(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	obj := mustObject(t, "/cal/work/e.ics",
		scheduledEventICSWithAttendees("e-uid", "Project sync", start, start.Add(time.Hour),
			"bob@example.net"))
	// An earlier save removed carol but its CANCEL was never delivered, so the
	// resource still owes it.
	calendar.SetPendingCancels(obj.Data, "e-uid", pendingCancels("carol@example.org"))
	fc.objects["/cal/work"] = []calendar.Object{obj}
	sender := &recordingSender{}
	s := invitationServer(t, fc, sender, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
		"uid":        {"e-uid"},
		"calendar":   {"/cal/work"},
		"title":      {"Renamed sync"},
		"from":       {start.Format("2006-01-02T15:04")},
		"to":         {start.Add(time.Hour).Format("2006-01-02T15:04")},
		"timezone":   {"UTC"},
		"attendees":  {"bob@example.net"},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	if len(sender.msgs) != 0 {
		t.Fatalf("unrelated edit sent %d messages, want none", len(sender.msgs))
	}
	if got := pendingAddresses(t, fc.objects["/cal/work"][0].Data, "e-uid"); len(got) != 1 || got[0] != "carol@example.org" {
		t.Fatalf("pending CANCELs after an unrelated edit = %v, want [carol@example.org]", got)
	}
}

// TestCalendarLaterRemovalPreservesPriorOutstandingCancel proves a later removal
// unions with a still-undelivered CANCEL from an earlier save rather than
// overwriting it, and delivering the new CANCEL clears only that one (ticket 04
// review).
func TestCalendarLaterRemovalPreservesPriorOutstandingCancel(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	obj := mustObject(t, "/cal/work/e.ics",
		scheduledEventICSWithAttendees("e-uid", "Project sync", start, start.Add(time.Hour),
			"bob@example.net", "dave@example.com"))
	calendar.SetPendingCancels(obj.Data, "e-uid", pendingCancels("carol@example.org"))
	fc.objects["/cal/work"] = []calendar.Object{obj}
	sender := &recordingSender{}
	// Snapshot the ledger while the event write is still stored, before the
	// delivered CANCEL rewrites it (the fake shares the component pointer).
	var written []string
	sender.fail = func(msg *smtp.Message) error {
		if len(msg.Recipients) == 1 && msg.Recipients[0] == "dave@example.com" {
			written = pendingAddresses(t, fc.objects["/cal/work"][0].Data, "e-uid")
		}
		return nil
	}
	s := invitationServer(t, fc, sender, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
		"uid":        {"e-uid"},
		"calendar":   {"/cal/work"},
		"title":      {"Project sync"},
		"from":       {start.Format("2006-01-02T15:04")},
		"to":         {start.Add(time.Hour).Format("2006-01-02T15:04")},
		"timezone":   {"UTC"},
		"attendees":  {"bob@example.net"},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	// The write carries both debts: the earlier carol CANCEL and the new dave
	// removal.
	if len(written) != 2 || written[0] != "carol@example.org" || written[1] != "dave@example.com" {
		t.Fatalf("written pending CANCELs = %v, want [carol@example.org dave@example.com]", written)
	}
	// Delivering dave's CANCEL must leave carol outstanding, not clear it.
	if got := pendingAddresses(t, fc.objects["/cal/work"][0].Data, "e-uid"); len(got) != 1 || got[0] != "carol@example.org" {
		t.Fatalf("pending CANCELs after the later removal = %v, want [carol@example.org]", got)
	}
	var cancels []*smtp.Message
	for _, msg := range sender.msgs {
		if method, _, _ := sentCalendar(t, msg.Data); method == calendar.MethodCancel {
			cancels = append(cancels, msg)
		}
	}
	if len(cancels) != 1 || len(cancels[0].Recipients) != 1 || cancels[0].Recipients[0] != "dave@example.com" {
		t.Fatalf("delivered CANCELs = %v, want only dave@example.com", cancels)
	}
}

// TestCalendarClearAllRetriedCancelCarriesOrganizer proves a CANCEL retried
// after a clear-all save still carries an ORGANIZER even though the stored event
// is now personal (RFC 5546 requires it): the retry falls back to the resolved
// send-as identity, mirroring the first attempt (ticket 04 review).
func TestCalendarClearAllRetriedCancelCarriesOrganizer(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		scheduledEventICSWithAttendees("e-uid", "Project sync", start, start.Add(time.Hour),
			"bob@example.net", "carol@example.org"))}
	sender := &recordingSender{err: context.DeadlineExceeded}
	s := invitationServer(t, fc, sender, nil)

	save := url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
		"uid":        {"e-uid"},
		"calendar":   {"/cal/work"},
		"title":      {"Project sync"},
		"from":       {start.Format("2006-01-02T15:04")},
		"to":         {start.Add(time.Hour).Format("2006-01-02T15:04")},
		"timezone":   {"UTC"},
		"attendees":  {""},
	}
	rec := calendarRequest(t, http.MethodPost, "/calendar/save", save, calendarUser(), s.handleCalendarSave)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	if len(sender.msgs) != 0 {
		t.Fatalf("save delivered %d messages despite the failed CANCEL, want 0", len(sender.msgs))
	}

	sender.err = nil
	retryForm := url.Values{}
	for key, values := range save {
		retryForm[key] = slices.Clone(values)
	}
	retryForm.Set("invite_retry", "1")
	retry := calendarRequest(t, http.MethodPost, "/calendar/save", retryForm, calendarUser(), s.handleCalendarSave)
	if retry.Code != http.StatusOK {
		t.Fatalf("retry status = %d, want 200\n%s", retry.Code, retry.Body.String())
	}
	if len(sender.msgs) != 2 {
		t.Fatalf("retry sent %d messages, want 2 CANCELs", len(sender.msgs))
	}
	for _, msg := range sender.msgs {
		method, vevent, _ := sentCalendar(t, msg.Data)
		if method != calendar.MethodCancel {
			t.Errorf("retried METHOD = %q, want CANCEL", method)
		}
		org := vevent.Props.Get(ical.PropOrganizer)
		if org == nil || org.Value != "mailto:alice@example.org" {
			t.Errorf("retried clear-all CANCEL ORGANIZER = %v, want mailto:alice@example.org", org)
		}
	}
	if got := pendingAddresses(t, fc.objects["/cal/work"][0].Data, "e-uid"); len(got) != 0 {
		t.Errorf("pending CANCELs after the retry = %v, want none", got)
	}
}

// TestCalendarEditRemovedAttendeeCancelRetriedExactlyOnce proves a save whose
// CANCEL to a removed attendee fails can be retried: the pending-CANCEL ledger
// written with the resource makes the outstanding CANCEL re-derivable, the retry
// delivers it exactly once, the remaining attendee is re-invited, and no CANCEL
// is sent to an attendee who was never removed.
func TestCalendarEditRemovedAttendeeCancelRetriedExactlyOnce(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		scheduledEventICSWithAttendees("e-uid", "Project sync", start, start.Add(time.Hour),
			"bob@example.net", "carol@example.org"))}
	failed := false
	sender := &recordingSender{fail: func(msg *smtp.Message) error {
		if !failed && len(msg.Recipients) == 1 && msg.Recipients[0] == "carol@example.org" {
			failed = true
			return context.DeadlineExceeded
		}
		return nil
	}}
	s := invitationServer(t, fc, sender, nil)

	save := url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
		"uid":        {"e-uid"},
		"calendar":   {"/cal/work"},
		"title":      {"Project sync"},
		"from":       {start.Format("2006-01-02T15:04")},
		"to":         {start.Add(time.Hour).Format("2006-01-02T15:04")},
		"timezone":   {"UTC"},
		"attendees":  {"bob@example.net"},
	}
	rec := calendarRequest(t, http.MethodPost, "/calendar/save", save, calendarUser(), s.handleCalendarSave)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "invitation email could not be sent") {
		t.Errorf("failed removal did not surface a retryable send error:\n%s", rec.Body.String())
	}
	// The re-rendered retry form must carry the written resource's path. A
	// zero saveResult on the failure path empties this hidden field and the
	// resubmit posts path="", which the retry rejects. This is the assertion
	// that catches the regression at the UI boundary.
	if !strings.Contains(rec.Body.String(), `name="path" value="/cal/work/e.ics"`) {
		t.Errorf("failed send re-rendered an empty resource path, so the retry form would post path=\"\":\n%s", rec.Body.String())
	}
	if len(sender.msgs) != 0 {
		t.Fatalf("save delivered %d messages despite the failed CANCEL, want 0", len(sender.msgs))
	}

	// The ledger survives the storage round trip: the failed save left the
	// outstanding CANCEL on the resource body, not in memory only.
	pending := pendingAddresses(t, fc.objects["/cal/work"][0].Data, "e-uid")
	if len(pending) != 1 || pending[0] != "carol@example.org" {
		t.Fatalf("stored pending CANCELs = %v, want [carol@example.org]", pending)
	}

	retryForm := url.Values{}
	for key, values := range save {
		retryForm[key] = slices.Clone(values)
	}
	retryForm.Set("invite_retry", "1")
	retry := calendarRequest(t, http.MethodPost, "/calendar/save", retryForm, calendarUser(), s.handleCalendarSave)
	if retry.Code != http.StatusOK {
		t.Fatalf("retry status = %d, want 200\n%s", retry.Code, retry.Body.String())
	}

	var cancels []*smtp.Message
	for _, msg := range sender.msgs {
		if method, _, _ := sentCalendar(t, msg.Data); method == calendar.MethodCancel {
			cancels = append(cancels, msg)
		}
	}
	if len(cancels) != 1 {
		t.Fatalf("delivered %d CANCELs across save and retry, want exactly 1 (carol)", len(cancels))
	}
	if got := cancels[0].Recipients; len(got) != 1 || got[0] != "carol@example.org" {
		t.Errorf("CANCEL recipients = %v, want [carol@example.org]", got)
	}
	_, vevent, _ := sentCalendar(t, cancels[0].Data)
	if seq := vevent.Props.Get(ical.PropSequence); seq == nil || seq.Value != "1" {
		t.Errorf("retried CANCEL SEQUENCE = %v, want the stored 1", seq)
	}
	if status := vevent.Props.Get(ical.PropStatus); status != nil {
		t.Errorf("retried CANCEL STATUS = %q, want omitted", status.Value)
	}
	if prop := vevent.Props.Get("X-WEBMAIL-CANCEL-PENDING"); prop != nil {
		t.Errorf("retried CANCEL leaked the ledger onto the wire: %v", prop)
	}
	for _, msg := range sender.msgs {
		method, _, _ := sentCalendar(t, msg.Data)
		if method == calendar.MethodCancel && len(msg.Recipients) == 1 && msg.Recipients[0] == "bob@example.net" {
			t.Error("CANCEL delivered to an attendee who was never removed")
		}
	}
	if got := pendingAddresses(t, fc.objects["/cal/work"][0].Data, "e-uid"); len(got) != 0 {
		t.Errorf("pending CANCELs after the retry = %v, want none", got)
	}
}

// renderedHiddenInput returns the value of the rendered form's hidden input
// named name. A test uses it to drive a retry from the form the server actually
// rendered, rather than a hand-built request that would paper over an empty
// rendered field.
func renderedHiddenInput(t *testing.T, body, name string) string {
	t.Helper()
	re := regexp.MustCompile(`<input[^>]*name="` + regexp.QuoteMeta(name) + `"[^>]*value="([^"]*)"`)
	m := re.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("rendered form has no hidden input %q:\n%s", name, body)
	}
	return m[1]
}

// TestCalendarEditRemovedAttendeeRetryDrivesFromRenderedForm is the guard the
// review asked for: rather than hand-building the retry request (which hid the
// fact that a failed update rendered an empty path), it reads the failed
// response's own hidden fields and posts exactly those back. A regression that
// zeroes the saveResult on the send-failure path leaves path="" here; the
// resendStoredInvitation rejects it and this test fails.
func TestCalendarEditRemovedAttendeeRetryDrivesFromRenderedForm(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		scheduledEventICSWithAttendees("e-uid", "Project sync", start, start.Add(time.Hour),
			"bob@example.net", "carol@example.org"))}
	failed := false
	sender := &recordingSender{fail: func(msg *smtp.Message) error {
		if !failed && len(msg.Recipients) == 1 && msg.Recipients[0] == "carol@example.org" {
			failed = true
			return context.DeadlineExceeded
		}
		return nil
	}}
	s := invitationServer(t, fc, sender, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
		"uid":        {"e-uid"},
		"calendar":   {"/cal/work"},
		"title":      {"Project sync"},
		"from":       {start.Format("2006-01-02T15:04")},
		"to":         {start.Add(time.Hour).Format("2006-01-02T15:04")},
		"timezone":   {"UTC"},
		"attendees":  {"bob@example.net"},
	}, calendarUser(), s.handleCalendarSave)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	if len(sender.msgs) != 0 {
		t.Fatalf("save delivered %d messages despite the failed CANCEL, want 0", len(sender.msgs))
	}

	// Build the retry only from what the server rendered: the hidden path/uid
	// and the invite_retry marker. Nothing here is carried over from the save
	// request, so a broken rendered form is caught.
	body := rec.Body.String()
	if !strings.Contains(body, `name="invite_retry"`) {
		t.Fatalf("failed send did not render the invite_retry marker:\n%s", body)
	}
	retry := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token":   {"csrf-1"},
		"path":         {renderedHiddenInput(t, body, "path")},
		"uid":          {renderedHiddenInput(t, body, "uid")},
		"invite_retry": {"1"},
	}, calendarUser(), s.handleCalendarSave)
	if retry.Code != http.StatusOK {
		t.Fatalf("retry status = %d, want 200\n%s", retry.Code, retry.Body.String())
	}
	if strings.Contains(retry.Body.String(), "invitation email could not be sent") {
		t.Fatalf("retry from the rendered form was rejected:\n%s", retry.Body.String())
	}

	cancels := 0
	for _, msg := range sender.msgs {
		if method, _, _ := sentCalendar(t, msg.Data); method == calendar.MethodCancel {
			if len(msg.Recipients) != 1 || msg.Recipients[0] != "carol@example.org" {
				t.Errorf("CANCEL recipients = %v, want [carol@example.org]", msg.Recipients)
			}
			cancels++
		}
	}
	if cancels != 1 {
		t.Fatalf("delivered %d CANCELs from the rendered-form retry, want exactly 1", cancels)
	}
	if got := pendingAddresses(t, fc.objects["/cal/work"][0].Data, "e-uid"); len(got) != 0 {
		t.Errorf("pending CANCELs after the rendered-form retry = %v, want none", got)
	}
}

// TestCalendarInviteRetryRendersNonEditablePanel proves a failed invitation send
// renders a read-only retry panel rather than the editable event form, so an
// edit typed into the re-rendered fields cannot be silently discarded: the panel
// carries only csrf_token, path, uid and invite_retry. The retry is then driven
// from the panel's own hidden fields, so an empty or missing rendered field
// fails the test rather than being papered over by a hand-built request.
func TestCalendarInviteRetryRendersNonEditablePanel(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	sender := &recordingSender{err: context.DeadlineExceeded}
	s := invitationServer(t, fc, sender, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"calendar":   {"/cal/work"},
		"title":      {"Project sync"},
		"from":       {"2026-06-01T15:00"},
		"to":         {"2026-06-01T15:30"},
		"timezone":   {"UTC"},
		"attendees":  {"bob@example.net"},
	}, calendarUser(), s.handleCalendarSave)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()

	// The retry state must present no control that accepts edits: every editable
	// field and the Save button are gone, replaced by one explicit retry action.
	for _, field := range []string{`name="title"`, `name="from"`, `name="to"`, `name="attendees"`, `name="notes"`, `name="calendar"`} {
		if strings.Contains(body, field) {
			t.Errorf("invite retry rendered editable field %s, which a save would discard:\n%s", field, body)
		}
	}
	if strings.Contains(body, "Save changes") {
		t.Errorf("invite retry rendered a Save changes button:\n%s", body)
	}
	if !strings.Contains(body, ">Retry sending</button>") {
		t.Errorf("invite retry has no explicit retry control:\n%s", body)
	}
	// The panel copy must be trigger-neutral: the same invite_retry flag is set
	// when an invitation send fails AND when a removal CANCEL is still owed, and
	// only the page's error line names which. Copy that says "invitation" is
	// wrong on the cancellation path.
	if !strings.Contains(body, "Retrying sends the message that could not be delivered.") {
		t.Errorf("retry panel copy is not trigger-neutral:\n%s", body)
	}
	if !strings.Contains(body, `name="invite_retry" value="1"`) {
		t.Errorf("invite retry panel lost its invite_retry marker:\n%s", body)
	}
	if !strings.Contains(body, "<strong>Project sync</strong>") {
		t.Errorf("invite retry panel does not name the saved event:\n%s", body)
	}

	// Drive the retry from the rendered panel's own hidden fields only.
	sender.err = nil
	retry := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token":   {renderedHiddenInput(t, body, "csrf_token")},
		"path":         {renderedHiddenInput(t, body, "path")},
		"uid":          {renderedHiddenInput(t, body, "uid")},
		"invite_retry": {"1"},
	}, calendarUser(), s.handleCalendarSave)
	if retry.Code != http.StatusOK {
		t.Fatalf("retry status = %d, want 200\n%s", retry.Code, retry.Body.String())
	}
	if strings.Contains(retry.Body.String(), "could not be sent") {
		t.Fatalf("retry from the rendered panel was rejected:\n%s", retry.Body.String())
	}
	if len(sender.msgs) != 1 {
		t.Fatalf("retry sent %d messages, want 1", len(sender.msgs))
	}
	if len(fc.put) != 1 {
		t.Errorf("retry wrote the resource again: put called %d times, want 1", len(fc.put))
	}
}

// TestCalendarSaveFailureBeforeWriteKeepsEditableForm proves a save rejected
// before the resource is written (here, a missing title) still re-renders the
// editable form: that validation path needs its fields back, and it must not be
// replaced by the read-only retry panel.
func TestCalendarSaveFailureBeforeWriteKeepsEditableForm(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	s := invitationServer(t, fc, &recordingSender{}, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"calendar":   {"/cal/work"},
		"from":       {"2026-06-01T15:00"},
		"to":         {"2026-06-01T15:30"},
		"timezone":   {"UTC"},
	}, calendarUser(), s.handleCalendarSave)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `name="title"`) {
		t.Errorf("pre-write validation failure did not re-render an editable field:\n%s", body)
	}
	if strings.Contains(body, `name="invite_retry"`) {
		t.Errorf("pre-write validation failure wrongly rendered the retry marker:\n%s", body)
	}
	if strings.Contains(body, `class="calendar-retry"`) {
		t.Errorf("pre-write validation failure wrongly rendered the retry panel:\n%s", body)
	}
}

// TestCalendarEditClearingAttendeesCancelsAll proves clearing the attendee list
// cancels every prior attendee (rather than sending nothing) and leaves a
// personal event behind.
func TestCalendarEditClearingAttendeesCancelsAll(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		scheduledEventICSWithAttendees("e-uid", "Project sync", start, start.Add(time.Hour),
			"bob@example.net", "carol@example.org"))}
	sender := &recordingSender{}
	s := invitationServer(t, fc, sender, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
		"uid":        {"e-uid"},
		"calendar":   {"/cal/work"},
		"title":      {"Project sync"},
		"from":       {start.Format("2006-01-02T15:04")},
		"to":         {start.Add(time.Hour).Format("2006-01-02T15:04")},
		"timezone":   {"UTC"},
		"attendees":  {""},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	if len(sender.msgs) != 2 {
		t.Fatalf("sent %d messages, want 2 CANCELs", len(sender.msgs))
	}
	got := map[string]bool{}
	for _, msg := range sender.msgs {
		method, vevent, _ := sentCalendar(t, msg.Data)
		if method != calendar.MethodCancel {
			t.Errorf("METHOD = %q, want CANCEL", method)
		}
		if status := vevent.Props.Get(ical.PropStatus); status != nil {
			t.Errorf("cleared-attendee CANCEL STATUS = %q, want omitted", status.Value)
		}
		if seq := vevent.Props.Get(ical.PropSequence); seq == nil || seq.Value != "1" {
			t.Errorf("CANCEL SEQUENCE = %v, want the bumped 1", seq)
		}
		got[msg.Recipients[0]] = true
	}
	if !got["bob@example.net"] || !got["carol@example.org"] {
		t.Errorf("CANCEL recipients = %v, want both prior attendees", got)
	}
	stored := findEvent(t, fc.put[0].cal, "")
	if len(stored.Props.Values(ical.PropAttendee)) != 0 || stored.Props.Get(ical.PropOrganizer) != nil {
		t.Error("cleared event must be personal (no ATTENDEE, no ORGANIZER)")
	}
}

// TestCalendarDeleteRetryAfterCancelFailure proves a failed CANCEL re-renders
// the stored event's form so the delete can be retried, and that retrying sends
// the CANCEL and removes the resource.
func TestCalendarDeleteRetryAfterCancelFailure(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		scheduledEventICSWithAttendees("e-uid", "Project sync", start, start.Add(time.Hour),
			"bob@example.net"))}
	sender := &recordingSender{err: context.DeadlineExceeded}
	s := invitationServer(t, fc, sender, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/delete", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
	}, calendarUser(), s.handleCalendarDelete)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(fc.deleted) != 0 {
		t.Fatalf("event deleted despite a failed cancellation: %v", fc.deleted)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `name="path" value="/cal/work/e.ics"`) {
		t.Errorf("failed cancel did not re-render the stored event form:\n%s", body)
	}
	if !strings.Contains(body, `formaction="/calendar/delete"`) {
		t.Errorf("failed cancel form has no Delete control to retry:\n%s", body)
	}
	if strings.Contains(body, "Save changes") {
		t.Errorf("failed cancel form shows Save, which would resend an invitation the user meant to cancel:\n%s", body)
	}

	sender.err = nil
	retry := calendarRequest(t, http.MethodPost, "/calendar/delete", url.Values{
		"csrf_token":   {"csrf-1"},
		"path":         {"/cal/work/e.ics"},
		"invite_retry": {"1"},
	}, calendarUser(), s.handleCalendarDelete)

	if retry.Code != http.StatusOK {
		t.Fatalf("retry status = %d, want 200", retry.Code)
	}
	if len(sender.msgs) != 1 {
		t.Fatalf("retry sent %d messages, want 1 CANCEL", len(sender.msgs))
	}
	if method, _, _ := sentCalendar(t, sender.msgs[0].Data); method != calendar.MethodCancel {
		t.Errorf("retry METHOD = %q, want CANCEL", method)
	}
	if len(fc.deleted) != 1 || fc.deleted[0] != "/cal/work/e.ics" {
		t.Errorf("deleted = %v, want the event resource", fc.deleted)
	}
}

// TestCalendarInvitationReplyTo proves the outgoing Reply-To is the identity's
// Reply-To when set, and otherwise the organizer address.
func TestCalendarInvitationReplyTo(t *testing.T) {
	t.Run("identity reply-to", func(t *testing.T) {
		fc := newFakeCalendar()
		fc.calendars = []calendar.Calendar{workCalendar()}
		ids := &fakeIdentityStore{rows: []store.Identity{{
			ID: 1, UserID: 9, DisplayName: "Alice Alias", Address: "alias@example.org", ReplyTo: "replies@example.org",
		}}}
		sender := &recordingSender{}
		s := invitationServer(t, fc, sender, ids)

		rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
			"csrf_token": {"csrf-1"},
			"calendar":   {"/cal/work"},
			"title":      {"Project sync"},
			"from":       {"2026-06-01T15:00"},
			"to":         {"2026-06-01T15:30"},
			"timezone":   {"UTC"},
			"attendees":  {"bob@example.net"},
			"organizer":  {"alias@example.org"},
		}, calendarUser(), s.handleCalendarSave)

		if rec.Code != http.StatusOK || len(sender.msgs) != 1 {
			t.Fatalf("status = %d, sent %d, want 200 and 1", rec.Code, len(sender.msgs))
		}
		if got := messageReplyTo(t, sender.msgs[0].Data); got != "replies@example.org" {
			t.Errorf("Reply-To = %q, want the identity's Reply-To", got)
		}
	})

	t.Run("defaults to the organizer address", func(t *testing.T) {
		fc := newFakeCalendar()
		fc.calendars = []calendar.Calendar{workCalendar()}
		sender := &recordingSender{}
		s := invitationServer(t, fc, sender, nil)

		rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
			"csrf_token": {"csrf-1"},
			"calendar":   {"/cal/work"},
			"title":      {"Project sync"},
			"from":       {"2026-06-01T15:00"},
			"to":         {"2026-06-01T15:30"},
			"timezone":   {"UTC"},
			"attendees":  {"bob@example.net"},
		}, calendarUser(), s.handleCalendarSave)

		if rec.Code != http.StatusOK || len(sender.msgs) != 1 {
			t.Fatalf("status = %d, sent %d, want 200 and 1", rec.Code, len(sender.msgs))
		}
		if got := messageReplyTo(t, sender.msgs[0].Data); got != "alice@example.org" {
			t.Errorf("Reply-To = %q, want the organizer address", got)
		}
	})
}

// messageReplyTo reads the bare address of the Reply-To header an outgoing
// message carries.
func messageReplyTo(t *testing.T, raw []byte) string {
	t.Helper()
	e, err := gomessage.Read(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("read sent message: %v", err)
	}
	addrs, err := mail.ParseAddressList(e.Header.Get("Reply-To"))
	if err != nil || len(addrs) != 1 {
		t.Fatalf("Reply-To %q is not one address (err %v)", e.Header.Get("Reply-To"), err)
	}
	return addrs[0].Address
}

// TestCalendarDeleteDeliversOutstandingCancel proves a whole-series delete
// delivers a removal CANCEL the resource still owes (from an earlier save whose
// send failed) before removing the resource, alongside the series CANCEL to the
// remaining attendees (ticket 04 review).
func TestCalendarDeleteDeliversOutstandingCancel(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	obj := mustObject(t, "/cal/work/e.ics",
		scheduledEventICSWithAttendees("e-uid", "Project sync", start, start.Add(time.Hour),
			"bob@example.net"))
	// An earlier save removed carol but its CANCEL was never delivered, so the
	// resource still owes it.
	calendar.SetPendingCancels(obj.Data, "e-uid", pendingCancels("carol@example.org"))
	fc.objects["/cal/work"] = []calendar.Object{obj}
	sender := &recordingSender{}
	s := invitationServer(t, fc, sender, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/delete", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
	}, calendarUser(), s.handleCalendarDelete)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	if len(fc.deleted) != 1 || fc.deleted[0] != "/cal/work/e.ics" {
		t.Fatalf("deleted = %v, want the event resource", fc.deleted)
	}
	cancels := map[string]bool{}
	for _, msg := range sender.msgs {
		method, _, _ := sentCalendar(t, msg.Data)
		if method != calendar.MethodCancel {
			t.Errorf("METHOD = %q, want CANCEL", method)
		}
		cancels[msg.Recipients[0]] = true
	}
	if !cancels["carol@example.org"] {
		t.Errorf("outstanding removal CANCEL never delivered; recipients = %v", cancels)
	}
	if !cancels["bob@example.net"] {
		t.Errorf("series CANCEL to the remaining attendee missing; recipients = %v", cancels)
	}
}

// TestCalendarDeleteKeepsOutstandingCancelOnSendFailure proves that when the
// outstanding removal CANCEL cannot be delivered the delete does not happen,
// leaving both the resource and its ledger for a later retry (ticket 04
// review).
func TestCalendarDeleteKeepsOutstandingCancelOnSendFailure(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	obj := mustObject(t, "/cal/work/e.ics",
		scheduledEventICSWithAttendees("e-uid", "Project sync", start, start.Add(time.Hour),
			"bob@example.net"))
	calendar.SetPendingCancels(obj.Data, "e-uid", pendingCancels("carol@example.org"))
	fc.objects["/cal/work"] = []calendar.Object{obj}
	sender := &recordingSender{err: context.DeadlineExceeded}
	s := invitationServer(t, fc, sender, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/delete", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
	}, calendarUser(), s.handleCalendarDelete)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	if len(fc.deleted) != 0 {
		t.Fatalf("event deleted despite a failed cancellation: %v", fc.deleted)
	}
	if !strings.Contains(rec.Body.String(), `formaction="/calendar/delete"`) {
		t.Errorf("failed cancellation did not re-render the Delete control to retry:\n%s", rec.Body.String())
	}
	if got := pendingAddresses(t, fc.objects["/cal/work"][0].Data, "e-uid"); len(got) != 1 || got[0] != "carol@example.org" {
		t.Errorf("pending CANCELs after the failed delete = %v, want [carol@example.org]", got)
	}
}

// TestCalendarSaveSurfacesRetryForPreservedOutstandingCancel proves a save that
// leaves an undelivered removal CANCEL in the ledger re-renders the saved event
// with the invite_retry affordance (so the owed CANCEL stays reachable once the
// original failure page is gone), and that a save leaving an empty ledger
// renders no such affordance (ticket 04 review).
func TestCalendarSaveSurfacesRetryForPreservedOutstandingCancel(t *testing.T) {
	saveForm := func(start time.Time) url.Values {
		return url.Values{
			"csrf_token": {"csrf-1"},
			"path":       {"/cal/work/e.ics"},
			"uid":        {"e-uid"},
			"calendar":   {"/cal/work"},
			"title":      {"Renamed sync"},
			"from":       {start.Format("2006-01-02T15:04")},
			"to":         {start.Add(time.Hour).Format("2006-01-02T15:04")},
			"timezone":   {"UTC"},
			"attendees":  {"bob@example.net"},
		}
	}

	t.Run("outstanding cancel surfaces retry", func(t *testing.T) {
		fc := newFakeCalendar()
		fc.calendars = []calendar.Calendar{workCalendar()}
		start := withinWindow(1, 9)
		obj := mustObject(t, "/cal/work/e.ics",
			scheduledEventICSWithAttendees("e-uid", "Project sync", start, start.Add(time.Hour),
				"bob@example.net"))
		calendar.SetPendingCancels(obj.Data, "e-uid", pendingCancels("carol@example.org"))
		fc.objects["/cal/work"] = []calendar.Object{obj}
		sender := &recordingSender{}
		s := invitationServer(t, fc, sender, nil)

		rec := calendarRequest(t, http.MethodPost, "/calendar/save", saveForm(start), calendarUser(), s.handleCalendarSave)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		if !strings.Contains(body, `name="invite_retry" value="1"`) {
			t.Errorf("save preserving an outstanding CANCEL did not surface the retry affordance:\n%s", body)
		}
		// The owed-CANCEL path shares the invite_retry flag, so the panel must not
		// claim an invitation was involved; the error line names the cancellation.
		if !strings.Contains(body, "Retrying sends the message that could not be delivered.") {
			t.Errorf("owed-CANCEL retry panel copy is not trigger-neutral:\n%s", body)
		}
		if !strings.Contains(body, "a cancellation email is still owed") {
			t.Errorf("owed-CANCEL save did not report the specific reason:\n%s", body)
		}
		if !strings.Contains(body, `name="path" value="/cal/work/e.ics"`) {
			t.Errorf("retry affordance does not name the saved resource:\n%s", body)
		}
		if len(sender.msgs) != 0 {
			t.Fatalf("preserving save sent %d messages, want none", len(sender.msgs))
		}
		if got := pendingAddresses(t, fc.objects["/cal/work"][0].Data, "e-uid"); len(got) != 1 || got[0] != "carol@example.org" {
			t.Fatalf("pending CANCELs after the save = %v, want [carol@example.org]", got)
		}

		// The surfaced retry delivers the owed CANCEL and clears the ledger.
		retry := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
			"csrf_token":   {"csrf-1"},
			"path":         {"/cal/work/e.ics"},
			"invite_retry": {"1"},
		}, calendarUser(), s.handleCalendarSave)
		if retry.Code != http.StatusOK {
			t.Fatalf("retry status = %d, want 200\n%s", retry.Code, retry.Body.String())
		}
		var cancels []string
		for _, msg := range sender.msgs {
			if method, _, _ := sentCalendar(t, msg.Data); method == calendar.MethodCancel {
				cancels = append(cancels, msg.Recipients...)
			}
		}
		if len(cancels) != 1 || cancels[0] != "carol@example.org" {
			t.Errorf("retry CANCEL recipients = %v, want [carol@example.org]", cancels)
		}
		if got := pendingAddresses(t, fc.objects["/cal/work"][0].Data, "e-uid"); len(got) != 0 {
			t.Errorf("pending CANCELs after the retry = %v, want none", got)
		}
	})

	t.Run("empty ledger surfaces nothing", func(t *testing.T) {
		fc := newFakeCalendar()
		fc.calendars = []calendar.Calendar{workCalendar()}
		start := withinWindow(1, 9)
		fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
			scheduledEventICSWithAttendees("e-uid", "Project sync", start, start.Add(time.Hour),
				"bob@example.net"))}
		sender := &recordingSender{}
		s := invitationServer(t, fc, sender, nil)

		rec := calendarRequest(t, http.MethodPost, "/calendar/save", saveForm(start), calendarUser(), s.handleCalendarSave)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), `name="invite_retry" value="1"`) {
			t.Errorf("save with an empty ledger surfaced a retry affordance:\n%s", rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "Event saved.") {
			t.Errorf("ordinary save did not report success:\n%s", rec.Body.String())
		}
	})
}

// TestCalendarSeriesDeleteKeepsReplyLedger proves a whole-series delete that
// cannot deliver its CANCEL leaves the resource — and its per-attendee reply
// ledger — intact for a retry, and that neither the attempted CANCEL nor the
// stored body leaks the ledger onto the wire.
func TestCalendarSeriesDeleteKeepsReplyLedger(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	obj := mustObject(t, "/cal/work/e.ics",
		scheduledEventICS("e-uid", "Project sync", start, start.Add(time.Hour), ""))
	applied := time.Date(2026, time.June, 1, 12, 0, 0, 0, time.UTC)
	calendar.SetAttendeeResponseRevision(obj.Data, "e-uid", "bob@example.net", 2, applied)
	fc.objects["/cal/work"] = []calendar.Object{obj}

	var attempted []*smtp.Message
	sender := &recordingSender{fail: func(msg *smtp.Message) error {
		attempted = append(attempted, msg)
		return context.DeadlineExceeded
	}}
	s := invitationServer(t, fc, sender, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/delete", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
	}, calendarUser(), s.handleCalendarDelete)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	if len(fc.deleted) != 0 {
		t.Fatalf("failed delete removed the resource: %v", fc.deleted)
	}
	seq, got, ok := calendar.AttendeeResponseRevision(fc.objects["/cal/work"][0].Data, "e-uid", "bob@example.net")
	if !ok || seq != 2 || !got.Equal(applied) {
		t.Fatalf("reply ledger after the failed series delete = (%d, %s, %v), want (2, %s, true)", seq, got, ok, applied)
	}
	if len(attempted) == 0 {
		t.Fatal("the delete attempted no CANCEL")
	}
	for _, msg := range attempted {
		_, vevent, _ := sentCalendar(t, msg.Data)
		for _, att := range vevent.Props.Values(ical.PropAttendee) {
			if att.Params.Get("X-WEBMAIL-RESP-SEQ") != "" || att.Params.Get("X-WEBMAIL-RESP-DTSTAMP") != "" {
				t.Errorf("CANCEL leaked the reply ledger on %s", att.Value)
			}
		}
	}
}

// pendingCancels builds a removal-CANCEL ledger from bare addresses, for a test
// that seeds one without a recorded send identity (the v0.8 ledger shape).
func pendingCancels(addresses ...string) []calendar.PendingCancel {
	out := make([]calendar.PendingCancel, 0, len(addresses))
	for _, address := range addresses {
		out = append(out, calendar.PendingCancel{Address: address})
	}
	return out
}

// pendingAddresses reads a stored removal-CANCEL ledger's addresses, so a test
// can assert on the ledger without caring about the recorded send identity.
func pendingAddresses(t *testing.T, data *ical.Calendar, uid string) []string {
	t.Helper()
	entries := calendar.PendingCancels(data, uid)
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		out = append(out, entry.Address)
	}
	return out
}

// messageFrom reads the single From address (name and address) of an outgoing
// message, so a test can compare the retried CANCEL's From to the first
// attempt's.
func messageFrom(t *testing.T, raw []byte) *mail.Address {
	t.Helper()
	e, err := gomessage.Read(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("read sent message: %v", err)
	}
	addrs, err := mail.ParseAddressList(e.Header.Get("From"))
	if err != nil || len(addrs) != 1 {
		t.Fatalf("From %q is not one address (err %v)", e.Header.Get("From"), err)
	}
	return addrs[0]
}

// TestCalendarClearAllRetryKeepsSendAsIdentity proves a clear-all CANCEL
// retried later carries the same ORGANIZER (including its CN) and From as the
// first attempt when a non-account send-as identity was used. Because a
// clear-all leaves the stored master personal (no ORGANIZER to re-derive from),
// the ledger must record the identity the first attempt used (ticket 03).
func TestCalendarClearAllRetryKeepsSendAsIdentity(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		icsEvent("e-uid", "Project sync", start, start.Add(time.Hour),
			"ORGANIZER;CN=Alias Display:mailto:alias@example.org\r\n"+
				"ATTENDEE;CN=Bob;PARTSTAT=NEEDS-ACTION;RSVP=TRUE:mailto:bob@example.net\r\n"+
				"SEQUENCE:0\r\n"))}
	ids := &fakeIdentityStore{rows: []store.Identity{{
		ID: 1, UserID: 9, DisplayName: "Alice Alias", Address: "alias@example.org",
	}}}
	var firstAttempt []*smtp.Message
	failed := false
	sender := &recordingSender{fail: func(msg *smtp.Message) error {
		firstAttempt = append(firstAttempt, msg)
		if failed {
			return nil
		}
		failed = true
		return context.DeadlineExceeded
	}}
	s := invitationServer(t, fc, sender, ids)

	save := url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
		"uid":        {"e-uid"},
		"calendar":   {"/cal/work"},
		"title":      {"Project sync"},
		"from":       {start.Format("2006-01-02T15:04")},
		"to":         {start.Add(time.Hour).Format("2006-01-02T15:04")},
		"timezone":   {"UTC"},
		"attendees":  {""},
		"organizer":  {"alias@example.org"},
	}
	rec := calendarRequest(t, http.MethodPost, "/calendar/save", save, calendarUser(), s.handleCalendarSave)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	if len(firstAttempt) != 1 {
		t.Fatalf("first attempt made %d sends, want 1 failed CANCEL", len(firstAttempt))
	}
	firstMethod, firstEvent, _ := sentCalendar(t, firstAttempt[0].Data)
	if firstMethod != calendar.MethodCancel {
		t.Fatalf("first attempt METHOD = %q, want CANCEL", firstMethod)
	}
	firstOrg := firstEvent.Props.Get(ical.PropOrganizer)
	if firstOrg == nil || firstOrg.Value != "mailto:alias@example.org" || firstOrg.Params.Get(ical.ParamCommonName) != "Alias Display" {
		t.Fatalf("first attempt ORGANIZER = %v, want mailto:alias@example.org CN=Alias Display", firstOrg)
	}
	firstFrom := messageFrom(t, firstAttempt[0].Data)
	if firstFrom.Address != "alias@example.org" || firstFrom.Name != "Alice Alias" {
		t.Fatalf("first attempt From = %v, want Alice Alias <alias@example.org>", firstFrom)
	}

	retryForm := url.Values{}
	for key, values := range save {
		retryForm[key] = slices.Clone(values)
	}
	retryForm.Set("invite_retry", "1")
	retry := calendarRequest(t, http.MethodPost, "/calendar/save", retryForm, calendarUser(), s.handleCalendarSave)
	if retry.Code != http.StatusOK {
		t.Fatalf("retry status = %d, want 200\n%s", retry.Code, retry.Body.String())
	}
	if len(sender.msgs) != 1 {
		t.Fatalf("retry sent %d messages, want 1 CANCEL", len(sender.msgs))
	}
	retryMethod, retryEvent, _ := sentCalendar(t, sender.msgs[0].Data)
	if retryMethod != calendar.MethodCancel {
		t.Fatalf("retry METHOD = %q, want CANCEL", retryMethod)
	}
	retryOrg := retryEvent.Props.Get(ical.PropOrganizer)
	if retryOrg == nil || retryOrg.Value != firstOrg.Value ||
		retryOrg.Params.Get(ical.ParamCommonName) != firstOrg.Params.Get(ical.ParamCommonName) {
		t.Errorf("retried CANCEL ORGANIZER = %v, want the first attempt's %v", retryOrg, firstOrg)
	}
	retryFrom := messageFrom(t, sender.msgs[0].Data)
	if retryFrom.Address != firstFrom.Address || retryFrom.Name != firstFrom.Name {
		t.Errorf("retried CANCEL From = %v, want the first attempt's %v", retryFrom, firstFrom)
	}
}

// TestCalendarOccurrenceDeleteSurfacesCancelRetry proves an occurrence delete
// that owes a removal CANCEL renders a reachable retry scoped to the
// occurrence, so retrying flushes the CANCEL without deleting the series
// (ticket 03).
func TestCalendarOccurrenceDeleteSurfacesCancelRetry(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	obj := mustObject(t, "/cal/work/r.ics",
		icsEvent("r", "Standup", start, start.Add(time.Hour),
			"RRULE:FREQ=DAILY;COUNT=3\r\n"+
				"ORGANIZER;CN=Alice:mailto:alice@example.org\r\n"+
				"ATTENDEE;CN=Bob;PARTSTAT=ACCEPTED:mailto:bob@example.net\r\n"+
				"SEQUENCE:2\r\n"))
	calendar.SetPendingCancels(obj.Data, "r", pendingCancels("carol@example.org"))
	fc.objects["/cal/work"] = []calendar.Object{obj}
	sender := &recordingSender{err: context.DeadlineExceeded}
	s := invitationServer(t, fc, sender, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/delete", url.Values{
		"csrf_token":    {"csrf-1"},
		"path":          {"/cal/work/r.ics"},
		"scope":         {"occurrence"},
		"recurrence_id": {recurrenceStamp(start)},
	}, calendarUser(), s.handleCalendarDelete)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	if len(fc.deleted) != 0 {
		t.Fatalf("occurrence delete removed the series resource: %v", fc.deleted)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Retry cancellation") {
		t.Fatalf("occurrence delete with an owed CANCEL rendered no retry control:\n%s", body)
	}
	if !strings.Contains(body, `name="scope" value="occurrence"`) {
		t.Errorf("occurrence retry form is not scoped to the occurrence:\n%s", body)
	}

	// Drive the retry from the rendered form's own hidden fields.
	sender.err = nil
	retry := calendarRequest(t, http.MethodPost, "/calendar/delete", url.Values{
		"csrf_token":    {renderedHiddenInput(t, body, "csrf_token")},
		"path":          {renderedHiddenInput(t, body, "path")},
		"uid":           {renderedHiddenInput(t, body, "uid")},
		"scope":         {renderedHiddenInput(t, body, "scope")},
		"recurrence_id": {renderedHiddenInput(t, body, "recurrence_id")},
	}, calendarUser(), s.handleCalendarDelete)
	if retry.Code != http.StatusOK {
		t.Fatalf("retry status = %d, want 200\n%s", retry.Code, retry.Body.String())
	}
	cancels := 0
	for _, msg := range sender.msgs {
		if method, _, _ := sentCalendar(t, msg.Data); method == calendar.MethodCancel {
			if len(msg.Recipients) != 1 || msg.Recipients[0] != "carol@example.org" {
				t.Errorf("retry CANCEL recipients = %v, want [carol@example.org]", msg.Recipients)
			}
			cancels++
		}
	}
	if cancels != 1 {
		t.Fatalf("retry delivered %d CANCELs, want exactly 1", cancels)
	}
	if got := pendingAddresses(t, fc.objects["/cal/work"][0].Data, "r"); len(got) != 0 {
		t.Errorf("pending CANCELs after the retry = %v, want none", got)
	}
	if len(fc.deleted) != 0 {
		t.Errorf("retry deleted the series resource: %v", fc.deleted)
	}
	if len(fc.put) == 0 {
		t.Fatal("the occurrence delete wrote no resource")
	}
	if rule := findEvent(t, fc.put[len(fc.put)-1].cal, "").Props.Get(ical.PropRecurrenceRule); rule == nil {
		t.Errorf("retry removed the series rule from the master")
	}
}
