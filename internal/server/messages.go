package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ErrFolderNotSynced reports that a folder has no mailbox-index row, so its
// envelope cache has never been populated. The list handler responds by
// cold-syncing the folder once and listing again.
var ErrFolderNotSynced = errors.New("server: folder not synced")

// defaultMessagePageSize is how many messages one list page shows.
const defaultMessagePageSize = 50

// coldSyncTimeout bounds one cold sync, which walks every UID in the folder, so
// a huge first folder cannot hang a single list request unboundedly.
const coldSyncTimeout = 60 * time.Second

// maxMessagePage bounds the requested page so Offset cannot overflow into a
// negative row number that the store rejects and the page renders as an error
// instead of an empty page.
const maxMessagePage = 10_000

// MessageQuery identifies one page of one folder for one account. Password is
// held in memory only and must never be logged.
type MessageQuery struct {
	UserID   int64
	Username string
	Password string
	Mailbox  string
	Page     int
	PageSize int
	// Location localizes the rendered dates; nil means UTC. It does not change
	// the cache query, only how the rows are labelled.
	Location *time.Location
}

// Limit is how many rows the store reads for the page: one page plus a
// lookahead row, which proves another page follows.
func (q MessageQuery) Limit() int { return q.PageSize + 1 }

// Offset is the zero-based row the page starts at.
func (q MessageQuery) Offset() int { return (q.Page - 1) * q.PageSize }

// MailMessage is the render model for one message-list row.
type MailMessage struct {
	UID           uint32
	From          string
	Subject       string
	Date          time.Time
	Size          int64
	Unread        bool
	Flagged       bool
	HasAttachment bool

	// Location is the timezone DateLabel renders in; nil means UTC.
	Location *time.Location
}

// DateLabel renders the message date, or an empty string when it has none. A
// non-nil Location renders it in the user's timezone (ticket 37).
func (m MailMessage) DateLabel() string {
	if m.Date.IsZero() {
		return ""
	}
	if m.Location != nil {
		return m.Date.In(m.Location).Format("2006-01-02 15:04")
	}
	return m.Date.Format("2006-01-02 15:04")
}

// SizeLabel renders the message size in binary units.
func (m MailMessage) SizeLabel() string {
	return humanSize(m.Size)
}

// MessagePage is the render model for one page of a folder's message list.
type MessagePage struct {
	Folder   string
	Messages []MailMessage
	Page     int
	HasPrev  bool
	HasNext  bool
	Error    string

	// Syncing reports that older pages are still being fetched, so the list
	// shows progress rather than a phantom empty state. Cached and Exists are N
	// and M for the "Syncing… N of M" label: rows cached so far of the server's
	// EXISTS count.
	Syncing bool
	Cached  int
	Exists  int
}

// Empty reports whether the folder has no messages to show. An error page and
// a still-syncing page are not empty: the error and progress notices win over
// the empty state, so a cold folder never flashes "no messages".
func (p MessagePage) Empty() bool { return len(p.Messages) == 0 && p.Error == "" && !p.Syncing }

// SyncingLabel is the honest progress line shown while a cold folder is still
// being populated: how many messages are cached of how many the server holds.
func (p MessagePage) SyncingLabel() string {
	return fmt.Sprintf("Syncing… %d of %d", p.Cached, p.Exists)
}

// PrevURL and NextURL are the pagination links. They point at the list
// fragment route so an htmx click swaps only the list.
func (p MessagePage) PrevURL() string { return p.pageURL(p.Page - 1) }
func (p MessagePage) NextURL() string { return p.pageURL(p.Page + 1) }

func (p MessagePage) pageURL(page int) string {
	return "/mail/messages?folder=" + url.QueryEscape(p.Folder) + "&page=" + strconv.Itoa(page)
}

// CachedPage is one page of a folder's cached message list plus the folder's
// sync progress. While a cold folder is being populated, Syncing is true and
// Cached/Exists back the "Syncing… N of M" label; once complete, Cached equals
// Exists.
type CachedPage struct {
	Messages []MailMessage
	Syncing  bool
	Cached   int
	Exists   int
}

