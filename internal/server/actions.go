package server

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// MessageActions performs the irreversible and flag mutations on one message
// that the message view offers: expunge-with-confirm delete and the \Flagged
// star toggle. It is a seam: handler tests substitute a fake, and the cache
// layer's CachedMessageStore implements it through the internal/imap Deleter
// and Flagger.
type MessageActions interface {
	// DeleteMessage marks the message \Deleted and expunges it, dropping its
	// envelope-cache row.
	DeleteMessage(ctx context.Context, q MessageOpenQuery) error
	// SetFlagged sets or clears \Flagged on the message, updating the cached
	// flag bit so the list reflects the change.
	SetFlagged(ctx context.Context, q MessageOpenQuery, flagged bool) error
}

// WithMessageActions supplies the delete/star mutations stored on Server.actions.
// A server built without it renders no delete or star control, so the message
// view does not advertise an action it cannot perform.
func WithMessageActions(a MessageActions) Option {
	return func(s *Server) { s.actions = a }
}

// actionQuery builds the mutation query from the authenticated user and the
// folder/uid carried on the request.
func actionQuery(user *AuthUser, folder string, uid uint32) MessageOpenQuery {
	return MessageOpenQuery{
		UserID:   user.ID,
		Username: user.Username,
		Password: user.Password,
		Mailbox:  folder,
		UID:      uid,
	}
}

// actionTarget reads the folder and uid from the query string, defaulting the
// folder to INBOX as the other message routes do. uid is bounded to uint32, so
// a huge or negative value is treated as absent.
func actionTarget(r *http.Request) (folder string, uid uint32) {
	folder = strings.TrimSpace(r.URL.Query().Get("folder"))
	if folder == "" {
		folder = defaultFolder
	}
	u, _ := strconv.ParseUint(strings.TrimSpace(r.URL.Query().Get("uid")), 10, 32)
	return folder, uint32(u)
}

// messageActionURL builds the POST endpoint for one action on one message. The
// folder, page and uid travel in the query string so the handler can re-render
// the list or the message view at the right position; the CSRF token travels in
// the form body.
func messageActionURL(action, folder string, page int, uid uint32) string {
	return "/mail/message/" + action + "?folder=" + url.QueryEscape(folder) +
		"&page=" + strconv.Itoa(page) +
		"&uid=" + strconv.FormatUint(uint64(uid), 10)
}

// handleMailDelete expunges the message named by folder/uid and re-renders the
// folder's list so the row disappears. Auth is enforced by the route; the CSRF
// token is checked before any IMAP work, matching the other message POSTs. The
// confirmation dialog is rendered on the control (hx-confirm), so a request
// only reaches here after the user has confirmed.
func (s *Server) handleMailDelete(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if !validCSRF(r, user.CSRFToken) {
		s.renderError(w, r, http.StatusForbidden, sessionExpiredError)
		return
	}
	folder, uid := actionTarget(r)
	page := pageNumber(r)
	if s.actions == nil || uid == 0 {
		s.renderListError(w, r, user, folder, page, "This message could not be deleted.")
		return
	}
	if err := s.actions.DeleteMessage(r.Context(), actionQuery(user, folder, uid)); err != nil {
		s.logger.ErrorContext(r.Context(), "delete message",
			"request_id", RequestID(r.Context()), "user", user.Username, "folder", folder, "uid", uid, "error", err)
		s.renderListError(w, r, user, folder, page, "This message could not be deleted.")
		return
	}
	s.renderList(w, r, user, folder, page)
}

// handleMailFlag sets or clears \Flagged on the message named by folder/uid and
// re-renders the message view so the star reflects the new state. The desired
// state arrives in the form's "flagged" field (the control posts the opposite
// of what it currently shows), making the operation deterministic rather than a
// read-modify-write race. CSRF is checked before any IMAP work.
func (s *Server) handleMailFlag(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if !validCSRF(r, user.CSRFToken) {
		s.renderError(w, r, http.StatusForbidden, sessionExpiredError)
		return
	}
	folder, uid := actionTarget(r)
	flagged := r.PostFormValue("flagged") == "1"
	if s.actions != nil && uid != 0 {
		if err := s.actions.SetFlagged(r.Context(), actionQuery(user, folder, uid), flagged); err != nil {
			s.logger.ErrorContext(r.Context(), "flag message",
				"request_id", RequestID(r.Context()), "user", user.Username, "folder", folder, "uid", uid, "error", err)
			view := s.messageView(r.Context(), user, folder, pageNumber(r), uid, s.requestOrigin(r))
			view.Error = "This message could not be updated."
			s.renderMessage(w, r, view)
			return
		}
	}
	s.renderMessage(w, r, s.messageView(r.Context(), user, folder, pageNumber(r), uid, s.requestOrigin(r)))
}

// renderList renders the message-list fragment for folder/page, the htmx target
// the delete control swaps into #mail-pane.
func (s *Server) renderList(w http.ResponseWriter, r *http.Request, user *AuthUser, folder string, page int) {
	if err := s.render.Render(w, r, "message-list", s.messagePage(r.Context(), user, folder, page)); err != nil {
		s.logger.ErrorContext(r.Context(), "render message list",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}

// renderListError renders the list fragment carrying an error notice, so a
// failed delete reports the failure in the pane the control targets.
func (s *Server) renderListError(w http.ResponseWriter, r *http.Request, user *AuthUser, folder string, page int, msg string) {
	list := s.messagePage(r.Context(), user, folder, page)
	list.Error = msg
	if err := s.render.Render(w, r, "message-list", list); err != nil {
		s.logger.ErrorContext(r.Context(), "render message list",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}

// renderMessage renders the message-view fragment, the htmx target the star
// control swaps into #mail-pane.
func (s *Server) renderMessage(w http.ResponseWriter, r *http.Request, view MessageView) {
	s.renderMessageStatus(w, r, http.StatusOK, view)
}

// renderMessageStatus renders the message-view fragment with an explicit status,
// so a rejected action (for example a refused image load) swaps the message view
// carrying its own error rather than replacing the pane with plain text.
func (s *Server) renderMessageStatus(w http.ResponseWriter, r *http.Request, status int, view MessageView) {
	if err := s.render.RenderStatus(w, r, status, "message", view); err != nil {
		s.logger.ErrorContext(r.Context(), "render message view",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}
