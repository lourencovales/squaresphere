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

	"git.assilvestrar.club/lourenco/squaresphere/internal/cache"
	"git.assilvestrar.club/lourenco/squaresphere/internal/mailbox"
)

// ErrFolderNotSynced reports that a folder has no mailbox-index row, so its
// envelope cache has never been populated. The list handler responds by
// cold-syncing the folder once and listing again.
var ErrFolderNotSynced = errors.New("server: folder not synced")

// defaultMessagePageSize is how many messages one list page shows.
const defaultMessagePageSize = 50

// coldSyncTimeout bounds the sync work a single request may do on a folder: the
// first cold page and the validation ladder's cheap branches. It deliberately
// does not bound a whole-mailbox fill — a rebuild or wipe is handed to the
// background worker (see CachedMessageStore.SyncFolder), so this budget covers
// one SELECT, page 1, and a valid or patch branch, never every UID in the
// folder.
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
	// Filter narrows the list to cached rows matching the quick filter; the
	// zero value lists the whole folder. Filtering reports that it is set, so
	// the store reads the filtered query rather than the plain one.
	Filter    cache.ListFilter
	Filtering bool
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

	// Snippet is the row's preview: the first line of the body, in muted ink
	// after the subject. It is empty for a message whose body the cache has not
	// seen (the envelope carries no body), and the row then renders the subject
	// alone.
	Snippet string

	// Folder is the mailbox the row was found in. Only a search that spans
	// folders sets it: the list is one folder already, so its rows leave it
	// empty and the row renders no folder label.
	Folder string

	// Earlier marks the first read row after the last unread one on page 1, so
	// the list can draw one divider where the unread run ends. It is a marker,
	// not a sort key: the rows keep date order.
	Earlier bool

	// Location is the timezone DateLabel renders in; nil means UTC.
	Location *time.Location
}

// DateLabel renders the message date as the list's relative label, or an empty
// string when it has none. A non-nil Location renders it in the user's timezone
// (ticket 37).
func (m MailMessage) DateLabel() string {
	return m.AgeLabel(time.Now())
}

// AgeLabel renders the message date relative to now: minutes under an hour,
// hours under a day, days under a week, then the calendar day — with the year
// only once it is not now's. The reference instant is a parameter so the buckets
// are testable; DateLabel is this at the current time. A date in the future (a
// skewed sender clock) reads as 0m rather than a negative count.
func (m MailMessage) AgeLabel(now time.Time) string {
	if m.Date.IsZero() {
		return ""
	}
	date := m.Date
	if m.Location != nil {
		date = date.In(m.Location)
		now = now.In(m.Location)
	}
	age := now.Sub(date)
	switch {
	case age < time.Hour:
		return strconv.Itoa(max(int(age/time.Minute), 0)) + "m"
	case age < 24*time.Hour:
		return strconv.Itoa(int(age/time.Hour)) + "h"
	case age < 7*24*time.Hour:
		return strconv.Itoa(int(age/(24*time.Hour))) + "d"
	case date.Year() == now.Year():
		return date.Format("Jan 2")
	default:
		return date.Format("Jan 2, 2006")
	}
}

// SizeLabel renders the message size in binary units.
func (m MailMessage) SizeLabel() string {
	return humanSize(m.Size)
}

// listFilter is the quick filter a message-list request carries: one text term
// plus the three chips, which AND with it. It is parsed from the query string,
// turned into the envelope-cache filter, and rendered back into the list
// header's form so the state survives a reload and a copied URL.
type listFilter struct {
	Text        string
	Unread      bool
	Flagged     bool
	Attachments bool
}

// active reports whether any part of the filter is set. A blank term and no
// chips is the plain folder list, not a filter that happens to match
// everything: the two states read differently and page differently.
func (f listFilter) active() bool {
	return f.Text != "" || f.Unread || f.Flagged || f.Attachments
}

