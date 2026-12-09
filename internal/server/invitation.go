package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"git.assilvestrar.club/lourenco/squaresphere/internal/calendar"
	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
	"git.assilvestrar.club/lourenco/squaresphere/internal/uerr"
)

// The intents the message view's RSVP banner posts. They name the user's choice
// rather than the iTIP method so the handler can drive the matching method.
const (
	intentAccept    = "accept"
	intentTentative = "tentative"
	intentDecline   = "decline"
	intentApply     = "apply"
	intentRemove    = "remove"
)

// Invitation errors the actions surface as a user-facing notice; the banner
// maps them through invitationFailure.
var (
	errCalendarUnavailable = errors.New("server: the calendar is unavailable")
	errCalendarLoad        = errors.New("server: the calendar could not be read")
	errCalendarWrite       = errors.New("server: the calendar could not be written")
	errReplyUnavailable    = errors.New("server: the reply could not be sent")
	// errStaleInvitation marks a REQUEST for a revision the user's stored copy
	// has already superseded; it is surfaced verbatim as the banner notice and
	// stops the REPLY that would otherwise follow.
	errStaleInvitation = errors.New("This invitation is for an older revision of the event and was ignored.")
)

// calendarLookupFrom and calendarLookupTo bound the by-UID search window. The
// CalDAV store exposes only a time-range query, so the search scans everything
// and matches the UID on the parsed master; a very wide window makes the scan
// complete rather than miss an event outside the agenda window (design §6
// records the missing by-UID query).
var (
	calendarLookupFrom = time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC)
	calendarLookupTo   = time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)
)

// partStatForIntent maps a REPLY-sending intent to the RSVP PARTSTAT design §5.5
// pins. The bool is false for an unknown intent.
func partStatForIntent(intent string) (string, bool) {
	switch intent {
	case intentAccept:
		return "ACCEPTED", true
	case intentTentative:
		return "TENTATIVE", true
	case intentDecline:
		return "DECLINED", true
	}
	return "", false
}

// invitation is one actionable iMIP part resolved against the user: which role
// they play, the VEVENTs it carries and the VEVENT master.
type invitation struct {
	method    string
	events    []calendar.Event
	master    calendar.Event
	attendee  *calendar.Attendee // the user's attendee entry (REQUEST/CANCEL)
	organizer *calendar.Organizer
}

// invitationView is the message-view banner for one actionable invitation.
type invitationView struct {
	Intent    string // "request", "reply" or "cancel"
	Summary   string
	Organizer string
	Attendee  string
	When      string
	PartStat  string
	ActionURL string
	CSRFToken string

	// Handled reports that the choice has been applied; the template shows
	// Notice instead of the controls.
	Handled bool
	Notice  string
	Error   string
}

// invitationURL is the RSVP endpoint for one message.
func invitationURL(folder string, page int, uid uint32, back string) string {
	v := url.Values{}
	v.Set("folder", folder)
	v.Set("page", strconv.Itoa(page))
	v.Set("uid", strconv.FormatUint(uint64(uid), 10))
	if back != "" {
		v.Set("back", back)
	}
	return "/mail/invitation?" + v.Encode()
}

// userAddressSet is the set of mailboxes the user may act as: their session
// account address plus every stored send-as identity (design §5.2). iMIP
// addresses are correlated against this, never against the RFC 5322 headers.
func (s *Server) userAddressSet(ctx context.Context, user *AuthUser) map[string]bool {
	set := map[string]bool{normalizeAddress(user.Username): true}
	identities, err := s.userIdentities(ctx, user)
	if err != nil {
		s.logger.ErrorContext(ctx, "invitation: load identities",
			"request_id", RequestID(ctx), "user", user.Username, "error", err)
		return set
	}
	for _, id := range identities {
		if key := normalizeAddress(id.Address); key != "" {
			set[key] = true
		}
	}
	return set
}

// normalizeAddress lowercases, trims and IDNA-normalizes an address for
// comparison: two wire forms of one internationalized mailbox share a key
// (ADR-0031). It delegates to the one comparison key in mailparse so the
// recipient, contact and iMIP sites cannot drift.
func normalizeAddress(address string) string {
	return mailparse.CompareKey(address)
}

