// Command squaresphere is the entrypoint for the self-hosted webmail server.
//
// It loads and validates the configuration at startup so that a bad
// configuration fails fast, before any listener or connection is opened, then
// opens the configured storage backend, wires the login dependencies (session
// repository, password vault, IMAP authenticator) and serves the HTTP surface.
// Further IMAP/SMTP wiring is added by later tickets.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/addressbook"
	"git.assilvestrar.club/lourenco/squaresphere/internal/auth"
	"git.assilvestrar.club/lourenco/squaresphere/internal/calendar"
	"git.assilvestrar.club/lourenco/squaresphere/internal/config"
	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
	"git.assilvestrar.club/lourenco/squaresphere/internal/push"
	"git.assilvestrar.club/lourenco/squaresphere/internal/server"
	"git.assilvestrar.club/lourenco/squaresphere/internal/session"
	"git.assilvestrar.club/lourenco/squaresphere/internal/smtp"
	"git.assilvestrar.club/lourenco/squaresphere/internal/storage"
	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// configEnv names the environment variable that points at the TOML config
// file. An empty value means "defaults plus environment overrides only".
const configEnv = "SQUARESPHERE_CONFIG"

// startupTimeout bounds the database connection check performed at startup.
const startupTimeout = 10 * time.Second

// Listener bounds. net/http's ReadTimeout, WriteTimeout and IdleTimeout default
// to zero, which means "wait forever": a client that opens a connection and
// dribbles a body, or one that holds an idle socket, pins a goroutine and a file
// descriptor until the peer goes away.
const (
	// readHeaderTimeout bounds the request line and headers, so a slowloris
	// connection cannot hold a slot by sending one header byte per second.
	readHeaderTimeout = 10 * time.Second

	// readTimeout bounds the whole request including its body. It has to cover
	// the largest legitimate upload: a compose POST carries the message and its
	// attachments as multipart, capped by limits.max_message_size (25 MiB by
	// default), so five minutes is a floor of roughly 0.7 Mbit/s of client
	// uplink. It also exceeds the realtime stream's write budget, so a stream
	// holding a connection open is never cut by the previous request's deadline.
	readTimeout = 5 * time.Minute

	// idleTimeout closes a kept-alive connection that has sent no new request.
	// It is comfortably above the realtime stream's heartbeat cadence, so a
	// parked mail page reusing its connection is never treated as idle. (A live
	// stream holds its own connection in the write phase, where IdleTimeout
	// does not apply.)
	idleTimeout = 2 * time.Minute

	// maxHeaderBytes bounds the request line plus headers. Cookies are the only
	// large part of this app's headers, and they are far under 32 KiB.
	maxHeaderBytes = 32 << 10

	// realtimeWriteBudget restates internal/server's realtimeWriteBudget, the
	// longest any single write to the /mail/events stream may take. It is
	// restated here because the listener's timeouts must stay outside it (see
	// readTimeout and writeTimeout).
	realtimeWriteBudget = 40 * time.Second

	// writeTimeout is the backstop for every response that does not arm a
	// deadline of its own. net/http counts it absolutely from the end of the
	// request headers, not from the last successful write, so it has to clear the
	// slowest legitimate response that keeps it. The two longest are a page render
	// waiting on a cold folder sync — internal/server's coldSyncTimeout is 60 s —
	// and a compose send, which is the 30 s SMTP timeout plus the \Sent append.
	// Two minutes is the first round value above both, and it is what a stalled
	// reader of an ordinary page is cut by. See newHTTPServer for the three paths
	// that override it.
	writeTimeout = 2 * time.Minute

	// shutdownGrace bounds the drain on SIGTERM/SIGINT: an in-flight send, an
	// attachment stream or a page render gets up to 15 s to finish, and an SSE
	// stream still holding its response is closed when the grace window expires
	// rather than delaying every restart indefinitely. The browser's extension
	// reconnects against the restarted process.
	shutdownGrace = 15 * time.Second
)

