package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode"

	"git.assilvestrar.club/lourenco/squaresphere/internal/calendar"
	"git.assilvestrar.club/lourenco/squaresphere/internal/compose"
	"git.assilvestrar.club/lourenco/squaresphere/internal/smtp"
	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
	"git.assilvestrar.club/lourenco/squaresphere/internal/uerr"
)

// errInvitationSend marks an SMTP failure while delivering an iTIP invitation.
// The calendar write has already succeeded, so the handler surfaces it as a
// retryable error without discarding the saved event.
var errInvitationSend = errors.New("server: calendar invitation could not be sent")

// inviteeInput is an event form's resolved invitees: the organizer send-as
// identity and the parsed, deduplicated attendee addresses. A zero value means
// a personal event, which sends no mail.
type inviteeInput struct {
	identity  store.Identity
	addresses []string
}

// active reports whether the event has at least one invitee.
func (in inviteeInput) active() bool { return len(in.addresses) > 0 }

// organizerFor is the ORGANIZER for the resolved identity, or nil for a
// personal event. When stored is a non-nil organizer with the same address, its
// CN is kept, so a no-op save does not drop the authored display name.
func (in inviteeInput) organizerFor(stored *calendar.Organizer) *calendar.Organizer {
	if !in.active() {
		return nil
	}
	organizer := &calendar.Organizer{Address: in.identity.Address, CN: in.identity.DisplayName}
	if organizer.CN == "" && stored != nil &&
		strings.EqualFold(strings.TrimSpace(organizer.Address), strings.TrimSpace(stored.Address)) {
		organizer.CN = stored.CN
	}
	return organizer
}

// attendees merges the form's addresses with the event's stored attendees,
// preserving each existing attendee's parameters (PARTSTAT and friends) and
// giving a new attendee the RFC defaults with RSVP=TRUE.
func (in inviteeInput) attendees(existing []calendar.Attendee) []calendar.Attendee {
	if !in.active() {
		return nil
	}
	return mergeAttendees(existing, in.addresses)
}

// resolveInvitees parses the form's attendee addresses and resolves the
// organizer identity. It returns an inactive input for a personal event, so an
// event with no attendees needs no identities and sends nothing.
func (s *Server) resolveInvitees(ctx context.Context, user *AuthUser, form eventForm) (inviteeInput, error) {
	addresses, err := parseAttendeeAddresses(form.Attendees)
	if err != nil {
		return inviteeInput{}, err
	}
	if len(addresses) == 0 {
		return inviteeInput{}, nil
	}
	identities, err := s.userIdentities(ctx, user)
	if err != nil {
		s.logger.ErrorContext(ctx, "calendar: load identities",
			"request_id", RequestID(ctx), "user", user.Username, "error", err)
		return inviteeInput{}, uerr.WithMessage(err, "Could not load your sending identities. Please try again.")
	}
	return inviteeInput{
		identity:  selectedIdentity(user.Username, identities, form.Organizer),
		addresses: addresses,
	}, nil
}

// parseAttendeeAddresses splits a comma/space/semicolon separated address list
// into bare mailboxes, preserving order and dropping case-insensitive
// duplicates. An address that does not parse is a form error.
func parseAttendeeAddresses(raw string) ([]string, error) {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || unicode.IsSpace(r)
	})
	seen := make(map[string]bool, len(fields))
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		addr, err := mail.ParseAddress(field)
		if err != nil {
			return nil, uerr.WithMessage(err, "Enter valid attendee email addresses.")
		}
		key := strings.ToLower(addr.Address)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, addr.Address)
	}
	return out, nil
}

// mergeAttendees builds the outgoing attendee list from addresses, keeping a
// stored attendee's parameters when one matches by address and defaulting a new
// attendee to NEEDS-ACTION with RSVP.
func mergeAttendees(existing []calendar.Attendee, addresses []string) []calendar.Attendee {
	byAddress := make(map[string]calendar.Attendee, len(existing))
	for _, att := range existing {
		byAddress[strings.ToLower(strings.TrimSpace(att.Address))] = att
	}
	out := make([]calendar.Attendee, 0, len(addresses))
	for _, address := range addresses {
		if stored, ok := byAddress[strings.ToLower(address)]; ok {
			stored.Address = address
			out = append(out, stored)
			continue
		}
		out = append(out, calendar.Attendee{Address: address, RSVP: true})
	}
	return out
}