// storeFilter is the envelope-cache filter this state asks for. Text is the one
// term matched against Subject or From; each chip sets its cached flag bit, with
// Unread in the negation mask because it selects messages whose \Seen bit is
// clear.
func (f listFilter) storeFilter() cache.ListFilter {
	out := cache.ListFilter{Text: f.Text}
	if f.Unread {
		out.NotFlags |= mailbox.FlagSeen
	}
	if f.Flagged {
		out.HasFlags |= mailbox.FlagFlagged
	}
	if f.Attachments {
		out.Attachments = true
	}
	return out
}

// setValues writes the set parts of the filter into v, so every URL that has to
// carry the filter — pagination, the realtime poll — spells it the same way. The
// chips are written as `1`, the convention the search form's checkboxes already
// submit.
func (f listFilter) setValues(v url.Values) {
	if f.Text != "" {
		v.Set("q", f.Text)
	}
	if f.Unread {
		v.Set("unread", "1")
	}
	if f.Flagged {
		v.Set("flagged", "1")
	}
	if f.Attachments {
		v.Set("attachments", "1")
	}
}

// listFilterFromQuery reads the quick filter from a message-list request. The
// chips are present-or-absent parameters, the same convention the search form
// uses, so a URL without them is unfiltered.
func listFilterFromQuery(vals url.Values) listFilter {
	return listFilter{
		Text:        strings.TrimSpace(vals.Get("q")),
		Unread:      vals.Has("unread"),
		Flagged:     vals.Has("flagged"),
		Attachments: vals.Has("attachments"),
	}
}

// MessagePage is the render model for one page of a folder's message list.
type MessagePage struct {
	Folder   string
	Messages []MailMessage
	Page     int
	HasPrev  bool
	HasNext  bool
	Error    string

	// Total is the folder's message count from the mailbox index, shown beside
	// the folder name as "N messages". It is the same EXISTS count the syncing
	// label counts up to.
	Total int
	// Matches is how many cached messages match the quick filter. It is shown as
	// "N matches" only while Filtering is true, because the folder total is the
	// honest count otherwise.
	Matches int
	// Query, Unread, Flagged and Attachments are the quick-filter state the
	// header's form renders with, so a reload or a shared URL keeps it. Filtering
	// reports that any of them is set.
	Query       string
	Unread      bool
	Flagged     bool
	Attachments bool
	Filtering   bool
	// NoMatches reports that a filter matched nothing. That is a different state
	// from an empty folder: the list names the filter as the reason and offers a
	// clear link instead of claiming the folder is empty.
	NoMatches bool

	// Syncing reports that older pages are still being fetched, so the list
	// shows progress rather than a phantom empty state. Cached and Exists are N
	// and M for the "Syncing… N of M" label: rows cached so far of the server's
	// EXISTS count.
	Syncing bool
	Cached  int
	Exists  int

	// Density is the list shape the user asked for ("auto", "compact", or
	// "comfortable"), rendered as data-density on the list root. It travels on
	// the page because the list partial, the realtime swap, and the pager all
	// render from this model.
	Density string

	// Status reports what a completed mutation did ("Flagged 5 messages"), so the
	// re-rendered list says so in a live region. It is set only by the bulk
	// actions; an ordinary render leaves it empty.
	Status string

	// FocusAfterSwap asks the list to take focus when it replaces the control
	// that opened it: a Back link or a pager link no longer exists after the
	// swap, so dropping focus to <body> would lose the reader's place. It is
	// false for a quick-filter swap, whose input is outside the list and keeps
	// focus, and for the realtime out-of-band refresh, which must not steal it.
	FocusAfterSwap bool

	// Bulk reports whether the selection column and the action bar are wired, so
	// the list never offers a checkbox and a batch action the server cannot
	// perform.
	Bulk bool
	// CSRFToken is the token the bulk form posts with the selection.
	CSRFToken string

	// MoveAvailable reports whether the account's server advertises MOVE (RFC
	// 6851). The move control and the attention actions are rendered only when it
	// is true, because D10 allows no fallback and D11 hides both together. False
	// is not an error: it says this server cannot move messages at all.
	MoveAvailable bool
	// MoveDestinations is the destination select's options: the account's folder
	// tree flattened and indented, without the folder the list is showing. It is
	// read from the same tree the sidebar renders, and left empty when
	// MoveAvailable is false so an incapable server pays for no folder listing.
	MoveDestinations []MoveDestination

	// DeleteMovesToTrash is what the bar's Delete does (ADR-0017's Trash
	// semantics): true submits the checked set to the Trash move directly, with
	// the undo toast instead of a confirmation; false keeps the confirm-and-
	// expunge flow, which is also the whole story when the server advertises no
	// \Trash mailbox or cannot MOVE.
	DeleteMovesToTrash bool

	// Warning is what a batch action did but could not finish — a move whose
	// messages arrived while the destination's cache index could not be
	// invalidated. Unlike Error it does not replace the list, because the rows the
	// action left behind are still correct and worth showing.
	Warning string
}

