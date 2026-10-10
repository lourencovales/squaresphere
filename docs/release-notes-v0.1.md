# Webmail v0.1 release notes

First tagged release. A self-hosted, single-binary IMAP/SMTP webmail in Go +
htmx, built to sit on an existing postfix + dovecot + postgres stack. This
release is the v0.1 feature floor: login, folder and message lists, reading,
search, compose/reply/forward, send, and realtime updates, with a Postgres
envelope cache behind the list and read paths.

Deployment is documented end to end in [`docs/deployment.md`](deployment.md);
the plan of record is [`docs/BLUEPRINT.md`](BLUEPRINT.md).

## What shipped

### Auth and sessions
- Login verified over IMAP against the user's real account; nothing is stored in
  plaintext.
- Server-side sessions in Postgres with the user's IMAP/SMTP password held in an
  AES-GCM **password vault** (the Roundcube model, [ADR-0003](adr/0003-session-password-vault.md)),
  including a `key_id` label so the key can be rotated later.
- Failed-login rate limiting, absolute + idle session expiry, a concurrent
  session cap, CSRF double-submit, and rotation on privilege change.

### Mail
- Folder discovery with `LIST (SPECIAL-USE)` and name fallbacks, folder tree
  with unread/status badges, and a graceful quota footer when `QUOTA` is absent.
- Paginated, server-sorted message list rendered from a Postgres **envelope
  cache** keyed by `(user_id, mailbox, uidvalidity, uid)` ([ADR-0002](adr/0002-envelope-cache-in-postgres.md));
  the sync validation ladder (HIGHESTMODSEQ → UIDNEXT/EXISTS → rebuild →
  UIDVALIDITY wipe) decides how much cache survives a reconnect.
- Incremental sync over UID ranges + CONDSTORE `CHANGEDSINCE`
  ([ADR-0007](adr/0007-sync-changedsince-qresync-deferred.md)); deletes via
  `UID EXPUNGE`.
- Message view: HTML sanitized with bluemonday + a CSS allowlist and rendered in
  a sandboxed, opaque-origin iframe under its own CSP
  ([ADR-0005](adr/0005-two-csp-scopes.md), [ADR-0009](adr/0009-message-frame-csp-origin.md));
  plain-text fallback; remote images blocked behind a click-to-load banner;
  `cid:` inline images resolved to same-origin part URLs; attachment download.
- Compose, reply, reply-all, and forward; draft save; send over SMTP submission
  (587 STARTTLS); save-to-Sent with a clear failure state.
- Search over the cached envelopes with an IMAP fallback.
- Realtime updates: a per-user IDLE watcher on the update bus, delivered to the
  page by a long-poll endpoint with htmx out-of-band swaps.
- Settings: page size, HTML/plain body preference, remote-image policy, and
  timezone, persisted per user; light/dark theme; keyboard shortcuts (see
  `?` in the app).

### Operations and engineering
- Strict, fail-fast TOML + `WEBMAIL_*` configuration
  ([`docs/configuration.md`](configuration.md)); only the session encryption key
  is required.
- Postgres schema applied by the separate `webmail-migrate` binary; the server
  never migrates on its own.
- Plugin **seams** and a typed hook bus are built and dispatched through three
  real seams, with the Roundcube-like plugin system documented in
  [`docs/plugins.md`](plugins.md) — no plugin loading ships in v0.1
  ([ADR-0004](adr/0004-plugin-seams-not-plugins.md)).
- Unit + integration test pyramids with `-race` and coverage, one-command CI
  (`./scripts/ci.sh`), and measured benchmarks
  ([`docs/benchmarks.md`](benchmarks.md), [`docs/coverage.md`](coverage.md)).

## Known limitations

These are recorded in the documents that own them; none is a silent omission.

- **`QUOTA` is absent on the reference server.** The quota footer is exercised
  through its graceful-unavailable path, not against a live quota; it renders no
  bar and no numbers there.
- **The integration suite is a single, non-hermetic run.** It requires the
  shared dev mail stack and local Postgres (`tests/integration/README.md`), uses
  one account per lane, and runs with no `t.Parallel`, so it must be run with
  `-count=1` and serialised. On a clean checkout without those services it skips
  and still passes; it therefore cannot prove the wire paths in an isolated CI
  environment on its own.
- **Cold sync is expensive.** A first visit to a 10k-message mailbox pays about
  18–20s just for the cache-population half (one Postgres `Upsert` per message,
  before the IMAP fetch is counted), so the blueprint's cold-page p95 < 500ms
  target is **not met**. The warm page (~2.4ms p95) and sanitize (~0.19ms)
  targets are met. See `docs/benchmarks.md` for the numbers and the batching
  knob that would fix it.
- **The IDLE watcher is per user, not per mailbox.** At most one watcher runs per
  user, re-pointed at whichever folder was selected most recently; realtime
  changes in other folders are not pushed live (they appear on the next fetch).
- **Delete and star actions are not implemented in v0.1.** No on-screen delete
  or star control is rendered, so neither action is reachable: the `d`/`s`
  shortcuts in `static/keyboard.js` bind to `[data-shortcut-action="delete"]`
  and `[data-shortcut-action="flag"]` controls that v0.1 never renders and are
  therefore no-ops. (Corrected 2026-10-10: an earlier draft of these notes
  wrongly claimed both actions were reachable through the existing message
  actions. They ship in v0.2.)

## Explicitly deferred past v0.1

The following are designed-for or noted, not implemented (see
`docs/BLUEPRINT.md` §8):

- Application-UI internationalisation.
- Prometheus/structured metrics beyond `slog` + request IDs.
- Session-encryption key rotation (the vault `key_id` leaves room for it).
- The plugin loader itself (compile-time loader now, gRPC/WASM later).
- Address book, identities/aliases, and ManageSieve filter editing.