// removedAttendees returns the stored attendees no longer present in current,
// compared by address case-insensitively and preserving the stored order. An
// update cancels each of these (design §4.2.10).
func removedAttendees(stored, current []calendar.Attendee) []calendar.Attendee {
	if len(stored) == 0 {
		return nil
	}
	keep := make(map[string]bool, len(current))
	for _, att := range current {
		keep[strings.ToLower(strings.TrimSpace(att.Address))] = true
	}
	out := make([]calendar.Attendee, 0, len(stored))
	for _, att := range stored {
		if !keep[strings.ToLower(strings.TrimSpace(att.Address))] {
			out = append(out, att)
		}
	}
	return out
}

// formatAttendeeAddresses renders an event's attendees for the form input as a
// comma-separated address list.
func formatAttendeeAddresses(attendees []calendar.Attendee) string {
	return strings.Join(attendeeAddressList(attendees), ", ")
}

// attendeeAddressList returns an attendee list's bare addresses, dropping any
// blank entry, so a caller can persist or send to them one by one.
func attendeeAddressList(attendees []calendar.Attendee) []string {
	addresses := make([]string, 0, len(attendees))
	for _, att := range attendees {
		if address := strings.TrimSpace(att.Address); address != "" {
			addresses = append(addresses, address)
		}
	}
	return addresses
}

// organizerIdentity resolves the send-as identity that matches a stored
// organizer address, so a CANCEL goes out From the event's organizer. A
// non-matching address (or an organizer with no stored identity) sends From the
// organizer address itself, carrying the stored CN.
func (s *Server) organizerIdentity(ctx context.Context, user *AuthUser, organizer *calendar.Organizer) (store.Identity, error) {
	if organizer == nil || strings.TrimSpace(organizer.Address) == "" {
		return accountIdentity(user.Username), nil
	}
	identities, err := s.userIdentities(ctx, user)
	if err != nil {
		s.logger.ErrorContext(ctx, "calendar: load identities",
			"request_id", RequestID(ctx), "user", user.Username, "error", err)
		return store.Identity{}, uerr.WithMessage(err, "Could not load your sending identities. Please try again.")
	}
	for _, id := range identities {
		if strings.EqualFold(strings.TrimSpace(id.Address), strings.TrimSpace(organizer.Address)) {
			return id, nil
		}
	}
	return store.Identity{Address: organizer.Address, DisplayName: organizer.CN}, nil
}

// sendInvitations sends one iTIP message per attendee. method is
// calendar.MethodRequest or calendar.MethodCancel; event carries the outgoing
// revision (its SEQUENCE and STATUS already set). A personal event sends
// nothing.
func (s *Server) sendInvitations(ctx context.Context, user *AuthUser, identity store.Identity, event calendar.Event, method string) error {
	if len(event.Attendees) == 0 {
		return nil
	}
	if s.sender == nil {
		return fmt.Errorf("%w: sending is unavailable", errInvitationSend)
	}
	replyTo := strings.TrimSpace(identity.ReplyTo)
	if replyTo == "" {
		replyTo = identity.Address
	}
	for _, attendee := range event.Attendees {
		out, err := buildInvitation(identity, replyTo, attendee, event, method)
		if err != nil {
			s.logger.ErrorContext(ctx, "calendar: build invitation",
				"request_id", RequestID(ctx), "user", user.Username, "method", method, "error", err)
			return fmt.Errorf("%w: %v", errInvitationSend, err)
		}
		if err := s.sender.Send(ctx, user.Username, user.Password, out); err != nil {
			s.logger.ErrorContext(ctx, "calendar: send invitation",
				"request_id", RequestID(ctx), "user", user.Username,
				"method", method, "recipient", attendee.Address, "error", err)
			return fmt.Errorf("%w: %v", errInvitationSend, err)
		}
	}
	return nil
}

