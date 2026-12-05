# Compatibility and support policy

This is the **v1.0 contract**. It records which interfaces stop moving, how they
may still change, what we test against, and what v1.0 deliberately does not
promise. Everything else in `docs/` describes how the software works; this file
describes what you may rely on.

It was written during the v1.0 effort. Until v1.0 is tagged, the frozen set below
is a statement of intent; from v1.0 onwards it is a promise.

## What v1.0 is

v1.0 is **a stability promise, not a feature milestone**. It means:

1. The interfaces named below are frozen, and the deprecation policy says how
   they may change.
2. An operator can run it and upgrade it: health endpoints to probe, and a tested
   upgrade path with a stated downgrade story.
3. The security properties are known: they were established by a threat model, an
   adversarial pass against its mitigations and a recorded external review. Those
   documents are history now (git, at the v1.0 and v2.0 security work) — the
   properties they found are held by the code and its tests, not by the prose.

New features arrive as 1.x. v1.0 adds no new feature surface beyond the additive
endpoints and tooling named below.

## Frozen interfaces

### Configuration

`docs/configuration.md` is the authoritative list of every key, and
`config.example.toml` mirrors it with development defaults. From v1.0 these
sections are frozen:

| Section | Purpose |
| --- | --- |
| `[server]` | listen address, base URL |
| `[server.tls]` | TLS termination toggle and certificate paths |
| `[imap]` | IMAP host/port/mode and connection-pool size |
| `[managesieve]` | ManageSieve host/port/mode |
| `[smtp]` | submission host/port, STARTTLS, timeouts |
| `[storage]` | backend selection: `postgres` (default) or `sqlite` |
| `[postgres]` | DSN and pool bounds |
| `[sqlite]` | embedded database path |
| `[session]` | cookie name, TTL, active key id, encryption key |
| `[limits]` | message size, attachment/recipient caps, page size |
| `[carddav]` | address-book endpoint and created-collection name |
| `[caldav]` | calendar endpoint and created-collection name |

The `[[session.retired_keys]]` array-of-tables is part of `[session]`, and is how
a rotated-out key stays readable until `webmail-rotate-key` has re-encrypted
every row. v1.0 adds a `--dry-run` flag to that command (see *What v1.0 is*).

Three keys are security-relevant and called out rather than left to the table:
`server.trusted_proxies` (only list a reverse proxy you control, since it decides
whose `X-Forwarded-For` is believed for login rate limiting),
`session.max_per_user` (concurrent sessions per user), and `session.idle_ttl`
(idle expiry).

Two behaviours are also part of the contract, because tooling depends on them:
keys are overridable with `WEBMAIL_*` environment variables, and **unknown keys
are rejected at startup** rather than ignored.

### HTTP routes

Registered in `internal/server/routes.go`. The inventory below is generated from
that file by `cmd/docsgen` (`./scripts/docs.sh`) — edit the router, never this
block. Every route in it keeps its path and method for the life of 1.x.

