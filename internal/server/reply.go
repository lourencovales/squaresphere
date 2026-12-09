package server

import (
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"

	"git.assilvestrar.club/lourenco/squaresphere/internal/compose"
	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
)

// composeAction is the prefill a compose-open route applies to an opened
// message.
type composeAction int

const (
	composeReply composeAction = iota
	composeReplyAll
	composeForward
)

// handleComposeReply renders the compose form prefilled as a reply.
func (s *Server) handleComposeReply(w http.ResponseWriter, r *http.Request) {
	s.handleComposePrefill(w, r, composeReply)
}

// handleComposeReplyAll renders the compose form prefilled as a reply-all.
func (s *Server) handleComposeReplyAll(w http.ResponseWriter, r *http.Request) {
	s.handleComposePrefill(w, r, composeReplyAll)
}

// handleComposeForward renders the compose form prefilled as a forward.
func (s *Server) handleComposeForward(w http.ResponseWriter, r *http.Request) {
	s.handleComposePrefill(w, r, composeForward)
}

// handleComposePrefill opens the message named by ?folder=&uid= and renders the
// compose form prefilled for the action. A missing source or message renders
// the form with an error instead, so the user is never sent to a blank page.
func (s *Server) handleComposePrefill(w http.ResponseWriter, r *http.Request, action composeAction) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	page, identities := s.composeBase(r.Context(), user)
	folder := strings.TrimSpace(r.URL.Query().Get("folder"))
	if folder == "" {
		folder = defaultFolder
	}
	uid, _ := strconv.ParseUint(strings.TrimSpace(r.URL.Query().Get("uid")), 10, 32)

	if s.opener == nil || uid == 0 {
		page.Error = "That message could not be opened for a reply."
		s.renderCompose(w, r, http.StatusOK, page)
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
		s.logger.ErrorContext(r.Context(), "compose prefill: open message",
			"request_id", RequestID(r.Context()), "user", user.Username,
			"folder", folder, "uid", uid, "error", err)
		page.Error = "That message could not be opened for a reply."
		s.renderCompose(w, r, http.StatusOK, page)
		return
	}
	// The identity a reply or reply-all is sent as is the address the original
	// arrived on; a forward starts a fresh message and uses the account.
	from := accountIdentity(user.Username)
	if action != composeForward {
		from = receivedIdentity(user.Username, identities,
			receivedAddresses(toMailAddresses(opened.Message.Header.To), toMailAddresses(opened.Message.Header.Cc)))
	}
	page.From = from.Address
	page.Identities = identityOptions(user.Username, identities, from.Address)
	applyComposePrefill(&page, from.Address, opened.Message, action)
	s.renderCompose(w, r, http.StatusOK, page)
}

// applyComposePrefill fills the form's fields from the built reply or forward.
// The HTML body is preferred when the original carried one, matching the format
// the user is editing; the plain rendering then remains the send path's
// alternative.
func applyComposePrefill(page *composePage, self string, m *mailparse.Message, action composeAction) {
	target := replyTarget(m)
	var msg *compose.Message
	if action == composeForward {
		msg = compose.Forward(target)
	} else {
		msg = compose.Reply(self, target, action == composeReplyAll)
	}
	page.To = addressLines(msg.To)
	page.Cc = addressLines(msg.Cc)
	page.Subject = msg.Subject
	page.InReplyTo = composeHeaderValue(msg, "In-Reply-To")
	page.References = composeHeaderValue(msg, "References")
	if msg.HTML != "" {
		page.Body, page.HTML = msg.HTML, true
	} else {
		page.Body, page.HTML = msg.Text, false
	}
}

// replyTarget converts the parsed model into the builder's input, carrying the
// Reply-To and the prior References chain mailparse has decoded so the builder
// honours them.
func replyTarget(m *mailparse.Message) compose.ReplyTarget {
	return compose.ReplyTarget{
		From:       toMailAddresses(m.Header.From),
		ReplyTo:    toMailAddresses(m.Header.ReplyTo),
		To:         toMailAddresses(m.Header.To),
		Cc:         toMailAddresses(m.Header.Cc),
		Subject:    m.Header.Subject,
		Date:       m.Header.Date,
		MessageID:  m.Header.MessageID,
		References: m.Header.References,
		Text:       m.Plain,
		HTML:       m.HTML,
	}
}

// toMailAddresses converts decoded model addresses back to net/mail addresses,
// dropping entries with no usable address.
func toMailAddresses(addrs []mailparse.Address) []*mail.Address {
	out := make([]*mail.Address, 0, len(addrs))
	for _, a := range addrs {
		addr := a.Mailbox
		if a.Host != "" {
			if addr != "" {
				addr += "@" + a.Host
			} else {
				addr = a.Host
			}
		}
		if addr == "" {
			continue
		}
		out = append(out, &mail.Address{Name: a.Name, Address: addr})
	}
	return out
}

// addressLines renders an address list as the comma-separated form the compose
// fields hold.
func addressLines(addrs []*mail.Address) string {
	if len(addrs) == 0 {
		return ""
	}
	parts := make([]string, 0, len(addrs))
	for _, a := range addrs {
		if a != nil {
			parts = append(parts, a.String())
		}
	}
	return strings.Join(parts, ", ")
}

// composeHeaderValue returns the value of the extra header field with key, or
// an empty string when it is absent.
func composeHeaderValue(msg *compose.Message, key string) string {
	for _, f := range msg.Headers {
		if f.Key == key {
			return f.Value
		}
	}
	return ""
}

// composePrefillURL builds the compose-open URL for one action, folder and UID.
func composePrefillURL(action, folder string, uid uint32) string {
	return "/compose/" + action +
		"?folder=" + url.QueryEscape(folder) +
		"&uid=" + strconv.FormatUint(uint64(uid), 10)
}
