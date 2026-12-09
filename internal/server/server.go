// Package server wires the HTTP surface: the stdlib method+path mux, the
// baseline middleware chain, and the handlers that render pages through
// internal/web. Later tickets add the routes; this ticket establishes the
// server, the middleware chain, and the placeholder entry page.
package server

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/cache"
	"git.assilvestrar.club/lourenco/squaresphere/internal/plugins"
	"git.assilvestrar.club/lourenco/squaresphere/internal/push"
	"git.assilvestrar.club/lourenco/squaresphere/internal/sanitize"
	"git.assilvestrar.club/lourenco/squaresphere/internal/undo"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// DraftStore is the account's saved compose draft: one marker-tagged message in
// the \Drafts folder that a save replaces, a resume reads back, and a discard
// deletes. It is a seam: handler tests substitute a fake, and the production
// PoolDraftSaver goes through the per-user connection registry.
type DraftStore interface {
	// SaveDraft replaces the account's saved draft with raw. userID keys the
	// envelope-cache rows the replaced draft leaves behind.
	SaveDraft(ctx context.Context, userID int64, username, password string, raw []byte) error
	// LoadDraft returns the raw saved draft, nil when the account has none.
	LoadDraft(ctx context.Context, username, password string) ([]byte, error)
	// DiscardDraft deletes the account's saved draft.
	DiscardDraft(ctx context.Context, userID int64, username, password string) error
}

// Server owns the route table and the dependencies handlers render with.
type Server struct {
	logger   *slog.Logger
	render   *web.Renderer
	mux      *http.ServeMux
	auth     AuthConfig
	folders  FolderSource
	drafts   DraftStore
	messages MessageStore
	opener   MessageSource
	search   SearchStore

	// actions performs the message view's delete and star mutations. Nil means
	// the server renders no delete or star control.
	actions MessageActions

	// bulk performs the list's batch flag and delete mutations. Nil means the
	// server renders no selection column and no action bar.
	bulk BulkActions

	// moveProbe reports whether the account's IMAP server advertises MOVE (RFC
	// 6851). Nil means no capability is offered: the list renders no move control
	// and the attention actions stay hidden.
	moveProbe MoveProbe

	// attentionFolders ensures the two attention folders exist on first use
	// (v1.5 ticket 08). Nil means an attention request reports that the folder
	// could not be created instead of moving messages nowhere.
	attentionFolders AttentionFolderCreator

	// undo is the per-account stack of reversible actions a toast can take back.
	// It is never nil: New supplies the default (50 entries, 30 seconds), and the
	// entries prune themselves on access, so an idle server holds no timer.
	undo *undo.Stack
	// undoMove performs the inverse of a completed move. Nil means the server
	// offers no undo at all: no toast is shown, and every action stays one-way.
	undoMove UndoMover

	// probe reports whether the storage backend answers, for the readiness
	// endpoint. Nil means readiness consults no dependency.
	probe HealthProbe

	maxMessageSize int64
	maxAttachments int

	// parts serves inline cid images; remotePolicy is the server-wide default
	// when the user has no per-user preference.
	//
	// partBudget overrides partWriteChunkBudget's production ten seconds so a
	// test can prove a stalled reader is released without waiting the full
	// budget. Zero means the production value (see partWriteBudget).
	partBudget   time.Duration
	parts        PartSource
	remotePolicy sanitize.RemotePolicy

	// renders memoizes sanitized message bodies, keyed by message identity,
	// remote-image policy and frame origin, so a repeated open does not
	// re-sanitize. It is never nil: New supplies a bounded default.
	renders *sanitize.RenderCache

	// renderStore is the persisted, second-level render cache: a cold renders
	// (after a restart) is filled from it before re-sanitizing. Nil disables
	// the second level, leaving only the in-memory cache.
	renderStore RenderStore

	// snippets backfills the envelope cache's preview line when a message the
	// handler already opened has a body. Nil means no write-back: the list then
	// renders subject-only, which is the state every unopened row is in anyway.
	snippets SnippetStore

	// realtimeWait overrides the stream's heartbeat interval. It is unexported and
	// set only by withRealtimeHeartbeat in tests, so a stream test can prove the
	// handler's deadline behaviour without waiting the production 15 s. Zero
	// means defaultRealtimeHeartbeat.
	realtimeWait time.Duration

	// realtime owns the per-user IDLE watchers the SSE stream endpoint drives.
	realtime *WatcherManager

	// pushStore and pushSender are the Web Push subscription surface and the
	// delivery seam (ADR-0031, ticket 6). A nil store answers the subscribe
	// route with the feature-off notice, and no reminder sweep is wired.
	pushStore     push.Store
	pushSender    push.Sender
	pushPublicKey string

	// sender submits composed messages over SMTP. A nil sender answers the send
	// route with "sending is unavailable".
	sender Sender

	// sent files the \Sent copy and clears the saved draft after a successful
	// send. A nil filer still sends mail but files no copy.
	sent SentFiler

	// sendGate suppresses a duplicate send for an account while one is already
	// in flight, so a double-click cannot transmit the same message twice.
	sendGate sendGate

	// settings persists per-user UI preferences (ticket 37). Nil serves the
	// built-in defaults and refuses saves.
	settings SettingsStore

	// contacts builds per-user CardDAV address books (ticket 16). Nil serves
	// the contacts page as unavailable and offers no compose autocomplete.
	contacts ContactStoreFactory
	// calendar builds per-user CalDAV calendars (ticket 09). Nil serves the
	// calendar as unavailable and offers no event CRUD.
	calendar CalendarStoreFactory
	// calendarPrefs persists the per-user calendar legend visibility and colour
	// (ticket 09). Nil keeps every calendar visible with its palette colour.
	calendarPrefs CalendarPrefStore
	// identities persists the per-user send-as identities (tickets 17, 18). Nil
	// offers only the session account's own address and refuses edits.
	identities IdentityStore

	// hooks is the typed hook bus the plugin seams dispatch through
	// (ADR-0004). It is always non-nil: New builds one so a seam never has to
	// nil-check.
	hooks *plugins.Bus

	// revalidateMu guards revalidated, the per-user-folder stamps the warm-cache
	// backoff reads. See messages_revalidate.go.
	revalidateMu sync.Mutex
	revalidated  map[revalidateKey]time.Time
	// nowFunc is the clock that backoff reads. Nil uses the wall clock; a test
	// substitutes one to walk past the interval without sleeping.
	nowFunc func() time.Time
}

