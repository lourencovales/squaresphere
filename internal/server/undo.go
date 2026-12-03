// This file implements the undo surface: the toast a reversible mail action
// announces itself with, the per-account stack of undoable commands behind it,
// and the endpoint the toast's button posts to.
//
// Undo is a toast action, not a dialog, and the toast carries a real form post
// rather than a script callback, so the undo works wherever a form does. The
// stack's parameters are Aerion's (50 entries, 30 seconds) and live in
// internal/undo; its entries are pruned on access rather than by a timer, so an
// expired undo costs nothing to hold and nothing to sweep.
//
// Only reversible actions are pushed. A move is reversible: it is one UID MOVE
// whose inverse is one UID MOVE the other way, addressed by the destination UIDs
// the server reported (COPYUID) or, when it reported none, by the messages'
// Message-IDs. Trash and spam are destinations of the same move control, so they
// are covered by the same entry. Delete is expunge-with-confirm and cannot be
// taken back once the expunge runs, so it stays exactly as it is: making delete
// undoable means deferring its expunge, which changes delete's contract and is
// not part of this surface.
package server

import (
	"context"
	"errors"
	"net/http"
	"strings"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
)

// undoURL is the endpoint the toast's button posts to. The entry's id is the
// path segment, and it is the whole identity of the undo: the form carries only
// where to re-render.
const undoURL = "/undo/"

// undoExpiredError is what an id the stack cannot claim renders. An id that
// timed out, one already used, one that never existed and one belonging to
// another account are one answer: the toast offered an undo that is no longer
// there, and naming which case it is would tell a stranger whether the id exists.
const undoExpiredError = "That action can no longer be undone."

// errUndoSessionGone reports that an undo ran without a live session behind it,
// so nothing could authenticate the inverse move.
var errUndoSessionGone = errors.New("undo: the session that offered the undo is gone")

// undoFailedError is what a claimed undo renders when its inverse move fails.
const undoFailedError = "These messages could not be moved back."

// UndoMover performs the inverse of one completed move. It is a seam: handler
// tests substitute a fake, and CachedMessageStore implements it through
// internal/imap's Mover.
type UndoMover interface {
	// MoveBack moves u's messages back into the folder they came from, resolving
	// them by destination UID when the server reported COPYUID and by Message-ID
	// otherwise.
	MoveBack(ctx context.Context, u UndoMove) error
}

// WithUndoMover supplies the mover the undo endpoint reverses through. A server
// built without it offers no toast: it does not advertise an undo it cannot
// perform, and every action stays one-way, as it was.
func WithUndoMover(m UndoMover) Option {
	return func(s *Server) { s.undoMove = m }
}

// UndoMove is one reversible move, as the undo endpoint replays it: the messages
// that a move put in Mailbox go back into Origin.
type UndoMove struct {
	UserID   int64
	Username string
	// Password authenticates the inverse move. It is filled in when the undo
	// runs, from the password the session's own request re-derived from the
	// vault; the stack never holds it, and it must never be logged.
	Password string
	// Mailbox is where the moved messages are now: the move's destination.
	Mailbox string
	// Origin is the folder they came from, and the one they go back to.
	Origin string
	// UIDs are the destination UIDs the server reported in COPYUID. Empty when
	// it reported none.
	UIDs []uint32
	// MessageIDs identify the messages when UIDs is empty: the identity the move
	// captured before the messages left the source.
	MessageIDs []string
}

// ToastView is the render model of the undo toast: what the action did, the form
// that takes it back, and the list to re-render afterwards.
//
// Folder, Page and the quick filter travel in the form so the undo's response
// re-renders the list the user acted from instead of an unfiltered page 1. They
// are the same fields the action bar posts, so the two forms read back through
// the same parsers.
type ToastView struct {
	Message     string
	UndoURL     string
	CSRFToken   string
	Folder      string
	Page        int
	Query       string
	Unread      bool
	Flagged     bool
	Attachments bool
}

// listWithToast is the render model of a response that re-renders the list and
// updates the toast region out of band. A nil Toast renders the region empty,
// which is how a completed undo dismisses the toast it came from.
type listWithToast struct {
	MessagePage
	Toast *ToastView
}