// The three responses that legitimately take longer than writeTimeout arm their
// own deadline from their handler through http.ResponseController.
// SetWriteDeadline, which replaces the server-level deadline on the connection:
//
//   - /mail/events re-arms a per-write budget before every write (internal/
//     server's realtimeWriteBudget), so a stream running indefinitely is never
//     cut by this number.
//   - attachment and message-part streaming refreshes a per-chunk deadline after
//     every successful write (internal/server's partWriteChunkBudget), so a
//     download over a slow link is bounded by progress, not by a clock that
//     started with the response.
//   - /static/ takes one absolute deadline for the whole file
//     (staticWriteDeadline), which is right for an asset of a few hundred KiB.
//
// Everything else — pages, fragments, form posts, /healthz — inherits the
// backstop, which is what closes the stalled-writer class for them.

// maintenanceInterval is how often the background sweeper removes expired
// sessions and long-stale failed-login windows. It is far longer than the
// rate-limit window, so it never contends with an in-force lockout.
const maintenanceInterval = time.Hour

// renderCacheRetention is how long a persisted render may sit unused before the
// sweep removes it. It is a backstop, not the primary lifecycle: a render is
// deleted with the envelope it describes, so only a row whose envelope vanished
// by a path the delete seams do not see can reach this bound. A month is long
// enough that a message opened repeatedly across a holiday keeps its body and
// short enough that an orphan cannot accumulate; the table it bounds holds up to
// a mebibyte per row.
const renderCacheRetention = 30 * 24 * time.Hour

// renderCachePurgeBatch bounds one render DELETE, so the sweep stays the small,
// indexed statement the other maintenance steps are.
const renderCachePurgeBatch = 500

// version is the build version, injected at release time with
// -ldflags "-X main.version=<tag>". It stays "dev" for local builds.
var version = "dev"

// imapClientConfig builds the IMAP dial configuration: the server coordinates
// plus the client identity the connections announce when the server advertises
// RFC 2971's ID (ADR-0031). One helper, so the auth probe, the connection
// registry and the IDLE watchers announce the same identity.
func imapClientConfig(cfg *config.Config, level slog.Level) imap.Config {
	wire := imap.Config{
		Host: cfg.IMAP.Host,
		Port: cfg.IMAP.Port,
		ID:   imap.IDData{Name: "squaresphere", Version: version},
	}
	if level == slog.LevelDebug {
		// At debug the IMAP wire itself is part of the diagnostic surface: the
		// 2026-12-09 desync incident ended at "which exact bytes", which needs
		// the raw exchange. The writer redacts LOGIN/AUTHENTICATE arguments.
		wire.WireDebug = imap.NewWireDebugWriter()
	}
	return wire
}

// wantsVersion reports whether args ask the process to print its version and
// exit. It is separated from main so it can be unit-tested.
func wantsVersion(args []string) bool {
	return len(args) > 0 && (args[0] == "-version" || args[0] == "--version")
}

func main() {
	if wantsVersion(os.Args[1:]) {
		fmt.Fprintln(os.Stdout, version)
		return
	}

	// SIGTERM (systemd stop, container stop) and SIGINT (Ctrl-C) cancel ctx,
	// which stops the listener accepting and drains what is in flight before the
	// defers below tear the dependencies down in reverse order.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx); err != nil {
		if !logSchemaTooNew(slog.Default(), err) {
			slog.Error("squaresphere failed", "error", err)
		}
		os.Exit(1)
	}
}

