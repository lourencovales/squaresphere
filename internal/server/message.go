package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/cache"
	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
	"git.assilvestrar.club/lourenco/squaresphere/internal/plugins"
	"git.assilvestrar.club/lourenco/squaresphere/internal/sanitize"
	"git.assilvestrar.club/lourenco/squaresphere/internal/updates"
)

// MessageOpenQuery identifies one message to open for one account. Password is
// held in memory only and must never be logged.
type MessageOpenQuery struct {
	UserID   int64
	Username string
	Password string
	Mailbox  string
	UID      uint32
}

// OpenedMessage is the handler-facing result of opening one message: the UID,
// the flag bitmask the fetch reported, the mailbox's UIDVALIDITY at open time,
// and the parsed model the view renders. UIDVALIDITY is part of the render
// cache identity: a mailbox recreated with a new UIDVALIDITY must not serve a
// body cached for the same UID under the old one (ADR-0002).
type OpenedMessage struct {
	UID     uint32
	Flags   int32
	Message *mailparse.Message

	// UIDValidity is the mailbox's UIDVALIDITY at open time, part of the render
	// cache identity (ADR-0002).
	UIDValidity uint32
}

// MessageSource is the narrow seam the message-view handler opens one message
// through. It hides the IMAP fetch, the streaming parse, and the connection
// registry, so the handler is unit-testable with a fake.
type MessageSource interface {
	// OpenMessage fetches and parses q's message. The returned model may carry
	// per-part parse errors and a truncation flag; those are not errors.
	OpenMessage(ctx context.Context, q MessageOpenQuery) (*OpenedMessage, error)
}

// WithMessageSource supplies the message opener. A server built without it
// reports that opening messages is unavailable.
func WithMessageSource(src MessageSource) Option {
	return func(s *Server) { s.opener = src }
}

// MessageView is the render model for one opened message.
type MessageView struct {
	Folder string
	Page   int
	UID    uint32

	Subject string
	From    string
	To      string
	Cc      string
	Date    string
	Body    string

	// FromAddress is the first complete From mailbox as bare mailbox@host, the
	// address the two sender actions act on. FromSearchURL searches every folder
	// for it through the dedicated search page (ticket 09, D24); AddContactURL
	// opens the contacts form with it prefilled. Both are empty when the header
	// carries no usable From address, and AddContactURL is empty too when the
	// address is already in the address book or the book cannot be read, so the
	// view never offers an action that would fail.
	FromAddress   string
	FromSearchURL string
	AddContactURL string

	// Truncated reports that at least one fetched body hit the size cap.
	Truncated bool
	// ParseErrors lists the non-fatal MIME failures the parse collected.
	ParseErrors []string

	// Error is set when the message could not be loaded at all.
	Error string
	// Gone is set when the server no longer holds the message the envelope row
	// describes: the view says so plainly in place of the body and the stale row
	// is dropped, which is not the same as a failed open.
	Gone bool

	HasPrev bool
	HasNext bool
	PrevURL string
	NextURL string

	// BackURL is the full page the message was opened from: the folder list or
	// the search results, carrying the filter or the search criteria and scope.
	// BackGetURL is the same origin as the fragment an htmx Back swap requests,
	// and BackLabel names the destination ("Back to list" or "Back to
	// results"). The three are built together from the link's back parameter so
	// a message opened from search returns to its results rather than the
	// folder.
	BackURL    string
	BackGetURL string
	BackLabel  string

	// ReplyURL, ReplyAllURL and ForwardURL open the compose form prefilled
	// from this message.
	ReplyURL    string
	ReplyAllURL string
	ForwardURL  string

	// Flagged reports whether the message carries \Flagged, so the star control
	// shows (and posts) the opposite state.
	Flagged bool

	// DeleteURL and FlagURL are the POST endpoints the delete and star controls
	// submit to. DeleteConfirmURL is the GET confirmation the delete control
	// opens first — the expunge path only: when DeleteMoves is true the delete
	// is a move to the account's Trash, applied directly, so the control posts
	// DeleteURL instead of opening a confirmation that would lie about what
	// happens. They are empty when the server has no MessageActions, so the
	// view never advertises an action it cannot perform.
	DeleteURL        string
	DeleteConfirmURL string
	DeleteMoves      bool
	FlagURL          string

	// MoveAvailable reports that the account's server advertises MOVE (RFC 6851),
	// which is what the two attention actions need: each one is a UID MOVE into
	// the folder it names (D10), so without the extension they are not offered at
	// all (D11).
	MoveAvailable bool

	// RemoteBlocked reports that remote images were blocked and a click-to-load
	// banner should be offered. RemoteNever reports that they are blocked for
	// good and no banner should be shown.
	RemoteBlocked bool
	RemoteNever   bool
	// RemoteURL is the click-to-load endpoint for this message.
	RemoteURL string
	// CSRFToken guards the click-to-load POST.
	CSRFToken string

	// Attachments lists the message's non-body parts with a download link each.
	Attachments []AttachmentView

	// Invitation is the RSVP banner for a message that carries an actionable
	// iMIP part (REQUEST/CANCEL as an attendee, REPLY as the organizer). It is
	// nil for every other message.
	Invitation *invitationView

	// SRCDoc is the complete document for the sandboxed message iframe: the
	// sanitized body wrapped with the message-scope CSP (ADR-0005). It is a
	// plain string, not template.HTML, so html/template escapes it as attribute
	// text for the iframe's srcdoc attribute; the browser decodes it back to the
	// document to render.
	SRCDoc string

	// DarkFilter reports that this view's frame carries the dark transform
	// (ticket 18): the reader's setting or their per-message override allows it
	// and the message does not ship its own dark styling. darkMail and
	// darkOverride are the decisions' inputs, kept off the template: the frame
	// marker and the toggle below are derived from them once, so the control and
	// the document cannot disagree.
	DarkFilter   bool
	darkMail     bool
	darkOverride darkMailOverride

	// DarkToggleURL re-renders this message with the opposite per-message dark
	// override, and DarkToggleLabel names what that does. Both are empty for a
	// body that is not a frame: plain text has no colours to invert, which is
	// why aerion skips its filter there too (dark-reader-research.md:55).
	DarkToggleURL   string
	DarkToggleLabel string
}

