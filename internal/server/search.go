package server

import (
	"context"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// searchDateLayout is the date format the search form's date inputs submit.
const searchDateLayout = "2006-01-02"

// searchScope is how wide a search looks: every mailbox the envelope cache
// holds for the user, or the one folder they are in. All folders is the default
// (D18); This folder is what a body term needs, because the cache indexes no
// message bodies and the search does not fan IMAP SEARCH across folders (D12).
type searchScope string

const (
	searchScopeAll    searchScope = "all"
	searchScopeFolder searchScope = "folder"
)

// searchScopeCookie remembers the scope the user last chose, so the page opens
// where they left it. It carries display state only — not a session and not a
// security decision — so it is neither HttpOnly nor signed, and a missing or
// unrecognised value reads as all folders.
const searchScopeCookie = "search_scope"

// searchScopeCookieMaxAge is how long the remembered scope lives: a year, the
// same order as the other display preferences the app sets.
const searchScopeCookieMaxAge = 365 * 24 * 60 * 60

// bodyScopeError is the notice a body term shows under All folders. The term is
// refused rather than silently dropped: returning unfiltered results would tell
// the user nothing about why their term had no effect.
const bodyScopeError = "Body search needs a folder. Choose “This folder”."

// errBodySearchNeedsAFolder is the same boundary at the store seam. The page
// refuses the term before a search runs, so this guards the seam rather than
// describing a user-facing path.
var errBodySearchNeedsAFolder = errors.New("server: body search needs a folder")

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

	// AllFolders searches every cached mailbox instead of Mailbox, which is what
	// the dedicated page's default scope does. The cache answers it directly:
	// there is no IMAP fallback, and a body term is refused (D12).
	AllFolders bool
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
	// Folder is the folder This folder narrows to, and the fallback folder a
	// result row links to when it came from the folder search.
	Folder string
	// AllFolders reports that the search covered every cached mailbox, which is
	// also what makes each result row name and link the folder it came from.
	AllFolders bool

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
	// NoCriteria reports that the query named nothing to search for. That is the
	// page's normal initial state, so it renders as a neutral hint rather than
	// the error notice a failed search uses.
	NoCriteria bool
	// ErrorField is the id of the search input the error belongs to, empty when
	// the failure is about the query as a whole.
	ErrorField string
	// Chips are the criteria the current search applied, each linking to the
	// same search without it from page 1.
	Chips []searchChip
	// BackURL returns to the folder the search was opened from.
	BackURL string
}

// searchChip is one active criterion above the results: its label and the URL
// that re-runs the search with that criterion removed, from page 1.
type searchChip struct {
	Label     string
	RemoveURL string
}

// ScopeAll and ScopeFolder report the scope, so the page's scope control knows
// which option is chosen without comparing strings in the template.
func (p SearchPage) ScopeAll() bool    { return p.AllFolders }
func (p SearchPage) ScopeFolder() bool { return !p.AllFolders }

