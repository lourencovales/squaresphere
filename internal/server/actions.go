package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"git.assilvestrar.club/lourenco/squaresphere/internal/mailbox"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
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

// messageActionQuery is the query string that places one message action: the
// folder, page and uid travel there so the handler can re-render the list or the
// message view at the right position.
func messageActionQuery(folder string, page int, uid uint32, back string) string {
	q := "?folder=" + url.QueryEscape(folder) +
		"&page=" + strconv.Itoa(page) +
		"&uid=" + strconv.FormatUint(uint64(uid), 10)
	if back != "" {
		q += "&back=" + url.QueryEscape(back)
	}
	return q
}

// messageActionURL builds the POST endpoint for one action on one message. The
// CSRF token travels in the form body.
func messageActionURL(action, folder string, page int, uid uint32, back string) string {
	return "/mail/message/" + action + messageActionQuery(folder, page, uid, back)
}

// messageDeleteConfirmURL is the GET endpoint that renders the delete
// confirmation for one message at the same position.
func messageDeleteConfirmURL(folder string, page int, uid uint32, back string) string {
	return "/mail/message/delete/confirm" + messageActionQuery(folder, page, uid, back)
}

// MessageDeleteConfirmView is the render model for the message delete
// confirmation fragment: what would be deleted, the POST that deletes it, and
// the link back to the message.
type MessageDeleteConfirmView struct {
	Subject   string
	From      string
	DeleteURL string
	CancelURL string
	CSRFToken string
}

// handleMailDeleteConfirm renders the mailbox page with the delete confirmation
// for one message in #mail-pane, so Delete asks before it expunges. Every entry
// path — a click, a typed URL, a reload, a history restore — is answered with the
// one mailbox document, and the swap site's hx-select picks the pane out of it
// (v2.0 ticket 02). The POST handler it submits to is unchanged, and the subject
// and sender are loaded through the same opener the message view uses so the
// confirmation can name the message.
func (s *Server) handleMailDeleteConfirm(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	folder, uid := actionTarget(r)
	page := pageNumber(r)
	back := backParam(r)
	view := MessageDeleteConfirmView{
		DeleteURL: messageActionURL("delete", folder, page, uid, back),
		CancelURL: messageURL(folder, page, uid, back),
		CSRFToken: user.CSRFToken,
	}
	if s.opener != nil && uid != 0 {
		opened, err := s.opener.OpenMessage(r.Context(), actionQuery(user, folder, uid))
		if err != nil {
			s.logger.ErrorContext(r.Context(), "delete confirmation: open message",
				"request_id", RequestID(r.Context()), "user", user.Username, "folder", folder, "uid", uid, "error", err)
		} else if opened != nil && opened.Message != nil {
			view.Subject = opened.Message.Header.Subject
			view.From = addressList(opened.Message.Header.From)
		}
	}
	shell := s.mailShell(r.Context(), user, folder)
	fragment, err := s.render.Fragment("message-delete-confirm", view)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "render message delete confirmation",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
		return
	}
	shell.Pane = fragment
	shell.PaneLabel = "Delete message"
	if err := s.render.RenderPage(w, r, "mail", shell); err != nil {
		s.logger.ErrorContext(r.Context(), "render message delete confirmation page",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}

// handleMailDelete deletes the message named by folder/uid and re-renders the
// folder's list so the row disappears. Auth is enforced by the route; the CSRF
// token is checked before any IMAP work, matching the other message POSTs.
// What delete means is resolved here (ADR-0017's Trash semantics): outside
// Trash and Junk the message moves to the account's \Trash mailbox — applied
// directly, announced by the undo toast the attention moves use, with the
// response naming the list page it re-renders so the address bar follows —
// while a delete from Trash or Junk, or on a server without a \Trash mailbox
// or MOVE, expunges as it always has. The confirmation is a separate
// server-rendered view (GET .../delete/confirm) linked by the expunge path's
// control, so a request normally reaches here only after the user has
// confirmed; the POST stays idempotent-safe for a replayed form.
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
	// The delete asks the same two questions the re-render asks — the folder
	// tree for the \Trash resolution and the MOVE probe — so one request memo
	// covers the invocation, as the mail page render does.
	ctx := withRequestMemo(r.Context(), newRequestMemo(user))
	if dest := s.deleteDestination(ctx, user, folder); dest != "" {
		q := BulkQuery{UserID: user.ID, Username: user.Username, Password: user.Password, Mailbox: folder, Page: page, UIDs: []uint32{uid}}
		result, err := s.bulk.MoveMany(ctx, q, dest)
		switch {
		case errors.Is(err, mailbox.ErrMoveUnsupported):
			// The render-time probe said MOVE was available and the server
			// disagreed. Refuse rather than expunge what the control described
			// as a move: the confirm-and-expunge path is still available.
			s.logger.ErrorContext(r.Context(), "delete message: move to Trash unsupported",
				"request_id", RequestID(r.Context()), "user", user.Username, "folder", folder, "uid", uid, "error", err)
			s.renderListError(w, r, user, folder, page, "This message could not be moved to Trash.")
		case err != nil && len(result.Moved) == 0:
			s.logger.ErrorContext(r.Context(), "delete message: move to Trash",
				"request_id", RequestID(r.Context()), "user", user.Username, "folder", folder, "uid", uid, "error", err)
			s.renderListError(w, r, user, folder, page, "This message could not be deleted.")
		default:
			if err != nil {
				s.logger.ErrorContext(r.Context(), "delete message: move to Trash, destination not invalidated",
					"request_id", RequestID(r.Context()), "user", user.Username, "folder", folder, "uid", uid, "error", err)
			}
			// The response re-renders the folder's list, a page the address bar
			// does not name: the message view the delete was posted from is what
			// the bar shows. Name the list page, the response-header half of the
			// history rule.
			w.Header().Set("HX-Push-Url", "/mail?folder="+url.QueryEscape(folder)+"&page="+strconv.Itoa(page))
			toast, status := s.movedOutcome(user, q, dest, result)
			list := s.messagePage(ctx, user, folder, page, listFilter{})
			list.Status = status
			if err := s.render.Render(w, r, "message-list-toast", listWithToast{MessagePage: list, Toast: toast}); err != nil {
				s.logger.ErrorContext(r.Context(), "render message list",
					"request_id", RequestID(r.Context()), "error", err)
				s.renderError(w, r, http.StatusInternalServerError, "")
			}
		}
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
			view := s.messageView(r.Context(), user, folder, pageNumber(r), uid, backParam(r), darkParam(r), s.requestOrigin(r))
			view.Error = "This message could not be updated."
			s.renderMessage(w, r, view)
			return
		}
	}
	s.renderMessage(w, r, s.messageView(r.Context(), user, folder, pageNumber(r), uid, backParam(r), darkParam(r), s.requestOrigin(r)))
}