// AttachmentView is one rendered attachment row: its display name, media type,
// human size and same-origin download URL. Inline parts (for example a cid:
// image) are listed too, so every part is reachable.
type AttachmentView struct {
	Filename    string
	ContentType string
	Size        string
	Inline      bool
	URL         string
}

// MessageURL is the link from a list row to the message view, carrying the
// folder and page so prev/next stay within the page the user came from, and the
// full page URL as its back parameter so Back returns to the same filtered
// list.
func (p MessagePage) MessageURL(m MailMessage) string {
	return messageURL(p.Folder, p.Page, m.UID, p.fullURL(p.Page))
}

// EventsURL is the realtime SSE stream endpoint for the folder page this
// message list is showing, so the mail page subscribes to the mailbox it is
// displaying. The stream carries named change events only; the list's own
// refresh URL (RefreshURL) carries the folder, page and quick filter, so an
// incoming message re-fetches the view the user is actually looking at instead
// of quietly replacing a filtered list with the whole folder.
func (p MessagePage) EventsURL() string {
	v := url.Values{}
	v.Set("folder", p.Folder)
	return "/mail/events?" + v.Encode()
}

// RefreshURL is the mail-page URL that re-renders this exact list — same
// folder, page and quick filter — for the realtime script to re-fetch a region
// from when a change event arrives. It is a page URL, not a fragment URL: the
// one-composition rule renders every entry path as the whole document, and the
// re-fetch selects its region out of it (ADR-0020).
func (p MessagePage) RefreshURL() string {
	return "/mail?" + p.listValues(p.Page).Encode()
}

// messageURL builds the message-view URL for one folder, page and UID. back is
// the full page the message was opened from; it is empty for a direct open, and
// the view then falls back to the folder list. It travels in the URL, not in a
// cookie, so a copied link and a history entry both return where they came
// from.
func messageURL(folder string, page int, uid uint32, back string) string {
	v := url.Values{}
	v.Set("folder", folder)
	v.Set("page", strconv.Itoa(page))
	v.Set("uid", strconv.FormatUint(uint64(uid), 10))
	if back != "" {
		v.Set("back", back)
	}
	return "/mail/message?" + v.Encode()
}

// mailPageURL is the full mail page for one folder page, the href a no-JS
// message link returns to.
func mailPageURL(folder string, page int) string {
	return "/mail?folder=" + url.QueryEscape(folder) + "&page=" + strconv.Itoa(page)
}

// listFragmentURL is the message-list fragment for one folder page, which is
// what the Back link's htmx request swaps into the pane. focus asks the response
// to move focus into the re-rendered list, because the Back link that opened it
// no longer exists.
func listFragmentURL(folder string, page int) string {
	return "/mail/messages?folder=" + url.QueryEscape(folder) +
		"&page=" + strconv.Itoa(page) + "&focus=list"
}

// backTarget is the resolved Back link of a message view: where it points, what
// htmx requests, and what it is called. A list origin gets the full mail page as
// the href and the list fragment as the htmx request; a search origin serves
// both from the search page, which renders a fragment to htmx and a page to a
// browser.
type backTarget struct {
	Label string
	Href  string
	Get   string
}

// resolveBackTarget builds the Back link from the message URL's back parameter.
// Only a same-origin /mail page is accepted: the value is rendered as a link,
// and an absolute or scheme-bearing URL must not be able to send the reader
// somewhere else. An absent or invalid value falls back to the folder list.
func resolveBackTarget(back, folder string, page int) backTarget {
	fallback := backTarget{Label: "Back to list", Href: mailPageURL(folder, page), Get: listFragmentURL(folder, page)}
	u, err := url.Parse(back)
	if err != nil || u.Scheme != "" || u.Host != "" || !isMailPagePath(u.Path) {
		return fallback
	}
	switch u.Path {
	case "/mail/search":
		href := u.String()
		return backTarget{Label: "Back to results", Href: href, Get: href}
	case "/mail":
		values := u.Query()
		values.Set("focus", "list")
		return backTarget{Label: "Back to list", Href: u.String(), Get: "/mail/messages?" + values.Encode()}
	default:
		return fallback
	}
}

// isMailPagePath reports whether p names a same-origin mail page: the bare list
// page or anything below it. The list origins this server hands out are the bare
// "/mail?..." (MessagePage.fullURL), so a check for the "/mail/" prefix alone
// would reject every list Back and silently drop its quick filter.
func isMailPagePath(p string) bool {
	return p == "/mail" || strings.HasPrefix(p, "/mail/")
}

