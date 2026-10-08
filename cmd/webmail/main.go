// Command webmail is the entrypoint for the self-hosted webmail server.
//
// It loads and validates the configuration at startup so that a bad
// configuration fails fast, before any listener or connection is opened, then
// serves the HTTP surface. IMAP/SMTP wiring is added by later tickets.
package main

import (
	"errors"
	"log/slog"
	"net/http"
	"os"
	"time"

	"git.assilvestrar.club/lourenco/webmail"
	"git.assilvestrar.club/lourenco/webmail/internal/config"
	"git.assilvestrar.club/lourenco/webmail/internal/server"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
)

// configEnv names the environment variable that points at the TOML config
// file. An empty value means "defaults plus environment overrides only".
const configEnv = "WEBMAIL_CONFIG"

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

	srv := server.New(slog.Default(), renderer, webmail.Static())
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
