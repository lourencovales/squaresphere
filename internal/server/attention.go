// This file implements the two attention folders (v1.5 ticket 08, D8/D13): the
// CREATE that makes `Reply Later` and `Set Aside` exist on first use, and the
// endpoint the message view's two actions and the list's `l`/`a` shortcuts post
// to. A folder is the model rather than an IMAP keyword, so every other client
// can see the result and nothing the cache does not know about is written.
//
// The action is offered only when the server advertises MOVE (D11): moving is one
// UID MOVE into the folder (D10) with no COPY fallback, so the two folders appear
// together with the move control and disappear with it. An account whose server
// cannot move still lists and reads folders that already exist.
package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"git.assilvestrar.club/lourenco/squaresphere/internal/mailbox"
)

// attentionURL is the endpoint both attention controls and the list's `l`/`a`
// shortcuts post to. The folder travels in the query string (see
// attentionActions), so the request names its action without depending on a
// submit button's own name and value reaching the server.
const attentionURL = "/mail/attention"

// The `which` values the endpoint accepts, one per folder. They are what the
// templates put in the URL and what static/keyboard.js looks for, so the spelling
// lives here once.
const (
	attentionReplyLaterParam = "reply-later"
	attentionSetAsideParam   = "set-aside"
)

// attentionFolders maps a request's `which` value to the mailbox it moves into.
var attentionFolders = map[string]string{
	attentionReplyLaterParam: AttentionReplyLater,
	attentionSetAsideParam:   AttentionSetAside,
}

// AttentionActions is the pair of endpoints the two attention controls post to,
// each carrying the folder it moves into as `which` in the query string. The URL
// is the deterministic place for the intent: it does not depend on how htmx
// serializes a submitter, and it lets the list expose two actions from one form
// without giving either button a name that the form's flag action could
// overwrite.
type AttentionActions struct {
	ReplyLater string
	SetAside   string
}

// attentionActions builds the endpoint pair from the one route.
func attentionActions() AttentionActions {
	return AttentionActions{
		ReplyLater: attentionURL + "?which=" + attentionReplyLaterParam,
		SetAside:   attentionURL + "?which=" + attentionSetAsideParam,
	}
}

// Attention is the endpoint pair the message view's two attention controls post
// to.
func (p MessageView) Attention() AttentionActions { return attentionActions() }

// Attention is the endpoint pair the list's keyboard-activated attention submits
// post to.
func (p MessagePage) Attention() AttentionActions { return attentionActions() }

// The refusals an attention request gets. They are sentinel values so one place
// turns them into the user-facing notice.
var (
	errAttentionUnknownAction = errors.New("server: unknown attention action")
	errAttentionUnavailable   = errors.New("server: no attention folder creator is configured")
)

// AttentionFolderCreator makes sure one named attention folder exists in the
// account: created on first use, reused afterwards. It is a seam — handler tests
// substitute a fake, and PoolFolderSource implements it through internal/imap's
// FolderCreator.
type AttentionFolderCreator interface {
	// EnsureFolder creates the top-level mailbox name unless the account already
	// has it. A failure is reported so the caller can leave the messages where
	// they are.
	EnsureFolder(ctx context.Context, username, password, name string) error
}

// WithAttentionFolders supplies the creator the attention endpoint ensures its
// folder through. A server built without it reports that the folder could not be
// created instead of moving messages nowhere.
func WithAttentionFolders(c AttentionFolderCreator) Option {
	return func(s *Server) { s.attentionFolders = c }
}

// EnsureAttentionFolder makes sure the named attention folder exists for user,
// creating it on first use. The name must be one of the two attention folders,
// so no request can make the app create a folder of its own choosing.
//
// Existence is decided by the creator's LIST, which returns early for a folder
// that is already there (D13) rather than by parsing a server's already-exists
// error text. A failed CREATE is returned with the folder's name in the error so
// the caller can say which folder is missing; nothing has moved at that point.
func (s *Server) EnsureAttentionFolder(ctx context.Context, user *AuthUser, name string) error {
	if name != AttentionReplyLater && name != AttentionSetAside {
		return errAttentionUnknownAction
	}
	if s.attentionFolders == nil {
		return errAttentionUnavailable
	}
	return s.attentionFolders.EnsureFolder(ctx, user.Username, user.Password, name)
}

// attentionUnavailableNotice is what an unusable `which` renders: the request
// named neither folder, so nothing is created and nothing moves.
const attentionUnavailableNotice = "That action is not available."