// handleMailMessage renders one opened message: the decoded headers, the body
// per the reader's preference — the plain part, the extracted text of an
// HTML-only part, or the sandboxed HTML frame — any truncation or per-part
// parse notices, and prev/next links to the neighbours on the current folder
// page.
func (s *Server) handleMailMessage(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	folder := strings.TrimSpace(r.URL.Query().Get("folder"))
	if folder == "" {
		folder = defaultFolder
	}
	// ParseUint bounds the value to uint32, so a huge or negative ?uid= is
	// treated as absent rather than wrapping.
	uid, _ := strconv.ParseUint(strings.TrimSpace(r.URL.Query().Get("uid")), 10, 32)
	view := s.messageView(r.Context(), user, folder, pageNumber(r), uint32(uid), backParam(r), darkParam(r), s.requestOrigin(r))
	s.renderMessage(w, r, view)
}

// WithRemotePolicy sets the server-wide default remote-image policy used when
// the user has no per-user preference. The zero value selects RemoteAsk.
func WithRemotePolicy(policy sanitize.RemotePolicy) Option {
	return func(s *Server) { s.remotePolicy = policy }
}

// remotePolicyFor resolves the remote-image policy for one user: their own
// preference when set, otherwise the server default, otherwise block-and-ask.
func (s *Server) remotePolicyFor(user *AuthUser) sanitize.RemotePolicy {
	if user != nil && user.RemotePolicy != "" {
		return user.RemotePolicy
	}
	if s.remotePolicy != "" {
		return s.remotePolicy
	}
	return sanitize.RemoteAsk
}

// handleMailLoadImages re-renders one message with remote images allowed for
// this view: the click-to-load path. It is a POST, guarded by CSRF, so a link
// prefetch or an <img> cannot trigger it. It refuses when the user's standing
// policy is never, so a hand-crafted POST cannot override a hard block.
func (s *Server) handleMailLoadImages(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if !validCSRF(r, user.CSRFToken) {
		s.renderError(w, r, http.StatusForbidden, sessionExpiredError)
		return
	}
	folder := strings.TrimSpace(r.URL.Query().Get("folder"))
	if folder == "" {
		folder = defaultFolder
	}
	uid, _ := strconv.ParseUint(strings.TrimSpace(r.URL.Query().Get("uid")), 10, 32)
	if s.remotePolicyFor(user) == sanitize.RemoteNever {
		// Keep the message in the pane: the refusal is about the image load, not
		// the message, and htmx swaps the whole target.
		view := s.messageViewPolicy(r.Context(), user, folder, pageNumber(r), uint32(uid), backParam(r), darkParam(r), sanitize.RemoteNever, s.requestOrigin(r))
		view.Error = "Remote images are disabled for this account."
		s.renderMessageStatus(w, r, http.StatusForbidden, view)
		return
	}
	view := s.messageViewPolicy(r.Context(), user, folder, pageNumber(r), uint32(uid), backParam(r), darkParam(r), sanitize.RemoteAllow, s.requestOrigin(r))
	s.renderMessage(w, r, view)
}

// backParam reads the message URL's back parameter: the full page the message
// was opened from, empty when the link did not name one.
func backParam(r *http.Request) string {
	return strings.TrimSpace(r.URL.Query().Get("back"))
}

// darkMailOverride is the per-message override of the dark-mail setting (ticket
// 18). It travels in the message URL as dark=on or dark=off rather than in a
// cookie or a store row: the choice then survives a refresh and a copied link,
// and it applies to the one view it was made in — aerion keeps the same override
// in a component store and resets it whenever the conversation changes
// (dark-reader-research.md:38-39, failure mode 7), which loses it on reload.
type darkMailOverride int8

const (
	// darkMailDefault follows the reader's setting and the message's own markup.
	darkMailDefault darkMailOverride = iota
	// darkMailOn forces the transform on, even for a message that ships its own
	// dark styling: the reader asked for it in this view.
	darkMailOn
	// darkMailOff forces it off for this view.
	darkMailOff
)

// darkParam reads the message URL's dark parameter. Anything but on or off —
// including no parameter at all — is the default, so a hand-edited URL falls back
// to the reader's setting instead of guessing.
func darkParam(r *http.Request) darkMailOverride {
	switch strings.TrimSpace(r.URL.Query().Get("dark")) {
	case "on":
		return darkMailOn
	case "off":
		return darkMailOff
	}
	return darkMailDefault
}

// filter reports whether this view's frame carries the dark transform. An
// explicit override wins over both inputs. Otherwise the reader's setting
// decides, and a message that ships its own dark styling is left alone: inverting
// it would turn its dark document light, which is the double-processed case
// aerion applies its filter to unconditionally (dark-reader-research.md:111-127).
func (o darkMailOverride) filter(setting, selfDark bool) bool {
	switch o {
	case darkMailOn:
		return true
	case darkMailOff:
		return false
	}
	return setting && !selfDark
}

// darkToggle builds the control that flips this view's dark transform: the same
// message URL carrying the opposite override, so one click re-renders the message
// with the choice in its URL and no state anywhere else.
func darkToggle(folder string, page int, uid uint32, back string, filterOn bool) (toggleURL, label string) {
	if filterOn {
		return messageURL(folder, page, uid, back) + "&dark=off", "Lighten this message"
	}
	return messageURL(folder, page, uid, back) + "&dark=on", "Darken this message"
}

// messageView builds the view model for one message. The message is opened
// through the MessageSource seam; the neighbours come from the same cached list
// page the user came from, so no extra IMAP work is done just for navigation.
func (s *Server) messageView(ctx context.Context, user *AuthUser, folder string, page int, uid uint32, back string, dark darkMailOverride, origin string) MessageView {
	return s.messageViewPolicy(ctx, user, folder, page, uid, back, dark, s.remotePolicyFor(user), origin)
}