// resendStoredInvitation resends the invitation already stored for the resource
// a retry form names, from the stored organizer identity to every stored
// attendee and with the stored SEQUENCE (no bump). It rewrites the resource only
// to clear delivered entries from the removal-CANCEL ledger, so it is the
// recovery path for a save whose SMTP send failed.
func (s *Server) resendStoredInvitation(ctx context.Context, user *AuthUser, actions CalendarActions, form eventForm) error {
	path := strings.TrimSpace(form.Path)
	if path == "" {
		return fmt.Errorf("calendar: invitation retry without a resource path")
	}
	object, err := actions.GetObject(ctx, path)
	if err != nil {
		s.logger.ErrorContext(ctx, "calendar: load event for invitation retry",
			"request_id", RequestID(ctx), "user", user.Username, "error", err)
		return uerr.WithMessage(err, "The event could not be loaded. Please try again.")
	}
	events, parseErr := calendar.ParseCalendar(object.Data, "")
	if parseErr != nil {
		s.logger.WarnContext(ctx, "calendar: parsing event for invitation retry",
			"request_id", RequestID(ctx), "user", user.Username, "error", parseErr)
	}
	master, ok := masterEvent(events)
	if !ok {
		return &uerr.Message{Text: "The event could not be loaded. Please try again."}
	}
	// A previous save may have failed after writing the resource but before
	// delivering every removal CANCEL. The stored ledger names exactly the
	// attendees still owed one, so flush those before (re)sending the current
	// attendees' REQUEST and never repeat a CANCEL that already went out.
	if pending := calendar.PendingCancels(object.Data, master.UID); len(pending) > 0 {
		if err := s.resendPendingCancels(ctx, user, actions, path, master, pending); err != nil {
			return err
		}
	}
	if len(master.Attendees) == 0 {
		return nil
	}
	identity, err := s.organizerIdentity(ctx, user, master.Organizer)
	if err != nil {
		return err
	}
	return s.sendInvitations(ctx, user, identity, master, calendar.MethodRequest)
}

// resendPendingCancels delivers the removal CANCELs the stored ledger still owes
// (STATUS omitted, only that attendee listed, the stored SEQUENCE), clearing
// each from the ledger as it goes so an interrupted retry resends only what is
// left.
func (s *Server) resendPendingCancels(ctx context.Context, user *AuthUser, actions CalendarActions, path string, master calendar.Event, pending []calendar.PendingCancel) error {
	for i, entry := range pending {
		// Prefer the send identity the first attempt recorded on the ledger: a
		// clear-all leaves the stored master personal, so re-deriving from it
		// would send a different ORGANIZER/From than the first attempt (ticket
		// 03). Fall back to the stored master's organizer, which a v0.8 ledger
		// (address only) or a removal that left the organizer still relies on.
		organizer := master.Organizer
		if entry.Organizer != "" {
			organizer = &calendar.Organizer{Address: entry.Organizer, CN: entry.OrganizerCN}
		}
		identity, err := s.organizerIdentity(ctx, user, organizer)
		if err != nil {
			return err
		}
		cancel := master
		if organizer != nil {
			cancel.Organizer = organizer
		} else {
			// A CANCEL still needs an ORGANIZER (RFC 5546). Fall back to the
			// resolved send-as identity, mirroring sendUpdateInvitations' first
			// attempt.
			cancel.Organizer = &calendar.Organizer{Address: identity.Address, CN: identity.DisplayName}
		}
		cancel.Status = "" // uninviting one attendee omits STATUS
		cancel.Attendees = []calendar.Attendee{{Address: entry.Address}}
		if err := s.sendInvitations(ctx, user, identity, cancel, calendar.MethodCancel); err != nil {
			return err
		}
		if err := s.setPendingCancels(ctx, user, actions, path, master.UID, pending[i+1:]); err != nil {
			return err
		}
	}
	return nil
}

// setPendingCancels rewrites the stored resource's removal-CANCEL ledger to
// pending (an empty set clears it), so a retry re-derives exactly the CANCELs
// still outstanding and the identity each was first sent with.
func (s *Server) setPendingCancels(ctx context.Context, user *AuthUser, actions CalendarActions, path, uid string, pending []calendar.PendingCancel) error {
	object, err := actions.GetObject(ctx, path)
	if err != nil {
		s.logger.ErrorContext(ctx, "calendar: load event for pending-cancel ledger",
			"request_id", RequestID(ctx), "user", user.Username, "path", path, "error", err)
		return uerr.WithMessage(err, "The event could not be saved. Please try again.")
	}
	calendar.SetPendingCancels(object.Data, uid, pending)
	if _, err := actions.PutObject(ctx, path, object.Data); err != nil {
		s.logger.ErrorContext(ctx, "calendar: store pending-cancel ledger",
			"request_id", RequestID(ctx), "user", user.Username, "path", path, "error", err)
		return uerr.WithMessage(err, "The event could not be saved. Please try again.")
	}
	return nil
}

