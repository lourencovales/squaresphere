# Webmail

A self-hosted IMAP/SMTP webmail client in Go + htmx, built to sit on an existing postfix + dovecot + postgres stack.

## Language

### Sync and cache

**Envelope cache**:
Per-message list metadata (decoded headers, flags, internal date, size) cached in Postgres so a message list renders without contacting IMAP.
_Avoid_: message cache, header cache, index.

**Mailbox index**:
Per-mailbox sync bookkeeping — UIDVALIDITY, UIDNEXT, HIGHESTMODSEQ, EXISTS — that decides whether the envelope cache can be trusted.
_Avoid_: mailbox state, folder metadata, cache index.

**Sync validation ladder**:
The ordered checks (HIGHESTMODSEQ unchanged → valid; UIDNEXT + EXISTS append-only → patch; else rebuild; UIDVALIDITY change → wipe) that decide how much of the envelope cache survives a reconnect.
_Avoid_: cache check, consistency check, full resync.

**UID**:
The stable per-message identifier within a mailbox, valid only for one UIDVALIDITY. Cache keys use UID; they never use the sequence number, which is session-scoped and reshuffles on every EXPUNGE (RFC 2683).
_Avoid_: message number, index. _See also_: sequence number (the position-based number, never a key).

### Credentials and sessions

**Session**:
The server-side record identified by an HttpOnly cookie that holds the authenticated user and their password vault.
_Avoid_: login, cookie.

**Password vault**:
The AES-GCM-encrypted copy of the user's IMAP/SMTP password held inside the session, per the Roundcube model.
_Avoid_: credential store, secret, token. _See also_: ADR-0003.

### Realtime

**IDLE watcher**:
A dedicated IMAP connection per user that issues IMAP IDLE and reports mailbox changes onto the update bus.
_Avoid_: listener, poller, notifier.

**Update bus**:
The in-process publish/subscribe channel carrying mailbox-change events from the IDLE watcher to the HTTP layer.
_Avoid_: event bus, notification service.

### Extensibility

**Seam**:
A compile-time Go interface at which behaviour can be substituted; the only extension point in v1.
_Avoid_: hook, plugin point. _See also_: hook bus.

**Hook bus**:
Runtime dispatch of typed hooks to registered plugins, retrofitted in Phase 8. A seam's dynamic counterpart; hooks do not exist in v1.
_Avoid_: plugin system, event bus.

### Rendering

**Render cache**:
The cached sanitized HTML body of a message, keyed to the message and the sanitization policy version.
_Avoid_: body cache.

**Remote content**:
Images and other resources a message references by URL, blocked by default behind a click-to-load placeholder.
_Avoid_: external images, trackers.

### Development

**Dev mail stack**:
The docker-compose postfix + dovecot + postgres stack that integration tests and manual smoke tests run against.
_Avoid_: test environment, mock server.