// resolveInvitation finds the message's first actionable iMIP part and resolves
// the user's role in it. It returns nil when the message carries no invitation
// the user can act on. The part's Content-Type method must match the VCALENDAR
// METHOD (RFC 6047 §2.4); an unknown method is ignored.
func (s *Server) resolveInvitation(ctx context.Context, user *AuthUser, m *mailparse.Message) *invitation {
	if m == nil || len(m.Calendars) == 0 {
		return nil
	}
	addresses := s.userAddressSet(ctx, user)
	for _, part := range m.Calendars {
		switch strings.ToUpper(strings.TrimSpace(part.Method)) {
		case calendar.MethodRequest, calendar.MethodCancel:
			inv := parseInvitation(part, strings.ToUpper(strings.TrimSpace(part.Method)))
			if inv == nil {
				continue
			}
			attendee := findAttendee(inv.master.Attendees, addresses)
			if attendee == nil {
				continue
			}
			inv.attendee = attendee
			return inv
		case calendar.MethodReply:
			inv := parseInvitation(part, calendar.MethodReply)
			if inv == nil {
				continue
			}
			if inv.master.Organizer == nil || !addresses[normalizeAddress(inv.master.Organizer.Address)] {
				continue
			}
			inv.organizer = inv.master.Organizer
			return inv
		}
	}
	return nil
}

// parseInvitation decodes one calendar part and verifies its VCALENDAR METHOD
// matches the part's Content-Type method. It returns nil when the body cannot
// be parsed or the method disagrees.
func parseInvitation(part mailparse.CalendarPart, want string) *invitation {
	method, events, _ := calendar.ParseITIP(part.Data)
	if !strings.EqualFold(strings.TrimSpace(method), want) {
		return nil
	}
	master, ok := masterEvent(events)
	if !ok {
		return nil
	}
	return &invitation{method: want, events: events, master: master}
}

// findAttendee returns the first individual attendee whose bare address is one
// of the user's addresses. A CUTYPE=GROUP attendee is skipped: design §5.2
// matches individual mailboxes, not a group that happens to carry the address.
func findAttendee(attendees []calendar.Attendee, addresses map[string]bool) *calendar.Attendee {
	for i := range attendees {
		if strings.EqualFold(strings.TrimSpace(attendees[i].CUTYPE), "GROUP") {
			continue
		}
		if addresses[normalizeAddress(attendees[i].Address)] {
			return &attendees[i]
		}
	}
	return nil
}

// applyInvitation sets view.Invitation for a message that carries an actionable
// invitation. It performs no calendar or mail writes: arrival never mutates the
// calendar (design §5.3).
func (s *Server) applyInvitation(ctx context.Context, user *AuthUser, view *MessageView, m *mailparse.Message, folder string, uid uint32) {
	inv := s.resolveInvitation(ctx, user, m)
	if inv == nil {
		return
	}
	banner := &invitationView{
		Summary:   inv.master.Summary,
		Organizer: formatPerson(inv.master.Organizer),
		When:      invitationWindow(inv.master),
		CSRFToken: view.CSRFToken,
		ActionURL: invitationURL(folder, pageOfMessage(view), uid, view.BackURL),
	}
	switch inv.method {
	case calendar.MethodRequest:
		banner.Intent = "request"
		if inv.attendee != nil {
			banner.PartStat = inv.attendee.PartStat
		}
	case calendar.MethodReply:
		banner.Intent = "reply"
		if len(inv.master.Attendees) > 0 {
			att := inv.master.Attendees[0]
			banner.Attendee = formatPerson(&calendar.Organizer{Address: att.Address, CN: att.CN})
			banner.PartStat = att.PartStat
		}
	case calendar.MethodCancel:
		banner.Intent = "cancel"
	}
	view.Invitation = banner
}

// formatPerson renders a cal-address with its display name for the banner, or
// an empty string for a nil party.
func formatPerson(p *calendar.Organizer) string {
	if p == nil {
		return ""
	}
	address := strings.TrimSpace(p.Address)
	name := strings.TrimSpace(p.CN)
	switch {
	case name != "" && address != "":
		return name + " <" + address + ">"
	case name != "":
		return name
	default:
		return address
	}
}

// calendarUIDComponent validates a calendar UID before it is used as a DAV
// resource path component and returns the path-escaped component. A UID is
// sender-controlled in the iMIP path, so a separator, a leading dot, an empty
// value, or a control character is refused: url.PathEscape would leave a
// separator as `%2F`/`%5C`, which a DAV server that decodes it could read as a
// traversal, and a dot-prefixed name is not a resource Squaresphere wrote. The
// error is errCalendarWrite so the caller refuses the write as it would any
// other failed store operation.
func calendarUIDComponent(uid string) (string, error) {
	if uid == "" || strings.HasPrefix(uid, ".") {
		return "", errCalendarWrite
	}
	for _, r := range uid {
		if r == '/' || r == '\\' || unicode.IsControl(r) {
			return "", errCalendarWrite
		}
	}
	return url.PathEscape(uid), nil
}