// handleMailAttention moves the posted set into one attention folder and
// re-renders the list it came from, with the folder tree so the sidebar shows a
// folder this request just created.
//
// The folder to move into arrives as `which` in the URL — the message view and the
// list render one endpoint per action — and the set comes from the same fields a
// bulk action reads (folder, page, repeated uid, and the quick filter), so the list
// comes back filtered and paged exactly as the user left it. With a selection the
// whole selection moves in one UID MOVE; with none the message view's form posts
// its single UID, which is the open message. An empty set is refused with a notice
// rather than treated as everything. CSRF is checked before any IMAP work, the
// folder is ensured before anything moves, and a CREATE failure leaves the
// messages in their source folder.
func (s *Server) handleMailAttention(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if !validCSRF(r, user.CSRFToken) {
		s.renderError(w, r, http.StatusForbidden, sessionExpiredError)
		return
	}
	q, err := bulkQuery(r, user)
	if err != nil {
		s.renderBulkList(w, r, user, q, "", bulkRefusal(err))
		return
	}
	// which travels in the URL (see AttentionActions); FormValue reads it there
	// and still accepts it in the body, which is what the handler tests post.
	name, ok := attentionFolders[strings.TrimSpace(r.FormValue("which"))]
	if !ok {
		s.renderBulkList(w, r, user, q, "", attentionUnavailableNotice)
		return
	}
	if s.bulk == nil {
		s.renderAttention(w, r, user, q, attentionOutcome{
			Error: "These messages could not be moved.",
		})
		return
	}
	if !s.moveAvailable(r.Context(), user) {
		// D11: a server without MOVE offers no move at all, so the controls go
		// with the refusal instead of staying on screen dead.
		s.renderAttention(w, r, user, q, attentionOutcome{
			Error:           moveUnsupportedError,
			MoveUnavailable: true,
		})
		return
	}
	if err := s.EnsureAttentionFolder(r.Context(), user, name); err != nil {
		s.logger.ErrorContext(r.Context(), "attention: ensure folder",
			"request_id", RequestID(r.Context()), "user", user.Username,
			"folder", name, "uids", len(q.UIDs), "error", err)
		s.renderAttention(w, r, user, q, attentionOutcome{
			Error: fmt.Sprintf("%s could not be created, so the messages were not moved.", name),
		})
		return
	}
	result, err := s.bulk.MoveMany(r.Context(), q, name)
	switch {
	case errors.Is(err, mailbox.ErrMoveUnsupported):
		s.renderAttention(w, r, user, q, attentionOutcome{
			Error:           moveUnsupportedError,
			MoveUnavailable: true,
		})
	case err != nil && len(result.Moved) == 0:
		s.logger.ErrorContext(r.Context(), "attention: move",
			"request_id", RequestID(r.Context()), "user", user.Username,
			"folder", q.Mailbox, "destination", name, "uids", len(q.UIDs), "error", err)
		s.renderAttention(w, r, user, q, attentionOutcome{
			Error: "These messages could not be moved.",
		})
	case err != nil:
		// The UID MOVE succeeded and the destination's cache index could not be
		// dropped: the messages are in the folder, but its next open may list a
		// stale view, so both facts are reported.
		s.logger.ErrorContext(r.Context(), "attention: destination not invalidated",
			"request_id", RequestID(r.Context()), "user", user.Username,
			"destination", name, "uids", len(result.Moved), "error", err)
		toast, status := s.movedOutcome(user, q, name, result)
		s.renderAttention(w, r, user, q, attentionOutcome{
			Toast:   toast,
			Status:  status,
			Warning: movedRefreshWarning(name),
		})
	default:
		toast, status := s.movedOutcome(user, q, name, result)
		s.renderAttention(w, r, user, q, attentionOutcome{Toast: toast, Status: status})
	}
}

// attentionOutcome is what the attention endpoint's re-render reports: the status
// line, a warning that does not hide the list, the list error that does, and
// whether the move control has to disappear with the refusal (D11).
type attentionOutcome struct {
	Status          string
	Warning         string
	Error           string
	MoveUnavailable bool
	// Toast is the undo affordance the reversible move announces itself with,
	// rendered out of band beside the list (ticket 05).
	Toast *ToastView
}

// attentionResult is the endpoint's render model: the re-rendered source list plus
// the account's folder tree. The tree renders out of band, so a folder this
// request created appears in the sidebar without a page reload.
type attentionResult struct {
	MessagePage
	Folders []*FolderNode
	Toast   *ToastView
}

// renderAttention re-renders the list the attention action came from under the
// same folder, page and quick filter, with o's notices, and refreshes the sidebar
// alongside it.
func (s *Server) renderAttention(w http.ResponseWriter, r *http.Request, user *AuthUser, q BulkQuery, o attentionOutcome) {
	list := s.messagePage(r.Context(), user, q.Mailbox, q.Page, q.Filter)
	if o.MoveUnavailable {
		hideMoveControl(&list)
	}
	list.Status = o.Status
	list.Warning = o.Warning
	list.Error = o.Error
	folders, _ := s.folderTree(r.Context(), user, q.Mailbox)
	result := attentionResult{MessagePage: list, Folders: folders, Toast: o.Toast}
	if err := s.render.Render(w, r, "attention-result", result); err != nil {
		s.logger.ErrorContext(r.Context(), "render attention result",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}
