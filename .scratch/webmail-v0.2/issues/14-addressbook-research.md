# 14: Address book protocol and client options

**Type:** research
**Blocked by:** none
**Status:** resolved

## Question

What should back an address book for a self-hosted postfix + dovecot stack?

- **CardDAV** — which Go client offers read **and write** (creating/editing contacts)? How is it authed — the same password vault, or separate credentials?
- **Local Postgres table** — contacts owned by webmail, no server round-trip; but not shared with the user's other clients.
- **JMAP** — likely out unless a JSContact store exists in the stack.

Recommend one with primary-source citations, note the vault implications, and state whether it can feed compose autocomplete. Feeds ticket 15.

## Answer (verified 2026-10-10)

**Read+write Go CardDAV client: confirmed.** `github.com/emersion/go-webdav/carddav` provides both client and server (RFC 6352), with `Client.GetAddressObject(ctx, path)` and `Client.PutAddressObject(path, vcard.Card)`; its release notes include "carddav: add Client.PutAddressObject". MIT; pkg.go.dev updated 2025-10-18. It matches the project's existing emersion dependency family.

**JMAP is standardized, not draft:** JMAP Contacts = RFC 9610; JSContact = RFC 9553, with JSContact 2.0 = RFC 9982. But it needs a JMAP server, and the dev stack has none.

**Dovecot is not a CardDAV server** — `docs/dev-environment.md` documents IMAP 993, SMTP 587/465/25, Postgres 55432 only; CardDAV would be a separate service.

**Decision (recommended; ticket 15 locks it):** v0.2 uses a **local Postgres addressbook** as the primary store — zero new service, zero new credential (reuses `user_id` + the ADR-0003 vault model), indexed autocomplete, and the same "Postgres as local mirror" pattern as the envelope cache. Design the table so **CardDAV via `emersion/go-webdav` can later sync into it**; that is a follow-up, not a v0.2 blocker.

Sources: https://pkg.go.dev/github.com/emersion/go-webdav/carddav ; https://github.com/emersion/go-webdav/releases ; https://datatracker.ietf.org/doc/rfc9610/ ; https://www.rfc-editor.org/info/rfc9553/ ; https://www.rfc-editor.org/info/rfc9982/