// pushUndoMove records the inverse of a completed move and returns the toast that
// offers it. It returns nil when the server cannot move messages back, or when
// the move recorded neither destination UIDs nor Message-IDs — in both cases
// nothing could be undone, so no toast is shown and the action stays one-way
// rather than promising an undo that cannot run.
func (s *Server) pushUndoMove(user *AuthUser, q BulkQuery, dest string, result imap.MoveResult) *ToastView {
	if s.undo == nil || s.undoMove == nil {
		return nil
	}
	if len(result.DestUIDs) == 0 && len(result.MessageIDs) == 0 {
		return nil
	}
	move := UndoMove{
		UserID:     user.ID,
		Username:   user.Username,
		Mailbox:    dest,
		Origin:     q.Mailbox,
		UIDs:       moveBackUIDs(result.DestUIDs),
		MessageIDs: result.MessageIDs,
	}
	entry := s.undo.Push(user.ID, movedStatus(len(result.Moved), dest), func(ctx context.Context) error {
		// The entry holds no credential (L1): the password is read from the
		// session that pressed the undo, which the auth middleware re-derived
		// from the vault for this request. An entry whose session is gone moves
		// nothing rather than acting on a stale password held for 30s.
		current, ok := UserFromContext(ctx)
		if !ok || current.ID != move.UserID || current.Password == "" {
			return errUndoSessionGone
		}
		move.Password = current.Password
		return s.undoMove.MoveBack(ctx, move)
	})
	return &ToastView{
		Message:     entry.Description,
		UndoURL:     undoURL + entry.ID,
		CSRFToken:   user.CSRFToken,
		Folder:      q.Mailbox,
		Page:        q.Page,
		Query:       q.Filter.Text,
		Unread:      q.Filter.Unread,
		Flagged:     q.Filter.Flagged,
		Attachments: q.Filter.Attachments,
	}
}

// movedOutcome is how a completed move announces itself: the toast that offers
// its undo, or — when this server cannot take the move back, or the move
// recorded nothing to find the messages by — the status line it always had. The
// two are exclusive so the sentence appears once, in the place that can act on
// it.
func (s *Server) movedOutcome(user *AuthUser, q BulkQuery, dest string, result imap.MoveResult) (*ToastView, string) {
	if toast := s.pushUndoMove(user, q, dest, result); toast != nil {
		return toast, ""
	}
	return nil, movedStatus(len(result.Moved), dest)
}

// moveBackUIDs is the destination UIDs in the plain numbers UndoMove carries.
func moveBackUIDs(uids []goimap.UID) []uint32 {
	if len(uids) == 0 {
		return nil
	}
	out := make([]uint32, len(uids))
	for i, uid := range uids {
		out[i] = uint32(uid)
	}
	return out
}

// handleMailUndo takes back one reversible action and re-renders the list it came
// from. Auth is enforced by the route; the CSRF token is checked before the
// stack is asked, and an id that cannot be claimed answers the standard error
// partial without running anything. The entry is claimed before its command runs,
// so a replayed form cannot undo the same action twice.
func (s *Server) handleMailUndo(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if !validCSRF(r, user.CSRFToken) {
		s.renderError(w, r, http.StatusForbidden, sessionExpiredError)
		return
	}
	folder := strings.TrimSpace(r.FormValue("folder"))
	if folder == "" {
		folder = defaultFolder
	}
	page := formPage(r)
	filter := listFilterFromQuery(r.Form)

	if s.undo == nil {
		s.renderError(w, r, http.StatusNotFound, undoExpiredError)
		return
	}
	entry, err := s.undo.Take(r.PathValue("id"), user.ID)
	if err != nil {
		s.renderError(w, r, http.StatusNotFound, undoExpiredError)
		return
	}
	if err := entry.Undo(r.Context()); err != nil {
		if errors.Is(err, errUndoSessionGone) {
			s.renderError(w, r, http.StatusNotFound, undoExpiredError)
			return
		}
		s.logger.ErrorContext(r.Context(), "undo",
			"request_id", RequestID(r.Context()), "user", user.Username,
			"description", entry.Description, "error", err)
		s.renderUndoList(w, r, user, folder, page, filter, "", undoFailedError)
		return
	}
	s.renderUndoList(w, r, user, folder, page, filter, "Moved back to "+folder+".", "")
}

// renderUndoList re-renders the list an undo came from and empties the toast
// region: the action is no longer pending, so the toast goes with it.
func (s *Server) renderUndoList(w http.ResponseWriter, r *http.Request, user *AuthUser, folder string, page int, filter listFilter, status, msg string) {
	list := s.messagePage(r.Context(), user, folder, page, filter)
	list.Status = status
	list.Error = msg
	if err := s.render.Render(w, r, "message-list-toast", listWithToast{MessagePage: list}); err != nil {
		s.logger.ErrorContext(r.Context(), "render undo result",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}

// Compile-time proof the cache adapter satisfies the seam.
var _ UndoMover = (*CachedMessageStore)(nil)
