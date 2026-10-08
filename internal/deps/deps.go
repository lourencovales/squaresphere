// Package deps pins the runtime dependencies the webmail packages do not import
// yet. Ticket 01 requires these libraries to be present and pinned in go.mod
// before the tickets that use them land; without an import somewhere,
// `go mod tidy` would drop them and break later work.
//
// This package is never imported by the binary. When a real package imports one
// of these dependencies (e.g. internal/imap imports imapclient), delete that
// line here and remove this package once it is empty.
package deps

import (
	// IMAP client (internal/imap).
	_ "github.com/emersion/go-imap/v2/imapclient"
	// SMTP client (internal/smtp).
	_ "github.com/emersion/go-smtp"
	// SASL mechanisms shared by IMAP and SMTP auth (internal/imap, internal/smtp).
	_ "github.com/emersion/go-sasl"
	// MIME parsing (internal/mailparse); the charset package registers decoders.
	_ "github.com/emersion/go-message"
	_ "github.com/emersion/go-message/charset"
	// Postgres driver and pool (internal/store, internal/cache, internal/session).
	_ "github.com/jackc/pgx/v5"
	_ "github.com/jackc/pgx/v5/pgxpool"
	// HTML sanitizing (internal/sanitize).
	_ "github.com/microcosm-cc/bluemonday"
	// HTML to plain text (internal/sanitize, internal/mailparse).
	_ "github.com/jaytaylor/html2text"
)
