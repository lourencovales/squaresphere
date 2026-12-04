# Release notes — v2.0

**Draft.** These notes are written as the 2.0 line lands and are not final until
the tag exists; the authoritative list of user-visible changes is the `[v2.0]`
section of [`CHANGELOG.md`](../CHANGELOG.md).

**One composition release, plus the hardening the audit found.** Every surface
is a page. No route, parameter, storage or protocol meaning changes; what
changes is that a surface answers one document on every entry path instead of
depending on how the reader arrived, and that the markup the promise is stated
in is now named in the contract and guarded by a test. The same release carries
the security, server and dependency work recorded under *Hardening* below, and
the upgrade steps are no longer "replace the binary": see *Upgrade*.

## The short version

In 1.x there was no rule for which of the two was the document, so "what does
`GET /mail/search` return?" had the answer "it depends": a dedicated page on a plain request, the mailbox
pane's content on an htmx swap. Two templates per surface meant a surface
reached by Back could differ from the same surface reached by a click, a
fragment could drift from the page that embedded it, and `docs/compatibility.md`
had to promise the split — in two places.

v2.0 removes the second home. The routes that split —

- `GET /mail/messages`, `GET /mail/search`, `GET /compose` and `GET
  /contacts/list`, plus the compose family (`/compose/reply`,
  `/compose/reply-all`, `/compose/forward`, `/compose/draft`,
  `/compose/draft/resume`, `/compose/draft/discard/confirm`) and the two delete
  confirmations (`GET /mail/message/delete/confirm`, `GET
  /mail/bulk/delete/confirm`), which rendered a fragment *as* the page —

now render the one document on every entry path, and a region swap selects its
region out of that document with `hx-select` and `outerHTML`.

`GET /help` is gone. The keyboard map it rendered is a dialog the layout draws
on every page with a mailbox, opened by the footer's `?` and by the `?` key, so
nothing reachable was lost.

## What this asks of a reader

- **A bookmark keeps working.** Every frozen path and method is unchanged;
  `GET /help` is the only removal, and it is recorded in the route table.
- **A script that scraped a fragment gets a document.** A request with
  `HX-Request: true` to a converted route is answered with the whole page, not
  the region. That is the intended trade: the page is the contract, the region is
  an optimisation.
- **Markup is now partly contract.** `docs/compatibility.md` freezes
  `main#main`, `header.app-bar`, `footer.app-footer`, unique ids, the app bar's
  five destinations, and `#message-list`, `#mail-pane` and `#contacts-list`.
  Everything else — other ids, class names, ordering, styling — is still not
  contract.

## Where the reasoning lives

- [`docs/adr/0020-one-composition.md`](adr/0020-one-composition.md) — the
  decision, the alternatives rejected (re-nesting the divergent surfaces in the
  shell; keeping the dual path and patching symptoms; swapping the whole body;
  branching on `HX-Request-Type`), the consequences, and the one honest cost: a
  region swap now sends a whole document, so `hx-select` correctness is
  load-bearing and is guarded by the swap-site tests rather than by the
  framework.
- [`docs/compatibility.md`](compatibility.md) — the contract itself: the frozen
  route tables, the one-document promise and its selectors, the htmx behaviour
  the promise rests on, and the explicit list of what is *not* contract.
- `internal/server/composition_internal_test.go` — the invariant, stated once,
  and the inventory every HTML route has to declare itself in.
- `internal/server/compatibility_contract_internal_test.go` — the guard that
  parses the contract document and the router against each other.

## Hardening

The security audit and the availability review behind this line found defects
in paths the 1.x line shipped, so the fixes are here rather than in a 1.x patch
— several are the kind an operator should deploy for, not schedule.

- **TLS now actually applies.** `[server.tls]` was parsed, validated and
  documented in 1.x, but the listener never used it: enabling it served plain
  HTTP on that port, with a `Secure` session cookie the browser then dropped.
  A deployment that believed it was serving TLS should check what it was
  serving. The listener now requires TLS 1.2 and refuses to start on unusable
  certificate or key material instead of silently degrading.
- **SIGTERM drains.** A stop signal used to kill the process outright, cutting
  in-flight sends and leaving IMAP IDLE sockets for the server to time out. It
  now stops accepting, waits up to 15 seconds for in-flight requests, and closes
  storage, IMAP, IDLE and ManageSieve in order. A restart during a send is safe.
- **The server has timeouts it did not have.** Read, idle and header timeouts
  are bounded, and each long-lived path — the event long poll, attachment
  streaming, `/static/` — carries its own write deadline, so a client that reads
  one byte and stops can no longer pin a connection and the pooled IMAP
  connection behind it.
- **Sessions and origin.** The session cookie is always written as
  `__Host-<name>`; `session.cookie_name` still names it, but cannot remove the
  prefix. A sibling subdomain can no longer plant or shadow a session. The app's
  CSP names `form-action`, `base-uri` and `object-src` explicitly.
- **The service worker no longer stores mail.** Navigations are not cached at
  all, only the public shell, so signing out and having another person use the
  same browser profile no longer risks serving the previous user's pages from
  cache.
- **Login is rate-limited per address as well as per account**, and the counting
  no longer punishes a correct password. Every login outcome is one `info` log
  line that names the resolved client address and never distinguishes a
  nonexistent account from a wrong password.
- **CardDAV and CalDAV request paths are authorized by the app.** Resource paths
  from a request were passed to the DAV library, which resolves them against the
  configured host, so an authenticated user could reach another principal's
  cards and events. Paths are now validated against the collection the user
  owns.
- **Smaller, still worth knowing:** the undo stack no longer holds the plaintext
  IMAP password, compose spools attachments to temp files instead of RAM, a
  ManageSieve script name cannot split a command, and a world-readable
  `config.toml` is reported at startup with the `chmod` that fixes it.

## Dependencies

go-imap/v2 `beta.9`, go-managesieve v1.1.0, `modernc.org/sqlite` v1.64.0 and
go-webdav v0.8.0, plus the root module's safe transitive set. Nothing in the
config or the stored data changes with any of them; the search index behaviour
was compared before and after the SQLite bump, and the DAV path guard was
re-proven against the new client. The procedure for a beta bump is
[ADR-0023](adr/0023-beta-dependency-upgrades.md).

## Upgrade

**One migration pair, one new key, and a unit file to re-install.**

- Run `webmail-migrate` (Postgres) or `webmail-migrate-store` (SQLite) before
  starting the new binary. `0013_render_cache_lifecycle` (Postgres) /
  `0014_render_cache_lifecycle` (SQLite) adds two indexes to the persisted
  render cache so a deleted message takes its cached render with it; it changes
  no column and no row, so the previous binary still reads and writes the table
  if you roll back.
- `[log] level` (`WEBMAIL_LOG_LEVEL`) is new, defaults to `info`, and accepts
  `debug`, `info`, `warn` or `error`. `debug` is where per-message and
  per-IMAP-command detail lives, including the connection-pool health record;
  `info` stays one line per decision or outcome.
- Re-install `systemd/webmail.service` if you use the shipped unit: it gains
  `StateDirectory=webmail`, `StateDirectoryMode=0700` and `UMask=0077`. Without
  them the documented SQLite deployment cannot create its database at all, and
  its `-wal`/`-shm` sidecars carrying encrypted vault pages are created 0644.
  If you run the unit from `docs/deployment.md` rather than from the repository,
  copy those three lines across.
- Static asset URLs are content-addressed (`/static/<hash>/…`). The unhashed
  path still serves, so a page rendered before the restart is slow, not broken.

A deployment that pinned a fragment-scraping integration should read *What this
asks of a reader* above first.
