# Changelog

All notable changes to webmail are recorded here. The release workflow extracts
the section matching the pushed tag (`## [vX.Y.Z]`) and uses it as the release
body, so each released version needs a heading in exactly that form.

## [Unreleased]

- ManageSieve (RFC 5804) filter editing: a client wrapper (TLS dial, SASL
  PLAIN/LOGIN, LISTSCRIPTS/GETSCRIPT/PUTSCRIPT/SETACTIVE/CHECKSCRIPT/DELETESCRIPT,
  reconnect handling) and a `[managesieve]` config section. The `/filters` page
  offers both a rules builder and a raw Sieve editor in one view; compile
  failures are surfaced, never silently dropped. All writes are `requireAuth` +
  CSRF. Tested against an in-process ManageSieve fake; the dev-server integration
  test skips when 4190 does not answer.

## [v0.1] - 2026-10-08

First tagged release. A self-hosted, single-binary IMAP/SMTP webmail in Go +
htmx, built to sit on an existing postfix + dovecot + postgres stack.

- Login verified over IMAP; server-side sessions with an AES-GCM password vault,
  failed-login rate limiting, CSRF protection, and a concurrent-session cap.
- Folder discovery and tree with unread/status badges, and a graceful quota
  footer when `QUOTA` is absent.
- Paginated message list from a Postgres envelope cache, cold and incremental
  sync (CONDSTORE `CHANGEDSINCE` with a validation ladder), deletes via
  `UID EXPUNGE`.
- Message reading: sanitized HTML in a sandboxed, opaque-origin iframe under its
  own CSP, plain-text fallback, remote-image blocking, inline `cid:` images, and
  attachment download.
- Compose, reply, reply-all, forward, draft save, SMTP send, and save-to-Sent.
- Search over cached envelopes with an IMAP fallback; realtime updates via a
  per-user IDLE watcher and long poll.
- Strict TOML + `WEBMAIL_*` configuration; migrations applied by a separate
  `webmail-migrate` binary.
- Plugin seams and a typed hook bus (no plugin loading); unit + integration test
  pyramids with `-race` and coverage; measured benchmarks.

See [`docs/release-notes-v0.1.md`](docs/release-notes-v0.1.md) for the full
notes and the accepted v0.1 limitations.
