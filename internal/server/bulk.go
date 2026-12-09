// This file implements the batch half of triage: the action bar's Flag, Unflag
// and Delete over a multi-message selection. It is additive to the per-message
// actions in actions.go — one message is still deleted or starred through the
// message view — and every path here is one IMAP command for the whole set plus
// one cache write, so selecting twenty messages costs the same round trips as
// selecting one.
//
// Delete keeps the confirm-first contract of the per-message action: the action
// bar links to a server-rendered confirmation naming the count and the folder,
// and only its form posts the expunge. Flags apply immediately, as D19 says.
package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"git.assilvestrar.club/lourenco/squaresphere/internal/mailbox"
)

// The bulk endpoints. The bar's form posts the flag change; Delete links to the
// confirm fragment and the confirmation posts the expunge.
const (
	bulkFlagURL          = "/mail/bulk/flag"
	bulkDeleteConfirmURL = "/mail/bulk/delete/confirm"
	bulkDeleteURL        = "/mail/bulk/delete"
	bulkMoveURL          = "/mail/bulk/move"
)

// maxBulkUIDs caps one selection at the largest page the list can show: a batch
// request can never act on more messages than one rendered list could have
// offered, so a hand-made form cannot turn the endpoint into a folder-wide
// operation.
const maxBulkUIDs = maxSettingsPageSize

// The refusals a malformed bulk request gets. They are sentinel values so the
// handlers keep one place that turns them into the user-facing notice.
var (
	errBulkEmpty = errors.New("server: no messages selected")
	errBulkLarge = fmt.Errorf("server: more than %d messages selected", maxBulkUIDs)
)

// BulkQuery identifies a selection of messages in one folder for one account.
// Password is held in memory only and must never be logged. Filter is the quick
// filter the list was showing when the selection was made, so the list a batch
// action re-renders is the same view the user acted from instead of silently
// dropping the filter.
type BulkQuery struct {
	UserID   int64
	Username string
	Password string
	Mailbox  string
	Page     int
	UIDs     []uint32
	Filter   listFilter
}

// BulkActions performs the batch mutations the list's action bar offers. It is a
// seam: handler tests substitute a fake, and the cache layer's
// CachedMessageStore implements it through the internal/imap Flagger and
// Deleter. Each method reports how many messages it acted on, so the re-rendered
// list can say so.
type BulkActions interface {
	// SetFlaggedMany sets or clears \Flagged on every selected message with one
	// UID STORE, updating each cached flag bit.
	SetFlaggedMany(ctx context.Context, q BulkQuery, flagged bool) (int, error)
	// DeleteMany marks the selection \Deleted, expunges it, and removes the
	// cached rows of the messages that left the mailbox.
	DeleteMany(ctx context.Context, q BulkQuery) (mailbox.DeleteResult, error)
	// MoveMany moves the whole selection into dest with one UID MOVE, drops the
	// moved rows from the source's cache and invalidates dest's index so it
	// re-syncs on its next open. A move that happened but whose destination could
	// not be invalidated returns the result together with the error, so the caller
	// can still report how many messages moved.
	MoveMany(ctx context.Context, q BulkQuery, dest string) (mailbox.MoveResult, error)
}

// WithBulkActions supplies the batch mutations stored on Server.bulk. A server
// built without it renders no selection column and no action bar, so the list
// does not advertise an action it cannot perform.
func WithBulkActions(a BulkActions) Option {
	return func(s *Server) { s.bulk = a }
}