// Empty reports whether the folder has no messages to show. An error page, a
// still-syncing page, and a filter that matched nothing are not empty: the
// error, progress and no-match notices each win over the empty-state notice, so
// a cold or filtered folder never claims to be empty.
func (p MessagePage) Empty() bool {
	return len(p.Messages) == 0 && p.Error == "" && !p.Syncing && !p.NoMatches
}

// SyncingLabel is the honest progress line shown while a cold folder is still
// being populated: how many messages are cached of how many the server holds.
func (p MessagePage) SyncingLabel() string {
	return fmt.Sprintf("Syncing… %d of %d", p.Cached, p.Exists)
}

// refineParam marks a quick-filter request on the list fragment route. The form
// sends it, and the handler answers with HX-Replace-Url naming the mail page;
// the marker itself is never part of the URL the browser keeps.
const refineParam = "refine"

// PrevURL and NextURL are the fragment the pager's htmx request asks for, so a
// click swaps only the list.
func (p MessagePage) PrevURL() string { return p.pageURL(p.Page - 1) }
func (p MessagePage) NextURL() string { return p.pageURL(p.Page + 1) }

// PrevPageURL and NextPageURL are the neighbouring pages as addresses: the
// pager's href, which is what a browser without htmx follows, and the history
// entry a pager click pushes. They are page URLs because the fragment route is
// not a page — following it renders a bare list with no shell — so the two URLs
// a pager link carries are deliberately different.
func (p MessagePage) PrevPageURL() string { return p.fullURL(p.Page - 1) }
func (p MessagePage) NextPageURL() string { return p.fullURL(p.Page + 1) }

// FilterURL is the mail page a quick-filter refinement belongs to: this folder,
// this page and the active filter, spelled as the page route. A refinement
// replaces the current history entry rather than adding one, and the entry it
// leaves must be a page, never the /mail/messages fragment route htmx would
// otherwise take from the response URL.
func (p MessagePage) FilterURL() string { return p.fullURL(p.Page) }

// ClearFilterURL is the mail page for this folder with no quick filter. It is a
// page URL rather than a list fragment: clearing the filter has to empty the
// header's own fields too, which a swap of the list alone cannot do.
func (p MessagePage) ClearFilterURL() string {
	return "/mail?folder=" + url.QueryEscape(p.Folder)
}

// pageURL rebuilds the list fragment URL for one page, carrying the active
// quick filter so paging neither loses it nor lands on a different filter than
// the one the page count belongs to, and asking the response to take focus
// because the pager link that requested it is replaced by the swap.
func (p MessagePage) pageURL(page int) string {
	return "/mail/messages?" + p.focusValues(page).Encode()
}

// fullURL is the full mail page for one page of this list, the href and
// history entry a message opened from the list returns to. The fragment route
// is not a page: pushing it would reload as a bare list with no shell.
func (p MessagePage) fullURL(page int) string {
	return "/mail?" + p.listValues(page).Encode()
}

// focusValues is listValues plus the focus request, so the pager and Back links
// share one spelling and an ordinary list render carries neither.
func (p MessagePage) focusValues(page int) url.Values {
	v := p.listValues(page)
	v.Set("focus", "list")
	return v
}

// listValues is the query every list URL carries: the folder, one page, and the
// active quick filter.
func (p MessagePage) listValues(page int) url.Values {
	v := url.Values{}
	v.Set("folder", p.Folder)
	v.Set("page", strconv.Itoa(page))
	p.filter().setValues(v)
	return v
}

