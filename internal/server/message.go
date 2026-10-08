package server

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jaytaylor/html2text"

	"git.assilvestrar.club/lourenco/webmail/internal/mailparse"
)

// MessageOpenQuery identifies one message to open for one account. Password is
// held in memory only and must never be logged.
type MessageOpenQuery struct {
	UserID   int64
	Username string
	Password string
	Mailbox  string
	UID      uint32
}

// OpenedMessage is the handler-facing result of opening one message: the UID,
// the flag bitmask the fetch reported, and the parsed model the view renders.
type OpenedMessage struct {
	UID     uint32
	Flags   int32
	Message *mailparse.Message
}

// MessageSource is the narrow seam the message-view handler opens one message
// through. It hides the IMAP fetch, the streaming parse, and the connection
// registry, so the handler is unit-testable with a fake.
type MessageSource interface {
	// OpenMessage fetches and parses q's message. The returned model may carry
	// per-part parse errors and a truncation flag; those are not errors.
	OpenMessage(ctx context.Context, q MessageOpenQuery) (*OpenedMessage, error)
}

// WithMessageSource supplies the message opener. A server built without it
// reports that opening messages is unavailable.
func WithMessageSource(src MessageSource) Option {
	return func(s *Server) { s.opener = src }
}

// MessageView is the render model for one opened message.
type MessageView struct {
	Folder string
	Page   int
	UID    uint32

	Subject string
	From    string
	To      string
	Cc      string
	Date    string
	Body    string

	// Truncated reports that at least one fetched body hit the size cap.
	Truncated bool
	// ParseErrors lists the non-fatal MIME failures the parse collected.
	ParseErrors []string

	// Error is set when the message could not be loaded at all.
	Error string

	HasPrev bool
	HasNext bool
	PrevURL string
	NextURL string
	BackURL string

	// ReplyURL, ReplyAllURL and ForwardURL open the compose form prefilled
	// from this message.
	ReplyURL    string
	ReplyAllURL string
	ForwardURL  string
}

// MessageURL is the link from a list row to the message view for uid, carrying
// the folder and page so prev/next stay within the page the user came from.
func (p MessagePage) MessageURL(uid uint32) string {
	return messageURL(p.Folder, p.Page, uid)
}

// messageURL builds the message-view URL for one folder, page and UID.
func messageURL(folder string, page int, uid uint32) string {
	return "/mail/message?folder=" + url.QueryEscape(folder) +
		"&page=" + strconv.Itoa(page) +
		"&uid=" + strconv.FormatUint(uint64(uid), 10)
}

// listURL is the link back to the message list fragment for one folder page.
func listURL(folder string, page int) string {
	return "/mail/messages?folder=" + url.QueryEscape(folder) + "&page=" + strconv.Itoa(page)
}