// Option configures optional Server dependencies.
type Option func(*Server)

// WithAuth supplies the login/logout dependencies. A server built without it
// still serves the unauthenticated pages; the guarded routes have nothing to
// authenticate against.
//
// The failure counter is wrapped rather than used bare: the login limiter counts
// in the durable store while it answers and in an in-process fallback while it
// does not (see fallbackFailureCounter), so a store outage degrades the lockout
// instead of suspending it.
func WithAuth(cfg AuthConfig) Option {
	return func(s *Server) {
		s.auth = cfg
		s.auth.Failures = newFailureCounter(s.logger, cfg.Failures)
	}
}

// WithRealtime supplies the per-user IDLE watcher lifecycle the SSE stream
// endpoint subscribes through. A server built without it serves no realtime
// updates; the stream endpoint then holds an open, silent stream.
func WithRealtime(m *WatcherManager) Option {
	return func(s *Server) { s.realtime = m }
}

// WithPush supplies the Web Push subscription store, the delivery seam and the
// public key a subscription must be created with. A server built without it
// answers the subscribe route with the feature-off notice and runs no reminder
// sweep.
func WithPush(store push.Store, sender push.Sender, publicKey string) Option {
	return func(s *Server) { s.pushStore, s.pushSender, s.pushPublicKey = store, sender, publicKey }
}

// WithPushIf is WithPush gated on enabled, so an unconfigured deployment
// wires nothing: the settings page reports the feature off and the subscribe
// endpoint refuses, instead of accepting a subscription no sweep would serve.
// The no-op option is a valid Option — Option is a func(*Server).
func WithPushIf(enabled bool, store push.Store, sender push.Sender, publicKey string) Option {
	if !enabled {
		return func(*Server) {}
	}
	return WithPush(store, sender, publicKey)
}