// run wires the process and serves it until ctx is cancelled. Startup failures
// are returned rather than exits, so every deferred Close runs: the registry, the
// watcher manager, the maintenance loop and the storage backend are released in
// dependency order instead of being cut by os.Exit.
func run(ctx context.Context) error {
	cfg, err := config.Load(os.Getenv(configEnv))
	if err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}

	// The default logger is what every package's slog.Debug calls reach, so the
	// configured level is installed before anything else runs: at info a per-
	// command or per-message record is dropped, at debug the same record (such as
	// the pool health sample) is kept, and Load has already rejected anything
	// that is not one of the four names.
	level, err := cfg.Log.SlogLevel()
	if err != nil {
		return fmt.Errorf("configure logger: %w", err)
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})))

	renderer, err := web.New(squaresphere.Templates())
	if err != nil {
		return fmt.Errorf("parse templates: %w", err)
	}

	vault, err := session.NewVault(cfg.Session)
	if err != nil {
		return fmt.Errorf("build session password vault: %w", err)
	}

	startupCtx, cancelStartup := context.WithTimeout(ctx, startupTimeout)
	defer cancelStartup()
	backend, err := storage.Open(startupCtx, storage.Config{
		Driver:      cfg.Storage.Driver,
		AutoMigrate: cfg.Storage.AutoMigrate,
		Postgres: storage.PostgresConfig{
			DSN:      cfg.Postgres.DSN,
			MaxConns: cfg.Postgres.MaxConns,
			MinConns: cfg.Postgres.MinConns,
		},
		SQLite: storage.SQLite{Path: cfg.SQLite.Path},
	})
	if err != nil {
		return fmt.Errorf("open storage: %w", err)
	}
	defer backend.Close()

	registry, err := imap.NewRegistry(
		imapClientConfig(cfg, level),
		imap.RegistryOptions{Pool: imap.PoolOptions{MaxConns: cfg.IMAP.PoolSize}},
	)
	if err != nil {
		return fmt.Errorf("build connection registry: %w", err)
	}
	defer registry.Close()

	// The realtime UI's per-user IDLE watchers, feeding the /mail/events
	// stream. Each user holds a live watcher on INBOX plus the folder the
	// browser currently views, capped so the user's IDLE connections stay inside
	// the connection budget.
	realtimeWatchers := server.NewWatcherManager(
		server.NewIMAPWatcherFactory(
			imapClientConfig(cfg, level),
			imap.WatcherOptions{},
		),
		server.WatcherManagerOptions{
			MaxWatchersPerUser: server.DefaultMaxWatchersPerUser,
			Logger:             slog.Default(),
		},
	)
	defer realtimeWatchers.Close()

	// The SMTP submission transport the compose send route drives, using each
	// user's session password.
	smtpTransport := smtp.NewClient(smtp.Config{
		Host:           cfg.SMTP.Host,
		Port:           cfg.SMTP.Port,
		TLSMode:        cfg.SMTP.TLSMode,
		DialTimeout:    cfg.SMTP.DialTimeout.Std(),
		Timeout:        cfg.SMTP.Timeout.Std(),
		MaxMessageSize: cfg.Limits.MaxMessageSize,
		MaxRecipients:  cfg.Limits.MaxRecipients,
	})

	// The envelope cache serves both the list (MessageStore) and the message
	// view's delete/star mutations (MessageActions), so one instance is wired to
	// both seams.
	messages := server.NewCachedMessageStore(registry, backend.Index, backend.Envelopes)

	// One folder source serves the sidebar and the attention folders' first-use
	// CREATE (v1.5 ticket 08), so both borrow the same pooled connections.
	folders := server.NewPoolFolderSource(registry)

	srv := server.New(slog.Default(), renderer, squaresphere.Static(),
		server.WithHealthProbe(backend),
		server.WithFolders(folders),
		server.WithAttentionFolders(folders),
		server.WithDraftStore(server.NewPoolDraftSaver(registry, messages)),
		server.WithMessages(messages),
		server.WithMessageActions(messages),
		server.WithBulkActions(messages),
		// The mover POST /undo/{id} reverses through (ticket 05). The same cached
		// store that performs the move performs its inverse, so a move's undo
		// toast has somewhere to go.
		server.WithUndoMover(messages),
		// MOVE capability detection (v1.5 ticket 06): the list offers a move only
		// when the account's server advertises RFC 6851, and never falls back.
		server.WithMoveProbe(registry),
		server.WithMessageSource(server.NewPoolMessageSource(registry)),
		server.WithSearch(server.NewCachedSearchStore(registry, backend.Index, backend.Envelopes)),
		server.WithComposeLimits(cfg.Limits.MaxMessageSize, cfg.Limits.MaxAttachments),
		server.WithAuth(server.AuthConfig{
			Sessions:   backend.Sessions,
			Vault:      vault,
			Auth:       auth.New(imapClientConfig(cfg, level)),
			Users:      backend.Users,
			Failures:   backend.Failures,
			Pools:      registry,
			CookieName: cfg.Session.CookieName,
			TTL:        cfg.Session.TTL.Std(),

			IdleTTL:            cfg.Session.IdleTTL.Std(),
			MaxSessionsPerUser: cfg.Session.MaxPerUser,
			TrustedProxies:     cfg.Server.TrustedProxyPrefixes(),
		}),
		server.WithPartSource(server.NewPoolPartSource(registry)),
		server.WithRealtime(realtimeWatchers),
		server.WithSender(smtpTransport),
		server.WithSentFiler(server.NewPoolSentFiler(registry, messages)),
		// Per-user UI preferences (ticket 37): the storage-backed store read
		// and written by the /settings handlers.
		server.WithSettings(backend.Settings),
		// The Compose autocomplete and contacts page's CardDAV address book
		// (ticket 16). CardDAV is the source of truth; requests authenticate
		// with the session's mail password, never a second credential.
		server.WithContacts(addressbook.NewFactory(cfg.CardDAV.URL).
			WithAddressBookName(cfg.CardDAV.AddressBookName)),
		// The agenda and event CRUD's CalDAV calendar (ticket 09). CalDAV is
		// the source of truth; requests authenticate with the session's mail
		// password, never a second credential.
		server.WithCalendar(calendar.NewFactory(cfg.CalDAV.URL).
			WithCalendarName(cfg.CalDAV.CalendarName)),
		// Web Push reminders (ticket 6): wired only when the VAPID keypair is
		// configured — unconfigured, the settings page says the feature is off
		// and the subscribe endpoint refuses, so nothing accepts a
		// subscription no sweep would serve.
		server.WithPushIf(cfg.Push.Enabled(), backend.Push, push.NewSender(push.SenderConfig{
			PublicKey:  cfg.Push.PublicKey,
			PrivateKey: cfg.Push.PrivateKey,
			Subject:    cfg.Push.Subject,
			TTL:        reminderTTL,
		}), cfg.Push.PublicKey),
		// Per-user calendar visibility and colour (ticket 09), persisted in
		// the same storage backend as the other preferences.
		server.WithCalendarPrefs(backend.CalendarPrefs),
		// Per-user send-as identities (tickets 17, 18): the store the settings
		// page edits and compose/reply select a From from. SMTP still
		// authenticates with the session password.
		server.WithIdentities(backend.Identities),
		// Persisted render cache (ticket 45): the second level behind the
		// in-memory sanitize.RenderCache, so a restart does not re-sanitize.
		server.WithRenderStore(backend.Render),
		// Preview line (v1.9 ticket 03): the message-open path backfills the
		// envelope cache's snippet from a body it has already decoded.
		server.WithSnippetStore(backend.Envelopes),
	)
	// Background maintenance: expired sessions and long-stale failed-login
	// windows are swept periodically so neither table grows without bound.
	stopMaintenance := startMaintenance(backend, slog.Default())
	defer stopMaintenance()

	// Background reminders (ticket 6): alarms whose fire instant has arrived
	// are delivered as Web Push to every subscription the user holds. The
	// sweep is the reminder path; without it, nothing fires reminders at all.
	stopReminders := startReminders(reminderSweeperConfig{
		sender: push.NewSender(push.SenderConfig{
			PublicKey:  cfg.Push.PublicKey,
			PrivateKey: cfg.Push.PrivateKey,
			Subject:    cfg.Push.Subject,
			TTL:        reminderTTL,
		}),
		store:    backend.Push,
		vault:    vault,
		users:    backend.Users,
		sessions: backend.LatestSessions,
		calendars: server.NewReminderCalendarSource(
			calendar.NewFactory(cfg.CalDAV.URL).
				WithCalendarName(cfg.CalDAV.CalendarName),
		),
		enabled: cfg.Push.Enabled(),
	}, slog.Default())
	defer stopReminders()

	slog.Info("squaresphere listening",
		"version", version,
		"listen_addr", cfg.Server.ListenAddr,
		"base_url", cfg.Server.BaseURL,
		"tls", cfg.Server.TLS.Enabled,
		"imap_host", cfg.IMAP.Host,
		"smtp_host", cfg.SMTP.Host,
	)
	return serveHTTP(ctx, newHTTPServer(cfg, srv.Handler()), cfg.Server.TLS)
}