// storeAttendeeResponse writes the user's chosen PARTSTAT to their stored copy
// of the event, creating the resource when it is absent (design §5.3).
//
// The stored copy is rebuilt from the invitation's VEVENT so a newer REQUEST
// refreshes its times, ORGANIZER, attendees and SEQUENCE (newer-wins), with the
// user's chosen PARTSTAT applied on top via ApplyAttendeePartStat. Because the
// rebuild goes through the event model, unmodelled attendee parameters are not
// carried over — the raw-object param merge only helps the organizer-side REPLY
// path (see applyReply). The resource keeps its stored path; a missing copy is
// created under the first calendar.
func (s *Server) storeAttendeeResponse(ctx context.Context, user *AuthUser, inv *invitation, partStat string) error {
	calStore, ok := s.calendarStore(user)
	if !ok {
		return errCalendarUnavailable
	}
	stored, err := s.findStoredEvent(ctx, calStore, inv.master.UID)
	if err != nil {
		return err
	}
	if stored != nil && staleRevision(stored.master, inv.master) {
		// A re-delivered REQUEST for a revision the user already superseded must
		// not roll the stored copy back (design §5.4's staleness rule). The
		// sentence is wrapped so the banner renders it verbatim; the sentinel
		// stays matchable through the wrapper.
		return uerr.WithMessage(errStaleInvitation, errStaleInvitation.Error())
	}
	if stored != nil {
		cal, err := encodeCalendar([]calendar.Event{inv.master})
		if err != nil {
			s.logger.ErrorContext(ctx, "invitation: encode invitation for stored copy",
				"request_id", RequestID(ctx), "user", user.Username, "uid", inv.master.UID, "error", err)
			return errCalendarWrite
		}
		if !calendar.ApplyAttendeePartStat(cal, inv.master.UID, inv.attendee.Address, partStat, "") {
			// A stored copy exists but the rebuilt invitation carries no attendee
			// for the user: the create path below would write a second resource at
			// calendars[0]/<uid>.ics for the same UID. Log it and refuse instead of
			// duplicating the resource (design §5.3).
			s.logger.ErrorContext(ctx, "invitation: refusing to duplicate the stored resource",
				"request_id", RequestID(ctx), "user", user.Username, "uid", inv.master.UID,
				"stored_path", stored.path, "address", inv.attendee.Address)
			return errCalendarWrite
		}
		// The rebuild above goes through the event model and so drops the
		// per-attendee reply ledger; re-apply the stored one, or a later
		// out-of-order REPLY would be applied instead of rejected.
		calendar.ReapplyAttendeeResponseRevisions(stored.object.Data, cal, inv.master.UID)
		if _, err := calStore.PutObject(ctx, stored.path, cal); err != nil {
			s.logger.ErrorContext(ctx, "invitation: store attendee response",
				"request_id", RequestID(ctx), "user", user.Username, "uid", inv.master.UID, "error", err)
			return errCalendarWrite
		}
		return nil
	}
	// Not stored: create the user's copy from the invitation, with their chosen
	// PARTSTAT.
	calendars, err := calStore.ListCalendars(ctx)
	if err != nil || len(calendars) == 0 {
		s.logger.ErrorContext(ctx, "invitation: list calendars",
			"request_id", RequestID(ctx), "user", user.Username, "error", err)
		return errCalendarWrite
	}
	event := inv.master
	updateAttendee(&event, inv.attendee.Address, partStat)
	uid, err := calendarUIDComponent(inv.master.UID)
	if err != nil {
		s.logger.ErrorContext(ctx, "invitation: refusing a hostile calendar UID",
			"request_id", RequestID(ctx), "user", user.Username, "uid", inv.master.UID)
		return errCalendarWrite
	}
	path := strings.TrimSuffix(calendars[0].Path, "/") + "/" + uid + ".ics"
	return s.putEvents(ctx, user, calStore, path, []calendar.Event{event})
}