// messageViewPolicy is messageView with an explicit remote-image policy, used
// by the click-to-load endpoint to re-render with images allowed, and an
// explicit dark-mail override from the message URL. origin is the request's
// scheme+host, used to build the message-frame CSP.
func (s *Server) messageViewPolicy(ctx context.Context, user *AuthUser, folder string, page int, uid uint32, back string, dark darkMailOverride, policy sanitize.RemotePolicy, origin string) MessageView {
	ctx, traffic := imap.StartTraffic(ctx)
	if requestMemoFor(ctx, user) == nil {
		// The view asks the list for its neighbours, which asks for the MOVE
		// capability and the move destinations, so this invocation needs a memo
		// too — and one per invocation only: a caller that already started one
		// (the list's own handler) keeps it.
		ctx = withRequestMemo(ctx, newRequestMemo(user))
	}
	defer func() {
		// The open's fan-out at debug, by the same policy as the list's: one
		// record per open carrying the command and acquire counts, visible from
		// the log level rather than a flag.
		s.logger.DebugContext(ctx, "message view: imap traffic",
			"request_id", RequestID(ctx), "route", "open", "folder", folder, "uid", uid, "imap", traffic)
	}()
	backLink := resolveBackTarget(back, folder, page)
	view := MessageView{Folder: folder, Page: page, UID: uid, BackURL: backLink.Href, BackGetURL: backLink.Get, BackLabel: backLink.Label, CSRFToken: user.CSRFToken,
		darkMail: user.DarkMail, darkOverride: dark}
	if uid != 0 {
		view.ReplyURL = composePrefillURL("reply", folder, uid)
		view.ReplyAllURL = composePrefillURL("reply-all", folder, uid)
		view.ForwardURL = composePrefillURL("forward", folder, uid)
		if s.actions != nil {
			view.DeleteURL = messageActionURL("delete", folder, page, uid, back)
			view.DeleteConfirmURL = messageDeleteConfirmURL(folder, page, uid, back)
			view.FlagURL = messageActionURL("flag", folder, page, uid, back)
			// The delete is a move to Trash when the account's \Trash is
			// resolvable and the server can MOVE (ADR-0017's Trash semantics);
			// otherwise the confirm-and-expunge flow is the whole story.
			view.DeleteMoves = s.deleteDestination(ctx, user, folder) != ""
		}
	}
	if uid == 0 {
		view.Error = "That message could not be found."
		return view
	}
	if s.messages != nil {
		rows := s.neighborRows(ctx, user, folder, page)
		view.HasPrev, view.HasNext, view.PrevURL, view.NextURL = neighborLinks(rows, folder, page, uid, back)
	}
	// MOVE is an account-wide capability, so the list and the open share one
	// answer per invocation through the request memo rather than probing twice.
	view.MoveAvailable = s.memoMoveAvailable(ctx, user)
	if s.opener == nil {
		s.logger.ErrorContext(ctx, "message view: no message source is configured",
			"request_id", RequestID(ctx))
		view.Error = "Opening messages is unavailable."
		return view
	}
	opened, err := s.opener.OpenMessage(ctx, MessageOpenQuery{
		UserID:   user.ID,
		Username: user.Username,
		Password: user.Password,
		Mailbox:  folder,
		UID:      uid,
	})
	if err != nil {
		if errors.Is(err, imap.ErrMessageNotFound) {
			// The envelope row describes a message the server no longer has — a
			// draft another client expunged, which a warm folder never
			// re-validates. Drop the row so the list stops listing it and say so
			// instead of failing every open of it.
			s.forgetGoneMessage(ctx, user, folder, uid, err)
			view.Gone = true
			return view
		}
		s.logger.ErrorContext(ctx, "message view: open message",
			"request_id", RequestID(ctx), "user", user.Username, "folder", folder, "uid", uid, "error", err)
		view.Error = "This message could not be loaded."
		return view
	}
	if opened == nil || opened.Message == nil {
		view.Error = "This message could not be loaded."
		return view
	}
	view.Flagged = opened.Flags&imap.FlagFlagged != 0
	s.applyMessage(ctx, &view, opened.Message, folder, uid, policy, origin, user.BodyPreference == bodyHTML, user.Location, renderCacheKey(user.ID, folder, uid, opened.UIDValidity, policy, origin), renderCacheKeyPersisted(user.ID, folder, uid, policy))
	// The body is decoded here already, so the list's preview line comes for
	// free: no separate fetch is made for a message the user never opens.
	s.storeSnippet(ctx, user.ID, folder, uid, opened.UIDValidity, snippetFromMessage(opened.Message))
	s.applySenderContext(ctx, user, &view, opened.Message.Header.From)
	s.applyInvitation(ctx, user, &view, opened.Message, folder, uid)
	return view
}

// forgetGoneMessage drops the cached row of a message the server no longer
// holds, so the folder's next render — a Back, the realtime poll, any list
// request — stops listing a message that cannot be opened, and tells the open
// pages about it so the list they are holding re-renders now rather than at the
// next hand-made render. A drop that fails is logged and swallowed: the reader
// is already being told the truth about the message, and a row left behind costs
// one more ghost, not a broken page.
func (s *Server) forgetGoneMessage(ctx context.Context, user *AuthUser, folder string, uid uint32, openErr error) {
	s.logger.InfoContext(ctx, "message view: message no longer in the mailbox",
		"request_id", RequestID(ctx), "user", user.Username, "folder", folder, "uid", uid, "error", openErr)
	if s.messages == nil {
		return
	}
	if err := s.messages.ForgetMessage(ctx, user.ID, folder, uid); err != nil {
		s.logger.WarnContext(ctx, "message view: drop the row of a message the server no longer has",
			"request_id", RequestID(ctx), "user", user.Username, "folder", folder, "uid", uid, "error", err)
		return
	}
	s.notifyMailboxChanged(ctx, user, folder, "ghost row dropped")
}