// filter is the quick-filter state this page was rendered under, as the value
// type the list reads a URL into, so a URL rebuilt from the page spells the
// filter exactly as the request that produced it did.
func (p MessagePage) filter() listFilter {
	return listFilter{
		Text:        p.Query,
		Unread:      p.Unread,
		Flagged:     p.Flagged,
		Attachments: p.Attachments,
	}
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
	// Matches is how many cached rows match a query's filter, counted by the
	// same predicates that produced the page. It is zero on an unfiltered read.
	Matches int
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
	// ForgetMessage drops the cached row of one message the IMAP server no
	// longer holds, so the folder's next render stops listing it. A warm folder
	// never re-validates its cache, so without this a ghost row created by
	// another client's expunge stays listed until the folder goes cold.
	ForgetMessage(ctx context.Context, userID int64, mailbox string, uid uint32) error
}

// WithMessages supplies the message store. A server built without it renders an
// empty list, so the mail page works before the cache is wired.
func WithMessages(store MessageStore) Option {
	return func(s *Server) { s.messages = store }
}

// MoveProbe reports whether an account's IMAP server advertises MOVE (RFC 6851).
// *imap.Registry is the production probe; a handler test substitutes a fake so a
// page render never dials. A server built without one reports MOVE unavailable,
// so the list never offers a control the server cannot honour.
type MoveProbe interface {
	MoveAvailable(ctx context.Context, username, password string) (bool, error)
}

