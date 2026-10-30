package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"strings"
	"sync"
	"time"

	"git.assilvestrar.club/lourenco/webmail/internal/compose"
	"git.assilvestrar.club/lourenco/webmail/internal/imap"
	"git.assilvestrar.club/lourenco/webmail/internal/plugins"
	"git.assilvestrar.club/lourenco/webmail/internal/smtp"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
)

// Sender transmits one composed message using the authenticated user's
// password. It is a seam: handler tests substitute a fake and the production
// implementation is *smtp.Client.
type Sender interface {
	Send(ctx context.Context, username, password string, msg *smtp.Message) error
}

// SentFiler files a successfully sent message in the account's \Sent folder and
// clears the saved draft. It is a seam: handler tests substitute a fake, and the
// production PoolSentFiler files through the per-user connection registry.
type SentFiler interface {
	FileSent(ctx context.Context, username, password string, raw []byte) error
}

// Compile-time proof the SMTP transport satisfies the seam.
var _ Sender = (*smtp.Client)(nil)

// WithSender supplies the SMTP transport the send handler drives. A server
// built without it answers the send route with a "sending is unavailable"
// status instead of failing.
func WithSender(sender Sender) Option {
	return func(s *Server) { s.sender = sender }
}

// WithSentFiler supplies the sent-copy filer the send handler drives after a
// successful SMTP transaction. A server built without it still sends mail but
// files no \Sent copy and clears no draft.
func WithSentFiler(f SentFiler) Option {
	return func(s *Server) { s.sent = f }
}