// updateAttendee sets the addressed attendee's PARTSTAT on a copy of the event,
// appending the attendee when the event carries none for that address.
func updateAttendee(event *calendar.Event, address, partStat string) {
	for i := range event.Attendees {
		if strings.EqualFold(strings.TrimSpace(event.Attendees[i].Address), strings.TrimSpace(address)) {
			event.Attendees[i].PartStat = partStat
			return
		}
	}
	event.Attendees = append(event.Attendees, calendar.Attendee{Address: address, PartStat: partStat, RSVP: true})
}

// sendReply sends the attendee's method=REPLY message to the organizer, from
// the identity whose address is the user's attendee address.
func (s *Server) sendReply(ctx context.Context, user *AuthUser, inv *invitation, partStat string) error {
	if s.sender == nil {
		return errReplyUnavailable
	}
	if inv.master.Organizer == nil || strings.TrimSpace(inv.master.Organizer.Address) == "" {
		return errReplyUnavailable
	}
	identities, err := s.userIdentities(ctx, user)
	if err != nil {
		s.logger.ErrorContext(ctx, "invitation: load identities",
			"request_id", RequestID(ctx), "user", user.Username, "error", err)
		return errReplyUnavailable
	}
	identity := selectedIdentity(user.Username, identities, inv.attendee.Address)
	replyTo := strings.TrimSpace(identity.ReplyTo)
	if replyTo == "" {
		replyTo = identity.Address
	}
	event := inv.master
	event.Attendees = []calendar.Attendee{replyAttendee(inv, partStat)}
	out, err := buildReply(identity, replyTo, *inv.master.Organizer, event)
	if err != nil {
		s.logger.ErrorContext(ctx, "invitation: build reply",
			"request_id", RequestID(ctx), "user", user.Username, "uid", inv.master.UID, "error", err)
		// The clip that could not be prepared carries the address parser's own
		// text, and a sender chose part of it: only the sentence reaches the
		// banner, the cause stays on the log line above.
		return uerr.WithMessage(err, "The response email could not be prepared.")
	}
	if err := s.sender.Send(ctx, user.Username, user.Password, out); err != nil {
		s.logger.ErrorContext(ctx, "invitation: send reply",
			"request_id", RequestID(ctx), "user", user.Username, "uid", inv.master.UID, "error", err)
		return errInvitationSend
	}
	return nil
}

// replyAttendee is the replying attendee with the chosen PARTSTAT, preserving
// the authored display name.
func replyAttendee(inv *invitation, partStat string) calendar.Attendee {
	var att calendar.Attendee
	if inv.attendee != nil {
		att = *inv.attendee
	}
	att.Address = inv.attendee.Address
	att.PartStat = partStat
	att.RSVP = false
	return att
}

// applyReply applies an organizer-side REPLY to the stored event: it updates
// only the addressed attendee, newer-wins on SEQUENCE, and never mutates when
// the reply is for an older revision (design §5.4). The returned string is the
// user-facing notice.
func (s *Server) applyReply(ctx context.Context, user *AuthUser, inv *invitation) (string, error) {
	calStore, ok := s.calendarStore(user)
	if !ok {
		return "", errCalendarUnavailable
	}
	stored, err := s.findStoredEvent(ctx, calStore, inv.master.UID)
	if err != nil {
		return "", err
	}
	if stored == nil {
		return "That event is not in your calendar.", nil
	}
	if len(inv.master.Attendees) == 0 {
		return "That reply names no attendee and was ignored.", nil
	}
	if len(inv.master.Attendees) > 1 {
		// A valid REPLY carries exactly one ATTENDEE (RFC 5546 §3.2.3); log the
		// non-conformant message and still apply the first attendee.
		s.logger.WarnContext(ctx, "invitation: reply carries more than one attendee",
			"request_id", RequestID(ctx), "user", user.Username, "uid", inv.master.UID,
			"attendees", len(inv.master.Attendees))
	}
	reply := inv.master.Attendees[0]
	// The guest-list check precedes the revision gate so a stranger's stale reply
	// is reported as not on the guest list, not as an old revision.
	if findAttendee(stored.master.Attendees, map[string]bool{normalizeAddress(reply.Address): true}) == nil {
		return "That reply is from someone who is not on the guest list and was ignored.", nil
	}
	if calendar.ReplySuperseded(stored.object.Data, inv.master.UID, reply.Address, inv.master.Sequence, inv.master.DTStamp, stored.master.Sequence) {
		return "That reply is for an older revision of the event and was ignored.", nil
	}
	if !calendar.ApplyAttendeePartStat(stored.object.Data, inv.master.UID, reply.Address, reply.PartStat, reply.CN) {
		return "That event is not in your calendar.", nil
	}
	// Record the applied revision on the attendee's line so a later out-of-order
	// reply from that attendee is rejected, without a reply from one attendee
	// suppressing another's first reply.
	calendar.SetAttendeeResponseRevision(stored.object.Data, inv.master.UID, reply.Address, inv.master.Sequence, inv.master.DTStamp)
	if _, err := calStore.PutObject(ctx, stored.path, stored.object.Data); err != nil {
		s.logger.ErrorContext(ctx, "invitation: apply reply",
			"request_id", RequestID(ctx), "user", user.Username, "uid", inv.master.UID, "error", err)
		return "", errCalendarWrite
	}
	return "The attendee's response was applied.", nil
}