// notifyMailboxChanged publishes a change this server made to a folder on the
// user's update bus, so every stream watching that folder — this tab's list,
// another tab's — announces it like an IDLE event, and each page's elements
// re-fetch the region they show. The bus is the existing path for a list change;
// no IMAP event exists for a row the
// server dropped itself. Published at debug because it is per-change machinery,
// while the decision that produced it is already logged at info by its caller.
func (s *Server) notifyMailboxChanged(ctx context.Context, user *AuthUser, folder, cause string) {
	if s.realtime == nil {
		return
	}
	delivered := s.realtime.Publish(user.Username, updates.Event{Mailbox: folder, Kind: updates.KindExpunge})
	s.logger.DebugContext(ctx, "realtime: published a local mailbox change",
		"request_id", RequestID(ctx), "user", user.Username, "folder", folder, "cause", cause, "delivered", delivered)
}

// applySenderContext fills the header's two sender actions (D24): the search
// that lists everything else this sender wrote, and — only when the address
// book can be read and does not already hold the address — the contacts form
// prefilled with it. A From line with no complete mailbox@host gets neither,
// and an unreachable address book hides the contact action rather than showing
// a link that would fail.
func (s *Server) applySenderContext(ctx context.Context, user *AuthUser, view *MessageView, from []mailparse.Address) {
	view.FromAddress = mailboxAddress(from)
	if view.FromAddress == "" {
		return
	}
	view.FromSearchURL = senderSearchURL(view.FromAddress)
	exists, available := s.contactExists(ctx, user, view.FromAddress)
	if available && !exists {
		view.AddContactURL = addContactURL(view.FromAddress)
	}
}

// renderCacheKey builds the render-cache key for one message under one policy
// and frame origin. The key includes the message identity (user, folder, UID,
// UIDVALIDITY), the remote-image policy, and the frame origin/CSP, so a body
// rendered for one of them is never served for another. UIDVALIDITY guards
// against a folder being recreated and a UID reassigned to a different message.
// The sanitize version is not in the key: RenderCache stamps each entry with it
// and invalidates on a bump.
func renderCacheKey(userID int64, folder string, uid, uidValidity uint32, policy sanitize.RemotePolicy, origin string) string {
	identity := strconv.FormatInt(userID, 10) + "\x00" + folder + "\x00" +
		strconv.FormatUint(uint64(uid), 10) + "\x00" + strconv.FormatUint(uint64(uidValidity), 10)
	return sanitize.RenderCacheKeyWithOrigin(identity, policy, origin)
}

// renderCacheKeyPersisted builds the persisted (second-level) cache key for one
// message. It carries the message identity, the sanitize policy version and the
// remote-image decision. The frame origin is deliberately excluded: it shapes
// only the message-scope CSP wrapper (MessageDocument), not the cached body
// itself, so one persisted body serves every origin. Presence of remote images
// is folded into images_allowed, the blueprint 5.5 key dimension; RemoteAsk and
// RemoteNever render the same blocked body, so both map to false.
func renderCacheKeyPersisted(userID int64, folder string, uid uint32, policy sanitize.RemotePolicy) cache.RenderKey {
	return cache.RenderKey{
		UserID:          userID,
		Mailbox:         folder,
		UID:             uid,
		SanitizeVersion: sanitize.SanitizeVersion,
		ImagesAllowed:   policy == sanitize.RemoteAllow,
	}
}

// neighborLinks finds uid in rows (ordered newest first) and returns the links
// to its neighbours on the same page. The first row has no previous and the
// last has no next, so the nav controls disappear at the page edges. back is
// carried into each neighbour URL so walking prev/next keeps the origin the
// message was opened from.
func neighborLinks(rows []MailMessage, folder string, page int, uid uint32, back string) (hasPrev, hasNext bool, prevURL, nextURL string) {
	for i, m := range rows {
		if m.UID != uid {
			continue
		}
		if i > 0 {
			hasPrev, prevURL = true, messageURL(folder, page, rows[i-1].UID, back)
		}
		if i+1 < len(rows) {
			hasNext, nextURL = true, messageURL(folder, page, rows[i+1].UID, back)
		}
		return
	}
	return
}

// neighborRows reads the cached rows of the folder page a message is being
// opened from, which is where its prev/next links come from. The open renders
// the message fragment alone — the list row's hx-get targets #mail-pane with
// hx-swap="innerHTML", the handler answers it with the "message" template, and
// that fragment carries no list — so only the rows and the MOVE capability are
// read here, not the page model: building the page would ask the account's
// server for the folder tree the destination select needs, which nothing in an
// opened message renders.
//
// A folder the cache holds no index for at all, or one still filling, goes
// through messagePage instead: that cold-syncs it (bounded by coldSyncTimeout,
// so a huge first folder cannot hang the request) and the neighbours a direct
// link to a never-opened folder renders are the ones it always rendered.
func (s *Server) neighborRows(ctx context.Context, user *AuthUser, folder string, page int) []MailMessage {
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
		return s.messagePage(ctx, user, folder, page, listFilter{}).Messages
	}
	if err != nil {
		s.logger.ErrorContext(ctx, "message view: read neighbour rows",
			"request_id", RequestID(ctx), "user", user.Username, "folder", folder, "error", err)
		return nil
	}
	rows := cached.Messages
	if len(rows) > q.PageSize {
		rows = rows[:q.PageSize]
	}
	return rows
}