// bulkQuery reads one bulk request into a BulkQuery. The folder, page, repeated
// uid fields and the quick filter may arrive in a POST body (the action bar's
// form) or a query string (the delete confirmation link and its Cancel), which
// r.Form merges; the FormValue calls below are what parse it. The UID set is
// parsed, bounded and deduplicated here, so no handler has to: an empty set and
// an oversized one are refused rather than sent to IMAP, and a UID repeated by
// a hand-made request acts once.
func bulkQuery(r *http.Request, user *AuthUser) (BulkQuery, error) {
	q := BulkQuery{
		UserID:   user.ID,
		Username: user.Username,
		Password: user.Password,
		Mailbox:  strings.TrimSpace(r.FormValue("folder")),
		Page:     formPage(r),
	}
	if q.Mailbox == "" {
		q.Mailbox = defaultFolder
	}
	// r.Form has now been parsed: the chips keep ticket 01's spelling, so a bulk
	// request is read by the same function the list reads a URL with.
	q.Filter = listFilterFromQuery(r.Form)
	uids, err := parseBulkUIDs(r.Form["uid"])
	if err != nil {
		return q, err
	}
	q.UIDs = uids
	return q, nil
}

// parseBulkUIDs turns the repeated uid form values into an ordered, deduplicated
// UID set. A value that is not a positive uint32 is dropped: it cannot name a
// message. The result is empty when nothing valid was selected, and a set beyond
// maxBulkUIDs is refused.
func parseBulkUIDs(values []string) ([]uint32, error) {
	uids := make([]uint32, 0, len(values))
	seen := make(map[uint32]struct{}, len(values))
	for _, value := range values {
		n, err := strconv.ParseUint(strings.TrimSpace(value), 10, 32)
		if err != nil || n == 0 {
			continue
		}
		uid := uint32(n)
		if _, ok := seen[uid]; ok {
			continue
		}
		seen[uid] = struct{}{}
		uids = append(uids, uid)
	}
	switch {
	case len(uids) == 0:
		return nil, errBulkEmpty
	case len(uids) > maxBulkUIDs:
		return nil, errBulkLarge
	}
	return uids, nil
}

// formPage reads the page a bulk request names, from the form body or the query
// string, applying the same bounds the list's pageNumber applies so a re-render
// lands on a page that exists.
func formPage(r *http.Request) int {
	n, err := strconv.Atoi(strings.TrimSpace(r.FormValue("page")))
	if err != nil || n < 1 {
		return 1
	}
	return min(n, maxMessagePage)
}

// bulkRefusal is the notice a refused selection renders in the list.
func bulkRefusal(err error) string {
	switch {
	case errors.Is(err, errBulkLarge):
		return fmt.Sprintf("Select at most %d messages at once.", maxBulkUIDs)
	case errors.Is(err, errBulkEmpty):
		return "No messages were selected."
	default:
		return "The selected messages could not be read."
	}
}

// messageCount renders a count with the noun it counts: "1 message",
// "3 messages".
func messageCount(n int) string {
	if n == 1 {
		return "1 message"
	}
	return strconv.Itoa(n) + " messages"
}

// handleMailBulkFlag sets or clears \Flagged on every selected message and
// re-renders the folder's list so the rows show the new state. The desired state
// arrives as the clicked button's own value ("action=flag" for Flag,
// "action=unflag" for Unflag), so the operation is deterministic rather than a
// read-modify-write race; the button carries the intent and the hidden fields
// carry the view, which is why the quick filter's `flagged` chip and the action
// never share a field name. CSRF is checked before any IMAP work.
func (s *Server) handleMailBulkFlag(w http.ResponseWriter, r *http.Request) {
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
	if s.bulk == nil {
		s.renderBulkList(w, r, user, q, "", "These messages could not be updated.")
		return
	}
	flagged := r.PostFormValue("action") == "flag"
	n, err := s.bulk.SetFlaggedMany(r.Context(), q, flagged)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "bulk flag",
			"request_id", RequestID(r.Context()), "user", user.Username,
			"folder", q.Mailbox, "uids", len(q.UIDs), "error", err)
		s.renderBulkList(w, r, user, q, "", "These messages could not be updated.")
		return
	}
	verb := "Flagged"
	if !flagged {
		verb = "Unflagged"
	}
	s.renderBulkList(w, r, user, q, verb+" "+messageCount(n), "")
}