// handleMailMessage renders one opened message: the decoded headers, the plain
// body (or a plaintext fallback when only HTML is present), any truncation or
// per-part parse notices, and prev/next links to the neighbours on the current
// folder page.
func (s *Server) handleMailMessage(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	folder := strings.TrimSpace(r.URL.Query().Get("folder"))
	if folder == "" {
		folder = defaultFolder
	}
	// ParseUint bounds the value to uint32, so a huge or negative ?uid= is
	// treated as absent rather than wrapping.
	uid, _ := strconv.ParseUint(strings.TrimSpace(r.URL.Query().Get("uid")), 10, 32)
	view := s.messageView(r.Context(), user, folder, pageNumber(r), uint32(uid))
	if err := s.render.Render(w, r, "message", view); err != nil {
		s.logger.ErrorContext(r.Context(), "render message view",
			"request_id", RequestID(r.Context()), "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
	}
}

// messageView builds the view model for one message. The message is opened
// through the MessageSource seam; the neighbours come from the same cached list
// page the user came from, so no extra IMAP work is done just for navigation.
func (s *Server) messageView(ctx context.Context, user *AuthUser, folder string, page int, uid uint32) MessageView {
	view := MessageView{Folder: folder, Page: page, UID: uid, BackURL: listURL(folder, page)}
	if uid != 0 {
		view.ReplyURL = composePrefillURL("reply", folder, uid)
		view.ReplyAllURL = composePrefillURL("reply-all", folder, uid)
		view.ForwardURL = composePrefillURL("forward", folder, uid)
	}
	if uid == 0 {
		view.Error = "That message could not be found."
		return view
	}
	if s.messages != nil {
		pageData := s.messagePage(ctx, user, folder, page)
		view.HasPrev, view.HasNext, view.PrevURL, view.NextURL = neighborLinks(pageData.Messages, folder, page, uid)
	}
	if s.opener == nil {
		s.logger.ErrorContext(ctx, "message view: no message source is configured",
			"request_id", RequestID(ctx))
		view.Error = "Opening messages is unavailable."
		return view
	}
	opened, err := s.opener.OpenMessage(ctx, MessageOpenQuery{
		UserID:   user.ID,
		Username: user.Username,
		Password: user.Password,
		Mailbox:  folder,
		UID:      uid,
	})
	if err != nil {
		s.logger.ErrorContext(ctx, "message view: open message",
			"request_id", RequestID(ctx), "user", user.Username, "folder", folder, "uid", uid, "error", err)
		view.Error = "This message could not be loaded."
		return view
	}
	if opened == nil || opened.Message == nil {
		view.Error = "This message could not be loaded."
		return view
	}
	applyMessage(&view, opened.Message)
	return view
}

// neighborLinks finds uid in rows (ordered newest first) and returns the links
// to its neighbours on the same page. The first row has no previous and the
// last has no next, so the nav controls disappear at the page edges.
func neighborLinks(rows []MailMessage, folder string, page int, uid uint32) (hasPrev, hasNext bool, prevURL, nextURL string) {
	for i, m := range rows {
		if m.UID != uid {
			continue
		}
		if i > 0 {
			hasPrev, prevURL = true, messageURL(folder, page, rows[i-1].UID)
		}
		if i+1 < len(rows) {
			hasNext, nextURL = true, messageURL(folder, page, rows[i+1].UID)
		}
		return
	}
	return
}

// applyMessage copies the parsed model into the view, surfacing truncation and
// per-part parse errors instead of swallowing them.
func applyMessage(view *MessageView, m *mailparse.Message) {
	view.Subject = m.Header.Subject
	view.From = addressList(m.Header.From)
	view.To = addressList(m.Header.To)
	view.Cc = addressList(m.Header.Cc)
	view.Date = dateLabel(m.Header.Date)
	view.Body = messageBody(m)
	view.Truncated = m.Truncated
	for _, e := range m.Errors {
		view.ParseErrors = append(view.ParseErrors, e.Error())
	}
}

// messageBody selects the body to show: the decoded plain part when present,
// otherwise a plaintext rendering of the raw HTML part. ADR-0008 makes plain
// the preference whenever a message carries both.
func messageBody(m *mailparse.Message) string {
	if m.Plain != "" {
		return m.Plain
	}
	if m.HTML == "" {
		return ""
	}
	text, err := html2text.FromString(m.HTML)
	if err != nil {
		// html2text only fails on a malformed document; the escaped raw HTML is
		// still safer to show than dropping the body.
		return m.HTML
	}
	return text
}

// dateLabel renders the decoded message date, or an empty string when the
// header carried no usable date.
func dateLabel(d time.Time) string {
	if d.IsZero() {
		return ""
	}
	return d.Format("2006-01-02 15:04")
}

// addressList renders decoded addresses as "Name <mailbox@host>" joined by
// commas.
func addressList(addrs []mailparse.Address) string {
	if len(addrs) == 0 {
		return ""
	}
	parts := make([]string, len(addrs))
	for i, a := range addrs {
		parts[i] = addressLine(a)
	}
	return strings.Join(parts, ", ")
}

// addressLine renders one decoded address, dropping the angle brackets when
// there is no display name.
func addressLine(a mailparse.Address) string {
	addr := a.Mailbox
	if a.Host != "" {
		if addr != "" {
			addr += "@" + a.Host
		} else {
			addr = a.Host
		}
	}
	switch {
	case a.Name != "" && addr != "":
		return a.Name + " <" + addr + ">"
	case a.Name != "":
		return a.Name
	default:
		return addr
	}
}