// newHTTPServer builds the listener's server: the configured address, the app
// handler, and the bounds that stop a slow or idle client from holding a
// connection forever. TLS termination is configured here too, so server.tls is
// honoured by the same object the tests can inspect.
func newHTTPServer(cfg *config.Config, handler http.Handler) *http.Server {
	srv := &http.Server{
		Addr:              cfg.Server.ListenAddr,
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
	}
	if cfg.Server.TLS.Enabled {
		// TLS 1.2 is the floor: 1.0 and 1.1 are deprecated and every client that
		// reaches a modern webmail speaks 1.2 or 1.3.
		srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	return srv
}

// serveHTTP listens on the configured address and serves until ctx is
// cancelled, then drains. It is the whole of the process's listener lifetime, so
// a serve error is returned rather than exiting: the caller's defers tear the
// dependencies down.
func serveHTTP(ctx context.Context, srv *http.Server, tlsCfg config.TLS) error {
	ln, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", srv.Addr, err)
	}
	return serve(ctx, srv, tlsCfg, ln)
}

// serve serves srv on ln until ctx is cancelled, then stops accepting, drains
// in-flight requests for up to shutdownGrace and closes the listener. It returns
// nil for an orderly stop and the listener's error if serving failed.
//
// When tlsCfg is enabled the listener speaks TLS or nothing: ServeTLS fails if
// the certificate or key cannot be loaded, and that error is returned instead of
// falling back to plaintext. An operator who enables server.tls and gets a
// cleartext port would also get a Secure session cookie the browser discards, so
// the failure has to be loud.
func serve(ctx context.Context, srv *http.Server, tlsCfg config.TLS, ln net.Listener) error {
	serveErr := make(chan error, 1)
	go func() {
		if tlsCfg.Enabled {
			serveErr <- srv.ServeTLS(ln, tlsCfg.CertFile, tlsCfg.KeyFile)
			return
		}
		serveErr <- srv.Serve(ln)
	}()

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
	}

	slog.Info("squaresphere stopping: draining in-flight requests", "grace", shutdownGrace)
	// Keep-alive goes first so a drained connection is not handed a new request
	// that would arrive after the drain completes and be cut by Close.
	srv.SetKeepAlivesEnabled(false)
	drainCtx, cancelDrain := context.WithTimeout(context.WithoutCancel(ctx), shutdownGrace)
	defer cancelDrain()
	if err := srv.Shutdown(drainCtx); err != nil {
		// A long poll or a stalled stream outlived the grace window. Close ends the
		// connections rather than holding the process open; the browser re-arms
		// its poll against the restarted listener.
		slog.Warn("squaresphere stopping: drain incomplete, closing connections", "error", err)
		_ = srv.Close()
	}
	if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	slog.Info("squaresphere stopped")
	return nil
}