// applyMessage copies the parsed model into the view, surfacing truncation and
// per-part parse errors instead of swallowing them. preferHTML forces the HTML
// part when the user asked for it (ADR-0008). loc localizes the rendered date.
// cacheKey memoizes the sanitized HTML body through the render cache; persistedKey
// is its Postgres second-level counterpart.
func (s *Server) applyMessage(ctx context.Context, view *MessageView, m *mailparse.Message, folder string, uid uint32, policy sanitize.RemotePolicy, origin string, preferHTML bool, loc *time.Location, cacheKey string, persistedKey cache.RenderKey) {
	view.Subject = m.Header.Subject
	view.From = addressList(m.Header.From)
	view.To = addressList(m.Header.To)
	view.Cc = addressList(m.Header.Cc)
	view.Date = readerDateLabel(m.Header.Date, loc)
	s.applyBody(ctx, view, m, folder, uid, policy, origin, preferHTML, cacheKey, persistedKey)
	applyAttachments(view, m.Attachments, folder, uid)
	view.Truncated = m.Truncated
	for _, e := range m.Errors {
		view.ParseErrors = append(view.ParseErrors, e.Error())
	}
}

// applyBody selects the body to show: the decoded plain part when present,
// otherwise — with the plain preference — the extracted text of the HTML part,
// and with the HTML preference the sanitized, remote-content-processed HTML
// part. ADR-0008 makes plain the preference whenever a message carries both,
// unless the user's setting forces HTML. Remote images are blocked per policy
// and cid references resolve to same-origin part URLs. cacheKey memoizes the
// HTML body in memory; persistedKey is the same render in the Postgres
// second-level cache.
func (s *Server) applyBody(ctx context.Context, view *MessageView, m *mailparse.Message, folder string, uid uint32, policy sanitize.RemotePolicy, origin string, preferHTML bool, cacheKey string, persistedKey cache.RenderKey) {
	if m.Plain != "" && !(preferHTML && m.HTML != "") {
		view.Body = m.Plain
		return
	}
	if m.HTML == "" {
		return
	}
	if !preferHTML {
		// No usable plain part and the reader asked for plain: show the text of
		// the HTML part rather than the frame their setting did not ask for.
		// SRCDoc stays empty, so the template takes its <pre> branch. A body
		// with no text at all (an image-only message) would render an empty
		// plain view, so it keeps the frame instead of losing its one content.
		if text := plainBodyText(m.HTML); text != "" {
			view.Body = text
			return
		}
	}
	s.renderHTMLBody(ctx, view, m, folder, uid, policy, origin, cacheKey, persistedKey)
}

// plainBodyText is the plain-text view of an HTML-only body: the part's visible
// text — htmlText skips the head, the stylesheets and the scripts — with every
// whitespace run collapsed to one space the way snippetText flattens a preview.
// It is not a snippet: the body is neither capped nor quote-trimmed, and it
// arrives here as text, so the template's automatic escaping into the <pre> has
// no markup to preserve and none can be reintroduced.
func plainBodyText(doc string) string {
	return strings.Join(strings.Fields(htmlText(doc)), " ")
}

// messageRenderArgs is the typed argument for the message.render hook. It
// carries the raw, not-yet-sanitized HTML body so a hook can rewrite it; the
// sanitizer and the sandboxed message iframe's CSP remain the security
// boundary, so a hook is exactly as trusted as the rest of the server.
// Returning Abort suppresses the HTML render, leaving the plain part as the
// only body.
type messageRenderArgs struct {
	Folder string
	UID    uint32
	HTML   string
}

// renderHTMLBody runs the message.render hook, then sanitizes the HTML part
// through the render cache and wraps it in the sandboxed frame's own document,
// recording whether remote images were blocked. The hook runs first so it can
// rewrite the body; a rewritten body is folded into the cache key so a cached
// entry for the original body is never served. A rewritten body is kept in the
// in-memory cache only: it is not the message's canonical render, so persisting
// it would let a later un-hooked open read the hook's output.
func (s *Server) renderHTMLBody(ctx context.Context, view *MessageView, m *mailparse.Message, folder string, uid uint32, policy sanitize.RemotePolicy, origin string, cacheKey string, persistedKey cache.RenderKey) {
	args := messageRenderArgs{Folder: folder, UID: uid, HTML: m.HTML}
	if out := plugins.Dispatch(s.hooks, ctx, plugins.HookMessageRender, &args); out.Abort {
		// Abort suppresses the HTML frame. When the message also carries a
		// plain part, show that instead of an empty body; with no plain part
		// the body is left empty, matching the hook contract.
		view.Body = m.Plain
		return
	}
	hooked := args.HTML != m.HTML
	if hooked {
		sum := sha256.Sum256([]byte(args.HTML))
		cacheKey += ":" + hex.EncodeToString(sum[:8])
	}
	part := func(section string) string {
		return partURL(folder, uid, section)
	}
	var entry sanitize.RenderEntry
	if hooked {
		entry = s.renders.Render(cacheKey, args.HTML, m.InlineCID, policy, part)
	} else {
		entry = s.renderCached(ctx, cacheKey, persistedKey, args.HTML, m.InlineCID, policy, part)
	}
	body, remoteBlocked := entry.Body, entry.Blocked
	// Wrap the sanitized body in the sandboxed frame's own document, which
	// points external links at the leave warning and carries the message-scope
	// CSP. It operates on already-sanitized HTML, so javascript: has already
	// been removed. The warning returns to this message view, so the link
	// carries it as the back parameter.
	// The dark-mail decision (ticket 18) is made once, on the render that produced
	// the entry, and carried on it: the frame marker, the toggle control below and
	// the cached frame document are all derived from that one answer. args.HTML is
	// the raw part, which is the last point a color-scheme meta tag or a
	// prefers-color-scheme rule exists: the policy drops both elements, so the
	// sanitized body could not answer the question.
	view.DarkFilter = view.darkOverride.filter(view.darkMail, entry.SelfDark)
	view.DarkToggleURL, view.DarkToggleLabel = darkToggle(folder, pageOfMessage(view), uid, view.BackURL, view.DarkFilter)
	view.SRCDoc = s.frameCached(cacheKey, folder, uid, view, body, policy, origin)
	if !remoteBlocked {
		return
	}
	switch policy {
	case sanitize.RemoteNever:
		view.RemoteNever = true
	default:
		view.RemoteBlocked = true
		view.RemoteURL = loadImagesURL(folder, pageOfMessage(view), uid, view.BackURL)
	}
}