// handleComposeSend validates the submitted message, builds the SMTP envelope
// and message bytes, and submits them through the Sender. On any failure the
// status fragment carries an actionable error while the form content the user
// typed is retained: an htmx request swaps only the status region, a plain form
// post gets the fields back.
func (s *Server) handleComposeSend(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	// Cap the whole request before parsing so an oversized upload cannot
	// exhaust memory. The base64-aware transport budget is the hard ceiling.
	r.Body = http.MaxBytesReader(w, r.Body, s.composeRequestLimit())
	if err := r.ParseMultipartForm(s.messageSizeLimit()); err != nil {
		s.renderCompose(w, r, "compose-status", composePage{Error: composeRequestError(err, s.messageSizeLimit())})
		return
	}

	if !validCSRF(r, user.CSRFToken) {
		s.renderComposeStatus(w, r, http.StatusForbidden, "compose-status", composePage{Error: sessionExpiredError})
		return
	}
	if s.sender == nil {
		s.logger.ErrorContext(r.Context(), "compose: sender is not configured",
			"request_id", RequestID(r.Context()))
		s.renderCompose(w, r, "compose-status", composePage{Error: "Sending is unavailable."})
		return
	}

	// A send already in flight for this account owns the SMTP transaction, so a
	// second request (a double-click or a retry racing the first) must not
	// transmit the same message again. The gate is released when the handler
	// returns, so a later send still goes through.
	if !s.sendGate.begin(user.Username) {
		s.renderCompose(w, r, "compose-status", composePage{Status: "A send is already in progress."})
		return
	}
	defer s.sendGate.end(user.Username)

	identities, err := s.userIdentities(r.Context(), user)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "compose: load identities",
			"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
		s.renderCompose(w, r, "compose-status", composePage{
			Error: "Could not load your sending identities. Please try again.",
		})
		return
	}

	msg, page := s.buildMessage(user, identities, r)
	if page.Error != "" {
		s.renderCompose(w, r, "compose-status", page)
		return
	}

	out, err := outgoingMessage(user, msg)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "compose: build outgoing message",
			"request_id", RequestID(r.Context()), "error", err)
		page.Error = "Could not prepare the message."
		s.renderCompose(w, r, "compose-status", page)
		return
	}

	// The message.send hook runs once the envelope and message bytes are built
	// and before the SMTP transaction. It may adjust the envelope (for example
	// add an archival recipient) or Abort to cancel the send.
	sendArgs := messageSendArgs{
		From:       out.From,
		Recipients: out.Recipients,
		Subject:    msg.Subject,
		Size:       len(out.Data),
	}
	if hookOut := plugins.Dispatch(s.hooks, r.Context(), plugins.HookMessageSend, &sendArgs); hookOut.Abort {
		page.Error = "Sending was blocked."
		s.renderCompose(w, r, "compose-status", page)
		return
	}
	out.From = sendArgs.From
	out.Recipients = normalizeRecipients(sendArgs.Recipients)
	if len(out.Recipients) == 0 {
		// The hook removed every recipient; nothing is left to send.
		page.Error = "Could not prepare the message."
		s.renderCompose(w, r, "compose-status", page)
		return
	}

	// The error may echo the mail server's status text, which never carries the
	// password; the password itself is not logged.
	if err := s.sender.Send(r.Context(), user.Username, user.Password, out); err != nil {
		s.logger.ErrorContext(r.Context(), "compose: send",
			"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
		page.Error = sendErrorMessage(err, s.messageSizeLimit())
		s.renderCompose(w, r, "compose-status", page)
		return
	}

	// The message is sent. The editable form must not survive it: a stale Send
	// button would transmit the same message a second time. The completion view
	// replaces the pane the form was rendered into and offers the next actions.
	if s.sent != nil {
		if err := s.sent.FileSent(r.Context(), user.Username, user.Password, out.Data); err != nil {
			s.logger.ErrorContext(r.Context(), "compose: file sent copy",
				"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
			page.Warning = "The message was sent, but it could not be filed in Sent."
		}
	}
	s.renderComposeSent(w, r, page)
}

// renderComposeSent renders the sent completion view. An htmx request sent the
// form with a status target, so the completion retargets the compose section the
// form lives in and swaps that section out; a plain form post gets the completion
// as the page. Either way the editable form is gone, so nothing can resend it.
//
// The retarget names the section rather than the mail pane the section is usually
// swapped into: the compose view is also served as a whole page (a direct
// navigation or a reload), which has no #mail-pane, and htmx silently drops a
// response whose retarget selector matches nothing — leaving the form, and its
// Send button, standing over a 200. The section is present in every shape the
// form can be posted from, because the posted form lives inside it.
func (s *Server) renderComposeSent(w http.ResponseWriter, r *http.Request, page composePage) {
	if web.IsHTMX(r) {
		w.Header().Set("HX-Retarget", "#compose")
		w.Header().Set("HX-Reswap", "outerHTML")
	}
	s.renderCompose(w, r, "compose-sent", page)
}

// sendGate suppresses a duplicate send for one account while the first is still
// in flight. A per-user entry mirrors PoolDraftSaver's per-user locks, so the
// same serialization reasoning applies without a second connection holder.
// Entries are removed when the send finishes, unlike the draft locks, because
// only in-flight state matters here.
type sendGate struct {
	mu   sync.Mutex
	busy map[string]bool
}

// begin claims username's send slot, reporting false when a send for that
// account is already in flight. The caller must not transmit on false.
func (g *sendGate) begin(username string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.busy == nil {
		g.busy = make(map[string]bool)
	}
	if g.busy[username] {
		return false
	}
	g.busy[username] = true
	return true
}

// end releases username's send slot.
func (g *sendGate) end(username string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.busy, username)
}

// messageSendArgs is the typed argument for the message.send hook: the outgoing
// envelope after composition. A hook may rewrite From or Recipients, or Abort
// to cancel the send. Subject and Size are read-only context.
type messageSendArgs struct {
	From       string
	Recipients []string
	Subject    string
	Size       int
}

// normalizeRecipients trims blanks and deduplicates bare addresses
// case-insensitively, the same rules envelopeRecipients applies to composed
// mail. The message.send hook may rewrite the recipient list, so it is re-run
// after the hook: a hook cannot slip a blank or duplicate RCPT TO past the
// validation the built-in envelope already performed.
func normalizeRecipients(addrs []string) []string {
	seen := make(map[string]bool, len(addrs))
	out := make([]string, 0, len(addrs))
	for _, raw := range addrs {
		addr := strings.TrimSpace(raw)
		if addr == "" {
			continue
		}
		key := strings.ToLower(addr)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, addr)
	}
	return out
}