// logSchemaTooNew logs err as a schema-too-new refusal, with the database's and
// this build's migration versions as fields, and reports whether it was one.
// Opening a SQLite backend migrates it, so a rollback to an older binary reaches
// the server as an ErrSchemaTooNew from storage.Open; the refusal has to read as
// an instruction to the operator, not as a generic open failure. It takes a
// logger rather than using the default so the refusal is testable.
func logSchemaTooNew(logger *slog.Logger, err error) bool {
	tooNew, ok := errors.AsType[store.ErrSchemaTooNew](err)
	if !ok {
		return false
	}
	logger.Error("database schema is newer than this build",
		"error", err,
		"db_version", tooNew.DBVersion,
		"build_version", tooNew.BuildVersion)
	return true
}

// startMaintenance sweeps expired sessions and long-stale failed-login windows
// in the background, returning a stop function the caller defers. Every sweep
// is bounded: expired sessions go in one indexed DELETE, and stale rate-limit
// windows are drained in bounded batches, so maintenance never becomes one
// large, lock-heavy statement. A sweep error is logged and the loop continues,
// so a transient database failure cannot take the server down.
func startMaintenance(backend *storage.Backend, logger *slog.Logger) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Go(func() {
		ticker := time.NewTicker(maintenanceInterval)
		defer ticker.Stop()
		sweep(ctx, backend, logger)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				sweep(ctx, backend, logger)
			}
		}
	})
	return func() {
		cancel()
		wg.Wait()
	}
}