// renderCached returns the cached render for doc, consulting the in-memory
// render cache (L1) and then the persisted render cache (L2) before
// re-sanitizing. A hit at either level is promoted into L1, so the next open is
// served from memory. A miss is sanitized once and written back to both levels;
// a store error is logged and treated as a miss, so a broken cache never fails
// a message view.
//
// The persisted entry carries the body and the blocked flag only, so an L2 hit
// pays the dark scan once, here, while it warms L1: every later open reads the
// answer off the entry instead of scanning the part again.
func (s *Server) renderCached(ctx context.Context, cacheKey string, persistedKey cache.RenderKey, doc string, inlineCID map[string]string, policy sanitize.RemotePolicy, part func(section string) string) sanitize.RenderEntry {
	if e, ok := s.renders.Get(cacheKey); ok {
		return e
	}
	if s.renderStore != nil {
		e, ok, err := s.renderStore.Get(ctx, persistedKey)
		switch {
		case err != nil:
			s.logger.WarnContext(ctx, "render cache: read persisted render",
				"request_id", RequestID(ctx), "error", err)
		case ok:
			entry := sanitize.NewRenderEntry(doc, e.Body, e.Blocked)
			s.renders.Put(cacheKey, entry)
			return entry
		}
	}
	body, blocked := sanitize.RenderBody(doc, inlineCID, policy, part)
	entry := sanitize.NewRenderEntry(doc, body, blocked)
	s.renders.Put(cacheKey, entry)
	if s.renderStore != nil {
		if err := s.renderStore.Put(ctx, persistedKey, cache.RenderEntry{Body: body, Blocked: blocked}); err != nil {
			s.logger.WarnContext(ctx, "render cache: persist render",
				"request_id", RequestID(ctx), "error", err)
		}
	}
	return entry
}

// frameCached wraps a sanitized body in the sandboxed frame document, serving a
// cached frame when the same body, policy, origin, dark answer and return path
// were wrapped before. Building the document is a parse plus four tree walks plus
// a serialize of the whole body, so at the part cap it cost more than the
// sanitize it wrapped, on every open that hit the body cache (ticket 12).
//
// The frame is stored in the same bounded cache under a key extended with its own
// two inputs, so the version stamping and the LRU bound are the ones the body
// cache already had. An evicted frame is rebuilt, never served wrong: the key
// names every input the document depends on.
func (s *Server) frameCached(cacheKey, folder string, uid uint32, view *MessageView, body string, policy sanitize.RemotePolicy, origin string) string {
	key := sanitize.FrameKey(cacheKey, view.DarkFilter, view.BackURL)
	if e, ok := s.renders.Get(key); ok {
		return e.Body
	}
	doc := sanitize.MessageDocument(body, sanitize.MessageScopeCSP(origin, policy == sanitize.RemoteAllow),
		sanitize.FrameOptions{Back: messageURL(folder, pageOfMessage(view), uid, view.BackURL), DarkFilter: view.DarkFilter})
	s.renders.Put(key, sanitize.RenderEntry{Body: doc})
	return doc
}

// pageOfMessage returns the page the opened message belongs to, defaulting to
// the first page so a missing page never yields a page=0 link.
func pageOfMessage(view *MessageView) int {
	if view.Page < 1 {
		return 1
	}
	return view.Page
}

// applyAttachments copies the parsed attachments into the view, giving each a
// same-origin download URL. A part with no section cannot be addressed and is
// skipped rather than rendered as a dead link.
func applyAttachments(view *MessageView, attachments []mailparse.Attachment, folder string, uid uint32) {
	for _, att := range attachments {
		section := sectionPath(att.Section)
		if section == "" {
			continue
		}
		name := att.Filename
		if name == "" {
			name = fallbackFilename(att.ContentType)
		}
		view.Attachments = append(view.Attachments, AttachmentView{
			Filename:    name,
			ContentType: att.ContentType,
			Size:        humanSize(att.Size),
			Inline:      att.Inline,
			URL:         attachmentURL(folder, uid, section),
		})
	}
}

// attachmentURL builds the same-origin download link for one part of a message.
func attachmentURL(folder string, uid uint32, section string) string {
	v := url.Values{}
	v.Set("folder", folder)
	v.Set("uid", strconv.FormatUint(uint64(uid), 10))
	v.Set("section", section)
	return "/mail/message/attachment?" + v.Encode()
}

