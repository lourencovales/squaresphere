# Envelope cache lives in Postgres, keyed by (user, mailbox, UIDVALIDITY, UID)

Message-list metadata is cached in Postgres rather than re-derived on each request, and every cache row is keyed by `(user_id, mailbox, uidvalidity, uid)` — never by IMAP sequence numbers, and never by bare UID. Sequence numbers are session-scoped and UIDs are unique only within a UIDVALIDITY, so the composite key is what keeps the cache correct across reconnects and expunges (RFC 2683).

## Considered Options

- **No cache; fetch from IMAP per list render** — correct but unusably slow on a large mailbox, and it makes search and pagination network-bound.
- **In-memory / Redis cache** — adds a second stateful dependency for a deployment goal (postfix + dovecot + postgres) that assumes Postgres already exists.
