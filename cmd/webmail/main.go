// Command webmail is the entrypoint for the self-hosted webmail server.
//
// It loads and validates the configuration at startup so that a bad
// configuration fails fast, before any listener or connection is opened, then
// wires the login dependencies (Postgres pool, session repository, password
// vault, IMAP authenticator) and serves the HTTP surface. Further IMAP/SMTP
// wiring is added by later tickets.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"time"

	"git.assilvestrar.club/lourenco/webmail"
	"git.assilvestrar.club/lourenco/webmail/internal/auth"
	"git.assilvestrar.club/lourenco/webmail/internal/cache"
	"git.assilvestrar.club/lourenco/webmail/internal/config"
	"git.assilvestrar.club/lourenco/webmail/internal/imap"
	"git.assilvestrar.club/lourenco/webmail/internal/server"
	"git.assilvestrar.club/lourenco/webmail/internal/session"
	"git.assilvestrar.club/lourenco/webmail/internal/smtp"
	"git.assilvestrar.club/lourenco/webmail/internal/store"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
)

// configEnv names the environment variable that points at the TOML config
// file. An empty value means "defaults plus environment overrides only".
const configEnv = "WEBMAIL_CONFIG"

// startupTimeout bounds the database connection check performed at startup.
const startupTimeout = 10 * time.Second

func main() {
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
	st, err := store.OpenWithConfig(ctx, store.Config{
		DSN:      cfg.Postgres.DSN,
		MaxConns: cfg.Postgres.MaxConns,
		MinConns: cfg.Postgres.MinConns,
	})
	if err != nil {
		slog.Error("failed to open database", "error", err)
		os.Exit(1)
	}
	defer st.Close()

	registry, err := imap.NewRegistry(
		imap.Config{Host: cfg.IMAP.Host, Port: cfg.IMAP.Port},
		imap.RegistryOptions{Pool: imap.PoolOptions{MaxConns: cfg.IMAP.PoolSize}},
	)
	if err != nil {
		slog.Error("failed to build connection registry", "error", err)
		os.Exit(1)
	}
	defer registry.Close()

	// The realtime UI's per-user IDLE watchers, driven by the /mail/updates
	// long poll; one watcher watches each user's selected mailbox.
	realtimeWatchers := server.NewWatcherManager(
		server.NewIMAPWatcherFactory(
			imap.Config{Host: cfg.IMAP.Host, Port: cfg.IMAP.Port},
			imap.WatcherOptions{},
		),
		server.WatcherManagerOptions{Logger: slog.Default()},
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

	srv := server.New(slog.Default(), renderer, webmail.Static(),
		server.WithFolders(server.NewPoolFolderSource(registry)),
		server.WithDraftSaver(server.NewPoolDraftSaver(registry)),
		server.WithMessages(server.NewCachedMessageStore(
			registry,
			cache.NewIndexRepository(st.Pool()),
			cache.NewEnvelopeRepository(st.Pool()),
		)),
		server.WithMessageSource(server.NewPoolMessageSource(registry)),
		server.WithSearch(server.NewCachedSearchStore(
			registry,
			cache.NewIndexRepository(st.Pool()),
			cache.NewEnvelopeRepository(st.Pool()),
		)),
		server.WithComposeLimits(cfg.Limits.MaxMessageSize, cfg.Limits.MaxAttachments),
		server.WithAuth(server.AuthConfig{
			Sessions:   session.New(st.Pool()),
			Vault:      vault,
			Auth:       auth.New(imap.Config{Host: cfg.IMAP.Host, Port: cfg.IMAP.Port}),
			Users:      st,
			Failures:   st,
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
		server.WithSentFiler(server.NewPoolSentFiler(registry)),
		// Per-user UI preferences (ticket 37): the Postgres-backed store read
		// and written by the /settings handlers.
		server.WithSettings(st),
		// Persisted render cache (ticket 45): the second level behind the
		// in-memory sanitize.RenderCache, so a restart does not re-sanitize.
		server.WithRenderStore(cache.NewRenderRepository(st.Pool())),
	)
	httpSrv := &http.Server{
		Addr:              cfg.Server.ListenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	slog.Info("webmail listening",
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