// renderList renders the message-list fragment for folder/page, the htmx target
// the delete control swaps into #mail-pane.
func (s *Server) renderList(w http.ResponseWriter, r *http.Request, user *AuthUser, folder string, page int) {
	if err := s.render.Render(w, r, "message-list", s.messagePage(r.Context(), user, folder, page, listFilterFromQuery(r.URL.Query()))); err != nil {
		s.logger.ErrorContext(r.Context(), "render message list",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}

// renderListError renders the list fragment carrying an error notice, so a
// failed delete reports the failure in the pane the control targets.
func (s *Server) renderListError(w http.ResponseWriter, r *http.Request, user *AuthUser, folder string, page int, msg string) {
	list := s.messagePage(r.Context(), user, folder, page, listFilterFromQuery(r.URL.Query()))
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
	// A whole-page message is a mailbox page whose pane holds the message: a
	// browser traversal replaces the body with this response, so answering with
	// the bare article would strip the toolbar, the folder tree and the pane the
	// user was just using. The htmx path keeps the fragment unchanged.
	if !web.IsHTMX(r) {
		if shell, ok := s.messageShell(r, view); ok {
			if err := s.render.RenderStatus(w, r, status, "mail", shell); err != nil {
				s.logger.ErrorContext(r.Context(), "render message page",
					"request_id", RequestID(r.Context()), "error", err)
				s.renderError(w, r, http.StatusInternalServerError, "")
			}
			return
		}
	}
	if err := s.render.RenderStatus(w, r, status, "message", view); err != nil {
		s.logger.ErrorContext(r.Context(), "render message view",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}

// messageShell composes the mailbox page around an opened message: the shell the
// list uses, with the rendered message in #mail-pane. It declines when the
// request carries no authenticated user or the fragment cannot be rendered, and
// the caller then keeps the plain fragment path rather than failing the render.
func (s *Server) messageShell(r *http.Request, view MessageView) (mailPage, bool) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		return mailPage{}, false
	}
	fragment, err := s.render.Fragment("message", view)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "render message fragment",
			"request_id", RequestID(r.Context()), "error", err)
		return mailPage{}, false
	}
	shell := s.mailShell(r.Context(), user, view.Folder)
	shell.Pane = fragment
	shell.PaneLabel = "Message"
	return shell, true
}
