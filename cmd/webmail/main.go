// Command webmail is the entrypoint for the self-hosted webmail server.
//
// It loads and validates the configuration at startup so that a bad
// configuration fails fast, before any listener or connection is opened, then
// opens the configured storage backend, wires the login dependencies (session
// repository, password vault, IMAP authenticator) and serves the HTTP surface.
// Further IMAP/SMTP wiring is added by later tickets.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"time"

	"git.assilvestrar.club/lourenco/webmail"
	"git.assilvestrar.club/lourenco/webmail/internal/addressbook"
	"git.assilvestrar.club/lourenco/webmail/internal/auth"
	"git.assilvestrar.club/lourenco/webmail/internal/calendar"
	"git.assilvestrar.club/lourenco/webmail/internal/config"
	"git.assilvestrar.club/lourenco/webmail/internal/imap"
	"git.assilvestrar.club/lourenco/webmail/internal/managesieve"
	"git.assilvestrar.club/lourenco/webmail/internal/server"
	"git.assilvestrar.club/lourenco/webmail/internal/session"
	"git.assilvestrar.club/lourenco/webmail/internal/smtp"
	"git.assilvestrar.club/lourenco/webmail/internal/storage"
	"git.assilvestrar.club/lourenco/webmail/internal/store"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
)

// configEnv names the environment variable that points at the TOML config
// file. An empty value means "defaults plus environment overrides only".
const configEnv = "WEBMAIL_CONFIG"

// startupTimeout bounds the database connection check performed at startup.
const startupTimeout = 10 * time.Second

// maintenanceInterval is how often the background sweeper removes expired
// sessions and long-stale failed-login windows. It is far longer than the
// rate-limit window, so it never contends with an in-force lockout.
const maintenanceInterval = time.Hour

// version is the build version, injected at release time with
// -ldflags "-X main.version=<tag>". It stays "dev" for local builds.
var version = "dev"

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

	cfg, err := config.Load(os.Getenv(configEnv))
	if err != nil {
		slog.Error("failed to load configuration", "error", err)
		os.Exit(1)
	}

	renderer, err := web.New(webmail.Templates())
	if err != nil {
		slog.Error("failed to parse templates", "error", err)
		os.Exit(1)
	}

	vault, err := session.NewVault(cfg.Session)
	if err != nil {
		slog.Error("failed to build session password vault", "error", err)
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), startupTimeout)
	defer cancel()
	backend, err := storage.Open(ctx, storage.Config{
		Driver: cfg.Storage.Driver,
		Postgres: storage.PostgresConfig{
			DSN:      cfg.Postgres.DSN,
			MaxConns: cfg.Postgres.MaxConns,
			MinConns: cfg.Postgres.MinConns,
		},
		SQLite: storage.SQLite{Path: cfg.SQLite.Path},
	})
	if err != nil {
		if !logSchemaTooNew(slog.Default(), err) {
			slog.Error("failed to open storage", "error", err)
		}
		os.Exit(1)
	}
	defer backend.Close()

	registry, err := imap.NewRegistry(
		imap.Config{Host: cfg.IMAP.Host, Port: cfg.IMAP.Port},
		imap.RegistryOptions{Pool: imap.PoolOptions{MaxConns: cfg.IMAP.PoolSize}},
	)
	if err != nil {
		slog.Error("failed to build connection registry", "error", err)
		os.Exit(1)
	}
	defer registry.Close()

	// The ManageSieve connection manager backs the filter editor (ticket 21).
	// Each connection authenticates with the session password; the manager
	// caches one per account and reconnects a dead one.
	sieveManager := managesieve.NewManager(managesieve.Config{
		Host:    cfg.ManageSieve.Host,
		Port:    cfg.ManageSieve.Port,
		TLSMode: cfg.ManageSieve.TLSMode,
	})
	defer sieveManager.Close()

	// The realtime UI's per-user IDLE watchers, driven by the /mail/updates
	// long poll. Each user holds a live watcher on INBOX plus the folder the
	// browser currently views, capped so the user's IDLE connections stay inside
	// the connection budget.
	realtimeWatchers := server.NewWatcherManager(
		server.NewIMAPWatcherFactory(
			imap.Config{Host: cfg.IMAP.Host, Port: cfg.IMAP.Port},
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
		StartTLS:       cfg.SMTP.StartTLS,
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

	srv := server.New(slog.Default(), renderer, webmail.Static(),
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
			Auth:       auth.New(imap.Config{Host: cfg.IMAP.Host, Port: cfg.IMAP.Port}),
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
		// Per-user calendar visibility and colour (ticket 09), persisted in
		// the same storage backend as the other preferences.
		server.WithCalendarPrefs(backend.CalendarPrefs),
		// Per-user send-as identities (tickets 17, 18): the store the settings
		// page edits and compose/reply select a From from. SMTP still
		// authenticates with the session password.
		server.WithIdentities(backend.Identities),
		// ManageSieve filter editing (ticket 21): the per-user script store
		// over the ManageSieve connection manager.
		server.WithFilters(server.NewPoolFilterStore(sieveManager)),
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

	httpSrv := &http.Server{
		Addr:              cfg.Server.ListenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	slog.Info("webmail listening",
		"version", version,
		"listen_addr", cfg.Server.ListenAddr,
		"base_url", cfg.Server.BaseURL,
		"imap_host", cfg.IMAP.Host,
		"smtp_host", cfg.SMTP.Host,
	)
	if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("http server stopped", "error", err)
		os.Exit(1)
	}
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

// sweep runs one bounded maintenance pass. A sweep error is logged and the loop
// continues, so a transient database failure cannot take the server down.
func sweep(ctx context.Context, backend *storage.Backend, logger *slog.Logger) {
	if err := backend.Maintain(ctx); err != nil {
		logger.Error("maintenance: sweep", "error", err)
	}
}