// reminderTTL is how long a push service may hold an undelivered reminder:
// a reminder delivered minutes late is worse than one not delivered at all,
// because it names a time the user has already passed.
const reminderTTL = 5 * 60

// reminderInterval is how often the reminder sweep looks for alarms whose
// fire instant has arrived. The window it reads is wide enough to cover the
// interval, so no alarm is skipped.
const reminderInterval = time.Minute

// reminderSweeperConfig is what the reminder sweep needs: the delivery seam,
// the subscription store, the calendar source and the credential path. It is
// the wiring shape of server.PushConfig plus the feature flag.
type reminderSweeperConfig struct {
	sender    push.Sender
	store     push.Store
	vault     server.PasswordVault
	users     server.UserStore
	sessions  server.ReminderSessionSource
	calendars server.ReminderCalendarSource
	enabled   bool
}

// startReminders runs the reminder sweep in the background, returning a stop
// function the caller defers. When push is not configured the sweeper does not
// start at all: the in-page notifications remain the only reminder surface,
// and nothing polls the calendar without a consumer for its alarms.
func startReminders(cfg reminderSweeperConfig, logger *slog.Logger) (stop func()) {
	if !cfg.enabled {
		return func() {}
	}
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	sweeper := server.NewReminderSweeper(server.PushConfig{
		Sender:     cfg.sender,
		Store:      cfg.store,
		Vault:      cfg.vault,
		Users:      cfg.users,
		Calendars:  cfg.calendars,
		SessionSrc: cfg.sessions,
		Enabled:    cfg.enabled,
	}, logger, reminderInterval)
	wg.Go(func() { sweeper.Run(ctx) })
	return func() {
		cancel()
		wg.Wait()
	}
}

// sweep runs one bounded maintenance pass. A sweep error is logged and the loop
// continues, so a transient database failure cannot take the server down.
func sweep(ctx context.Context, backend *storage.Backend, logger *slog.Logger) {
	if err := backend.Maintain(ctx); err != nil {
		logger.Error("maintenance: sweep", "error", err)
	}
	purgeStaleRenders(ctx, backend, logger)
}

// purgeStaleRenders removes the persisted renders last written before the
// retention bound, in bounded batches, so a row whose envelope was deleted by a
// path the delete seams do not see cannot keep up to a mebibyte alive forever.
// It is the age bound behind the lifecycle, not a replacement for it: deleting a
// render with its envelope is what keeps the table proportional to the mailbox.
func purgeStaleRenders(ctx context.Context, backend *storage.Backend, logger *slog.Logger) {
	cutoff := time.Now().Add(-renderCacheRetention)
	var total int64
	for {
		n, err := backend.Render.PurgeOlderThan(ctx, cutoff, renderCachePurgeBatch)
		if err != nil {
			logger.Error("maintenance: purge stale renders", "error", err)
			return
		}
		total += n
		if n < renderCachePurgeBatch {
			break
		}
	}
	if total > 0 {
		logger.Info("maintenance: purged stale renders", "rows", total, "cutoff", cutoff)
	}
}