// MoreCriteria reports that one of the fields behind the page's "More fields"
// disclosure is set, so the page opens that disclosure rather than hiding a
// criterion the search ran with.
func (p SearchPage) MoreCriteria() bool {
	return p.From != "" || p.To != "" || p.Text != "" || p.Since != "" ||
		p.Before != "" || p.Unread || p.Flagged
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
// empty, and neither is a page that never asked for anything, so the error
// notice and the enter-a-term hint both win over the empty state.
func (p SearchPage) Empty() bool {
	return len(p.Messages) == 0 && p.Error == "" && !p.NoCriteria
}

// MessageURL is the link from a result row to the message view: the row's own
// folder when the search spanned folders, else the folder being searched, plus
// the page so the view can offer a link back.
func (p SearchPage) MessageURL(m MailMessage) string {
	folder := m.Folder
	if folder == "" {
		folder = p.Folder
	}
	return messageURL(folder, p.Page, m.UID, p.pageURL(p.Page))
}

// PrevURL and NextURL are the pagination links. They point at the search route
// so an htmx click swaps only the results.
func (p SearchPage) PrevURL() string { return p.pageURL(p.Page - 1) }
func (p SearchPage) NextURL() string { return p.pageURL(p.Page + 1) }

// searchValues is the query string every link on the page rebuilds from: the
// criteria, the folder, and the scope. Writing them in one place is what keeps
// paging and chip removal from dropping a criterion.
func (p SearchPage) searchValues() url.Values {
	v := url.Values{}
	v.Set("folder", p.Folder)
	if p.AllFolders {
		v.Set("scope", string(searchScopeAll))
	} else {
		v.Set("scope", string(searchScopeFolder))
	}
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
	return v
}

// pageURL rebuilds the search URL for one page, carrying every set criterion
// and the scope so paging does not lose either.
func (p SearchPage) pageURL(page int) string {
	v := p.searchValues()
	v.Set("page", strconv.Itoa(page))
	return "/mail/search?" + v.Encode()
}

// chipURL is the URL that re-runs the search without one criterion, from page
// 1. Dropping the scope goes back to All folders explicitly, because omitting
// the parameter would fall back to the remembered scope.
func (p SearchPage) chipURL(drop string) string {
	v := p.searchValues()
	if drop == "scope" {
		v.Set("scope", string(searchScopeAll))
	} else {
		v.Del(drop)
	}
	return "/mail/search?" + v.Encode()
}

// searchChips lists the criteria this search applied, each with the link that
// removes it. The scope is a chip too, so a narrowed search says so and can be
// widened in one click.
func (p SearchPage) searchChips() []searchChip {
	chips := make([]searchChip, 0, 9)
	add := func(key, label string) {
		chips = append(chips, searchChip{Label: label, RemoveURL: p.chipURL(key)})
	}
	if !p.AllFolders {
		add("scope", "Folder: "+p.Folder)
	}
	if p.Subject != "" {
		add("subject", "Subject: "+p.Subject)
	}
	if p.From != "" {
		add("from", "From: "+p.From)
	}
	if p.To != "" {
		add("to", "To: "+p.To)
	}
	if p.Text != "" {
		add("text", "Body: "+p.Text)
	}
	if p.Since != "" {
		add("since", "Since "+p.Since)
	}
	if p.Before != "" {
		add("before", "Before "+p.Before)
	}
	if p.Unread {
		add("unread", "Unread")
	}
	if p.Flagged {
		add("flagged", "Flagged")
	}
	return chips
}

// handleMailSearch renders the search surface (D18) as the mailbox page: the
// one mailbox document with the criteria form and its results in #mail-pane, so
// a plain load, an htmx swap and a history restore are answered with the same
// page, and the pager's and the chips' hx-select picks the pane out of it (v2.0
// tickets 06 and 02). The query parameters and their meaning are unchanged.
func (s *Server) handleMailSearch(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	scope := resolveSearchScope(w, r)
	q := searchQuery(r, user)
	q.AllFolders = scope == searchScopeAll
	page := s.searchPage(r.Context(), user, q, pageNumber(r))
	shell := s.mailShell(r.Context(), user, q.Mailbox)
	results, err := s.render.Fragment("search", page)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "render search results",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
		return
	}
	shell.Pane = results
	shell.PaneLabel = "Search results"
	if err := s.render.RenderPage(w, r, "mail", shell); err != nil {
		s.logger.ErrorContext(r.Context(), "render search page",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}

// parseSearchScope reads a scope value. Only the two documented names count; an
// unknown or empty value reports false, so a typo in the URL does not override
// the remembered scope.
func parseSearchScope(value string) (searchScope, bool) {
	switch scope := searchScope(value); scope {
	case searchScopeAll, searchScopeFolder:
		return scope, true
	}
	return searchScopeAll, false
}

// resolveSearchScope decides which scope this request searches and remembers it
// for the next visit: a valid ?scope= wins, otherwise the cookie the last visit
// left, otherwise all folders. The effective value is written back as a
// SameSite=Lax cookie so a reload opens where this request left off.
func resolveSearchScope(w http.ResponseWriter, r *http.Request) searchScope {
	scope := searchScopeAll
	if c, err := r.Cookie(searchScopeCookie); err == nil {
		if remembered, ok := parseSearchScope(c.Value); ok {
			scope = remembered
		}
	}
	if asked, ok := parseSearchScope(r.URL.Query().Get("scope")); ok {
		scope = asked
	}
	http.SetCookie(w, &http.Cookie{
		Name:     searchScopeCookie,
		Value:    string(scope),
		Path:     "/",
		MaxAge:   searchScopeCookieMaxAge,
		SameSite: http.SameSiteLaxMode,
	})
	return scope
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
		// BackURL returns to the folder the search was opened from, whatever the
		// search itself does.
		BackURL: "/mail?folder=" + url.QueryEscape(q.Mailbox),
	}
	out.AllFolders = q.AllFolders
	out.Chips = out.searchChips()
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
	// A body term under All folders is refused, not silently dropped: the cache
	// indexes no bodies and this search does not ask every folder's IMAP.
	if q.AllFolders && q.Text != "" {
		out.Error = bodyScopeError
		return out
	}
	if !q.HasCriteria() {
		out.NoCriteria = true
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