<!-- begin:routes -->
| Route | Access |
| --- | --- |
| `GET /calendar` | session |
| `POST /calendar/delete` | session |
| `GET /calendar/delete/confirm` | session |
| `GET /calendar/event` | session |
| `GET /calendar/new` | session |
| `POST /calendar/save` | session |
| `POST /calendar/visibility` | session |
| `GET /compose` | session |
| `GET /compose/draft` | session |
| `POST /compose/draft` | session |
| `POST /compose/draft/discard` | session |
| `GET /compose/draft/discard/confirm` | session |
| `GET /compose/draft/resume` | session |
| `GET /compose/forward` | session |
| `GET /compose/reply` | session |
| `GET /compose/reply-all` | session |
| `POST /compose/send` | session |
| `GET /contacts` | session |
| `POST /contacts/delete` | session |
| `GET /contacts/delete/confirm` | session |
| `GET /contacts/edit` | session |
| `GET /contacts/list` | session |
| `POST /contacts/save` | session |
| `GET /filters` | session |
| `POST /filters/activate` | session |
| `POST /filters/build` | session |
| `POST /filters/check` | session |
| `POST /filters/delete` | session |
| `GET /filters/delete/confirm` | session |
| `POST /filters/save` | session |
| `GET /filters/script` | session |
| `GET /healthz` | public |
| `GET /leave` | session |
| `GET /login` | public |
| `POST /login` | public |
| `POST /logout` | session |
| `GET /mail` | session |
| `POST /mail/attention` | session |
| `POST /mail/bulk/delete` | session |
| `GET /mail/bulk/delete/confirm` | session |
| `POST /mail/bulk/flag` | session |
| `POST /mail/bulk/move` | session |
| `POST /mail/invitation` | session |
| `GET /mail/message` | session |
| `GET /mail/message/attachment` | session |
| `POST /mail/message/delete` | session |
| `GET /mail/message/delete/confirm` | session |
| `POST /mail/message/flag` | session |
| `POST /mail/message/images` | session |
| `GET /mail/message/part` | session |
| `GET /mail/messages` | session |
| `GET /mail/search` | session |
| `GET /mail/updates` | session |
| `GET /manifest.webmanifest` | public |
| `GET /readyz` | public |
| `GET /settings` | session |
| `POST /settings` | session |
| `POST /settings/identities` | session |
| `POST /settings/identities/delete` | session |
| `GET /settings/identities/delete/confirm` | session |
| `GET /static/` | public |
| `GET /sw.js` | public |
| `POST /undo/{id}` | session |
| `GET /{$}` | public |
<!-- end:routes -->

`public` routes answer before a session exists: the landing redirect, the
sign-in form, the static assets, the service worker, the PWA manifest and the
two probes. `session` routes sit behind the signed-in session, which is where
every mail, calendar, contacts, settings and filter surface lives.

**One row has left this table as part of the 2.0 line.** `GET /help` — the
keyboard-shortcut page — was removed at operator direction, and the removal
landed in the v1.11 working tree ahead of the 2.0 tag rather than at it. It is
recorded as a 2.0 change, not as a 1.x deprecation: the row is gone because the
2.0 contract will restate this table without it. Nothing a reader could reach was
lost. The keyboard map is a `<dialog id="keyboard-help">` that
`templates/base.html` draws on every page with a mailbox, opened by the footer's
`?` button and by the `?` key (`static/keyboard.js`), so the page removed
rendered only what that dialog already renders. Until 2.0 is tagged, this
paragraph is the whole difference between this table and the 1.x one: no other
route differs.

The health endpoints are part of the v1.0 surface, not a later addition: both are
frozen alongside the rest of the route table, they are unauthenticated (a probe
cannot sign in), and they answer with a constant body so they disclose nothing.
Their semantics — liveness never consults storage, readiness is bounded by a
timeout — are documented in [`docs/deployment.md`](deployment.md).

### Storage schema

Schema changes ship as migrations in `migrations/postgres/` and
`migrations/sqlite/`. From v1.0:

- Existing tables, columns and their meanings are frozen.
- Migrations are **additive**: a new column or index may appear; an existing
  column is not renamed or retyped within 1.x.
- The two dialects evolve in lockstep, because both backends are first-class and
  are validated by one shared conformance suite
  (`internal/storage/conformance`). The SQLite set carries one migration the
  Postgres set does not — the FTS5 envelope index — because Postgres searches by
  scan instead.

### Additions after v1.0: v1.5 remains additive

v1.5 (the triage release) added to this surface without changing any meaning
frozen above. Everything listed here is part of the contract from v1.5 onward
and follows the same deprecation policy; nothing here renames, removes or
retargets a v1.0 route, column or behaviour.

**Routes.** Registered like the others in `internal/server/routes.go`, all
authenticated and all additive:

| Route | Purpose |
| --- | --- |
| `POST /mail/bulk/flag` | batch flag or unflag the checked set in one UID STORE; the button names its intent in `action=flag\|unflag` |
| `GET /mail/bulk/delete/confirm` | renders the batch delete confirmation, naming the count and folder; a GET that writes nothing |
| `POST /mail/bulk/delete` | expunges the checked set, the same UID EXPUNGE path a single delete uses |
| `POST /mail/bulk/move` | UID MOVE (RFC 6851) the checked set into a destination validated against the current folder tree |
| `POST /mail/attention` | ensures `Reply Later` or `Set Aside` (idempotent IMAP CREATE, chosen by `which=reply-later\|set-aside`) and moves the set into it |