// WithMoveProbe supplies the MOVE capability probe the list asks once per
// render.
func WithMoveProbe(p MoveProbe) Option {
	return func(s *Server) { s.moveProbe = p }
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

// handleMailMessages renders the mailbox page with one page of the folder's
// list in #mail-pane: the quick filter's and the pager's target. It is the
// document /mail renders — the same shell, folder tree and pane — so the route
// is a page on every entry path, and a swap site's hx-select picks the list out
// of that document (v2.0 ticket 02).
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
	shell := s.mailShell(r.Context(), user, folder)
	page := s.messagePage(r.Context(), user, shell.Selected, pageNumber(r), listFilterFromQuery(r.URL.Query()))
	page.FocusAfterSwap = r.URL.Query().Get("focus") == "list"
	// A quick-filter change refines the current surface, so it replaces the
	// history entry instead of adding one. htmx would take the replacement URL
	// from the response, which is the mail page carrying the same folder, page
	// and filter; the header names it explicitly. The refine marker is what
	// distinguishes a refinement from a pager request, which pushes its own page
	// URL and must not be replaced.
	if r.URL.Query().Get(refineParam) == "1" {
		w.Header().Set("HX-Replace-Url", page.FilterURL())
	}
	list, err := s.render.Fragment("message-list", page)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "render message list",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
		return
	}
	shell.Pane = list
	shell.PaneLabel = "Message list"
	if err := s.render.RenderPage(w, r, "mail", shell); err != nil {
		s.logger.ErrorContext(r.Context(), "render message list page",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}

// moveAvailable asks the capability probe whether this account's server can move
// messages. A probe failure is logged and reported as unavailable: the list must
// not offer a control the server may not honour, and a capability probe is never
// a reason to fail the page.
func (s *Server) moveAvailable(ctx context.Context, user *AuthUser) bool {
	if s.moveProbe == nil {
		return false
	}
	available, err := s.moveProbe.MoveAvailable(ctx, user.Username, user.Password)
	if err != nil {
		s.logger.WarnContext(ctx, "message list: probe MOVE capability",
			"request_id", RequestID(ctx), "user", user.Username, "error", err)
		return false
	}
	return available
}

// messagePage lists one page of folder for user, cold-syncing the folder once
// when it has never been cached. A store or sync failure is logged and rendered
// as an error notice rather than failing the mail page.
//
// A filtered list always starts at page 1: matches appear and vanish as the term
// changes, so a deep offset would skip the very rows the filter selects.
func (s *Server) messagePage(ctx context.Context, user *AuthUser, folder string, page int, filter listFilter) MessagePage {
	ctx, traffic := mailbox.StartTraffic(ctx)
	defer func() {
		// Per-command work is debug by policy, and this one record is the whole
		// fan-out a list costs: commands issued and pooled connections taken. It
		// reads the existing log level, so an operator gets it with
		// `level = "debug"` and no rebuild.
		s.logger.DebugContext(ctx, "message list: imap traffic",
			"request_id", RequestID(ctx), "route", "list", "folder", folder, "imap", traffic)
	}()
	out := MessagePage{
		Folder:        folder,
		Page:          page,
		Query:         filter.Text,
		Unread:        filter.Unread,
		Flagged:       filter.Flagged,
		Attachments:   filter.Attachments,
		Filtering:     filter.active(),
		Density:       listDensity(user.ListDensity),
		Bulk:          s.bulk != nil,
		CSRFToken:     user.CSRFToken,
		MoveAvailable: s.memoMoveAvailable(ctx, user),
		// What the bar's Delete does (ADR-0017's Trash semantics): a move to the
		// account's \Trash when one is resolvable and the server can MOVE, an
		// expunge behind the confirm otherwise. The resolution is memoised, so
		// this reads the same answer the handlers act on.
		DeleteMovesToTrash: s.deleteDestination(ctx, user, folder) != "",
	}
	if out.MoveAvailable {
		// One LIST joins the render, and only when the server can move at all:
		// the select's options are the same tree the sidebar shows, so the control
		// cannot offer a destination the endpoint would refuse.
		out.MoveDestinations = s.moveDestinations(ctx, user, folder)
	}
	if out.Filtering {
		out.Page, page = 1, 1
	}
	if s.messages == nil {
		return out
	}
	q := MessageQuery{
		UserID:    user.ID,
		Username:  user.Username,
		Password:  user.Password,
		Mailbox:   folder,
		Page:      page,
		PageSize:  messagePageSize(user),
		Filter:    filter.storeFilter(),
		Filtering: out.Filtering,
		Location:  user.Location,
	}
	cached, err := s.messages.ListMessages(ctx, q, q.Limit(), q.Offset())
	switch {
	case errors.Is(err, ErrFolderNotSynced) || (err == nil && cached.Syncing):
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
		s.warmRevalidateDue(user.ID, folder)
		cached, err = s.messages.ListMessages(ctx, q, q.Limit(), q.Offset())
	case err == nil && s.warmRevalidateDue(user.ID, folder):
		// A warm folder is served from cache, but its cache can drift from the
		// server: a message another client expunged keeps its row until something
		// asks. Revalidate on select at most once per warmRevalidateInterval, so a
		// folder viewed repeatedly pays one round trip per interval rather than one
		// per view.
		if s.revalidateWarmFolder(ctx, user, folder, q) {
			cached, err = s.messages.ListMessages(ctx, q, q.Limit(), q.Offset())
		}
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
	// The unread/read boundary is only honest for the whole folder's page 1. A
	// filtered list is a subset (and always page 1), so its rows say nothing
	// about where the unread run ends.
	if page == 1 && !out.Filtering {
		markEarlierDivider(rows)
	}
	out.Syncing = cached.Syncing
	out.Cached = cached.Cached
	out.Exists = cached.Exists
	out.Total = cached.Exists
	out.Matches = cached.Matches
	// A still-filling folder is not a no-match state: rows the filter would match
	// may simply not be cached yet, so the progress notice stays the truth.
	out.NoMatches = out.Filtering && len(rows) == 0 && !out.Syncing
	return out
}

// markEarlierDivider flags the first read row that follows at least one unread
// row, so the template can draw the "Earlier" divider there. It returns without
// a flag when the page is all unread or all read, and it never reorders: the
// rows stay in date order and the flag only adds a marker.
func markEarlierDivider(rows []MailMessage) {
	seenUnread := false
	for i := range rows {
		switch {
		case rows[i].Unread:
			seenUnread = true
		case seenUnread:
			rows[i].Earlier = true
			return
		}
	}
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
