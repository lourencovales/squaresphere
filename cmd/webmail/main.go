// Command webmail is the entrypoint for the self-hosted webmail server.
//
// It loads and validates the configuration at startup so that a bad
// configuration fails fast, before any listener or connection is opened. The
// HTTP server and IMAP/SMTP wiring are added by later tickets.
package main

import (
	"log/slog"
	"os"

	"git.assilvestrar.club/lourenco/webmail/internal/config"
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

	slog.Info("webmail starting",
		"listen_addr", cfg.Server.ListenAddr,
		"base_url", cfg.Server.BaseURL,
		"imap_host", cfg.IMAP.Host,
		"smtp_host", cfg.SMTP.Host,
	)
}
