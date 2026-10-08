# Webmail

A self-hosted IMAP/SMTP webmail client in Go + htmx, built to sit on an existing
postfix + dovecot + postgres mail stack. The plan of record is
`docs/BLUEPRINT.md` (rendered from `docs/blueprint.json`); architecture
decisions live in `docs/adr/` and domain vocabulary in `GLOSSARY.md`.

## Library stack

| Purpose | Library | Why |
| --- | --- | --- |
| IMAP client | `github.com/emersion/go-imap/v2` | Active line (v2); folded-in IDLE/UIDPLUS/SORT/SPECIAL-USE, streaming APIs, `UnilateralDataHandler`, and CONDSTORE needed by the envelope cache. v1 is frozen and has none of these. |
| SMTP client | `github.com/emersion/go-smtp` | Maintained RFC 5321 client + server; replaces the frozen stdlib `net/smtp`. |
| MIME parsing | `github.com/emersion/go-message` (+ `charset`) | Streaming RFC 5322/2045/2046/2047 parser; the `charset` blank import adds charset decoding for bodies and RFC 2047 words. |
| SASL | `github.com/emersion/go-sasl` | PLAIN/LOGIN/EXTERNAL/OAUTHBEARER mechanisms shared by IMAP and SMTP auth. |
| Postgres | `github.com/jackc/pgx/v5` | First-class Postgres driver and `pgxpool`; the envelope cache and sessions live in Postgres. |
| HTML sanitizing | `github.com/microcosm-cc/bluemonday` | Policy-driven sanitizer for untrusted email HTML. |
| HTML → text | `github.com/jaytaylor/html2text` | Plain-text fallback rendering of HTML-only mail. |
| TOML config | `github.com/pelletier/go-toml/v2` | Strict TOML decoding (`DisallowUnknownFields`) so a typo'd key fails fast at startup. |

Exact versions are pinned in `go.mod`/`go.sum`. `go-imap/v2` is pinned at or
above `v2.0.0-beta.8` per `docs/adr/0001-mail-library-stack.md`.

### Why not `go-mail/mail`

`github.com/go-mail/mail` is **not** a fork of `emersion/go-message`. It is a
fork of **gomail**, a sending-only wrapper with no MIME parsing engine, and its
repository was **archived (read-only) on 2024-11-28**. It is unmaintained and
would not cover parsing, so new work uses `go-smtp` for sending and
`go-message` for parsing. See `docs/research/00-go-mail-libraries.md`.

## Layout

```text
cmd/webmail/          server entrypoint
internal/
  config/             TOML + env configuration
  deps/               dependency pins for not-yet-imported libraries
  server/             HTTP server, routing, middleware
  session/            server-side sessions and password vault
  auth/               login verification
  imap/               IMAP client, pool, sync, IDLE
  cache/              Postgres envelope cache
  mailparse/          message model and MIME parsing
  sanitize/           HTML/CSS sanitization
  compose/            message composition
  smtp/               mail sending
  web/                render helpers and handlers
  plugins/            v1 plugin seams (no plugins yet)
migrations/           Postgres schema migrations
templates/            html/template layouts (partials/ for fragments)
static/               vendored assets (htmx, css, js)
tests/integration/    integration tests against the dev mail stack
docs/                 blueprint, ADRs, research, configuration
```

## Build and test

```sh
go build ./...
go vet ./...
go test ./...
```

## Configuration

Copy `config.example.toml` and point `WEBMAIL_CONFIG` at it, or rely on the
development defaults plus `WEBMAIL_*` environment overrides. The session
encryption key is required and should be supplied via
`WEBMAIL_SESSION_ENCRYPTION_KEY` (`openssl rand -base64 32`). See
`docs/configuration.md` for every key and its environment override.