// outgoingMessage converts the compose model into one SMTP transaction. The
// envelope recipients are To + Cc + Bcc, deduplicated; the transmitted message
// drops the Bcc header and the draft bookkeeping marker and carries a
// Message-ID, so the Bcc recipients stay invisible to everyone who receives it.
func outgoingMessage(user *AuthUser, msg *compose.Message) (*smtp.Message, error) {
	from := user.Username
	if len(msg.From) > 0 && msg.From[0] != nil && msg.From[0].Address != "" {
		from = msg.From[0].Address
	}
	recipients := envelopeRecipients(msg.To, msg.Cc, msg.Bcc)
	if len(recipients) == 0 {
		return nil, errors.New("no recipients")
	}

	sent := *msg
	sent.Bcc = nil
	sent.Headers = outgoingHeaders(msg.Headers, from)

	var buf bytes.Buffer
	if err := compose.Write(&buf, &sent); err != nil {
		return nil, err
	}
	return &smtp.Message{From: from, Recipients: recipients, Data: buf.Bytes()}, nil
}

// outgoingHeaders copies the caller's extra fields without the draft marker and
// appends a Message-ID unless one is already present.
func outgoingHeaders(headers []compose.HeaderField, from string) []compose.HeaderField {
	out := make([]compose.HeaderField, 0, len(headers)+1)
	hasMessageID := false
	for _, f := range headers {
		if strings.EqualFold(f.Key, imap.DraftMarkerHeader) {
			continue
		}
		if strings.EqualFold(f.Key, "Message-ID") {
			hasMessageID = true
		}
		out = append(out, f)
	}
	if !hasMessageID {
		out = append(out, compose.HeaderField{Key: "Message-ID", Value: newMessageID(from)})
	}
	return out
}

// envelopeRecipients collects the RCPT TO addresses from To, Cc, and Bcc,
// dropping blanks and duplicates by bare address, case-insensitively.
func envelopeRecipients(groups ...[]*mail.Address) []string {
	seen := make(map[string]bool)
	var out []string
	for _, group := range groups {
		for _, a := range group {
			if a == nil {
				continue
			}
			addr := strings.TrimSpace(a.Address)
			if addr == "" {
				continue
			}
			key := strings.ToLower(addr)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, addr)
		}
	}
	return out
}

// newMessageID returns a unique RFC 5322 Message-ID in the sender's domain. A
// failure from crypto/rand (which does not happen on supported platforms) falls
// back to a timestamp so a send still carries an identifier.
func newMessageID(from string) string {
	domain := "localhost"
	if _, d, ok := strings.Cut(from, "@"); ok && d != "" {
		domain = d
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("<%d@%s>", time.Now().UnixNano(), domain)
	}
	return "<" + hex.EncodeToString(b[:]) + "@" + domain + ">"
}

// sendErrorMessage maps a send failure to a user-facing sentence. The message
// never contains the password.
func sendErrorMessage(err error, maxSize int64) string {
	switch {
	case errors.Is(err, smtp.ErrAuth):
		return "The mail server rejected the saved password. Sign out and sign in again, then retry."
	case errors.Is(err, smtp.ErrTooManyRecipients):
		if over, ok := errors.AsType[*smtp.TooManyRecipientsError](err); ok {
			return fmt.Sprintf("Too many recipients (limit %d). Remove some and try again.", over.Limit)
		}
		return "Too many recipients. Remove some and try again."
	case errors.Is(err, smtp.ErrTooLarge):
		return fmt.Sprintf("The message is too large (limit %d MB).", maxSize>>20)
	}
	if rerr, ok := errors.AsType[*smtp.RecipientError](err); ok {
		if msg := strings.TrimSpace(rerr.Message); msg != "" {
			return fmt.Sprintf("The recipient %s was rejected: %s", rerr.Recipient, msg)
		}
		return fmt.Sprintf("The recipient %s was rejected. Check the address and try again.", rerr.Recipient)
	}
	return "Sending failed. Your message was kept — please try again."
}
