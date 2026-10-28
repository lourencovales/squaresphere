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
	"strconv"
	"strings"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
)

// The bulk endpoints. The bar's form posts the flag change; Delete links to the
// confirm fragment and the confirmation posts the expunge.
const (
	bulkFlagURL          = "/mail/bulk/flag"
	bulkDeleteConfirmURL = "/mail/bulk/delete/confirm"
	bulkDeleteURL        = "/mail/bulk/delete"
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
	DeleteMany(ctx context.Context, q BulkQuery) (imap.DeleteResult, error)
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

// handleMailBulkDeleteConfirm renders the batch delete confirmation into the
// pane, so Delete asks before it expunges. It names the count and the folder so
// the user can tell which selection is about to go, and its form carries the UID
// set through to the POST. The route is a GET like the per-message confirmation,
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
	if err := s.render.Render(w, r, "bulk-delete-confirm", view); err != nil {
		s.logger.ErrorContext(r.Context(), "render bulk delete confirmation",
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
	list := s.messagePage(r.Context(), user, q.Mailbox, q.Page, q.Filter)
	list.Status = status
	list.Error = msg
	if err := s.render.Render(w, r, "message-list", list); err != nil {
		s.logger.ErrorContext(r.Context(), "render message list",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}

// BulkFlagURL is the action bar's form action: the endpoint its Flag and Unflag
// buttons submit to, carrying the UID set from the checked boxes.
func (p MessagePage) BulkFlagURL() string { return bulkFlagURL }

// BulkDeleteConfirmURL is the GET that renders the batch delete confirmation
// for this list: its folder, page and quick filter. The UID set is not in the
// URL: htmx includes the checked boxes when the control is activated, so a
// selection never has to be encoded in a link the server rendered before the
// user chose.
func (p MessagePage) BulkDeleteConfirmURL() string {
	return bulkDeleteConfirmURL + "?" + bulkListValues(p.Folder, p.Page, p.filter()).Encode()
}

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
