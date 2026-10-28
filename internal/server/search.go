package server

import (
	"context"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// searchDateLayout is the date format the search form's date inputs submit.
const searchDateLayout = "2006-01-02"

// SearchQuery identifies one message search for one account. A zero-value
// criterion is unset. Password is held in memory only and must never be logged.
type SearchQuery struct {
	UserID   int64
	Username string
	Password string
	Mailbox  string

	// Subject, From and To match the corresponding header, substring and
	// case-insensitive.
	Subject string
	From    string
	To      string
	// Text searches the message body. The envelope cache stores no body, so a
	// set Text always takes the IMAP fallback.
	Text string
	// Since includes messages with an internal date on or after it; zero is
	// unset.
	Since time.Time
	// Before includes messages with an internal date strictly before it; zero
	// is unset.
	Before time.Time
	// SinceRaw and BeforeRaw are the submitted date fields before parsing, so
	// an unparseable one can be reported against the input that carried it.
	SinceRaw  string
	BeforeRaw string
	// Unread restricts the search to unseen messages.
	Unread bool
	// Flagged restricts the search to flagged messages.
	Flagged bool

	Page     int
	PageSize int
}

// Limit is how many rows the store reads for the page: one page plus a
// lookahead row, which proves another page follows.
func (q SearchQuery) Limit() int { return q.PageSize + 1 }

// Offset is the zero-based row the page starts at.
func (q SearchQuery) Offset() int { return (q.Page - 1) * q.PageSize }

// cacheIndexable reports whether the envelope cache can answer the query. A
// body search cannot: the cache stores only list metadata.
func (q SearchQuery) cacheIndexable() bool { return q.Text == "" }

// HasCriteria reports whether the query asks for anything. An empty query
// matches everything, which the UI treats as "enter a search term" rather than
// dumping the mailbox.
func (q SearchQuery) HasCriteria() bool {
	return q.Subject != "" || q.From != "" || q.To != "" || q.Text != "" ||
		!q.Since.IsZero() || !q.Before.IsZero() || q.Unread || q.Flagged
}

// SearchSource names where a page of results came from, so the UI and tests can
// tell a warm-cache answer from an IMAP fallback.
type SearchSource uint8

const (
	// SearchSourceCache reports that the envelope cache answered the search.
	SearchSourceCache SearchSource = iota
	// SearchSourceServer reports that the search fell back to IMAP.
	SearchSourceServer
)

// String renders the source for the UI and test failures.
func (s SearchSource) String() string {
	switch s {
	case SearchSourceCache:
		return "cache"
	case SearchSourceServer:
		return "server"
	default:
		return "unknown"
	}
}

// SearchResults is one page of search results plus the source that produced it.
type SearchResults struct {
	Messages []MailMessage
	Source   SearchSource
}

// SearchStore is the narrow seam the search handler reads results through. The
// production CachedSearchStore answers from the envelope cache when it can and
// falls back to IMAP otherwise; a test fake stands in for it.
type SearchStore interface {
	// Search returns up to limit results for q's search, newest first,
	// starting at offset.
	Search(ctx context.Context, q SearchQuery, limit, offset int) (SearchResults, error)
}

// WithSearch supplies the search store. A server built without it reports that
// search is unavailable, so the mail page still works before it is wired.
func WithSearch(store SearchStore) Option {
	return func(s *Server) { s.search = store }
}

// SearchPage is the render model for one page of search results, carrying the
// query fields so pagination can rebuild the request and the form stays filled.
type SearchPage struct {
	Folder string

	Subject string
	From    string
	To      string
	Text    string
	Since   string
	Before  string
	Unread  bool
	Flagged bool

	Messages []MailMessage
	Page     int
	HasPrev  bool
	HasNext  bool
	// Bulk reports whether each row carries a selection checkbox. Batch
	// selection belongs to the list (ticket 03) and search results do not offer
	// it, so the shared message-rows partial always reads false here.
	Bulk bool
	// Source is "cache" or "server", the origin of the rendered results.
	Source string
	// Error is set when the search could not run at all.
	Error string
	// ErrorField is the id of the search input the error belongs to, empty when
	// the failure is about the query as a whole.
	ErrorField string
}

// ErrorFieldAttr names the search input an error belongs to, for static/ui.js
// to pair it with aria-invalid and aria-describedby.
func (p SearchPage) ErrorFieldAttr() template.HTMLAttr {
	if p.ErrorField == "" {
		return ""
	}
	return template.HTMLAttr(` data-error-for="` + p.ErrorField + `"`)
}

// Empty reports whether the search returned no rows. An error page is not
// empty, so the error notice wins over the empty state.
func (p SearchPage) Empty() bool { return len(p.Messages) == 0 && p.Error == "" }

// PrevURL and NextURL are the pagination links. They point at the search
// fragment route so an htmx click swaps only the results.
func (p SearchPage) PrevURL() string { return p.pageURL(p.Page - 1) }
func (p SearchPage) NextURL() string { return p.pageURL(p.Page + 1) }

// MessageURL is the link from a result row to the message view for uid, scoped
// to the search page so the view can offer a link back.
func (p SearchPage) MessageURL(uid uint32) string {
	return "/mail/message?folder=" + url.QueryEscape(p.Folder) +
		"&page=" + strconv.Itoa(p.Page) +
		"&uid=" + strconv.FormatUint(uint64(uid), 10)
}

// pageURL rebuilds the search fragment URL for one page, carrying every set
// criterion so paging does not lose the query.
func (p SearchPage) pageURL(page int) string {
	v := url.Values{}
	v.Set("folder", p.Folder)
	if p.Subject != "" {
		v.Set("subject", p.Subject)
	}
	if p.From != "" {
		v.Set("from", p.From)
	}
	if p.To != "" {
		v.Set("to", p.To)
	}
	if p.Text != "" {
		v.Set("text", p.Text)
	}
	if p.Since != "" {
		v.Set("since", p.Since)
	}
	if p.Before != "" {
		v.Set("before", p.Before)
	}
	if p.Unread {
		v.Set("unread", "1")
	}
	if p.Flagged {
		v.Set("flagged", "1")
	}
	v.Set("page", strconv.Itoa(page))
	return "/mail/search?" + v.Encode()
}

// handleMailSearch renders the search-results fragment: the htmx target of the
// mail page's search form.
func (s *Server) handleMailSearch(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	q := searchQuery(r, user)
	page := s.searchPage(r.Context(), user, q, pageNumber(r))
	if err := s.render.Render(w, r, "search", page); err != nil {
		s.logger.ErrorContext(r.Context(), "render search results",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}

// searchQuery reads the search criteria from the request. The folder defaults
// to INBOX and an unparseable date is treated as unset rather than failing the
// request.
func searchQuery(r *http.Request, user *AuthUser) SearchQuery {
	vals := r.URL.Query()
	folder := strings.TrimSpace(vals.Get("folder"))
	if folder == "" {
		folder = defaultFolder
	}
	return SearchQuery{
		UserID:    user.ID,
		Username:  user.Username,
		Password:  user.Password,
		Mailbox:   folder,
		Subject:   strings.TrimSpace(vals.Get("subject")),
		From:      strings.TrimSpace(vals.Get("from")),
		To:        strings.TrimSpace(vals.Get("to")),
		Text:      strings.TrimSpace(vals.Get("text")),
		Since:     parseSearchDate(vals.Get("since")),
		Before:    parseSearchDate(vals.Get("before")),
		SinceRaw:  strings.TrimSpace(vals.Get("since")),
		BeforeRaw: strings.TrimSpace(vals.Get("before")),
		Unread:    vals.Has("unread"),
		Flagged:   vals.Has("flagged"),
	}
}

// parseSearchDate parses a YYYY-MM-DD date input, returning the zero time for
// an empty or malformed value so a bad link degrades to "no date filter".
func parseSearchDate(value string) time.Time {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}
	}
	t, err := time.Parse(searchDateLayout, value)
	if err != nil {
		return time.Time{}
	}
	return t
}

// searchPage runs q's search and builds the render model. A missing store or a
// store failure is logged and rendered as an error notice rather than failing
// the page.
func (s *Server) searchPage(ctx context.Context, user *AuthUser, q SearchQuery, page int) SearchPage {
	out := SearchPage{
		Folder:  q.Mailbox,
		Subject: q.Subject,
		From:    q.From,
		To:      q.To,
		Text:    q.Text,
		Since:   dateValue(q.Since),
		Before:  dateValue(q.Before),
		Unread:  q.Unread,
		Flagged: q.Flagged,
		Page:    page,
	}
	// A date the form submitted but the parser could not read is reported
	// against its input rather than silently dropped: returning unfiltered
	// results would tell the user nothing about their typo.
	if q.SinceRaw != "" && q.Since.IsZero() {
		out.Error, out.ErrorField = "The Since date is not a valid date.", "search-since"
		return out
	}
	if q.BeforeRaw != "" && q.Before.IsZero() {
		out.Error, out.ErrorField = "The Before date is not a valid date.", "search-before"
		return out
	}
	if !q.HasCriteria() {
		out.Error = "Enter a search term."
		return out
	}
	if s.search == nil {
		out.Error = "Search is unavailable."
		return out
	}

	q.Page, q.PageSize = page, messagePageSize(user)
	res, err := s.search.Search(ctx, q, q.Limit(), q.Offset())
	if err != nil {
		s.logger.ErrorContext(ctx, "search: read results",
			"request_id", RequestID(ctx), "user", user.Username, "folder", q.Mailbox, "error", err)
		out.Error = "Search failed. Please try again."
		return out
	}

	msgs := res.Messages
	if user != nil && user.Location != nil {
		for i := range msgs {
			msgs[i].Location = user.Location
		}
	}
	if len(msgs) > q.PageSize {
		out.HasNext = true
		msgs = msgs[:q.PageSize]
	}
	out.HasPrev = page > 1
	out.Messages = msgs
	out.Source = res.Source.String()
	return out
}

// dateValue renders t as the search form's date format, or "" when unset.
func dateValue(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(searchDateLayout)
}
