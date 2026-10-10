# The address book is a CardDAV client, not a local contacts table

The v0.1 research for an address book weighed a local Postgres table against a CardDAV client, and leaned local because the reference stack documented no DAV service. The operator runs a CardDAV server (Radicale at `https://dav.assilvestrar.club/radicale/`), so a second store would duplicate the source of truth contacts already live in.

The address book is therefore a **CardDAV client** (`github.com/emersion/go-webdav/carddav`) against the configured endpoint, authenticating with the session's mail username and password from the vault — no second credential. There is no local source-of-truth table; only a small in-memory read cache fronts compose autocomplete so a keystroke is not a WebDAV request.

## Considered Options

- **Local Postgres store** — self-contained, but duplicates contacts the CardDAV server already owns and cannot share them with phones or other clients.
- **JMAP Contacts** — standardized (RFC 9610), but needs a JMAP server the stack does not run.
- **Read-only CardDAV** — smaller surface, but not an address book.

## Consequences

Contacts are only as available as the CardDAV server, and the deployment must keep that server's authentication in sync with the mail password (the shared-passdb assumption). Discovery through `.well-known` redirects can fail behind an edge that slash-redirects PROPFIND; the client falls back to the configured collection path, and the edge should be fixed rather than relying on that fallback. A later sync/cache layer can build on the same client without changing this decision.