The bulk routes cap the set at one page (`maxBulkUIDs`) and validate CSRF before
any IMAP command. Where the server does not advertise MOVE, `/mail/bulk/move`
and `/mail/attention` report that they cannot act and the client does not render
the controls; no route is removed or hidden from the table above.

The existing `GET /mail/messages` list route also gained optional `q`,
`unread`, `flagged`, and `attachments` query parameters in v1.5 (the quick
filter). They are additive: a request without them is the v1.0 route, and they
are part of the contract from v1.5 onward because the list writes them into
linkable URLs.

**One route carries a parameter set that is part of the contract.**
`GET /mail/search`'s query parameters (`folder`, `subject`, `from`, `to`,
`text`, `since`, `before`, `unread`, `flagged`, `scope`, `page`) keep their
meaning from v1.5 onward. The seven-field search form left the mail header,
which is markup. (v1.5 recorded here that this route answered a plain request
with a dedicated search page and an htmx request with the results fragment; that
split is gone in 2.0 — see
[One document on every entry path](#one-document-on-every-entry-path-v20) below.)

**Schema.** One additive column, in lockstep on both backends:

| Migration | Change |
| --- | --- |
| `migrations/postgres/0008_user_density.sql` | `user_settings.list_density text NOT NULL DEFAULT 'auto'` |
| `migrations/sqlite/0009_user_density.sql` | the same column (this set's `0008` is the SQLite-only FTS index) |

It is defaulted, so a row written before it reads back as `auto` — exactly the
behaviour it already had. `migrations/schema_test.go` pins the migration set, so
another migration cannot land without that decision being taken on purpose.

**Delete semantics are unchanged.** Per-message delete is still
`POST /mail/message/delete` behind a confirmation, and batch delete is the same
UID EXPUNGE on a set behind its own confirmation. No Trash folder is used, no
`\Trash` move happens, and there is no undo: delete is permanent in v1.5 exactly
as it was in v1.0. Move is a new action beside delete, not a replacement for it.

**Upgrade and downgrade consequence.** v1.5 is the first release since v1.0 to
add a migration, so the plain binary-swap downgrade ends here: migrations are
forward-only, so an operator should take a dump (`pg_dump`, or `VACUUM INTO` on
SQLite) and keep the pre-v1.5 binaries before upgrading. The new column happens
to be readable by a pre-v1.5 binary, but that is luck rather than a promise and
does not extend to the next migration. The procedure, and the explicit v1.5
notes, are in [`docs/deployment.md`](deployment.md#7-upgrade-and-downgrade).

### Additions after v1.5: v1.6 remains additive

v1.6 (UX continuity and recovery) added six authenticated routes and no schema
migration. Nothing here renames, removes or retargets a v1.0/v1.5 route, column
or behaviour; delete stays expunge-with-confirm (now including Sieve scripts and
calendar events), and the saved draft continues to live in the account's
`\Drafts` folder exactly as it always has.

**Routes.** Registered in `internal/server/routes.go`, all authenticated and all
additive:

| Route | Purpose |
| --- | --- |
| `GET /compose/draft` | the saved-draft recovery notice; since 2.0 it is the mailbox page like every other surface, not a fragment on one entry path and a page on another |
| `GET /compose/draft/resume` | resumes the saved draft into the compose form |
| `GET /compose/draft/discard/confirm` | renders the discard confirmation; a GET that writes nothing |
| `POST /compose/draft/discard` | deletes the saved draft from `\Drafts` |
| `GET /calendar/delete/confirm` | renders the calendar-event delete confirmation, naming the event and its occurrence/series scope |
| `GET /filters/delete/confirm` | renders the Sieve-script delete confirmation, naming the script and whether it is active |

The underlying write routes are unchanged in what they do: the calendar and
filter confirmations submit to the same `POST /calendar/delete` and
`POST /filters/delete` that existed before, with the same CSRF validation, while
`POST /compose/draft/discard` is the new counterpart to the existing
`POST /compose/draft`. The two `GET …/delete/confirm` routes render only and make
no mutation, matching the existing `/mail/bulk/delete/confirm` convention.

**One route carries an extra parameter, with the same path and semantics.**
`GET /mail/message` now accepts an optional `back` parameter — the full
same-origin page the message was opened from. It is validated to `/mail` or a
`/mail/` path and travels in the URL, not a cookie; an absent or invalid value
falls back to the folder list. The route, its existing `folder`, `page` and `uid` parameters,
and the rendered message are otherwise unchanged.

**Transport budget.** Compose's HTTP request-body allowance accounts for the
base64 expansion of attachments restored from a saved draft. The decoded message
and attachment size limits are unchanged. The global middleware uses the same
outer allowance, so non-compose routes also tolerate that larger transport body;
their route-specific validation is unchanged.

**No schema change.** v1.6 adds no migration on either backend. The saved draft
is a marker-tagged message in the account's `\Drafts` folder (the same
representation the compose form has written since v1.0), not a new column or
table.

**Delete semantics are unchanged.** Per-message and batch delete stay
expunge-with-confirm; the new confirmations wrap the existing
`POST /filters/delete` and `POST /calendar/delete` without changing what they do.

### One document on every entry path (v2.0)

**Every HTML surface is a page.** For every HTML route in this document, and for
every entry path — a click, a typed URL, a reload, a no-JS load, Back or
Forward, an htmx region swap, an htmx history restore — the answer is the same
one document. A region swap is an **optimisation over that one composition**:
the same page, fetched again and reduced before it is inserted.

The document holds each of these exactly once:

| Selector | Count on every HTML route |
| --- | --- |
| `main#main` | exactly one |
| `header.app-bar` | exactly one |
| `footer.app-footer` | exactly one |
| ids | no id appears twice |

One exemption, and it is one exemption in both places: a surface with no mailbox
and no mode to name draws no bar and no footer. That is `GET /login` (the
sign-in card) and `GET /leave` (the leave warning), and both still have exactly
one `main#main` and no duplicate ids. `GET /mail/updates` is not a surface: its
long poll answers an `hx-swap-oob` bundle that patches two regions in place and
cannot be a document.

**The htmx behaviour this promise rests on.** Measured against the bundled htmx
4.0.0 (v2.0 ticket 02), and no longer incidental:

| Behaviour | What the contract is |
| --- | --- |
| `hx-select` + `outerHTML` | A swap site names a **narrow region** — `#message-list`, `#mail-pane`, `#contacts-list`, or the surface's own region (`#compose-draft`, `#compose-status`, `#calendar`, `#filters`, `.settings`) — in `hx-select` and asks for `outerHTML`, so a region is replaced by that region. A swap site **never names `#main`**: the shell is not a region, and selecting it is how a whole document ends up nested inside a page. |
| `HX-Replace-Url` | A quick-filter refinement (`GET /mail/messages?refine=1`) replaces the current history entry instead of pushing one, and the response names the URL it leaves: the mail page carrying the same folder, page and filter. The `refine` marker itself never reaches the address bar. A pager click pushes its own page URL instead. |
| `HX-Request-Type` | The runtime sends it and the server **must not branch on it**. Measured: it reports `full` both for a region swap that carries `hx-select` and for a body swap, so it cannot tell the two apart. `HX-Request` — present on an element-triggered swap, absent on a history restore — is the only request header the renderer reads. |

**What 2.0 changed.** The structure is the release; there is no new feature
surface here.

- **Four pane-swap routes became page renders:** `GET /mail/messages`,
  `GET /mail/search`, `GET /compose` and `GET /contacts/list`. The compose family
  followed them (`/compose/reply`, `/compose/reply-all`, `/compose/forward`,
  `/compose/draft`, `/compose/draft/resume`, `/compose/draft/discard/confirm`),
  as did the two delete confirmations (`GET /mail/message/delete/confirm`,
  `GET /mail/bulk/delete/confirm`), which had rendered a fragment as if it were
  a page. Every one of them now answers every entry path with the page, and the
  swap site selects its region out of it.
- **`GET /help` was removed**, as recorded beside the route table above.
- **The fragment path remains**, as an optimisation over the one composition
  rather than a second document. It is what a region swap is answered with where
  a route has not been converted; it renders the same subtree the page embeds.
  The decision, its alternatives and its cost are
  [ADR-0020](adr/0020-one-composition.md).
- **A new HTML route must declare its surface.** It joins the invariant's
  inventory, or states in code why it renders no document, so it cannot dodge
  this promise quietly. The inventory, the invariant and the route-declaration
  check are one test file, `internal/server/composition_internal_test.go`.
- **This section is guarded, not just written.** A Go test parses this file and
  asserts that every route in the tables above is registered on the router, so a
  row naming a route that does not exist — or a frozen route that quietly leaves
  the router — fails the build rather than the promise. A second assertion reads
  the four selectors above out of a rendered page for a representative surface
  each, using the same invariant the surface tests use. The guard is
  `internal/server/compatibility_contract_internal_test.go`, and it is why the
  route tables are parsed rather than trusted: see
  [How this document is maintained](#how-this-document-is-maintained).

**Which markup is contract, and which is not.** Restating *What is deliberately
not frozen* for the part 2.0 made load-bearing:

| Markup | Status |
| --- | --- |
| `main#main`, `header.app-bar`, `footer.app-footer`, unique ids | **Contract** — the one-document promise above |
| The app bar's five destinations: Mail, Calendar, Contacts, Settings, Filters | **Contract** — one bar above `#main` lists all five, inline on a wide viewport and behind one disclosure control below 44rem |
| `#message-list`, `#mail-pane`, `#contacts-list` | **Contract** — the regions a swap site names, so a swap of one surface cannot arrive as another |
| Every other id, class name, attribute name, element order, template name, and all styling | **Not contract** — may change in any release |

A change to a **Contract** row is a decision, not an edit: it needs an ADR and a
change to this document, like every other frozen interface. Class names and
styling may move without either.

### What is deliberately *not* frozen

Saying what is frozen is only useful next to what is not:

- **The plugin hook API is not part of the contract.** `internal/plugins` is an
  internal seam. `hooks.md`-style commitments do not exist, and
  [ADR-0004](adr/0004-plugin-seams-not-plugins.md) records the seams as the only
  extension point — a decision, not a contract.
- **Internal Go packages are not public API.** `internal/...` may be reorganised
  in any release. The supported interfaces are the binary, its config, its routes
  and its schema.
- **HTML, CSS and template markup are not a contract**, with one exception. The
  fragments, class names and DOM structure may change in any release. The
  exception is the handful of selectors and destinations named under *One
  document on every entry path* above (`main#main`, `header.app-bar`,
  `footer.app-footer`, unique ids, the bar's five destinations, `#message-list`,
  `#mail-pane`, `#contacts-list`); those are frozen because 2.0's one-composition
  promise is stated in them, and their test lives in
  `internal/server`. Everything outside that list is not contract.
- **Log message wording is not a contract.** The `slog` records and their fields
  are for humans; do not build parsers on them beyond the level and message
  presence.

## Deprecation policy

A frozen interface is never removed or changed in place. It is deprecated first:

1. **Announce.** The release that deprecates it says so in its release notes and
   in this document's successors, and — where the process can warn — logs a
   startup or request-time warning naming the replacement.
2. **Keep working.** The deprecated form keeps working for at least one further
   minor release, and until the next major version after that where it is
   practical to do so.
3. **Remove.** Removal happens in a major version (2.0), not a 1.x minor.

This policy governs the 1.x line, and it is intact: no 1.x release removes or
changes a frozen interface in place. A change that belongs to the upcoming major
is a different thing — it is listed in the HTTP routes table as a 2.0 change, and
the 1.x freeze is not amended to allow it. `GET /help` is the first of those: a
2.0-line removal, landed early in the v1.11 working tree at operator direction
and recorded beside the table it left. When 2.0 is tagged, this section is
replaced by the 2.0 contract, which restates the routes table in full.

Per interface:

- **Config keys.** Removing a key is a breaking change, because unknown keys are
  rejected at startup and the process would refuse to boot. A deprecated key
  therefore warns at startup for at least one release before it is removed.
  Renames are performed by accepting the old name with a warning.
- **Routes.** A renamed route serves a redirect or alias from the old path for at
  least one minor release.
- **Schema.** A column is dropped only after the release that stopped writing it,
  and never in the same migration that migrates data away from it.

## Support envelope

"Supported" means **we test this**; it is not a claim about what might work.

| Component | Supported | Notes |
| --- | --- | --- |
| Dovecot | 2.3, 2.4 | special-use folders, `mail_max_userip_connections` ≥ pool size, IDLE |
| Postfix | 3.x | submission on 587 with STARTTLS |
| Postgres | 14+ | the default backend |
| SQLite | via the bundled CGO-free `modernc.org/sqlite` | **single writer**; one instance, local disk, never a network filesystem |
| Browsers | evergreen, current and previous major | Chrome, Firefox, Safari, Edge |

Anything outside this table is **best-effort**: we will not knowingly break it,
but it is not tested, and a bug that appears only there is not a release blocker.
Specifically: Dovecot older than 2.3, non-Postfix submission servers, Postgres
below 14, other database engines, and browsers without service-worker support.

The **scale envelope is deliberately unstated**. No user count, mailbox size or
concurrency figure is promised in 1.0, and none of the numbers behind the design
is a sizing measurement. The per-operation latencies in
[`docs/benchmarks.md`](benchmarks.md) *are* measured, and are reported as
latency with their hardware caveat, not as capacity guidance. Sizing guidance is
deferred to 1.x.

## Supported upgrade sources

**v0.9 only.** An installation older than v0.9 upgrades through v0.9 first, then
to v1.0. Anything further back is not a supported source, and this is stated
rather than implied because an untested multi-version jump is where data loss
happens.

The tested path, its verification on both backends, and the downgrade story are
delivered by the v1.0 upgrade-path work and recorded in
[`docs/deployment.md`](deployment.md); this section records *which* sources are
promised, not how the path is tested.

## Deliberately not addressed in v1.0

Recorded so that a reader can tell a decision from an oversight:

- **Localization and WCAG conformance are not addressed in 1.0.** The UI is
  English-only, and accessibility beyond semantic markup and keyboard shortcuts is
  not claimed.
- **Prometheus and structured metrics beyond `slog` + request id do not ship.**
  Observability is health/readiness endpoints plus logs.
- **Live `QUOTA` and live ManageSieve are untested and unsupported.** The code
  exists for the standard Dovecot/Pigeonhole stack; it is not verified against a
  real server here, and a deployment relying on it does so on its own.
- **Offline queued actions and client-side sync do not ship**, and may not be
  added without superseding [ADR-0014](adr/0014-offline-service-worker.md), which
  forbids them. Offline reading is read-only.
- **S/MIME and calendar sharing/ACLs do not ship** — see ADR-0013 and the DAV
  server's missing `access-control`.
- **Plugin loading does not ship.** Compile-time seams and an internal hook bus
  exist; nothing loads a plugin.

## How this document is maintained

This file is the contract the rest of the work is measured against. A change to
what is frozen, to the deprecation policy, or to the support envelope is a
decision, not an edit: it needs an ADR, and the release checklist checks this
file against the tree before the release is tagged. Every interface named above
is verified against the source rather than recalled.

Since 2.0 the route tables and the one-document promise were machine-checked by
`internal/server/compatibility_contract_internal_test.go`. That test is gone: the
documentation doctrine ([ADR-0027](adr/0027-documentation-is-generated-or-pruned.md))
tests code, not prose, and the route inventory it compared against is now
generated from `internal/server/routes.go` by `cmd/docsgen` (`./scripts/docs.sh`)
inside the marked block above. What remains hand-written here — the promises, the
frozen families and the access rules — is reviewed, not asserted. A row that
promises a route the router does not register is a review finding rather than a
build failure.