// handleMailBulkMove moves the selection into the folder the action bar's
// destination select named and re-renders the list it came from. Unlike delete,
// a batch move applies immediately (D19): the messages are in the destination
// rather than gone, so asking first would only interrupt the triage D2 makes the
// daily path. CSRF is checked before any IMAP work, and the destination is
// validated against the account's current folder tree before a command is sent.
func (s *Server) handleMailBulkMove(w http.ResponseWriter, r *http.Request) {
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
	if s.bulk == nil {
		s.renderBulkList(w, r, user, q, "", "These messages could not be moved.")
		return
	}
	dest := strings.TrimSpace(r.FormValue("dest"))
	if err := s.validateMoveDestination(r.Context(), user, q.Mailbox, dest); err != nil {
		s.renderBulkList(w, r, user, q, "", moveRefusal(err))
		return
	}
	result, err := s.bulk.MoveMany(r.Context(), q, dest)
	switch {
	case errors.Is(err, mailbox.ErrMoveUnsupported):
		// D11: a server without MOVE offers no move at all, so the control goes
		// with the refusal instead of staying on screen dead.
		s.renderBulkOutcome(w, r, user, q, bulkOutcome{
			Error:  moveUnsupportedError,
			Adjust: hideMoveControl,
		})
	case err != nil && len(result.Moved) == 0:
		s.logger.ErrorContext(r.Context(), "bulk move",
			"request_id", RequestID(r.Context()), "user", user.Username,
			"folder", q.Mailbox, "destination", dest, "uids", len(q.UIDs), "error", err)
		s.renderBulkList(w, r, user, q, "", "These messages could not be moved.")
	case err != nil:
		// The UID MOVE succeeded and the destination's cache index could not be
		// dropped, so the messages are in the destination but its next open may
		// list a stale view. Both facts are reported: what moved — as a toast when
		// it can be taken back, as a status line when it cannot — and the refresh
		// the destination still needs.
		s.logger.ErrorContext(r.Context(), "bulk move: destination not invalidated",
			"request_id", RequestID(r.Context()), "user", user.Username,
			"folder", q.Mailbox, "destination", dest, "uids", len(result.Moved), "error", err)
		toast, status := s.movedOutcome(user, q, dest, result)
		s.renderBulkOutcome(w, r, user, q, bulkOutcome{
			Toast:   toast,
			Status:  status,
			Warning: movedRefreshWarning(dest),
		})
	default:
		toast, status := s.movedOutcome(user, q, dest, result)
		s.renderBulkOutcome(w, r, user, q, bulkOutcome{Toast: toast, Status: status})
	}
}

// movedStatus is the status line a completed move announces: how many messages
// went where.
func movedStatus(n int, dest string) string {
	return fmt.Sprintf("Moved %s to %s.", messageCount(n), dest)
}

// movedRefreshWarning reports a move whose destination could not be invalidated:
// the messages are there, but the destination's cached listing is stale until it
// is opened again.
func movedRefreshWarning(dest string) string {
	return fmt.Sprintf("%s could not be refreshed; reopen it to see the moved messages.", dest)
}

// The refusals a move request gets when its destination is unusable. They are
// sentinel values so one function turns them into the user-facing notice.
var (
	errMoveNoDestination      = errors.New("server: no destination folder chosen")
	errMoveToSource           = errors.New("server: destination is the source folder")
	errMoveUnknownDestination = errors.New("server: destination is not a folder of this account")
)

// moveUnsupportedError is the list error a server without MOVE renders: it says
// why nothing moved and, with hideMoveControl, why the control is gone.
const moveUnsupportedError = "This server cannot move messages."

// moveRefusal is the notice a move with an unusable destination renders.
func moveRefusal(err error) string {
	switch {
	case errors.Is(err, errMoveNoDestination):
		return "Choose a folder to move the messages to."
	case errors.Is(err, errMoveToSource):
		return "The messages are already in that folder."
	default:
		return "That folder is not in the folder list."
	}
}