// removeCancelled removes the stored event a CANCEL refers to, but only when the
// CANCEL's SEQUENCE is not older than the stored one (design §5.3). An unknown
// UID is logged and ignored.
func (s *Server) removeCancelled(ctx context.Context, user *AuthUser, inv *invitation) (string, error) {
	calStore, ok := s.calendarStore(user)
	if !ok {
		return "", errCalendarUnavailable
	}
	stored, err := s.findStoredEvent(ctx, calStore, inv.master.UID)
	if err != nil {
		return "", err
	}
	if stored == nil {
		s.logger.InfoContext(ctx, "invitation: cancellation for an unknown event",
			"request_id", RequestID(ctx), "user", user.Username, "uid", inv.master.UID)
		return "That event is not in your calendar.", nil
	}
	if staleRevision(stored.master, inv.master) {
		return "That cancellation is for an older revision of the event and was ignored.", nil
	}
	if err := calStore.DeleteObject(ctx, stored.path); err != nil {
		s.logger.ErrorContext(ctx, "invitation: remove cancelled event",
			"request_id", RequestID(ctx), "user", user.Username, "uid", inv.master.UID, "error", err)
		return "", errCalendarWrite
	}
	return "The cancelled event was removed from your calendar.", nil
}

// handleMailInvitation applies one RSVP choice posted from the message view's
// invitation banner and re-renders the message pane. It validates CSRF like the
// other mutations and re-opens the message, so the message body — not a hidden
// field — is the source of truth for what is being answered.
func (s *Server) handleMailInvitation(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if err := r.ParseForm(); err != nil || !validCSRF(r, user.CSRFToken) {
		s.renderError(w, r, http.StatusForbidden, sessionExpiredError)
		return
	}
	folder := strings.TrimSpace(r.URL.Query().Get("folder"))
	if folder == "" {
		folder = defaultFolder
	}
	uid, _ := strconv.ParseUint(strings.TrimSpace(r.URL.Query().Get("uid")), 10, 32)
	intent := strings.TrimSpace(r.FormValue("intent"))
	if s.opener == nil {
		s.renderMessage(w, r, MessageView{Folder: folder, Page: pageNumber(r), UID: uint32(uid), CSRFToken: user.CSRFToken, Error: "Opening messages is unavailable."})
		return
	}
	opened, err := s.opener.OpenMessage(r.Context(), MessageOpenQuery{
		UserID:   user.ID,
		Username: user.Username,
		Password: user.Password,
		Mailbox:  folder,
		UID:      uint32(uid),
	})
	if err != nil || opened == nil || opened.Message == nil {
		s.logger.ErrorContext(r.Context(), "invitation: open message",
			"request_id", RequestID(r.Context()), "user", user.Username, "uid", uid, "error", err)
		s.renderMessage(w, r, s.messageView(r.Context(), user, folder, pageNumber(r), uint32(uid), backParam(r), darkParam(r), s.requestOrigin(r)))
		return
	}
	inv := s.resolveInvitation(r.Context(), user, opened.Message)
	notice, actionErr := s.runInvitationIntent(r.Context(), user, inv, intent)

	view := s.messageView(r.Context(), user, folder, pageNumber(r), uint32(uid), backParam(r), darkParam(r), s.requestOrigin(r))
	if view.Invitation != nil {
		view.Invitation.Handled = true
		view.Invitation.Notice = notice
		if actionErr != nil {
			view.Invitation.Error = invitationFailure(actionErr)
		}
	}
	s.renderMessage(w, r, view)
}

