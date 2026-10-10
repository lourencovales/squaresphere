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

**Keyring**:
The set of vault keys a running server can decrypt with: one active key that seals, plus retired keys that only open.
_Avoid_: key list, key store.

**Key rotation**:
Re-encrypting every vault row under a new active key, returning the previous key to the keyring as decrypt-only so an interrupted rotation leaves every row readable.
_Avoid_: rekey, key change.

### Identities and address book

**Identity**:
A per-user send-as record (display name, From address, optional Reply-To) that supplies the outgoing headers; it never carries a second mail credential.
_Avoid_: alias, persona, account, profile.

**Address book**:
The user's contacts, held on an external CardDAV server that is the source of truth; the webmail keeps no local contacts table.
_Avoid_: contact list, address store, address list.

**Contact**:
A single vCard entry in the address book, surfaced in the contacts page and in compose autocomplete.
_Avoid_: lead, person, recipient.

### Filtering

**Sieve script**:
A server-side mail-filtering program stored on the mail server and edited through ManageSieve; one script is active at a time.
_Avoid_: filter, rule, rule set.

**Rules builder**:
The structured form that generates Sieve for the baseline case and hands the result to the raw editor for anything outside it.
_Avoid_: rule editor, form, GUI.

### Realtime

**IDLE watcher**:
A dedicated IMAP connection per watched mailbox that issues IMAP IDLE and reports mailbox changes onto the update bus. v0.2 keys watchers per user + mailbox — INBOX pinned plus the viewed folder, capped at two per user.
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

**Fake tier**:
The in-process IMAP and SMTP servers that let the client's protocol paths run with no external services, under a plain `go test`.
_Avoid_: mock layer, stub server, test double.

**Hermetic test**:
A test that needs nothing outside the process — no dev stack, no network, no shared account — so it can run in the hosted CI runner.
_Avoid_: isolated test, offline test, unit test.