// MessageStore is the narrow seam the list handler reads the envelope cache
// through. ListMessages serves a synced (or still-syncing) folder; SyncFolder
// brings a folder up to date, progressively on a cold one. Keeping both
// operations on one seam lets the handler stay free of Postgres and IMAP, and
// lets a test fake prove a warm cache is served without ever touching the
// syncer.
type MessageStore interface {
	// ListMessages returns up to limit cached rows for q's folder, newest
	// first, starting at offset, plus the folder's sync progress. It returns
	// ErrFolderNotSynced only when the folder has no mailbox-index row at all; a
	// folder that is still syncing returns its partial rows.
	ListMessages(ctx context.Context, q MessageQuery, limit, offset int) (CachedPage, error)
	// SyncFolder brings q's folder up to date: the incremental ladder on a
	// complete folder, or a progressive cold sync on an unsynced or still-
	// syncing one. changed reports whether a complete folder's cache moved, so a
	// realtime poll arming can push an immediate swap; a cold or still-filling
	// folder always reports false so the poll cannot hot-loop on its progress.
	SyncFolder(ctx context.Context, q MessageQuery) (changed bool, err error)
}

// WithMessages supplies the message store. A server built without it renders an
// empty list, so the mail page works before the cache is wired.
func WithMessages(store MessageStore) Option {
	return func(s *Server) { s.messages = store }
}

// pageNumber reads the 1-based page from the query, defaulting to 1 and never
// returning less than 1, so ?page=0 or ?page=-1 still shows the first page.
func pageNumber(r *http.Request) int {
	n, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil || n < 1 {
		return 1
	}
	return min(n, maxMessagePage)
}

// handleMailMessages renders just the message-list fragment: the target of the
// pagination controls' htmx requests.
func (s *Server) handleMailMessages(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	folder := strings.TrimSpace(r.URL.Query().Get("folder"))
	if folder == "" {
		folder = defaultFolder
	}
	page := s.messagePage(r.Context(), user, folder, pageNumber(r))
	if err := s.render.Render(w, r, "message-list", page); err != nil {
		s.logger.ErrorContext(r.Context(), "render message list",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}

// messagePage lists one page of folder for user, cold-syncing the folder once
// when it has never been cached. A store or sync failure is logged and rendered
// as an error notice rather than failing the mail page.
func (s *Server) messagePage(ctx context.Context, user *AuthUser, folder string, page int) MessagePage {
	out := MessagePage{Folder: folder, Page: page}
	if s.messages == nil {
		return out
	}
	q := MessageQuery{
		UserID:   user.ID,
		Username: user.Username,
		Password: user.Password,
		Mailbox:  folder,
		Page:     page,
		PageSize: messagePageSize(user),
		Location: user.Location,
	}
	cached, err := s.messages.ListMessages(ctx, q, q.Limit(), q.Offset())
	if errors.Is(err, ErrFolderNotSynced) || (err == nil && cached.Syncing) {
		// Cold folder, or one whose background fill is still running (possibly
		// after a crash). SyncFolder writes page 1 and returns; the older pages
		// continue on a detached worker, so this request is not held for the
		// whole mailbox.
		syncCtx, cancel := context.WithTimeout(ctx, coldSyncTimeout)
		_, err = s.messages.SyncFolder(syncCtx, q)
		cancel()
		if err != nil {
			s.logger.ErrorContext(ctx, "message list: cold sync",
				"request_id", RequestID(ctx), "user", user.Username, "folder", folder, "error", err)
			out.Error = "This folder could not be loaded."
			return out
		}
		cached, err = s.messages.ListMessages(ctx, q, q.Limit(), q.Offset())
	}
	if err != nil {
		s.logger.ErrorContext(ctx, "message list: read cache",
			"request_id", RequestID(ctx), "user", user.Username, "folder", folder, "error", err)
		out.Error = "This folder could not be loaded."
		return out
	}
	rows := cached.Messages
	if q.Location != nil {
		for i := range rows {
			rows[i].Location = q.Location
		}
	}
	if len(rows) > q.PageSize {
		out.HasNext = true
		rows = rows[:q.PageSize]
	}
	out.HasPrev = page > 1
	out.Messages = rows
	out.Syncing = cached.Syncing
	out.Cached = cached.Cached
	out.Exists = cached.Exists
	return out
}

// messagePageSize returns the page size for user's message list: their stored
// preference clamped to the accepted range when set, otherwise the application
// default. The clamp hardens against a value that reached the store without
// passing the settings form's validation.
func messagePageSize(user *AuthUser) int {
	if user != nil && user.PageSize > 0 {
		return min(user.PageSize, maxSettingsPageSize)
	}
	return defaultMessagePageSize
}

// humanSize renders a byte count in binary units, one decimal place above a
// kilobyte.
func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return strconv.FormatInt(n, 10) + " B"
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGT"[exp])
}