// WithRenderCache supplies the sanitized-body cache the message view renders
// through. A server built without it uses a bounded default cache; a nil cache
// is ignored.
func WithRenderCache(cache *sanitize.RenderCache) Option {
	return func(s *Server) {
		if cache != nil {
			s.renders = cache
		}
	}
}

// RenderStore is the persisted render-cache seam: the Postgres message_render
// table that survives a restart. It is the second level behind the in-memory
// sanitize.RenderCache, so a cold first level is filled from it instead of
// re-sanitizing. A nil store disables the second level.
type RenderStore interface {
	// Get returns the persisted render for key, reporting ok=false on a miss.
	Get(ctx context.Context, key cache.RenderKey) (cache.RenderEntry, bool, error)
	// Put stores e under key, replacing any render already cached for it.
	Put(ctx context.Context, key cache.RenderKey, e cache.RenderEntry) error
}

// WithRenderStore supplies the persisted render cache consulted behind the
// in-memory one. A server built without it uses only the in-memory cache.
func WithRenderStore(store RenderStore) Option {
	return func(s *Server) { s.renderStore = store }
}

// SnippetStore is the write half of the envelope cache's snippet column: the
// preview a list row renders after the subject. The message-open path backfills
// it from a body it has already decoded, so the cache never fetches a body of
// its own and a row that is never opened stays subject-only.
// cache.EnvelopeStore satisfies it.
type SnippetStore interface {
	// SetSnippet stores snippet for the envelope keyed by
	// (userID, mailbox, uidValidity, uid) and reports how many rows it changed.
	// A write of the value the row already holds changes none, which is what
	// keeps a repeat open from taking the write lock.
	SetSnippet(ctx context.Context, userID int64, mailbox string, uidValidity, uid uint32, snippet string) (int64, error)
}

// WithSnippetStore supplies the envelope cache the message view backfills its
// preview line into. A server built without it renders no preview: the list is
// then subject-only, with no other change.
func WithSnippetStore(store SnippetStore) Option {
	return func(s *Server) { s.snippets = store }
}

// New builds the server and registers its routes. static is the vendored asset
// tree served under /static/; pass nil to disable static serving in tests.
func New(logger *slog.Logger, renderer *web.Renderer, static fs.FS, opts ...Option) *Server {
	s := &Server{
		logger:  logger,
		render:  renderer,
		mux:     http.NewServeMux(),
		renders: sanitize.NewRenderCache(0, 0),
		hooks:   plugins.NewBus(),
		undo:    undo.NewStack(undo.DefaultMaxSize, undo.DefaultTimeout),
	}
	for _, opt := range opts {
		opt(s)
	}
	// The layout's header draws the session controls from the Shell, so the
	// renderer is told where a request's session is: the same AuthUser
	// requireAuth attaches, read here once instead of every surface restating it
	// in its own view model. A request with no user (the sign-in card, the leave
	// warning, the error page) states ChromeNone and draws no bar to fill.
	//
	// A caller may state no renderer at all (the route-table tests register
	// routes and render nothing), so the source is wired only when there is one.
	if renderer != nil {
		renderer.SetSessionSource(func(ctx context.Context) (web.Session, bool) {
			user, ok := UserFromContext(ctx)
			if !ok {
				return web.Session{}, false
			}
			// Theme rides the session because the layout renders it on the
			// document root: the palette choice belongs to the response, not to
			// any one surface (ADR-0032).
			return web.Session{User: user.Username, CSRFToken: user.CSRFToken, Theme: user.Theme}, true
		})
	}
	s.routes(static)
	return s
}

// Handler returns the mux wrapped in the baseline middleware chain: logging
// (which assigns the request id) outermost, then panic recovery, which logs
// that id, then security headers, then the body cap that bounds every route.
func (s *Server) Handler() http.Handler {
	return Chain(
		s.mux,
		Logging(s.logger),
		Recover(s.logger, s.render),
		SecurityHeaders,
		BodyLimit(s.composeRequestLimit()),
	)
}