// sectionPath renders an IMAP part path as its dotted label, e.g. [1, 3] ->
// "1.3". It returns "" for a part with no path.
func sectionPath(path []int) string {
	if len(path) == 0 {
		return ""
	}
	labels := make([]string, len(path))
	for i, n := range path {
		labels[i] = strconv.Itoa(n)
	}
	return strings.Join(labels, ".")
}

// fallbackFilename names a part that carried no filename, guessing an extension
// from its media type so the download still opens usably.
func fallbackFilename(contentType string) string {
	if exts, err := mime.ExtensionsByType(contentType); err == nil && len(exts) > 0 {
		return "attachment" + exts[0]
	}
	return "attachment"
}

// loadImagesURL is the click-to-load endpoint for one message. back keeps the
// re-rendered view's Back link pointing at the list or results it came from.
func loadImagesURL(folder string, page int, uid uint32, back string) string {
	v := url.Values{}
	v.Set("folder", folder)
	v.Set("page", strconv.Itoa(page))
	v.Set("uid", strconv.FormatUint(uint64(uid), 10))
	if back != "" {
		v.Set("back", back)
	}
	return "/mail/message/images?" + v.Encode()
}

// requestOrigin returns the request's own scheme and host as "scheme://host".
// The sandboxed message frame has an opaque origin, so its CSP cannot use the
// 'self' token and must name this origin explicitly. X-Forwarded-Proto is
// honored (for a TLS-terminating proxy) only when the transport peer is a
// configured trusted proxy — the same rule X-Forwarded-For follows — so a
// direct client cannot spoof the scheme. Only http and https are accepted, and
// the host always comes from the request, so even a trusted proxy's header can
// never point the policy at a different host.
//
// The host is trusted verbatim, with no allowlist, and that is deliberate
// (sanitization review P2-4). A client that reaches the server directly with
// Host: evil.example gets a frame CSP naming http://evil.example, and the impact
// is self-inflicted only: that CSP governs the requester's own frame document,
// it cannot widen anyone else's policy, and the render cache key includes the
// origin (renderCacheKey), so one origin's render is never served for another.
// The requester loses its own inline images rather than gaining anything — the
// body's root-relative /mail/message/part URLs resolve against the real page
// origin, so the mismatched CSP blocks exactly those fetches. Validating would
// be better only if there were a configured list of names to validate against;
// there is not. server.base_url is a single canonical URL (config.Server), not
// an allowlist, and is not consulted here. What would change this: a deployment
// behind a proxy that fixes Host, or a future ticket that derives an allowlist
// from server.base_url.
func (s *Server) requestOrigin(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if s.peerIsTrustedProxy(r) {
		if proto := r.Header.Get("X-Forwarded-Proto"); proto == "http" || proto == "https" {
			scheme = proto
		}
	}
	return scheme + "://" + r.Host
}

// dateLabel renders the decoded message date, or an empty string when the
// header carried no usable date. A non-nil loc renders it in the user's
// timezone.
func dateLabel(d time.Time, loc *time.Location) string {
	if d.IsZero() {
		return ""
	}
	if loc != nil {
		d = d.In(loc)
	}
	return d.Format("2006-01-02 15:04")
}

// readerDateLabel renders the reader's From line date in the calendar-day form
// the list uses (AgeLabel's long form) followed by the clock time, so the meta
// line reads "From Alice <alice@example.test> · Mar 4, 2026, 05:06" instead of an
// ISO stamp (v1.9 ticket 07, F7). The year is always spelled out: the reader is
// the one place the full timestamp is authoritative, and AgeLabel's elision
// exists to keep a list column narrow.
func readerDateLabel(d time.Time, loc *time.Location) string {
	if d.IsZero() {
		return ""
	}
	if loc != nil {
		d = d.In(loc)
	}
	return d.Format("Jan 2, 2006, 15:04")
}

// mailboxAddress returns the first complete address in addrs as bare
// mailbox@host, the form the search and the address book both match on. An
// entry with a display name but no host has nothing to match, so it is skipped
// rather than carrying half an address into a link.
func mailboxAddress(addrs []mailparse.Address) string {
	for _, a := range addrs {
		if a.Mailbox == "" || a.Host == "" {
			continue
		}
		return a.Mailbox + "@" + a.Host
	}
	return ""
}

// senderSearchURL opens the dedicated search page (ticket 09) filtered to one
// sender. The scope is written explicitly as all folders, because a message
// answers "what else has this person sent me?" across every mailbox, not just
// the folder it happens to be filed in.
func senderSearchURL(address string) string {
	v := url.Values{}
	v.Set("from", address)
	v.Set("scope", string(searchScopeAll))
	return "/mail/search?" + v.Encode()
}

// addContactURL opens the contacts page with the new-contact form prefilled
// with address. handleContacts reads the parameter and fills Emails.
func addContactURL(address string) string {
	return "/contacts?email=" + url.QueryEscape(address)
}

// addressList renders decoded addresses as "Name <mailbox@host>" joined by
// commas.
func addressList(addrs []mailparse.Address) string {
	if len(addrs) == 0 {
		return ""
	}
	parts := make([]string, len(addrs))
	for i, a := range addrs {
		parts[i] = addressLine(a)
	}
	return strings.Join(parts, ", ")
}

// addressLine renders one decoded address, dropping the angle brackets when
// there is no display name.
func addressLine(a mailparse.Address) string {
	addr := a.Mailbox
	if a.Host != "" {
		if addr != "" {
			addr += "@" + a.Host
		} else {
			addr = a.Host
		}
	}
	switch {
	case a.Name != "" && addr != "":
		return a.Name + " <" + addr + ">"
	case a.Name != "":
		return a.Name
	default:
		return addr
	}
}