// runInvitationIntent dispatches one banner choice. It returns the success
// notice or an error the caller renders.
func (s *Server) runInvitationIntent(ctx context.Context, user *AuthUser, inv *invitation, intent string) (string, error) {
	if inv == nil {
		return "", errors.New("This message does not carry an invitation you can act on.")
	}
	switch intent {
	case intentAccept, intentTentative, intentDecline:
		if inv.method != calendar.MethodRequest || inv.attendee == nil {
			return "", errors.New("This invitation cannot be answered.")
		}
		partStat, _ := partStatForIntent(intent)
		if err := s.storeAttendeeResponse(ctx, user, inv, partStat); err != nil {
			return "", err
		}
		if err := s.sendReply(ctx, user, inv, partStat); err != nil {
			return "", err
		}
		return "Your response was sent to the organizer.", nil
	case intentApply:
		if inv.method != calendar.MethodReply {
			return "", errors.New("This message does not carry an attendee response.")
		}
		return s.applyReply(ctx, user, inv)
	case intentRemove:
		if inv.method != calendar.MethodCancel {
			return "", errors.New("This message does not cancel an event.")
		}
		return s.removeCancelled(ctx, user, inv)
	}
	return "", errors.New("Unknown invitation action.")
}

// invitationFailure maps an internal invitation error onto the user-facing
// notice the banner shows.
func invitationFailure(err error) string {
	switch {
	case errors.Is(err, errCalendarUnavailable):
		return "The calendar is unavailable."
	case errors.Is(err, errCalendarLoad):
		return "The calendar could not be read. Please try again."
	case errors.Is(err, errCalendarWrite):
		return "The calendar could not be updated. Please try again."
	case errors.Is(err, errInvitationSend), errors.Is(err, errReplyUnavailable):
		return "The response email could not be sent. Please try again."
	default:
		// Every cause that reaches this branch is operator detail, or a sentence
		// the failing step wrapped with uerr.WithMessage. PageMessage renders the
		// vouched-for sentence and the taxonomy's generic fallback otherwise; it
		// never renders a cause's own text, so the banner cannot show developer
		// wording or a value a sender chose.
		return uerr.PageMessage(err)
	}
}

// storedEvent is the user's resource carrying a UID.
type storedEvent struct {
	path   string
	object calendar.Object
	master calendar.Event
}

// staleRevision reports whether the stored revision obsoletes incoming, so a
// message carrying incoming must be ignored. A higher SEQUENCE always wins. At
// equal SEQUENCE the DTSTAMP tie-break needs evidence on both sides: a missing
// incoming DTSTAMP never supersedes a stamped stored revision — the stored
// copy is the newer one by the only revision evidence there is — while a stored
// copy with no DTSTAMP still proves nothing and so cannot make the incoming
// copy stale. A stamped incoming copy is compared against a stamped stored copy
// by calendar.Event.Newer.
func staleRevision(stored, incoming calendar.Event) bool {
	if stored.Sequence == incoming.Sequence && incoming.DTStamp.IsZero() {
		return !stored.DTStamp.IsZero()
	}
	return stored.Newer(incoming)
}

// findStoredEvent locates the user's stored resource carrying uid. It scans
// every calendar over the wide lookup window and matches the UID on the parsed
// master.
func (s *Server) findStoredEvent(ctx context.Context, calStore CalendarStore, uid string) (*storedEvent, error) {
	if strings.TrimSpace(uid) == "" {
		return nil, nil
	}
	calendars, err := calStore.ListCalendars(ctx)
	if err != nil {
		s.logger.ErrorContext(ctx, "invitation: list calendars",
			"request_id", RequestID(ctx), "error", err)
		return nil, errCalendarLoad
	}
	for _, cal := range calendars {
		objects, err := calStore.QueryObjects(ctx, cal.Path, calendarLookupFrom, calendarLookupTo)
		if err != nil {
			s.logger.ErrorContext(ctx, "invitation: query calendar",
				"request_id", RequestID(ctx), "calendar", cal.Path, "error", err)
			return nil, errCalendarLoad
		}
		for _, object := range objects {
			events, _ := calendar.ParseCalendar(object.Data, cal.Name)
			// A resource carries one UID; every VEVENT shares it, so the master
			// answers the lookup even when overrides are present.
			if master, ok := masterEvent(events); ok && master.UID == uid {
				return &storedEvent{path: object.Path, object: object, master: master}, nil
			}
		}
	}
	return nil, nil
}