// validateMoveDestination refuses dest unless it is a folder of user's current
// tree and not the folder the selection came from. It checks the same flattened
// tree the select rendered, so the control cannot offer a destination this check
// would refuse, and a hand-made request cannot move into a folder that does not
// exist or back into the source.
func (s *Server) validateMoveDestination(ctx context.Context, user *AuthUser, mailbox, dest string) error {
	switch {
	case dest == "":
		return errMoveNoDestination
	case dest == mailbox:
		return errMoveToSource
	}
	destinations := s.moveDestinations(ctx, user, mailbox)
	if !slices.ContainsFunc(destinations, func(d MoveDestination) bool { return d.Name == dest }) {
		return errMoveUnknownDestination
	}
	return nil
}

// moveDestinations is the destination select's options for a selection in
// mailbox: the account's folder tree, flattened and indented, without mailbox.
func (s *Server) moveDestinations(ctx context.Context, user *AuthUser, mailbox string) []MoveDestination {
	folders, _ := s.memoFolderTree(ctx, user, mailbox)
	return moveDestinations(folders, mailbox)
}

// deleteDestination resolves what Delete means for a selection in folder
// (ADR-0017's deferred Trash semantics, landed in v2): the account's \Trash
// special-use mailbox when the selection can move there, or "" when the delete
// stays an expunge — the selection is already in Trash or Junk, the server
// advertises no \Trash, or it cannot MOVE. Both the folder tree and the MOVE
// probe are request-memoised, so resolving this costs the render nothing it
// does not already pay.
func (s *Server) deleteDestination(ctx context.Context, user *AuthUser, folder string) string {
	if s.bulk == nil || !s.memoMoveAvailable(ctx, user) {
		return ""
	}
	folders, _ := s.memoFolderTree(ctx, user, folder)
	var trash, junk string
	var walk func(nodes []*FolderNode)
	walk = func(nodes []*FolderNode) {
		for _, n := range nodes {
			switch n.SpecialUse {
			case mailbox.SpecialUseTrash:
				trash = n.Name
			case mailbox.SpecialUseJunk:
				junk = n.Name
			}
			walk(n.Children)
		}
	}
	walk(folders)
	if trash == "" || trash == folder || folder == junk {
		// Nowhere to move to, the selection is already in Trash, or the
		// selection is in Junk: the delete stays an expunge.
		return ""
	}
	return trash
}

// hideMoveControl removes the move control from a re-render. It is used after
// the server refused the move for want of the MOVE extension (D11), so the list
// stops offering a control that cannot work.
func hideMoveControl(p *MessagePage) {
	p.MoveAvailable = false
	p.MoveDestinations = nil
}

// BulkDeleteConfirmView is the render model for the batch delete confirmation:
// what would be deleted, the POST that deletes it, and the way back to the list.
// Query, Unread, Flagged and Attachments are the quick filter the selection was
// made under, so the confirmation renders the same hidden fields the action bar
// does and the list comes back filtered. They are named like MessagePage's, so
// both forms render the shared bulk-filter-fields partial.
type BulkDeleteConfirmView struct {
	Folder      string
	Page        int
	UIDs        []uint32
	Count       string
	DeleteURL   string
	CancelURL   string
	CSRFToken   string
	Query       string
	Unread      bool
	Flagged     bool
	Attachments bool
}