// buildInvitation renders one iTIP message: a multipart/alternative body with a
// plain-text fallback and a disposition-less text/calendar part (design §2),
// sent to a single attendee.
func buildInvitation(identity store.Identity, replyTo string, attendee calendar.Attendee, event calendar.Event, method string) (*smtp.Message, error) {
	data, err := calendar.EncodeITIP([]calendar.Event{event}, method, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	msg := &compose.Message{
		From:     []*mail.Address{identityAddress(identity)},
		To:       []*mail.Address{{Name: attendee.CN, Address: attendee.Address}},
		ReplyTo:  []*mail.Address{{Address: replyTo}},
		Subject:  invitationSubject(method, event.Summary),
		Text:     invitationText(method, event),
		Calendar: &compose.CalendarPart{Method: method, Component: "vevent", Data: data},
		Headers: []compose.HeaderField{
			{Key: "Content-Class", Value: "urn:content-classes:calendarmessage"},
		},
	}
	var buf bytes.Buffer
	if err := compose.Write(&buf, msg); err != nil {
		return nil, err
	}
	return &smtp.Message{
		From:       identity.Address,
		Recipients: []string{attendee.Address},
		Data:       buf.Bytes(),
	}, nil
}

// buildReply renders one iTIP method=REPLY message: a plain-text fallback and a
// disposition-less text/calendar part (design §2.3), sent to the organizer from
// the replying attendee's identity.
func buildReply(identity store.Identity, replyTo string, organizer calendar.Organizer, event calendar.Event) (*smtp.Message, error) {
	data, err := calendar.EncodeITIP([]calendar.Event{event}, calendar.MethodReply, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	msg := &compose.Message{
		From:     []*mail.Address{identityAddress(identity)},
		To:       []*mail.Address{{Name: organizer.CN, Address: organizer.Address}},
		ReplyTo:  []*mail.Address{{Address: replyTo}},
		Subject:  replySubject(event.Summary),
		Text:     replyText(event),
		Calendar: &compose.CalendarPart{Method: calendar.MethodReply, Component: "vevent", Data: data},
		Headers: []compose.HeaderField{
			{Key: "Content-Class", Value: "urn:content-classes:calendarmessage"},
		},
	}
	var buf bytes.Buffer
	if err := compose.Write(&buf, msg); err != nil {
		return nil, err
	}
	return &smtp.Message{
		From:       identity.Address,
		Recipients: []string{organizer.Address},
		Data:       buf.Bytes(),
	}, nil
}

// replySubject names the reply for the mail client's list view.
func replySubject(summary string) string {
	title := strings.TrimSpace(summary)
	if title == "" {
		title = "(no title)"
	}
	return "Re: " + title
}

// replyText renders the human-readable fallback for a REPLY, so a client that
// ignores the calendar part still shows the response.
func replyText(event calendar.Event) string {
	title := strings.TrimSpace(event.Summary)
	if title == "" {
		title = "(no title)"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Response to: %s\n", title)
	fmt.Fprintf(&b, "When: %s\n", invitationWindow(event))
	if len(event.Attendees) > 0 {
		attendee := event.Attendees[0]
		if attendee.CN != "" {
			fmt.Fprintf(&b, "Attendee: %s <%s>\n", attendee.CN, attendee.Address)
		} else {
			fmt.Fprintf(&b, "Attendee: %s\n", attendee.Address)
		}
		fmt.Fprintf(&b, "Status: %s\n", attendee.PartStat)
	}
	return b.String()
}

// invitationSubject names the message for the mail client's list view.
func invitationSubject(method, summary string) string {
	if strings.TrimSpace(summary) == "" {
		summary = "(no title)"
	}
	if method == calendar.MethodCancel {
		return "Cancelled: " + summary
	}
	return "Invitation: " + summary
}

// invitationText renders the human-readable fallback (RFC 6047 §4.2), so a
// client that ignores the calendar part still shows the details.
func invitationText(method string, event calendar.Event) string {
	verb := "Invitation"
	if method == calendar.MethodCancel {
		verb = "Cancelled"
	}
	title := strings.TrimSpace(event.Summary)
	if title == "" {
		title = "(no title)"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s\n", verb, title)
	fmt.Fprintf(&b, "When: %s\n", invitationWindow(event))
	if event.Location != "" {
		fmt.Fprintf(&b, "Where: %s\n", event.Location)
	}
	if event.Organizer != nil {
		if event.Organizer.CN != "" {
			fmt.Fprintf(&b, "Organizer: %s <%s>\n", event.Organizer.CN, event.Organizer.Address)
		} else {
			fmt.Fprintf(&b, "Organizer: %s\n", event.Organizer.Address)
		}
	}
	return b.String()
}

// invitationWindow formats an event's time for the plain-text fallback.
func invitationWindow(event calendar.Event) string {
	if event.AllDay {
		if event.End.After(event.Start) && !sameDate(event.Start, event.End.AddDate(0, 0, -1)) {
			return event.Start.Format("2006-01-02") + " – " + event.End.AddDate(0, 0, -1).Format("2006-01-02")
		}
		return event.Start.Format("2006-01-02")
	}
	return event.Start.Format("2006-01-02 15:04") + "–" + event.End.Format("15:04 MST")
}