// handleMailBulkDeleteConfirm renders the mailbox page with the batch delete
// confirmation in #mail-pane, so Delete asks before it expunges. It names the
// count and the folder so the user can tell which selection is about to go, and
// its form carries the UID set through to the POST. Every entry path is answered
// with the one mailbox document and the swap site's hx-select picks the pane out
// of it (v2.0 ticket 02). The route is a GET like the per-message confirmation,
// and it reads no mail: nothing here writes.
func (s *Server) handleMailBulkDeleteConfirm(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	q, err := bulkQuery(r, user)
	if err != nil {
		s.renderError(w, r, http.StatusBadRequest, bulkRefusal(err))
		return
	}
	view := BulkDeleteConfirmView{
		Folder:      q.Mailbox,
		Page:        q.Page,
		UIDs:        q.UIDs,
		Count:       messageCount(len(q.UIDs)),
		DeleteURL:   bulkDeleteURL,
		CancelURL:   listPageURL(q.Mailbox, q.Page, q.Filter),
		CSRFToken:   user.CSRFToken,
		Query:       q.Filter.Text,
		Unread:      q.Filter.Unread,
		Flagged:     q.Filter.Flagged,
		Attachments: q.Filter.Attachments,
	}
	shell := s.mailShell(r.Context(), user, q.Mailbox)
	fragment, err := s.render.Fragment("bulk-delete-confirm", view)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "render bulk delete confirmation",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
		return
	}
	shell.Pane = fragment
	shell.PaneLabel = "Delete messages"
	if err := s.render.RenderPage(w, r, "mail", shell); err != nil {
		s.logger.ErrorContext(r.Context(), "render bulk delete confirmation page",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}

// handleMailBulkDelete expunges the selected messages in one UID STORE plus one
// expunge and re-renders the folder's list so the rows disappear. The
// confirmation view is a separate server-rendered fragment, so a request
// normally reaches here only after the user has confirmed; the POST stays
// idempotent-safe for a replayed form. CSRF is checked before any IMAP work.
func (s *Server) handleMailBulkDelete(w http.ResponseWriter, r *http.Request) {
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
	if s.bulk == nil {
		s.renderBulkList(w, r, user, q, "", "These messages could not be deleted.")
		return
	}
	// Trash semantics (ADR-0017's deferred revisit): outside Trash and Junk the
	// delete is one UID MOVE to the account's \Trash mailbox, applied
	// immediately and undone through the same toast the attention moves use —
	// the confirmation dialog exists for the expunge, and a move that the undo
	// can take back is not an expunge. From Trash and Junk the delete expunges,
	// and only there does the rendered confirmation speak the truth. The
	// resolution and the re-render ask the same folder tree and MOVE probe, so
	// one request memo covers the invocation.
	ctx := withRequestMemo(r.Context(), newRequestMemo(user))
	if dest := s.deleteDestination(ctx, user, q.Mailbox); dest != "" {
		result, err := s.bulk.MoveMany(ctx, q, dest)
		switch {
		case errors.Is(err, mailbox.ErrMoveUnsupported):
			// The render-time probe said MOVE was available and the server
			// disagreed. Refuse rather than expunge what the user was told would
			// be moved: the confirm-and-expunge control is still one click away.
			s.renderBulkList(w, r, user, q, "", "These messages could not be moved to Trash.")
		case err != nil && len(result.Moved) == 0:
			s.logger.ErrorContext(r.Context(), "bulk delete: move to Trash",
				"request_id", RequestID(r.Context()), "user", user.Username,
				"folder", q.Mailbox, "uids", len(q.UIDs), "error", err)
			s.renderBulkList(w, r, user, q, "", "These messages could not be deleted.")
		default:
			if err != nil {
				s.logger.ErrorContext(r.Context(), "bulk delete: move to Trash, destination not invalidated",
					"request_id", RequestID(r.Context()), "user", user.Username,
					"folder", q.Mailbox, "uids", len(result.Moved), "error", err)
			}
			toast, status := s.movedOutcome(user, q, dest, result)
			s.renderBulkOutcome(w, r, user, q, bulkOutcome{Toast: toast, Status: status})
		}
		return
	}
	result, err := s.bulk.DeleteMany(r.Context(), q)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "bulk delete",
			"request_id", RequestID(r.Context()), "user", user.Username,
			"folder", q.Mailbox, "uids", len(q.UIDs), "error", err)
		s.renderBulkList(w, r, user, q, "", "These messages could not be deleted.")
		return
	}
	s.renderBulkList(w, r, user, q, "Deleted "+messageCount(len(result.Expunged)), "")
}

// renderBulkList re-renders the list a bulk action came from, carrying the
// outcome as a status line or the failure as the list's error. The rows are read
// again under the quick filter the selection was made with, so a flag change
// shows its new state and a delete drops its rows without silently widening the
// list the user was looking at; the selection survives on the client for the
// UIDs that are still there.
func (s *Server) renderBulkList(w http.ResponseWriter, r *http.Request, user *AuthUser, q BulkQuery, status, msg string) {
	s.renderBulkOutcome(w, r, user, q, bulkOutcome{Status: status, Error: msg})
}

// bulkOutcome is what a batch action's re-render reports: the status line, a
// warning that does not hide the list, the list error that does, and a hook that
// may change the page before it renders (the move handler hides the destination
// control after the server refuses MOVE).
type bulkOutcome struct {
	Status  string
	Warning string
	Error   string
	Adjust  func(*MessagePage)
	// Toast is the undo affordance a reversible action announces itself with. It
	// carries the action's own sentence, so a toast takes the place of Status
	// rather than repeating it, and it rides the response out of band.
	Toast *ToastView
}

// renderBulkOutcome re-renders the list a batch action came from with o's
// notices. The rows are re-read under the same folder, page and quick filter, so
// the list the user acted from is the list that comes back.
func (s *Server) renderBulkOutcome(w http.ResponseWriter, r *http.Request, user *AuthUser, q BulkQuery, o bulkOutcome) {
	list := s.messagePage(r.Context(), user, q.Mailbox, q.Page, q.Filter)
	if o.Adjust != nil {
		o.Adjust(&list)
	}
	list.Status = o.Status
	list.Warning = o.Warning
	list.Error = o.Error
	name, data := "message-list", any(list)
	if o.Toast != nil {
		name, data = "message-list-toast", listWithToast{MessagePage: list, Toast: o.Toast}
	}
	if err := s.render.Render(w, r, name, data); err != nil {
		s.logger.ErrorContext(r.Context(), "render message list",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}

// BulkFlagURL is the action bar's form action: the endpoint its Flag and Unflag
// buttons submit to, carrying the UID set from the checked boxes.
func (p MessagePage) BulkFlagURL() string { return bulkFlagURL }

// BulkMoveURL is the action bar's move endpoint: the destination select and the
// Move button travel with the form's UID set, folder, page and quick filter, so
// the move comes back to the list it was made from.
func (p MessagePage) BulkMoveURL() string { return bulkMoveURL }

// BulkDeleteConfirmURL is the GET that renders the batch delete confirmation
// for this list: its folder, page and quick filter. The UID set is not in the
// URL: htmx includes the checked boxes when the control is activated, so a
// selection never has to be encoded in a link the server rendered before the
// user chose.
func (p MessagePage) BulkDeleteConfirmURL() string {
	return bulkDeleteConfirmURL + "?" + bulkListValues(p.Folder, p.Page, p.filter()).Encode()
}

// BulkDeleteURL is the batch delete's POST endpoint, the control the bar's
// Delete submits to when the delete is a move to Trash (the expunge path keeps
// the confirmation, so its control names BulkDeleteConfirmURL).
func (p MessagePage) BulkDeleteURL() string { return bulkDeleteURL }

// bulkListValues is the query a bulk link carries: the folder, one page and the
// active quick filter, spelled by listFilter.setValues so it matches the list's
// own pagination and realtime URLs.
func bulkListValues(folder string, page int, filter listFilter) url.Values {
	v := url.Values{}
	v.Set("folder", folder)
	v.Set("page", strconv.Itoa(page))
	filter.setValues(v)
	return v
}

// listPageURL is the mail page for folder/page under filter, the way back to the
// list from a view that replaced the pane.
func listPageURL(folder string, page int, filter listFilter) string {
	return "/mail?" + bulkListValues(folder, page, filter).Encode()
}
