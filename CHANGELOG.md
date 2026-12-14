# Changelog

All notable changes to Squaresphere are recorded here: the shipped entries, then
the release narrative that used to live in `docs/release-notes-v*.md`. The release
workflow extracts the section matching the pushed tag (`## [vX.Y.Z]`) up to the
`<!-- /release-body -->` marker and uses that as the release body, so each
released version needs a heading in exactly that form and exactly one marker.

## [v2.0] - 2026-12-14

<a id="release-v2.0"></a>

What changes after the betas: the product's name, three corrections to the
keyboard contract, the packaging that makes an Arch install one command, and
the fixes and hardening below.
The betas' content — the interaction model, the SQLite backend, the theme
preference, the one-binary deployment, delete-to-Trash — is the [v2.0-beta],
[v2.0-beta-2] and [v2.0-beta-3] sections below.

- **The product is squaresphere** (ADR-0034) — a play on Roundcube. The
  module path, the binaries, the systemd unit and its paths, and the
  configuration surface rename with it: the environment prefix is
  `SQUARESPHERE_`, and the legacy `WEBMAIL_` spelling keeps working for one
  release so an upgrade reconfigures at the operator's pace (the fallback is
  scheduled to go at v2.1). The session and CSRF cookie names rename too, so
  every signed-in browser is logged out exactly once at upgrade. The
  repository is public as of this release; the credential audit behind that
  scanned all 964 commits and found fixture data and nothing else.
- **An Arch package ships with the source** (`packaging/arch/PKGBUILD`):
  `makepkg` builds the hardened binary and installs it with the systemd unit,
  the service user, and the config example — build, install and update are
  one workflow on an Arch box.
- **/ opens the search page**, scoped to the folder you are in, where the
  pane renders the Search control — the convention Gmail and GitHub set. The
  quick filter keeps no key: the field is visible at the top of the list
  header, with its Unread, Flagged and Attachments chips. The slash is
  claimed on every surface, because Firefox opens its own quick-find bar on
  an unprevented /.
- **l is retired.** Reply Later stays a folder with its controls where they
  render; a one-key move to it asked for muscle memory nothing else shares.
- **Enter opens the Move dropdown.** Browsers disagreed — Firefox did
  nothing, Chrome opened the menu — and open-on-Enter is what the key that
  activates everything else on the bar should do. The chosen folder still
  moves only through the Move button, so a stray Enter never relocates mail.
- **The action keys fire while a checkbox has focus.** Checking rows with
  the mouse left focus on the checkbox, which the keyboard map treated as a
  typing surface, so the action keys died exactly when a checked set existed
  to act on.
- **The More menu is clamped to its buttons.** A percentage width resolved
  against the wrong containing block and let the menu overflow the controls
  that open it.
- **The IMAP wire is logged at debug level.** With
  `SQUARESPHERE_LOG_LEVEL=debug`, the client's protocol trace lands in the
  log — commands, responses, and the literal bytes of a desync — with
  credentials redacted positionally, so the `( `-shaped desyncs that need a
  wire dump to diagnose are capturable in production.
- **The single-contact layout stays at the top of the page.** The contacts
  form used to span both grid rows, stretching the search strip and starting a
  short list halfway down the page; the strip and the list are one wrapper now,
  so the form's height stays in its own column.
- **The unread badge no longer breaks its folder row.** A long folder name with
  a large count wrapped the row and stretched the pill; the badge now displays
  `99+` with the exact count in its title, and the name ellipsizes while the
  badge cannot shrink.
- **Recurring events cannot expand without bound.** Calendar expansion now
  stops at 1,000 occurrences in a rendered window (100,000 scanned from
  `DTSTART`) and skips a denser rule with the existing warning, so a crafted
  `FREQ=SECONDLY` invitation cannot exhaust the process when a view is opened.
- **Web Push subscriptions are hardened.** An endpoint must be an `https://` URL
  on the default port with no credentials and no non-public IP literal;
  delivery resolves through a guard that refuses private, loopback, link-local
  and reserved addresses, ignores proxies and redirects, and is bounded by a
  10 s timeout. Each user may hold at most 10 subscriptions, an endpoint owned
  by another account cannot be repointed, and a gone endpoint is pruned once
  instead of retried for every alarm. The stored User-Agent is truncated on a
  rune boundary.
- **Dependency advisories cleared** — `golang.org/x/net` v0.64.0 fixes the
  reachable IDNA CPU advisory (and the ReverseProxy trailer issue), and the
  indirect `golang-jwt/jwt/v5` moves to v5.2.2; `govulncheck ./...` reports no
  vulnerabilities.
- **The docs are written for operators.** The README carries a candid origin
  story and points to the operator documents; the deployment, configuration and
  compatibility references drop ADR and internal implementation links, and
  `config.example.toml` no longer uses the pre-rename product name.
- **The docs' screenshots are re-captured** on the renamed build — mail, the reader, calendar and contacts, at the window the grammar declares them for.

<!-- /release-body -->

## [v2.0-beta-3] - 2026-12-09

<a id="release-v2.0-beta-3"></a>

The interface work, the deploy-shape fix, and the realtime and history
repairs the beta-2 deployments surfaced.

- **The interface theme is a per-account preference** (ADR-0032). The settings
  page gains a Theme control — follow the operating system (the previous and
  still-default behaviour), light, or dark — stored with the account and
  rendered server-side, so the choice follows the reader across devices with
  no flash before first paint. Ships one migration
  (`0015_user_theme.sql`; SQLite `0016`).
- **The deployment is one binary** (ADR-0033): the server applies pending
  Postgres migrations itself at startup — the default — so a release is copy
  `webmail`, restart. `storage.auto_migrate = false` keeps the DDL step an
  explicit `webmail-migrate` run for operators who want it. The stale-
  migrate-binary failure mode (a migrate older than the server reporting "up
  to date") is off the required path.
- **Delete moves to Trash** (ADR-0017's deferred revisit). Outside Trash and
  Junk a delete is one move to the account's \Trash mailbox — no
  confirmation, undone with the toast's Undo button — and the
  "permanently deleted" confirmation now appears only where it is true:
  deleting from Trash or from Junk, or on a server without a \Trash mailbox
  or the MOVE extension, which keep the expunge-with-confirm behaviour.
- **j and k walk adjacent messages while one is open**, the way they move the
  cursor in the list, clicking the view's rendered Previous/Next controls;
  the mode bar shows the hints only where neighbours exist.
- **Back and Forward are consistent across every page.** A swap that replaces
  a page now enters browser history, so Back returns to the page the user was
  looking at instead of popping past it (calendar event forms, the composer,
  contact and message confirmations, search pagination, the quick filter, and
  the rest of the swept surfaces), and saving an event or contact names the
  page the response re-rendered.
- **The realtime watcher recovers instead of stalling.** A server that ends
  its own IDLE, or a response the parser cannot place, used to leave the
  watcher deaf or dead for minutes at a time; it now re-issues on a healthy
  connection, and the SSE stream's flush through the middleware chain is
  fixed (a deleted pane was the old failure shape on every event page).

## [v2.0-beta-2] - 2026-12-09

<a id="release-v2.0-beta-2"></a>

The 2.0 contract reset and its ratified tickets, landed after the
[v2.0-beta] tag.

- **Contract — the v2.0 contract replaces the v1.0 contract.**
  [`docs/compatibility.md`](docs/compatibility.md) is rewritten around one
  principle: capability probing with defined degradation is the contract —
  never a vendor, version or capability vector. CONDSTORE and UIDPLUS stay the
  only requirements ([ADR-0030](docs/adr/0030-require-condstore-and-uidplus.md));
  everything else lands in a probe table stating what each extension buys and
  what degrades without it. The contract also states the sync-cursor rule (a
  modseq the server's history no longer covers yields a full refetch — a normal
  outcome), the submission contract (RFC 8314's dual port, TLS-only auth,
  `SIZE`/`8BITMIME`/`SMTPUTF8`), the browser contract (SSE realtime, Web Push
  reminders), and a not-adopted list with revisit criteria — QRESYNC, IMAP4rev2,
  UTF8=ACCEPT, OAuth2, JMAP, COMPRESS/NOTIFY. The rationale and the evidence are
  [ADR-0031](docs/adr/0031-v2-contract-reset.md); the items below are its
  tickets, each shipping its own entry.

- **IMAP — the client announces itself with ID (RFC 2971).** After login, when
  the server advertises `ID`, every connection — the auth probe, each pooled
  connection, the IDLE watcher — sends `ID ("name" "webmail" "version" …)`,
  so the server's `imap_id_log` distinguishes webmail's sessions from other
  clients'. An ID failure is diagnostics: it never fails a login.
- **IMAP — unread badges via LIST-STATUS (RFC 5819).** The sidebar's unread
  count was rendered from a field no source ever filled: always 0. A server
  advertising LIST-STATUS now gets one `LIST "" "*" RETURN (STATUS (UNSEEN))`
  per folder tree — the whole tree's counts in the command the tree already
  cost. A server without the extension shows no badge rather than paying a
  STATUS per folder.
- **Addresses — internationalized mailboxes compare as one mailbox.** RFC 6531
  lets the same address travel as a U-label or an A-label domain; the recipient
  dedupe, the address-book match and the iMIP attendee match now normalize the
  comparison key (NFC local part, IDNA A-label domain), so `user@bücher.example`
  and `user@xn--bcher-kva.example` are one person. The wire keeps what the
  user typed.

- **Reminders — calendar reminders deliver over Web Push.** A background
  sweep expands each user's upcoming `VALARM`s through recurrence and delivers
  every due reminder as an encrypted push (RFC 8030/8291/8292, VAPID
  authenticated) to each device the user subscribed from the settings page;
  endpoints the push service reports gone are pruned. Configured with
  `[push] vapid_public_key`/`vapid_private_key`/`vapid_subject`
  ([`docs/configuration.md`](docs/configuration.md)); unconfigured — the
  default — nothing changes: in-page notifications remain, and the subscribe
  endpoint says so instead of accepting a subscription. Desktop push arrives
  only while the browser process runs, a stated limitation of the mechanism.
  ([ADR-0031](docs/adr/0031-v2-contract-reset.md))

- **Realtime — the long poll is now a server-sent-event stream.** One
  `text/event-stream` per session at `GET /mail/events` replaces the 25-second
  long-poll at `GET /mail/updates`, which is removed: the route was frozen, and
  v2.0 is the only release where it can go without an alias
  ([ADR-0031](docs/adr/0031-v2-contract-reset.md)). The stream is served
  through the first-party htmx `hx-sse` extension, now vendored beside the core
  bundle (`static/ext/hx-sse.min.js`, pinned by sha256 in
  [`docs/frontend.md`](docs/frontend.md)) — the long poll's rationale, "the
  vendored bundle ships no SSE", was true only of the core file. What the
  browser gains: instant events instead of a poll cycle, automatic reconnect
  with backoff, and `Last-Event-ID` replay — a reconnecting page is re-synced
  on connect instead of waiting for the next change. The stream carries named
  `webmail:change` events naming the mailbox that changed; the page's own
  elements re-fetch their regions with the view state the user is actually
  looking at, so a persistent connection cannot go stale the way a re-armed
  poll could. A reverse proxy must not buffer the stream
  ([`docs/deployment.md`](docs/deployment.md) notes it; the app sends
  `X-Accel-Buffering: no`).

- **Breaking — `[smtp] starttls` is now `[smtp] tls_mode`.** The boolean key
  and its `WEBMAIL_SMTP_STARTTLS` override are replaced by
  `tls_mode = "implicit" | "starttls" | "none"` (default `starttls`, the same
  behaviour the bool expressed), sharing the vocabulary `imap.tls_mode` already
  uses. A deployment whose TOML still carries `starttls` will refuse to start
  with an error naming the key — delete it, and set `tls_mode` if 587/STARTTLS
  is not what you want. **Implicit TLS on 465 is now supported** (RFC 8314
  §3.3), and the client declares `SMTPUTF8` when the envelope carries an
  internationalized mailbox; `BODY=8BITMIME` is declared on every submission
  to a server that advertises it ([ADR-0031](docs/adr/0031-v2-contract-reset.md)).

- **Breaking — the mail server must have CONDSTORE and UIDPLUS.** Sign-in now
  verifies the server advertises both extensions (RFC 7162, RFC 4315) and
  refuses with a 502 naming them when either is absent
  ([ADR-0030](docs/adr/0030-require-condstore-and-uidplus.md)). Dovecot — the
  only server in the support envelope — has shipped both since long before the
  2.3 floor, so the requirement formalizes what was already true. What it
  removes is invisible degradation: a server without CONDSTORE re-fetched a
  whole folder's headers on every open, and a server without UIDPLUS broke
  draft saving outright while delete silently took a longer fallback path.
  A deployment whose server lacks either now fails at sign-in with a message
  an operator can act on, rather than degrading after sign-in with nothing in
  the interface to explain it.

<!-- /release-body -->

## [v2.0-beta] - 2026-12-08

<a id="release-v2.0-beta"></a>

The 2.0 line's contract is the v1.0 one restated: the 1.x promises carry over,
with the changes below. Entries landed here as they shipped; a change that
breaks a frozen interface still needs an ADR naming it
([docs/compatibility.md](docs/compatibility.md)).

- **Breaking — `GET /help` is gone.** The keyboard-shortcut page was removed at
  operator direction, and the removal landed in the v1.11 working tree ahead of
  this tag. It rendered nothing a reader could not already reach: the shortcut
  map is a `<dialog id="keyboard-help">` that the layout draws on every page with
  a mailbox, opened by the footer's `?` button and by the `?` key. A bookmark or
  a script that requests `/help` now gets the app's 404 page; the frozen route
  table in `docs/compatibility.md` records the change and why, and the dialog is
  unchanged.
- **Structure — one composition: every surface is a page.** The routes that
  answered a plain GET with something other than the page their own swaps landed
  in now render one document on every entry path — a click, a typed URL, a
  reload, Back/Forward, an htmx region swap, a history restore. `GET
  /mail/messages`, `GET /mail/search`, `GET /compose` (with `/compose/reply`,
  `/compose/reply-all`, `/compose/forward`, `/compose/draft`,
  `/compose/draft/resume`, `/compose/draft/discard/confirm`) and `GET
  /contacts/list` became page renders, and `GET /mail/message/delete/confirm`
  and `GET /mail/bulk/delete/confirm`, which rendered a fragment as if it were a
  page, are mailbox pages. A region swap is now an **optimisation over that one
  composition**: the response is the whole document and the swap site's
  `hx-select` reduces it to a narrow region, with `outerHTML` — never `#main`.
  The routes, their parameters and their meaning are unchanged; what changed is
  that there is one document instead of two. The decision, its rejected
  alternatives and its one honest cost are
  [ADR-0020](docs/adr/0020-one-composition.md).
- **Contract — `docs/compatibility.md` now names the markup it promises.** The
  one-document promise freezes four selectors (`main#main`, `header.app-bar`,
  `footer.app-footer`, no duplicate ids), the app bar's five destinations (Mail,
  Calendar, Contacts, Settings, Filters), and the three regions a swap site may
  name (`#message-list`, `#mail-pane`, `#contacts-list`). Everything else about
  the markup — other ids, class names, element order, styling — stays explicitly
  out of contract. The document also records the htmx behaviour the promise
  rests on (`hx-select` + `outerHTML` on a narrow region, `HX-Replace-Url` for a
  `refine=1` quick-filter refinement, and `HX-Request-Type` existing but not
  branchable). The document is reviewed, not tested: [ADR-0027](docs/adr/0027-documentation-is-generated-or-pruned.md)
  deleted the Go tests that parsed it, and the route inventory it used to carry
  is generated into [`docs/routes.md`](docs/routes.md) by `cmd/docsgen` instead.
- **Breaking — quota and ManageSieve are gone.** The `QUOTA` client and the
  sidebar meter, `internal/managesieve`, the seven `/filters` routes, the filter
  templates and the `[managesieve]` configuration section are removed
  ([ADR-0029](docs/adr/0029-quota-and-managesieve-are-not-in-the-2.0-surface.md)).
  Neither live path had ever run against a server that provides it, and three
  documents called them "config-gated" while nothing gated them. The app bar now
  lists four destinations — Mail, Calendar, Contacts, Settings — and the render
  baselines moved with it. **A deployment whose TOML still carries
  `[managesieve]` will refuse to start**, because unknown keys abort startup with
  an error naming the setting: delete the section.
- **Runtime — the vendored htmx moves from 4.0.0 to 4.0.2, skipping 4.0.1.**
  `static/htmx.min.js` is now the 4.0.2 build (sha256
  `fd25ba3fe5e44768756f23862a6daa4f928192199a121e825e882e719bc8aabd`), pinned in
  `docs/frontend.md`. **4.0.1 is deliberately skipped**: it worked around Chrome
  150–156 dropping HTML comments, and that workaround broke swaps on Chrome
  124–145 ([#4215](https://github.com/bigskysoftware/htmx/pull/4215), reverting
  [#4150](https://github.com/bigskysoftware/htmx/pull/4150)) — a range inside the
  browsers `docs/compatibility.md` promises to support. What this deployment
  gains is the history path and the debounce semantics: 4.0.1 improved
  Back/Forward reliability and the `hx-history-cache` POST stamp, restored 2.x's
  "a new trigger cancels a pending `delay`" for the autosave and quick-filter
  triggers, and fixed the `changed` modifier; 4.0.2 then stopped a pending
  `delay` being cancelled by `hx-on` handlers and fixed a spurious history
  restore on fragment navigation in Firefox 159+. No htmx attribute this app
  uses was removed or renamed — `hx-sync`, `hx-boost`, `hx-partial`, `hx-head`,
  `hx-sse`/`hx-ws` and `hx-live`, which the two releases also changed, are not
  used in `templates/`.
- **Timeline.** The 2.0-line changes listed here, this one included, landed in
  the v1.11/v1.12 working tree ahead of the 2.0 tag rather than at it, so a 1.x
  release carries none of them.
- **Layout — one navigation bar, and it lists places.** The app bar above
  `#main` is the app's only navigation and is drawn on every authenticated page,
  so a surface reached by a click, a typed URL, a reload or a browser
  Back/Forward restore carries the same bar with the same mode marked. It lists
  Mail, Calendar, Contacts, Settings and Filters; the keyboard map is not a
  destination but the footer's `?`, so the Help link is not one of them.
  Switching mode is a page load, so the mailbox toolbar keeps only its session
  controls (Compose, Search, who you are, Sign out).
- **Surfaces — the design pass and the review that tested it.** Eleven operator
  rulings on eleven surfaces and the UI review's own fixes landed after the
  composition work: one band above the list instead of two with Compose and
  Search in the filter row, two rows of calendar chrome instead of five, each
  filter pill one control, the message action row tiered with Delete outside
  the disclosure, contacts stacked as one column, compose on one measure, the
  identities column given the panel beside it, the reader's way back restored,
  and a 44px hit box for every app-bar destination on a phone. Geometry was
  re-baselined once per batch rather than per commit, and
  `.scratch/webmail-v2.0/issues/after-the-design-batch.md` records the order and
  which review claim did not reproduce.
- **Security — the DAV clients authorize the path, not the server.** CardDAV and
  CalDAV resource paths taken from the request were handed to go-webdav, which
  resolves a leading-slash path against the configured DAV host, so an
  authenticated user could read, overwrite or delete any resource on the shared
  server with their own credentials (`3325dba`). Both clients now run
  `dav.ValidateResourcePath` — empty, relative, traversing (including repeatedly
  percent-decoded `%2e%2e`/`%2f`) and collection-less paths are refused — and
  validate against the collection the user actually owns, discovered for the
  address book and from `ListCalendars` for the calendar, so the check and the
  rendered agenda agree. Every caller inherits it, and `df28675` re-proves the
  guard against go-webdav v0.8.0.
- **Security — credentials stopped being held.** The undo stack stored the
  plaintext IMAP password in every entry, up to 30 s × 50 of them (`6526735`);
  an entry now carries no credential and its closure reads the session user
  from the request context, answering with the standard expired-undo text when
  there is none. Compose stopped reading uploads into RAM: each is spooled to a
  temp file and the MIME writer streams it through a 64 KiB buffer, with
  `Cleanup` running on the success and the failure path, so a request's peak
  attachment memory is no longer the whole upload set (`4cde8c4`). A root
  `config.toml` — which may hold the key that decrypts every stored password —
  is gitignored, and `Load` warns with the path, the mode and the `chmod` that
  fixes it when group or world access is granted (`97ada14`).
- **Security — the login limiter has an address ceiling and pays back a
  success.** A coarse counter beside the keyed one caps failures per client
  address — 50 in the same 15-minute window, against the keyed counter's 5 — so
  a spray that spends one guess on each username meets a ceiling (`6fa1887`).
  It reserved its slot before the credentials were read and never returned it,
  so the fifty-first correct sign-in from one address answered 429; a success
  now releases the slot it reserved, one per success rather than the whole
  budget, so the anti-spray property holds (`41de3b6`). The limiter degrades to
  an in-process one when the shared store fails instead of refusing logins
  (`715d765`). Every login outcome is one `info` line — success, invalid
  credentials, locked out — carrying the resolved client address and the
  request id and no password, password-derived value or session id
  (`cd4c2d3`); a nonexistent account logs exactly what a wrong password logs, so
  the log is not a user-enumeration oracle. A locked-out reader is told the wait
  a retry needs rather than the window length (`dc9190a`, `4639ede`).
- **Security — the browser-facing surface.** `cookieName()` always returns
  `__Host-<configured name>`, so `session.cookie_name` names the cookie without
  being able to strip the binding and a sibling subdomain can neither donate a
  session nor shadow the real cookie (`7d4b38f`). The app CSP names
  `form-action 'self'`, `base-uri 'self'` and `object-src 'none'`, none of which
  inherits from `default-src` (`527715c`). The sandboxed message frame's
  accessible title names the sender and the subject instead of a generic
  "Message body", with its opaque origin, token list and frame CSP unchanged
  (`c866ca7`). The service worker caches the public shell only: an authenticated
  navigation is never stored, so a second user of the same browser profile
  cannot be served the first user's mail after a server-side session end
  (`7ce57ac`). ManageSieve's `GetScript` quoted the caller's name straight onto
  the wire, so a name carrying CR/LF split the command in two; the name paths
  validate first and `quote()` drops CR, LF and NUL as a backstop (`f173cc2`).
- **Server — TLS is applied, the process drains, and every socket has a bound.**
  `[server.tls]` was parsed, validated and documented while the listener was a
  bare `ListenAndServe`, so an operator who enabled it served plaintext HTTP
  with a `Secure` cookie the browser drops; the listener now serves through
  `ServeTLS` with TLS 1.2 minimum and fails the start on unusable key material
  rather than degrading (`7fbec63`). `main`'s body is `run(ctx)` under
  `signal.NotifyContext`, ending in a `Shutdown` bounded by a 15 s grace window,
  so in-flight sends finish and the storage, IMAP, IDLE and ManageSieve defers
  run — previously every startup error path called `os.Exit` and skipped them
  (`36bd8fb`). The listener gained a 5-minute `ReadTimeout`, a 2-minute
  `IdleTimeout` and a 32 KiB `MaxHeaderBytes`, none of which net/http bounds by
  default (`d3ef46b`), and each long-lived path states its own write deadline
  through `http.ResponseController` — a re-armed wait for `/mail/updates`, a
  fresh 10 s per 32 KiB chunk for attachment and part streaming, one absolute
  30 s for `/static/` — over a 2-minute server backstop, where a client that read
  one byte and stopped could pin a goroutine and its pooled IMAP connection
  indefinitely (`9522388`).
- **Server — the systemd unit can write its own database and keeps it private.**
  `ProtectSystem=strict` with no writable path meant the documented SQLite
  deployment could not create its database at all, and no `UMask=` meant the
  `-wal`/`-shm` sidecars carrying the encrypted vault pages were created 0644;
  the unit gains `StateDirectory=webmail`, `StateDirectoryMode=0700` and
  `UMask=0077`, and three tests read the unit and the runbook and fail if either
  regresses (`ebac0af`).
- **IMAP — a request's end reaches the socket, and an abandoned connection is
  not reused.** Thirteen command entry points ran under
  `boundedWait(context.Background(), …)`, so a closed tab or a timed-out page
  held a pooled connection for the full 30 s command timeout and the caller's
  cancellation bought nothing; they now thread the request's context through
  their interfaces (`2e512ed`). IMAP replies cannot be cancelled, so a command
  abandoned mid-flight marks its client broken and `Pool.release` closes it
  instead of returning a socket whose reader still holds the departed caller's
  reply. The four long-lived goroutines — the pool's command goroutine, the
  watcher's run loop and its IDLE wait, and the cold-sync fill — recover a panic
  with a stated decision for each, where before only the HTTP middleware
  recovered and one background panic took every session down (`ae31f6a`).
- **IMAP — the fan-out is measured, then cut.** `imap.TrafficCounter` tallies the
  commands and pool acquires one request costs, logged at `debug`, which is what
  turned the review's fan-out claim into before-and-after numbers in
  `tests/faketier` (`843c9c4`). Opening a message no longer builds a list page it
  renders nothing from — 8 commands/3 acquires to 6/2 (`74e0a86`); MOVE is
  probed once per open (`0e4eb03`) and, with the folder tree and the quota
  answer, once per request through a per-invocation memo (`32e23d6`); the pool's
  liveness NOOP stays, with the reason recorded (`3808900`). A filtered page and
  its total come from one statement carrying `count(*) OVER ()` instead of two
  scans, halving a filtered render's ~47 ms on a 10k-row corpus (`e656a18`).
- **Cache — the persisted render cache has a lifecycle, the in-memory one has a
  byte bound.** `message_render` had no deletion on expunge, wipe or UIDVALIDITY
  change and no age bound, so every opened message could leave up to a mebibyte
  behind for good; deletion hangs off the two seams every envelope delete already
  funnels through, and a 30-day `PurgeOlderThan` runs in the maintenance sweep,
  with one additive index pair per dialect (`0013_render_cache_lifecycle`, SQLite
  `0014_…`) that a previous binary still reads and writes (`005159a`). The L1
  render cache was bounded by 256 entries alone — roughly a quarter of a
  gigabyte of RSS at the part cap — and now evicts least-recently-used entries
  until a 64 MiB byte bound also holds (`e1c3cae`).
- **Dependencies.** go-imap/v2 to `beta.9` (`007a7b3`), go-managesieve to v1.1.0
  (`2548d85`), sqlite to v1.64.0 (`cf098b5`), go-webdav to v0.8.0 (`691a7b1`),
  the root module's safe transitive set to its latest patch/minor (`0f15184`),
  and the browser-smoke module's chromedp and cdproto (`798b3f9`). Each landed
  with the evidence its risk asked for: the betas diffed against the module
  cache for the behaviours this tree depends on, with the procedure written down
  in [ADR-0023](docs/adr/0023-beta-dependency-upgrades.md) (`81e42a3`); the
  SQLite bump checked over 19 search queries for byte-identical results, because
  the FTS5 trigram index comes from that module (`cf098b5`); the DAV traversal
  guard re-proven. ADR-0023 also records that the automation gap is open, with
  what was checked and why no config was added (`eaf30a9`).
- **CI, release and static assets.** govulncheck is a pinned (v1.10.0), two-tier
  gate in both the workflow and `scripts/ci.sh`, and checkout is SHA-pinned
  everywhere (`95f7199`); the release build carries `-trimpath` and
  `-ldflags "-s -w"` and publishes a sha256 beside the artifact, with a
  `test -s` so a missing checksum cannot report success (`54062ef`); the two
  committed ELF probe binaries are untracked (`77181a7`). `/static/` gained a
  content-hash ETag and gzip (`b3ba2f9`) and then content-addressed URLs — the
  layout emits `/static/<hash>/<asset>` answering `max-age=31536000, immutable`,
  while the versionless path keeps serving with `no-cache` because `static/sw.js`
  precaches those names by hand, and a stale hash redirects rather than 404s
  (`528d862`).
- **Configuration and behaviour.** `[log] level` (`WEBMAIL_LOG_LEVEL`) selects
  `debug`, `info`, `warn` or `error`, defaults to `info` and rejects any other
  value at startup, so `slog.Debug` — the pool-health record included — is
  reachable in production (`a81383e`). The undo stack is keyed per account
  instead of one process-wide stack, so one account's destructive action can no
  longer push another's entry out of the 50-entry window (`670a9f0`). A message
  may carry at most 1000 MIME parts, a breach reported as the existing parse
  warning (`5c16fb7`). The dead `internal/deps` pin package, three hooks nothing
  dispatches and the slice `omitempty` tags are gone (`11f78f9`).

<!-- /release-body -->

## [v1.11] - 2026-12-01

<a id="release-v1.11"></a>

Ponytail audit: **twenty findings, one per ticket, and no new feature.** A
whole-repo quality audit ranked twenty defects against `5598173`; this phase paid
them in its order — the eight must-fix correctness and availability defects where
the cache, the sync ladder and the request deadline meet, then twelve should-fix
and nice-to-have findings, mostly duplication, dead weight and one
migration-posture change. Four lane merges (`85fc007`, `1b96eab`, `fdfb1ed`,
`242ce57`) carry them. The audit's report is not carried on `main`, so every
finding is restated under its own heading in `.scratch/webmail-v1.11/record.md`,
and the seven findings that rested on a timing, query-plan or wire-protocol
hypothesis opened with a reproduction whose result decided the fix.

- **User-visible fixes.** A named `text/plain` part is an attachment *and* a body
  candidate again, through the shared classifier at both call sites
  (`TestParseKeepsNamedTextPartsAsAttachments`). Editing a contact keeps every
  address instead of the first: addresses are modelled as a list end to end
  through model, form, template and CardDAV write. The session cap can no longer
  evict the session that just logged in — `CapSessionsPerUser` takes a `keepID`.
  A refused CalDAV, CardDAV or ManageSieve call renders a generic sentence
  instead of raw internal error text, and the source gate now catches that shape.
  A Sieve script name carrying an embedded CR/LF/NUL is refused before the
  command line is built. A calendar save or delete builds its agenda page once,
  not twice, and two calendar toggles in different tabs no longer overwrite each
  other (single-row upsert on the existing primary key). The contacts form
  numbers its address rows from one.
- **Sync and realtime.** A delete or move the app performed records a local
  expunge in the mailbox index, so the next sync takes the patch rung instead of
  re-fetching the folder. A rebuild or wipe now runs on the detached cold-sync
  path: the page is served from the stale or partial cache and the next poll
  shows the result, so a large folder no longer fails the request that reached
  it. The syncing mark precedes the wipe and stays set when the UID listing
  fails. Stopping an IDLE watcher is bounded and runs outside the manager's
  mutex, and the eviction path that had two mail tabs tear down each other's
  watcher is deleted — at the cap the requested folder polls instead.
- **Performance, measured before it was claimed.** The Postgres date index now
  matches the `internaldate DESC NULLS LAST, uid DESC` order every list and
  search uses; on a 60 000-row INBOX the list query went from a parallel seq scan
  with a top-N heapsort (1681 shared buffers, 22.5 ms) to an index scan (6
  buffers, 0.06 ms). A message open at the part cap improved 78.5% on a render
  cache hit (98.02 ms → 21.08 ms) because the cache entry carries the
  dark-styling answer and the frame document's per-message inputs. The four round
  trips behind every authenticated request lost the per-request session write
  (the touch is skipped inside a one-minute interval, well inside the twelve-hour
  idle window) and an `ExpiresAt` branch that could not fire; the settings read
  traced at exactly one per request, below the two that would have justified
  memoising it, so it was left alone and the count recorded as the result.
- **Schema and the lean sweep.** One migration pair per dialect
  (`0012_date_index.sql`, `0013_date_index.sql`) recreates the index and drops
  seven columns nothing read: four per-message decode columns — three of which
  also recorded a wrong value — and three sync columns never written at all. It
  is the set's first non-additive migration, so the comment states the rollback
  path (restore the backup). The Postgres filter predicates are factored into
  `listFilterConds` and `searchConds` as SQLite already had them, and five dead
  exports including `store.Open` are deleted against a pre-change `deadcode`
  capture.
- **Gates.** One route-table test drives the real router with a valid session and
  a wrong CSRF token over every mutating route, and asserts its row count equals
  the number of `POST` patterns the router registers, so a mutating route added
  without a row fails the suite. The blueprint's `v1.11-1` phase is marked
  shipped.

Verification: per ticket, `gofmt -l .`, `CGO_ENABLED=0 go build ./...`,
`go vet ./...` and `go test ./...` clean, plus an independent reviewer; the
schema work ran against the dev Postgres cluster with `EXPLAIN (ANALYZE,
BUFFERS)` captured before and after, and the message-open benchmark is recorded
in `docs/benchmarks.md`. No ticket closed `wontfix`: every reproduction showed
the defect it was written for.

<!-- /release-body -->

## [v1.10.0] - 2026-11-19

<a id="release-v1.10.0"></a>

UI composition: **one page grammar, one field primitive, one idiom per state.** No
route, handler, htmx behaviour, palette or elevation change — twelve tickets,
thirteen commits (`50f6856..1e5ca91`), CSS and template structure plus the
documentation and gates that keep it there. The phase set out to stop every
surface inventing its own anatomy, and closed with a positive structural gate
that makes the primitives non-optional.

- **Page shell.** `--text-title` (`1.1rem`) is the one heading step, the back-nav
  anchor precedes every page heading, `.panel` is declared once, and the account
  pages share the `.page` column. `TestAppCSSTitlesShareOneStep`,
  `TestAppCSSPanelIsOneRule`, `TestPageShellTemplatesNameThePanel`.
- **`.field` primitive.** A label above its control, the ladder's smallest rung
  between them, the middle rung below, capped at `--measure-form`;
  `.field--wide` releases the cap. Seven per-surface field classes and both
  `7rem` label columns are gone (`TestAppCSSFieldIsOnePrimitive`,
  `TestTemplateFieldClassesAreThePrimitive`).
- **Pinned footer.** `body` is a viewport-height flex column, `#main` its
  stretching row, and the status footer is `position: sticky; bottom: 0`, so a
  short page ends on it instead of in a 388–552px void
  (`TestAppCSSPinsTheFooterToTheViewportBottom`).
- **Phone density and the row at 390px.** Chrome above the first row drops to
  the touch control height, the quota folds into the chip strip and the filter
  criteria collapse behind a native disclosure; the row becomes the single-line
  44px phone row with a hairline separator, and the selection column's width
  goes to the subject (`TestAppCSSPhoneCompressesTheChrome`,
  `TestAppCSSPhoneRowsAreSeparated`, `TestAppCSSPhoneRowSpendsNoTrackOnSelection`).
- **State primitive.** One `.empty-state`, one grouped `:disabled` rule, two
  hover idioms, one `a[aria-current="page"]` rule and one htmx indicator
  (`TestAppCSSEmptyStateIsOneRule`, `TestAppCSSDisabledControlsHaveOneIdiom`).
- **Compose, filters and calendar cells.** Compose gains the shared back link, the
  title step and a reserved status track; filters render one state instead of four
  simultaneous contradictory ones (`TestFiltersRendersOneState`); a busy month
  cell bounds its rows behind `.cell-more`.
- **Screenshot-review fixes.** What only a render showed: `#main` states the shell's
  bottom inset, so the last panel no longer meets the sticky footer's rule flush, and
  `cmd/shots` grows the emulated viewport to the document's height — pinning the vh-sized
  boxes at the nominal size first, then restoring it — so a full-page capture photographs
  the footer at the page's foot instead of stuck across the middle. `#compose-sent`,
  `/filters`' one-state `.filters-problem` notice and `/settings`' `Calendar reminders`
  become `.panel` boxes, and the settings heading-groups take the shared title step. At
  820px the sender lane caps at `min(14rem, 25%)` of the row, so a growth limit stops
  being spent before the flexible subject lane grows and subjects stop being clipped
  (`TestAppCSSMessageRowIsAFixedOriginGrid`); below `48rem` an unavailable quota segment
  (`#folder-quota.folder-quota--unavailable`) gives the chip strip its row back, so every
  folder chip fits on one row (`TestAppCSSPhoneFoldsTheQuotaIntoTheFolderStrip`).
- **Positive structural gate.** `TestEveryRouteRendersTheShellPrimitives`,
  `TestAppCSSRawLengthsAreAllowlisted` and
  `TestAppCSSRootDeclarationsAreInventoried` cover the half the negative
  assertions could not.
- **Tooling and bookkeeping.** `cmd/shots` is per-page fault-tolerant so the reader
  view is captured again; DESIGN.md is refreshed; `.scratch/webmail-v1.9` and
  `v1.10` phases are in `docs/blueprint.json`; and the CI path filter no longer
  ignores `DESIGN.md`.

Verification: `gofmt`, `CGO_ENABLED=0 go build ./...`, `go vet ./...` and
`go test ./...` clean; `python3 scripts/render-blueprint.py` byte-stable; browser
smoke green on the reference environment. Post-close follow-ups landed in the
same tree: `TestBlueprintMDMatchesJSON` guards the blueprint render, integration
fixtures moved to their own `FixtureCorpus` folder so the suite stops emptying
`test1`'s INBOX, `cmd/geometry` added a committed 110-metric geometry baseline,
and the design gates were tightened onto `DESIGN.md`.

<!-- /release-body -->

## [v1.9.0] - 2026-11-17

<a id="release-v1.9.0"></a>

Information-design port: **parcel's lessons, not parcel's pixels.** Seven tickets,
`4889427..50f6856`, on the existing server-rendered htmx and one-stylesheet
architecture — no new dependency, no route or schema change beyond the snippet
column's backfill.

- **ADR-0018 evolves the design language.** Glyph slots for flag/attachment, a
  second chroma role (`attention`) for starred/flagged state, a quote-depth bar
  ramp (`quote-1-bar`..`quote-3-bar`) and the mode bar join everforest's flat,
  token-only system.
- **The list row is a fixed-origin grid.** Sender at a fixed origin, flags as
  glyph slots, one snippet column, relative ages pinned right; hierarchy comes
  from weight and tone, not column headers (`TestAppCSSMessageRowIsAFixedOriginGrid`).
- **Snippet column.** Schema, opportunistic backfill and inline preview on every
  row, unquoted.
- **Reader.** Quote depth is encoded as indent + coloured bar + faint tint per
  level, the meta line joins the interpunct rhythm, and the action glyphs are
  drawn.
- **The keyboard is drawn.** A permanent mode-labelled bar with the live key map,
  each pair a real button, hidden on a phone (`TestAppCSSDrawsTheModeBarAsAPlainBand`).
- **Search matches are coloured**, not highlighted: the matched substring renders
  in the accent inside subject and snippet.
- **Ticket 07** closed the phase-2 browser-smoke pass: the phone row's subject lane
  was starved by an over-wide sender ceiling, the reader's meta tail ran on, and
  the search probe counted rows with a pre-v1.9 selector.

Verification: `go build ./...`, `go vet ./...` and `go test ./...` clean; browser
smoke `cmd/smoke` exits 0 with every implemented check PASS/SKIP and `cmd/diag`
reports no FAIL against the current tree.

<!-- /release-body -->

## [v1.8.0] - 2026-11-07

<a id="release-v1.8.0"></a>

Post-v1.7 screenshot review: **three ranked findings, three fixes.** Template and
CSS only — no route, handler or schema change — from an independent review of the
v1.7-final captures.

- **The calendar month/week grid stacks below `48rem`** instead of clipping seven
  columns into a phone, and an event-heavy desktop cell no longer overflows.
- **Every section page has a way back to mail.** Calendar, settings, contacts and
  filters gained the same back link the search page already had, above the
  heading.
- **An empty search query is a neutral empty state**, not the red `role="alert"`
  error it rendered before.

Recorded as out of scope: desktop sparseness on the marketing-ish surfaces (a
deliberate density decision), test-data artifacts in the captures, and the
dev-environment's unreachable ManageSieve. Verification: `go build ./...`,
`go vet ./...` and `go test ./...` clean; screenshots re-captured for the three
changed surfaces.

<!-- /release-body -->

## [v1.7.1] - 2026-11-04

<a id="release-v1.7.1"></a>

Navigation and history patch: **the URL names the page.** No schema, route,
palette, geometry or client-script change — three markup attributes, two
view-model URLs, one response header, and a shell reused for the whole-page
message render. Every other existing behaviour test stays green; three that
encoded the old address-bar behaviour were updated with the contract they now
pin (`TestMessageListPagerPreservesFilter`,
`TestMailPageHeaderRendersTheQuickFilter`, and `TestMessageViewActionEmphasis`,
which now measures the message surface rather than the whole page), and the
message-restore guard was strengthened to assert the shell it had always
claimed.

- **Folder selection is a history entry.** The folder anchor carried the right
  page URL but no `hx-push-url`, so selecting Archive swapped `#main` and left
  the address bar on `/mail` (INBOX). Back from a message opened there restored
  INBOX — the reported bug. The anchor now pushes `/mail?folder=…`, and attention
  folders ride the same anchor.
- **The pager carries two URLs.** `href` and `hx-push-url` are the mail page
  (`PrevPageURL`/`NextPageURL`); `hx-get` stays the `/mail/messages` fragment the
  swap needs. Before, both were the fragment route, so the no-JS pager rendered a
  bare list with no shell.
- **A quick-filter refinement replaces the entry with a page URL.** The form no
  longer lets htmx take the response URL (which was the fragment route) into the
  address bar; a `refine=1` marker makes the list route answer with
  `HX-Replace-Url: /mail?folder=…&page=…&q=…`. The marker never reaches the URL.
- **A whole-page message is the mailbox page.** `GET /mail/message?…` without htmx
  headers rendered only `<article class="message-view">`: no toolbar, no folder
  tree, no `#mail-pane`. Because a history restore replaces the whole body, a
  Forward — or a Back into a message from another surface — left the application
  behind. The shell now hosts the message in `#mail-pane`, built once
  (`mailShell`) and shared with `GET /mail`; the htmx path still gets the plain
  fragment.
- Recorded but not changed: pane surfaces (Compose, Settings, Filters, Contacts,
  Calendar, Help) keep no history entry, and their whole-page renders remain
  shell-less. The v1.7.1 record lists these, the service-worker banner loss after a
  body swap, and `nav.js` not re-running.

Verification: `gofmt`, `CGO_ENABLED=0 go build ./...`, `go vet ./...` and
`go test ./...` clean; `./scripts/check-gate.sh` green; browser smoke adds a
`HISTORY` check that walks folder → message → Back → Forward and asserts the
folder's rows return and the message returns inside the shell.

<!-- /release-body -->

## [v1.7.3] - 2026-11-04

<a id="release-v1.7.3"></a>

Error-branch coverage: **the half of `internal/server` a user only meets when
something is wrong.** Tests, plus one narrow seam change in the connection-pool
adapters so their behaviour is reachable from an in-package test — no route,
schema, template or script change, and the production constructor still wraps the
same registry.

- **Calendar and contacts refusals.** A failed CalDAV read reports its reason, a
  malformed `recurrence_id` is refused rather than silently widening a delete to
  the whole series, the delete confirmation requires an event path, and an
  incomplete visibility post saves nothing. On contacts, a failed confirmation
  read, delete and save are reported, a failed save keeps the typed values, and
  the per-contact email cap, the email search match, the display-name fallback
  and autocomplete's bound and failure tolerance are pinned.
- **Session, confirmation and compose.** A route reached without a session, a
  confirmation that cannot name its object, and a sent copy that fails to file
  but must still clear its draft.
- **The pool adapters.** A closed registry makes every `Borrow` return
  `imap.ErrRegistryClosed` with no network, which also exercises
  `cache_search.searchServer`'s checkout failure and `CachedMessageStore`'s
  `registryAcquirer`.
- **ManageSieve's pure helpers** gain their table.

`internal/server` 80.0% (915 uncovered statements) → 83.4% (763), module
80.7% → 82.2%, both re-measured from a clean worktree. Verification:
`./scripts/ci.sh` reports CI OK; `go build ./...`, `go vet ./...` and
`go test ./...` clean.

<!-- /release-body -->

## [v1.7.2] - 2026-11-04

<a id="release-v1.7.2"></a>

Coverage-floor patch: **the number the pre-release gate enforces is measured
against code that is tested.** Maintenance only — tests, `docs/coverage.md` and
the tracker; no behaviour, route, schema or template change, and the measurement
basis is unchanged (`scripts/ci.sh`, plain `go test ./... -coverprofile`, floor
80%).

- Both SQL backends had gained the filtered list, the cross-folder search and the
  batch flag write since v1.0 and were exercised only through the server's fakes:
  `internal/cache` had fallen to 53.6% and `internal/storage/sqlite` to 68.8%,
  which is what put the module at 79.7% against its floor. The shortfall
  predated the navigation patch and reproduced on a clean worktree.
- Real tests against both databases now pin the filter's subject-or-sender OR and
  the flag bitmask in both directions, page/count agreement, the bad-paging
  guards, `SetFlags` (batch, uncached UID, empty selection), `Invalidate` and its
  idempotence, `SearchAll`'s cross-folder order and paging, session deletion and
  the SQLite ping.
- `docs/coverage.md` carries the measured table and names the remaining thin
  spots (`internal/server`'s error branches, the conformance suite's helpers,
  `internal/managesieve`'s unreachable live server).

`internal/cache` 53.6% → 84.5%, `internal/storage/sqlite` 68.8% → 81.9%, module
79.7% → 80.7%; `./scripts/ci.sh` passes.

<!-- /release-body -->

## [v1.7] - 2026-10-30

<a id="release-v1.7"></a>

Visual density release: **the interface composes instead of stacking.** No
protocol, storage, routing, interaction-model or colour change — v1.7 is CSS and
template structure only: every route, handler and script behaviour is unchanged,
every behaviour test still passes unmodified (one CSS seam test now asserts
the token it reads), the everforest palette and both
themes are untouched, and the phone keeps the shape v1.6 gave it. What changes is
geometry: content has a measure, the shell centres, and every surface composes
from one grammar instead of stretching blocks across whatever width it is given.

- **A layout grammar, declared once.** `static/app.css` now carries the geometry
  as `:root` custom properties: `--shell-measure` (`84rem`), three measures
  (`--measure-prose` `72ch`, `--measure-form` `30rem`, `--measure-dialog`
  `34rem`), one control scale (`--control-height` `2.25rem` with a `2.75rem`
  phone step), one quarter-rem spacing ladder (`--space-1` through `--space-4`),
  and the pane proportions (`--pane-sidebar-min` `12rem`,
  `--pane-sidebar-width` `16rem`, `--pane-list-min` `24rem`, `--pane-gap`
  `0.75rem`). `DESIGN.md` codifies the five rules and the `baseline-ui` skill
  checks them, so a later surface cannot drift back to full-width stacking. The
  grammar caps and composes; it does not compact.
- **Wide screens balance.** `#main` stops growing at `84rem` and centres what is
  left over, so a 1440- or 3072-pixel window reads as a page with even gutters
  instead of a workspace pinned to its left edge. The offline banner and the
  status footer stay full-bleed outside it.
- **The mailbox is composed panes.** The desktop mail surface is the grammar's
  two tracks — a navigation sidebar between `12rem` and `16rem` beside one
  flexible column floored at `24rem`, a `0.75rem` gap apart. An opened message
  takes that flexible column in place of the list rather than claiming a third
  track, so opening a message never reflows the shell; the app bar and the
  sidebar space on the ladder. v1.6 focus, history and search-return behaviour is
  byte-for-byte unchanged.
- **The search page pairs form and results.** The criteria form is a shrinkable
  column of the form measure beside the result pane, which keeps the list
  minimum; the retired `42rem` literal is gone. Between `48rem` and the width at
  which both tracks fit at their measures, the form column gives way inside the
  page rather than pushing the grid past the viewport — the case a 769–899px
  window used to overflow.
- **The message view holds a readable line.** The header block stays chrome and
  spans the pane; the body, the notices, the attachments and the pager sit in one
  prose-measure column instead of running the width of a wide window.
- **Compose and login are measured surfaces.** Compose is capped at the form
  measure with its address rows on the `7rem` label column and its wide rows
  taking the measure itself; the draft notice, the form, the status line and the
  sent completion land on that one column, and a whole-page compose centres in
  the shell. The login panel keeps its `min(26rem, 100% - 2rem)` centred cap and
  spaces from the ladder.
- **The calendar sits in the measure it needs.** The event form is capped at the
  form measure with a label column that collapses below `48rem`; the day view's
  hour grid and the agenda take the prose measure, while the week grid keeps the
  pane's width, because seven columns are what that width is for. `/calendar`
  owes the page its inset and the in-pane calendar keeps its v1.6 placement; the
  delete confirmation stays a panel at the dialog measure.
- **Settings, contacts and filters are pages, not stretched blocks.** A shared
  `.page` column — two form measures plus the gap, centred in the shell — carries
  all three: settings sets Preferences beside the send-as identities with the
  reminders across the foot, contacts sets the address book beside the form that
  edits it, and filters stacks its panels in the order its own instructions
  describe. The identity, contact and filter delete confirmations are panels at
  the dialog measure, centred with the page's inset.
- **Accepted limitations.** No assistive-technology (AT) pass was run, and browser
  smoke remains in `tools/browser-smoke/` outside CI. The filter
  delete-confirmation could not be rendered on the reference dev server
  (ManageSieve is unreachable there), so it is pinned structurally by the shared
  `.confirm-delete` rules and the template test rather than by a screenshot. The
  two settings tracks sit `12px` under the form measure because `.page`'s padding
  is inside its border box (report-only). In-pane compose is deliberately
  left-aligned — the pane's padding is the inset, and a cap is a maximum, never a
  target — and the calendar's delete confirmation keeps its v1.6 placement rather
  than centring.

<!-- /release-body -->

## [v1.6] - 2026-10-30

<a id="release-v1.6"></a>

UX continuity and recovery release: **focus, history and recovery stop being
accidental.** No schema, protocol or delete-semantics change; the six new routes
are additive, and the saved draft stays in `\Drafts` exactly as it always has.

- **Focus survives a self-replacing swap.** The message view, the calendar
  section, the search results and the two new delete confirmations move focus to
  their heading; the message list asks for focus explicitly (`focus=list`) on a
  Back or pager swap, so focus lands on the re-rendered list while a quick-filter
  swap keeps focus in the filter input.
- **Message open, prev/next and Back are real history entries.** `hx-push-url`
  records each step, and a history restore is answered with the full page, not a
  fragment, so the browser Back/Forward buttons restore the expected list,
  message and search-origin states.
- **Search-opened messages return to their results.** The origin travels in the
  message URL as a same-origin-validated `back` parameter; a message opened from
  search renders **Back to results** and prev/next walk the results, carrying
  every criterion and scope, while a list origin returns to the filtered folder.
- **Compose finishes with a completion view, not a stale form.** A successful
  send replaces the editable form with a `Message sent` summary, any `\Sent`
  filing warning, and next actions; the Send button is gone, so the same message
  cannot be transmitted twice. A failed send keeps the typed content and chosen
  attachments.
- **The saved draft is discoverable and resumable.** Compose names the draft and
  offers Resume and Discard; resuming restores recipients, subject, body and
  format, send identity, threading headers and attachments. Discard is confirmed
  on its own step and leaves what is typed in the form untouched.
- **`j`/`k` move focus to each row's message link.** The row keeps the visual
  `.selected` treatment, DOM focus moves onto its `.message-link`, and the
  unsupported `aria-selected` attribute is gone from ordinary table rows; Enter
  activates the focused link natively, and `x` toggles the same row.
- **Sieve and calendar deletion ask first.** Both gain server-rendered
  confirmations that name the object and the permanent effect, keep CSRF, and
  restore the origin on Cancel. The calendar confirmation re-asks
  occurrence-or-series for recurring events.
- **Mobile message actions fold behind a native disclosure.** At phone width
  Reply stays primary and Reply all/Forward/Flag/Delete fold into a
  `<details>` disclosure with larger touch targets; above `48rem` the same markup
  flattens, so the desktop row is unchanged.
- **Calendar period appears once, and reminder colours are tokens.** Month,
  Week and Day keep the grid's accessible caption; Agenda keeps its visible
  label. The reminder strip's raw amber colours are replaced with the
  `--surface-muted`/`--border` tokens.
- **Accepted limitations.** No real assistive-technology (AT) pass was run.
  A no-JavaScript sent form is answered with the completion
  page, but a no-JavaScript refresh still re-POSTs the send (a pre-existing
  browser behaviour, not new in v1.6). The draft model is one draft per account:
  saving replaces the previous marker-tagged draft, so there is no draft list.
  Browser smoke remains in `tools/browser-smoke/` and outside CI.

<!-- /release-body -->

## [v1.5] - 2026-10-28

<a id="release-v1.5"></a>

Triage release: **the list becomes a place to act.** No protocol, storage or
security behaviour changed, with the deliberate exceptions named below — mail can
now be moved with IMAP `MOVE`, and two folders can be created by using them. The
visual language is untouched: no token, no second accent, no shadow.

- **The list header carries the folder, its count and a quick filter.** The mail
  pane names the current folder and shows the folder total, plus `N matches`
  while filtering. One text field and three state chips (Unread, Flagged,
  Attachments) query the folder **on the server**, reset to page 1, combine, and
  write themselves to the URL so a filtered view is linkable and survives a
  reload. An empty result and an empty folder keep separate messages, and a
  filtered list says so.
- **Density is a preference, and unread mail is separated from read mail.** A new
  Settings choice, `List density` (`Auto`, `Compact`, `Comfortable`), fixes the
  list's shape at every width instead of following the viewport; `Auto` is the
  behaviour the app already had. On page 1 an `Earlier` divider is drawn after the
  last unread row — date order and the row model are unchanged, and there is no
  divider on later pages or while filtering.
- **Rows can be selected, and a contextual action bar acts on the set.** Each row
  has a checkbox; checked rows raise a bar with the count, Flag, Unflag, Delete,
  `Move to…` and Clear. It is sticky under the list header on a desktop and
  docked above the safe area on a phone. Flag and unflag are one `UID STORE`;
  delete asks first, naming the count and the folder; a realtime refresh keeps
  the rows you selected and drops the ones that are gone. Selection is keyed by
  folder and UID, so a UID reused in another folder starts unchecked.
- **`?` opens a keyboard map, and seven bindings were added.** `/` focuses the
  quick filter, `x` toggles a row, `;` jumps to the action bar, `Esc` closes the
  help dialog or clears the selection, `Ctrl+K` opens search, and `l`/`a` move to
  the two attention folders. The dialog is a native `<dialog>` grouped into
  Navigation, Reading, Actions and Bulk; `/help` shows the same table. Page
  shortcuts do not fire behind the open dialog.
- **A one-line status footer reports connectivity.** Every page ends with an
  `Online` or `Offline` line outside every htmx target, updated from the browser's
  own events: no polling, no endpoint, no new request.
- **Mail can be moved.** A `Move to…` native folder select sits in the action bar
  and sends one RFC 6851 `UID MOVE` for the whole selection, then reports
  `Moved N to X` and returns to the page and filter you were on. Without the
  server extension there is no move control at all — there is no COPY+DELETE
  fallback that could duplicate a message.
- **`Reply Later` and `Set Aside` are real folders.** `l` and `a`, the message
  actions and the action bar move mail into two top-level folders that are
  created the first time they are used (`LIST` first, then an idempotent `CREATE`,
  reusing a folder that already has the name). They are visible to every other
  client because they are ordinary IMAP folders. If creating one fails the
  message stays where it was and the error is shown; a server without `MOVE` does
  not offer the actions at all.
- **Search is a page, not a permanent form.** `Ctrl+K` opens a dedicated search
  page whose criteria are removable chips. Subject, from, to, dates and flags
  search **every folder** from the envelope cache, and each result names the
  folder it was found in. A body term needs `This folder` — the page says so
  rather than silently ignoring it — and the last scope is remembered. The
  seven-field form left the mail header; the quick filter stays.
- **The message header answers "what else has this person sent me?"** `From this
  sender` opens the search page filtered by that exact address across all folders,
  and `Add to contacts` appears when CardDAV is available and does not already
  hold the address, opening the prefilled contact form.
- **One migration.** `user_settings.list_density` is added by
  `migrations/postgres/0008_user_density.sql` and
  `migrations/sqlite/0009_user_density.sql`, additive and defaulted to `auto`, so
  existing settings read back unchanged. It also retires the plain binary-swap
  downgrade: take a dump and keep the previous binaries.
- **Accepted limitations.** Move requires RFC 6851 (Dovecot advertises it; a
  server that does not loses move and the attention actions together). There is
  no undo — delete is confirmed and then permanent, a wrong move is recovered by
  moving back. The two attention folders are created by the app on first use,
  which is a write to the user's mailbox and visible in every other client. Body
  search needs a folder, and the no-JavaScript delete confirmation carries the
  session's CSRF token in its URL (it writes nothing; the POST validates its own
  token). Folder unread badges remain the pre-existing `0`. No threading, no
  Trash semantics, no focus page.

<!-- /release-body -->

## [v1.4] - 2026-10-27

<a id="release-v1.4"></a>

Branding release: **the browser chrome joins the palette.** No mail, calendar,
storage or protocol behaviour changed. The tab strip, the PWA title bar, the
splash screen and the home-screen icon were the last surfaces still painted the
pre-everforest placeholder blue.

- **The tab strip follows the theme.** Both the app layout and the offline
document carry two `theme-color` metas: the dark workspace `#232a2e` as the
un-scoped default and the light `#f4f0d9` scoped to
`prefers-color-scheme: light`. A browser that ignores the `media` attribute
falls back to the dark value, so no browser gets a colour from outside the
palette.
- **The manifest carries the dark workspace.** `background_color` and
`theme_color` are `#232a2e`. A manifest takes one value and cannot follow the
OS theme, so the installed app's splash and title bar are dark in both themes —
the one deliberate mismatch, recorded rather than hidden.
- **The icon mark is everforest.** The three PNGs keep their shipped geometry
and are recoloured from tokens: the tile is `--surface` `#2d353b` and the
envelope is `--text` `#d3c6aa`, at the same sizes, with the maskable variant
still inside the safe circle a launcher may crop to. `scripts/recolour-icons.py`
records how the binaries were produced; nothing in the build runs it.
- **The settings Save no longer traps a field.** The preferences Save stays
sticky at the bottom of its section, and every field now carries a
`scroll-margin-bottom` equal to the dock, so a field that comes to rest at the
viewport edge is scrolled clear of the button instead of under it. The button
remains the section's only primary action.
- **Chrome colours are tested against the stylesheet, not a second table.** Four
tests derive the expected values from `static/app.css`, so a palette change that
forgets the chrome fails instead of drifting.
- **Accepted limitations.** A manifest cannot follow `prefers-color-scheme`. The
icon mark is a recolour of the shipped placeholder, not a designed mark — there
is no drawing source in the repo and this version does not invent one. The
external human security review (`v1.0-1.3`, part 3) remains outstanding and is
not claimed by this release.

<!-- /release-body -->

## [v1.3] - 2026-10-26

<a id="release-v1.3"></a>

Surface release: **the four remaining surfaces and the login page get their structure.** No
mail, calendar, storage or security behaviour changed, with one deliberate exception — the
calendar now opens on the month view and reminder consent moved to Settings.

- **The message view reads as a message.** Headers are compact one-line rows with a
  right-aligned date; To/Cc sit behind a native disclosure; the action row moved above the
  body so Reply, Forward and Delete are visible without scrolling. Reply is the primary
  action, Delete the danger ghost. The body is capped at `72ch` on both the plain-text and
  the HTML-iframe container — the sandboxed document itself is untouched.
- **Compose is a form, not a list of paragraphs.** A shared label/field grid, a full-width
  subject, a message box of at least `40vh`, a primary Send and a secondary Save draft, and a
  styled native attachment input with a list of the chosen file names. Save draft is first in
  both DOM and visual order, so pressing Enter in a field still saves a draft and never sends;
  Send sits to its right with the accent fill.
- **Settings uses one idiom.** Preferences and every identity form are fieldsets with legends
  and labels above their fields; each section saves itself, the preference Save is the only
  primary and stays reachable in a tall form. Identity field errors keep their associations,
  and the delete-confirm path is unchanged.
- **The calendar is one row and opens on the month.** Period navigation, view switcher and New
  event share one toolbar row at desktop and wrap into two deliberate rows on a phone. The
  four tracked-out micro-label overrides are gone. CalDAV event colours remain exactly as the
  user chose them upstream and are documented as the one third-party palette.
- **Reminder consent moved to Settings.** The “Enable reminders” control and its state now
  live in a Settings section; the pending-alarm list and the scheduler stay on the calendar,
  where alarms are computed. The client never posts an empty schedule, so opening Settings
  cannot cancel the calendar’s alarms. Users who had already granted permission need do
  nothing; users who had not will find the control in Settings.
- **Login is a panel.** A centred, measured panel with labels above fields and a primary Sign
  in, in both themes. The single generic error is intentionally unchanged. Help prose is
  capped at `72ch`.
- **Accepted limitations.** HTML mail inside the sandboxed frame keeps its own layout — the
  `72ch` measure applies to the frame element, not its document. Compose attachments are a
  styled native input, not a drag-and-drop zone. The duplicate To/Cc announcement when the
  recipient disclosure is open is deliberate.

<!-- /release-body -->

## [v1.2] - 2026-10-26

<a id="release-v1.2"></a>

Design-language release: **the UI review's direction lands.** No mail, calendar or storage
behaviour changed; what changed is how the app looks, how it behaves at phone width, and
what it announces.

- **The palette is everforest, in both themes.** Dark first (ADR-0016), then light, with one
  rule in both directions: where upstream's colour fails the text contrast minimum, the hue
  is kept and only the lightness moves — `--danger`, `--text-muted`, `--border-control`,
  `--accent` and `--focus` are all fitted inks. Raw everforest light measures 2.1–3.1:1 on
  its own background, so a literal port would have traded a 7.2:1 link for a 3.1:1 one.
- **Controls joined the token system.** They had no styling at all: dark mode rendered
  `#3b3b3b` inputs and `#6b6b6b` buttons on a `#1d2127` page, i.e. browser chrome from
  outside the palette. One shared rule block now paints them from `--control-bg`,
  `--border-control`, `--surface-muted` and `--text` in both themes.
- **The app is usable at phone width.** A one-row bar with a native menu, one search field
  with a filters disclosure, a folder strip instead of a stacked pane, and the message list
  as two-line cards. `Size` and `Flags` columns are gone; unread is weight plus a dot.
- **The palette is a test, not a paragraph.** `TestAppCSSTokenContrast` parses both `:root`
  blocks out of the served stylesheet and asserts every text pair at 4.5 and every control
  boundary at 3.0, with `--border` the single documented decorative exemption.
  `TestDesignMDMatchesAppCSS` fails if `DESIGN.md` drifts from the dark block.
- **Announcements survive the swap.** The app already had 32 `role=status`/`role=alert`
  nodes, but every one was inserted by the swap that produced it. Two persistent regions now
  receive what a fragment announces.
- **Destructive actions ask first.** Message, contact and send-as identity deletion each get
  a server-rendered confirmation view; the links still work with JavaScript disabled.
- **Field errors are associated with their field** where the server knows which field failed
  (`aria-describedby` + `aria-invalid`), and the login form keeps its single generic error so
  per-field markup cannot become a username oracle.
- **Focus follows a surface change.** Pager, settings, filters, search and the confirm views
  move focus to their heading; a folder switch deliberately keeps focus on the folder link.
- **A malformed search date is reported instead of ignored.** It used to return unfiltered
  results in silence.

Known, and deliberate: `theme-color`, the manifest and the app icons still hardcode
`#2b6cb0`; the message/compose/settings/calendar rewrites are not in this release; and the
column headers leave the accessibility tree on phones (the cells describe themselves).

<!-- /release-body -->

## [v1.0.2] - 2026-10-13

<a id="release-v1.0.2"></a>

Patch release: **the four deferred hardening items are closed.** Each is a
mitigation the v1.0.x reviews recorded rather than forced; none was a release
blocker, and each now ships with a test.

- **Every IMAP `CAPABILITY` probe is bounded.** The `Select`/CONDSTORE,
  `ListUIDs`/SORT, `SupportsUIDPlus` and ESEARCH probes now run through the same
  `boundedWait`/`boundedValue` bound as every other pooled command, with the
  caller's context threaded through, so a server that answers `LOGIN` and then
  stalls on `CAPABILITY` can no longer hold a pool token.
- **A replayed invitation cannot strip `DTSTAMP` to overwrite newer state.** An
  equal-`SEQUENCE` `REQUEST` whose incoming `DTSTAMP` is missing is now refused;
  `DTSTAMP` is required by RFC 5545, so a missing one is non-conformant. A stored
  copy with no stamp still accepts (staleness cannot be proven from nothing).
- **The vault authenticates the row's identity.** New session credentials are
  sealed as an envelope v2 whose additional data binds the session's user id, so
  an attacker with database *write* access can no longer relocate a sealed
  envelope to another user's session. v1 envelopes stay readable, rotation
  re-seals them as v2, and an empty binding is refused.
- **The service-worker page cache is bounded in time.** Rendered pages carry a
  cached-at stamp and are not served offline once older than the 12‑hour idle
  session TTL; the existing purge on logout, sign-in, a redirected navigation and
  a `/login` response is unchanged. The offline window with no client contact is
  **bounded, not eliminated**, and the threat model says so.

Verification: `./scripts/ci.sh` green (CGO-free build, `vet`, `-race` at the 80%
coverage floor, integration suite), and the seeded browser smoke passed end to end.

<!-- /release-body -->

## [v1.0.1] - 2026-10-13

<a id="release-v1.0.1"></a>

Patch release: **the security re-audit, executed this time.** v1.0's adversarial
pass reasoned from source because the agent VM had no shell; this pass ran the
probes and tests and had the results reviewed, then fixed what it found. No P0/P1
— the credential/mail-data blocker held again.

- **An executing re-audit.** Three reviewer lanes over the sanitizer/render
  boundary, the session/vault/auth path, and iMIP/store/supply-chain, with the
  probes run rather than described: the full suite under the race detector, the 47
  hostile sanitizer probes, a direct CSS `image(`/`url(` probe, and a seeded
  browser smoke against the rebuilt binary. Findings and evidence live in
  `.scratch/webmail-v1.0/record.md#03-independent-security-review` (the evidence
  bundle itself is in git history beside that record, as `security-audit-v2/`).
- **The login CSRF cookie is host-bound.** The anonymous double-submit cookie is
  renamed `__Host-webmail_csrf`, so a sibling subdomain can no longer plant or
  overwrite it.
- **A forged invitation cannot shape a DAV path.** `calendarUIDComponent` refuses a
  sender-controlled UID containing a separator, a leading dot, an empty value or a
  control character before the resource path is built.
- **`image/svg+xml` is no longer served inline**; it takes the attachment path like
  any other active content.
- **`X-Forwarded-Proto` is honoured only behind a trusted proxy**, matching the
  `X-Forwarded-For` rule.
- **The login lockout closes its race and its window.** A slot is reserved
  atomically before authentication, the previous window is counted so a burst
  across a window boundary cannot spend the threshold twice, the reservation is
  released when the mail server is unreachable, and cleared on success.
  `ReleaseFailure` is a single atomic decrement on both storage backends.
- **Threat-model prose corrected** where it overstated the code (T1, T3, T5, T10,
  T12, T13 and the stalled-mail-server boundary), with the remaining gaps recorded
  rather than left implicit.

Outstanding, unchanged: the external human security review (ticket `03`, part 3).
Deferred with reasons: the four unbounded IMAP `CAPABILITY` probes, service-worker
page-cache keying, vault AAD row-identity binding, and the deliberate
DTSTAMP-stripped replay acceptance.

Verification: `./scripts/ci.sh` green (CGO-free build, `vet`, `-race` at the 80%
coverage floor, integration suite), and the browser smoke passed end to end.

<!-- /release-body -->

## [v1.0] - 2026-10-13

<a id="release-v1.0"></a>

Tenth release: **the stability promise.** v1.0 is not a feature milestone — it
freezes the interfaces with a written deprecation policy, makes the thing
operable (health endpoints, a tested upgrade path with a downgrade story), and
writes down what its security rests on and then attacks it. Full notes:
[the v1.0 release notes](#release-v1.0).

- **The v1.0 contract.** `docs/compatibility.md` freezes the config sections, HTTP
  routes and storage schema, states the deprecation policy, pins the support
  envelope (Dovecot 2.3/2.4, Postfix 3.x, Postgres 14+, evergreen browsers, the
  bundled SQLite driver), and names v0.9 as the only supported upgrade source.
  The plugin hook API is explicitly **not** frozen; the plugin design document
  that once described a loader is now [ADR-0004](docs/adr/0004-plugin-seams-not-plugins.md).
- **Health and readiness.** `GET /healthz` (liveness, consults no dependency) and
  `GET /readyz` (readiness, bounded to 2s, `503` when the store is unreachable).
  Unauthenticated and constant-body, so they leak nothing.
- **A tested upgrade path and a downgrade story.** v1.0 adds no migration, so the
  upgrade is a binary replacement and the downgrade is a binary swap; a tripwire
  test fails the moment a migration is added, because that ends the guarantee.
- **Rotation gains a dry run.** `webmail-rotate-key -dry-run` reports rows per key
  and exits non-zero when the configured keyring cannot open a row — which a real
  rotation would stop on.
- **The unverified paths are declared unsupported.** Live `QUOTA` and ManageSieve
  keep their code but stop being "deferred", which implied delivery; their
  degradation is what is tested.
- **The quality gate is enforced.** `./scripts/ci.sh` fails below 80% module
  coverage, and when a package ships Go code with no tests. Both demonstrated
  failing.
- **Five bugs found by running the plan rather than reading it:** the documented
  Postgres upgrade segfaulted (`openPostgres` never set the migration runner, and
  had not since v0.2); the folder pane could hang forever (the listing and quota
  calls bypassed the pool's command timeout); a data race in that same pattern
  across four call sites; the click-to-load remote-image feature did nothing (the
  frame CSP ignored the policy); and coverage was flaky between identical runs.
- **An adversarial security pass** attacked all fourteen modelled mitigations. No
  P0/P1 — the credential/mail-data blocker held — but it falsified four claims,
  all corrected rather than left to flatter the code. The external human review is
  outstanding and the ticket is `ready-for-human`.

<!-- /release-body -->

## [v0.9] - 2026-10-12

<a id="release-v0.9"></a>

Ninth release: **invitation-ledger correctness, retry UX, and hour-grid DST
cosmetics**, plus the plan-of-record truth. The reply ledger survives every
resource-rebuilding write, a failed invitation/occurrence `CANCEL` retries
through a read-only control that cannot discard edits, a clear-all `CANCEL`
keeps its first attempt's send-as identity, and the calendar hour grid stops
mis-labelling DST columns. The original 37-task MVP plan now says it shipped,
and the deferred offline work is recorded as blocked on a superseding ADR.

- **Reply ledger survives every rebuild.** `ReapplyAttendeeResponseRevisions`
  copies the stored `X-WEBMAIL-RESP-SEQ`/`-DTSTAMP` ledger onto the matching
  rebuilt `ATTENDEE` lines on the whole-event edit, the occurrence save/cancel
  seam, and `storeAttendeeResponse`'s stored-copy rebuild; both ledger
  properties are still stripped from every outgoing `REQUEST`/`CANCEL`/`REPLY`.
- **Read-only invitation retry.** A failed invitation retry renders a distinct
  panel carrying only CSRF/path/UID/flag with one **Retry sending** control and
  no editable field, so a resubmit can no longer silently discard edits; the
  delete-retry branch and a pre-write failure stay editable.
- **Occurrence-delete retry and clear-all `CANCEL` identity.** An occurrence
  delete flushes the removal-`CANCEL` ledger and, on failure, surfaces a
  read-only retry scoped to the occurrence (never the series). The ledger now
  records `X-WEBMAIL-CANCEL-ORGANIZER`/`-ORGANIZER-CN`, so a retried clear-all
  `CANCEL` carries the same `ORGANIZER` (incl. `CN`) and `From` as the first
  attempt; a v0.8 address-only ledger still reads.
- **Hour-grid retry re-render and DST cosmetics.** A successful retry from a
  day/week grid re-renders that grid (a month retry returns to its month). Each
  hour-grid column builds its own hour labels, so a label matches its line across
  a 23-/25-hour DST column, and `dayStart`/`addDays` fix midnight-less zones such
  as `America/Havana` (correct 23-mark day, correct day keys).
- **Plan of record.** All 37 MVP tasks in phases 1–8 are annotated with a status
  verified against the tree (all shipped); `v0.6-2.3` (reply ledger) is struck
  from the deferred list; `v0.6-2.1` (queued actions/client-side calendar sync)
  stays deferred and is recorded as needing a superseding **ADR-0014**, which
  gains a visible `Update (v0.9)` note; `v0.2-5` stays deferred. The v0.8 notes,
  now [above](#release-v0.8), point at what v0.9 closed.
- **Verification.** `./scripts/ci.sh` `CI OK`; integration **32 PASS / 1 SKIP**;
  conformance **22/22 on Postgres and SQLite**; browser smoke **19 PASS / 1 SKIP,
  exit 0**; every ticket independently reviewed.
- **Accepted limitations** (full list in
  [the v0.9 release notes](#release-v0.9)): inherent —
  unsigned invitations (no S/MIME), no sharing/ACLs, no horizontal scale-out,
  best-effort background reminders; open — queued actions/client-side calendar
  sync (`v0.6-2.1`), **deferred and blocked on superseding ADR-0014**;
  `RebuildSearchIndex` operator-run; SQLite short-term search folding; and the
  unchanged v0.7 SQLite single-writer/local-disk limits.

<!-- /release-body -->

## [v0.8] - 2026-10-12

<a id="release-v0.8"></a>

Eighth release: **FTS5-backed SQLite search, a SQLite → Postgres store-migration
tool, OFD locking enabled in code, a re-derivable removed-attendee `CANCEL`, and
the calendar hour grid with drag/resize and keyboard moves.** Postgres stays the
default; for a Postgres deployment there is **no schema change and no
configuration change**.

- **SQLite OFD locking in code.** `sqlite.Open` enables OFD locking before the
  first connection opens, so no `MODERNC_SQLITE_OFD_LOCK` variable is needed;
  unavailable/too-late is logged, never fatal, and the effective mode is logged.
  The variable stays an optional escape hatch.
- **SQLite → Postgres migration tool.** `cmd/webmail-migrate-store` copies every
  durable table (upserts keyed on real primary keys, FK order, one transaction
  per table), preserves `users.id`/`identities.id` and advances their sequences,
  converts representations, is idempotent/resumable, and exits non-zero on a
  per-table row-count mismatch. `message_render`/`rate_limit` are opt-in.
- **FTS5 SQLite search.** A SQLite-only `envelope_fts` index over
  subject/from/to, trigger-maintained and backfilled, with the **trigram**
  tokenizer preserving case-insensitive substring semantics (Unicode folding for
  terms ≥3 runes; shorter terms fall back to the scan). Postgres search is
  untouched. On a 10k corpus: **2.54 ms** indexed vs **24.07 ms** scanned
  (Postgres scan 6.98 ms).
- **Re-derivable removed-attendee `CANCEL`.** The outstanding set is stored on
  the resource (`X-WEBMAIL-CANCEL-PENDING`) in the same PUT as the edit and
  cleared per attendee as each `CANCEL` is delivered (send-then-clear), so a
  crash bounds to a duplicate, never a loss; every write preserves it and the
  whole-series delete flushes it.
- **Calendar hour grid.** Day/week views position events on a real-hour axis
  (DST-correct), with drag-to-move, drag-to-resize (15-minute snap), and keyboard
  moves with focus restored across the swap. The form/cell-click paths still
  work and the grid degrades without JavaScript; month/agenda views unchanged.
- **Conformance and verification.** 22/22 conformance cases on both drivers;
  browser harness `CALENDAR-GRID` green (**18 PASS / 2 SKIP**); each ticket
  independently reviewed.
- **Accepted limitations** (full list in
  [the v0.8 release notes](#release-v0.8)): inherent —
  invitations stay unsigned (no S/MIME), no calendar sharing/ACLs, no horizontal
  scale-out, background reminders best-effort; open — a whole-event edit still
  resets the per-attendee reply ledger, queued actions/client-side sync; and the
  v0.8 residuals — the invitation retry form silently discards edits, an
  occurrence-delete surfaces no retry, a retried clear-all `CANCEL` can differ in
  ORGANIZER/From and omits the CN, and the week-axis DST label drift (~4%) and a
  DST zone that removes local midnight (e.g. `America/Havana`) are cosmetic. The
  v0.7 limitations (one SQLite writer, local disk) are unchanged.

<!-- /release-body -->

## [v0.7] - 2026-10-12

<a id="release-v0.7"></a>

Seventh release: an **embedded SQLite storage backend** alongside Postgres, so a
single-user or family install can run one binary and one file, and the CGO-free
build is now enforced. Postgres stays the default; for a Postgres deployment
there is **no schema change and no configuration change**.

- **CGO-free enforced.** `CGO_ENABLED=0` on the CI build steps, the release job,
  and `scripts/ci.sh`, so a future cgo dependency fails the build instead of
  silently dropping the self-contained binary. The race detector still needs
  cgo, so the guarantee is a **build** guarantee.
- **Storage seam.** `internal/storage` (`Backend` of interface-typed seams +
  `Open`) selects the driver at startup; Postgres remains the default and only
  previously-available driver, and `cmd/webmail` no longer names a Postgres
  type. Config gains `storage.driver` and a `[sqlite]` block.
- **SQLite backend.** Repositories for users, sessions (and vault rotation),
  rate limiting, settings, calendar prefs, identities, the mailbox index, the
  envelope cache, the render cache, and search; the driver opens with WAL,
  `busy_timeout`, `foreign_keys(1)`, `_txlock=immediate`, unix-second
  timestamps, `StrictPragmas`, and a bounded pool. `cmd/migrate` and
  `cmd/webmail-rotate-key` work against either backend.
- **Dual migrations.** `migrations/postgres/` is byte-identical to before and
  `migrations/sqlite/` mirrors it in lockstep through a dialect-aware runner;
  `modernc.org/sqlite v1.60.1` is the first dependency in the cgo-free build.
- **Cross-driver conformance suite.** One behaviour contract, **20 cases** run
  against both drivers, plus schema-drift checks for nullability and every
  `ON DELETE`.
- **Accepted v0.7 limitations** (full list in
  [the v0.7 release notes](#release-v0.7)): SQLite allows one
  writer at a time (a cold sync's batched write can make a concurrent `Touch`
  wait up to the 5 s busy timeout), it must live on local disk and per file is
  one instance (no horizontal scale-out), there is **no data-migration tool in
  either direction** (SQLite is for new, small installs), SQLite search folds case
  **ASCII-only** (a non-ASCII case-insensitive match can hit on Postgres but miss
  on SQLite), and unix-second timestamps can flip an `expires_at` comparison
  inside the final second (irrelevant at multi-hour TTLs).

<!-- /release-body -->

## [v0.6] - 2026-10-12

<a id="release-v0.6"></a>

Sixth release: **installable PWA, read-only offline, and background calendar
reminders**, plus the v0.5 invitation hardening (ticket 09). No schema or
configuration change.

- **Installable PWA.** A web app manifest with 192/512/maskable icons and a
  service worker at `/sw.js` (scope `/`), both public; the CSP names
  `worker-src 'self'` and `manifest-src 'self'`.
- **Read-only offline.** The worker precaches a versioned shell; navigations are
  network-first with a cache fallback, static assets cache-first, and **htmx
  fragments and all mutations are never intercepted**. An offline banner marks a
  cached page, and the rendered-page cache is **purged when the session ends** so
  a second user on the same profile cannot see the first user's mail.
- **Background reminders.** The page hands the worker its pending `VALARM` list;
  the worker raises the notification with no tab open, re-requesting the schedule
  on `periodicsync`/restart, and focuses the app on click. Best-effort; the
  open-tab path remains the fallback.
- **Invitation hardening (ticket 09).** Equal-`SEQUENCE` revisions break the tie
  on `DTSTAMP` (RFC 5546 §2.1.5), applied per attendee, so a delayed first reply
  is not dropped by another attendee's reply; a stale `REQUEST` is ignored and
  sends no REPLY.
- **Browser harness.** `tools/browser-smoke/cmd/smoke` gains `SW-REGISTERED` and
  `OFFLINE-PAGE`; the run is 18 PASS / 1 SKIP.
- **Accepted v0.6 limitations** (full list in
  [the v0.6 release notes](#release-v0.6)): offline is
  read-only and page-shaped (no queued actions, no client-side calendar sync);
  background reminders are best-effort (no push, no Notification Triggers); a
  whole-event edit resets the per-attendee reply ledger; and the v0.5
  limitations (unsigned invitations, remove-only `CANCEL`, no hour grid, no
  sharing/ACLs) are unchanged.

<!-- /release-body -->

## [v0.5] - 2026-10-11

<a id="release-v0.5"></a>

Fifth release: **calendar depth, calendar alarms, and email-based invitations
(iMIP)**, plus the two v0.4.1 bug fixes (first released here) and a versioned
browser smoke harness. No schema or configuration change.

- **v0.4.1 fixes.** The realtime long poll reconciles the watched folder once
  when its IDLE watcher starts, so mail delivered while no watcher was live
  (a restart, an external expunge) appears without waiting for the next new
  message; and the sandboxed HTML message body is sized by CSS, since an
  opaque-origin frame cannot be auto-fit.
- **Calendar views.** Day/week/month grids alongside the agenda, sharing one
  expand pipeline; Monday-first, local-midnight windows; bookmarkable
  `view`/`date` navigation; click a day cell to create.
- **Calendar alarms.** `VALARM` `DISPLAY` reminders (relative/absolute triggers)
  as open-tab browser notifications behind a consent control.
- **Invitations (iMIP).** Send `REQUEST`/`CANCEL` as a disposition-less
  `text/calendar` part inside `multipart/alternative`; receive `REQUEST`/
  `REPLY`/`CANCEL` with identity correlation; prompt on arrival and confirm a
  reply before it changes anything ([ADR-0013](docs/adr/0013-imip-invitations.md)).
- **Series-edit fix.** A whole-series edit merges the form's changes onto the
  parsed master, preserving authored `EXDATE`/`RDATE`/`STATUS` and `ORGANIZER`.
- **Browser harness.** `tools/browser-smoke/` nested module (`cmd/smoke`,
  `cmd/diag`); the main module keeps no browser dependency.
- Docs: [the v0.5 release notes](#release-v0.5), ADR-0013, and
  `docs/research/v0.5/{imip-invitations,radicale-calendar-capabilities}.md`.
- **Accepted v0.5 limitations** (full list in
  [the v0.5 release notes](#release-v0.5)): invitations are
  unsigned (no S/MIME, [ADR-0013](docs/adr/0013-imip-invitations.md)); the
  `DTSTAMP` tie-break and stale-`REQUEST` gate are deferred; calendar `CANCEL`
  is remove-only on the attendee side; alarms need an open tab; and there is no
  hour grid/drag-resize, sharing/ACLs, or offline/PWA.

<!-- /release-body -->

## [v0.4] - 2026-10-11

<a id="release-v0.4"></a>

Fourth release: the **frontend runtime moves to htmx 4.0.0**. A
behaviour-preserving port of the vendored htmx bundle, the explicit-inheritance
and event-name changes 4.0 requires, and adoption of 4.0's swap-all response
handling with server-rendered error fragments.

- **htmx 4.0.0 vendored.** `static/htmx.min.js` upgraded from 2.0.4 to 4.0.0
  (sha256 + SRI recorded in `docs/frontend.md`); still self-hosted, no CDN, no
  build step and no npm dependency ([ADR-0006](docs/adr/0006-htmx-server-rendered.md),
  [ADR-0012](docs/adr/0012-htmx-4-runtime.md)).
- **Mechanical 4.0 port.** `hx-disabled-elt` → `hx-disable`; event listeners
  renamed to the `htmx:phase:action` scheme (`htmx:config:request`,
  `htmx:before:request`, `htmx:after:request`, `htmx:after:swap`) with event
  detail read from `evt.detail.ctx.*`. The htmx upgrade checker found one real
  implicit-inheritance reliance (`filters.html`), fixed with
  `hx-target:inherited`/`hx-swap:inherited`.
- **Error responses are now swap content.** Dropped the transitional `noSwap`
  override and converted the htmx-reachable `http.Error` plain-text bodies into
  rendered fragments (a `renderError` floor plus section-specific
  `renderComposeStatus`/`renderMessageStatus`); browser resource fetches
  (`part.go`) stay plain text. This also repairs the login-error path, whose 4xx
  fragment htmx 2 did not swap.
- **Compose upload progress.** The removed `htmx:xhr:progress` event (fetch
  port) is replaced by an in-flight `htmx-indicator` on the compose form,
  inherited by the Send button via `hx-indicator:inherited`.
- **Verification.** Upgrade checker run and classified (only intentional /
  confirmed-false-positive findings); `gofmt`/build/vet and full `go test ./...`
  including the integration suite green; each ticket independently reviewed.

Accepted v0.4 limitations (see
[the v0.4 release notes](#release-v0.4)): **granular upload
progress is dropped** (indeterminate indicator instead); the **browser smoke
checklist is deferred** (not run in the agent VM; covered by automated
fragment/status tests); htmx 4.x is upstream npm `next` until early 2027, but is
vendored here at a pinned version.

<!-- /release-body -->

## [v0.3] - 2026-10-10

<a id="release-v0.3"></a>

Third release: the **CalDAV calendar**. An agenda view of upcoming events,
full event create/edit/delete, and timezone-aware recurrence with a
single-occurrence vs whole-series edit choice, all through CalDAV against the
existing Radicale server and the session credential.

- **CalDAV client + shared DAV discovery.** `internal/calendar` wraps
  `emersion/go-webdav/caldav` as the source of truth (no local events table);
  RFC 6764 discovery is factored into a shared `internal/dav` package the
  address book now delegates to; a default calendar is created with an Extended
  MKCOL when none exists; the agenda reads the window with a live
  `calendar-query`. New `[caldav]` config (`url`, `calendar_name`).
- **Event model, recurrence, and timezones.** iCalendar round-trip via
  `go-ical`; `RRULE` (`COUNT`/`UNTIL`), `RDATE`, and `EXDATE` expansion,
  DST-correct, via `rrule-go`; `RECURRENCE-ID` overrides; `TZID` kept as
  authored and converted to the viewer's timezone for display; per-event parse
  warnings instead of a blanked view.
- **Agenda view and event CRUD.** `/calendar` agenda grouped by day with
  per-calendar colour dots, a visibility legend, and an empty state; event
  create/edit/delete behind `requireAuth` + CSRF; multi-calendar prefs in
  migration `0007_calendar_prefs.sql`.
- **Single-occurrence vs series edits.** An occurrence edit writes a
  `RECURRENCE-ID` override and leaves the series intact; a series edit rewrites
  the master while keeping its overrides; occurrence vs series delete; the
  server honours the scope the UI asks for.
- **Verification.** A live CalDAV round-trip against real Radicale
  (`tests/integration`), hermetic calendar coverage in `tests/faketier`
  (in-process CalDAV server driving the real client), and `CI OK`.

Accepted v0.3 limitations (see
[the v0.3 release notes](#release-v0.3)): a **series edit
rebuilds the master from the form model**, so authored `EXDATE`/`RDATE`/
`STATUS` are not carried over and `ORGANIZER` is dropped; **"this and future"
is out** (Radicale has no `THISANDFUTURE`); the calendar is **agenda-only** (no
month/week/day views); and **invitations/RSVP, shared calendars, alarms
(`VALARM`), and offline/PWA caching are out of scope**.

<!-- /release-body -->

## [v0.2] - 2026-10-10

<a id="release-v0.2"></a>

Second release. Closes the v0.1 debt ledger (fast cold sync, per-mailbox
realtime, on-screen delete/star, key rotation) and adds three named features
(address book, send-as identities, ManageSieve filter editing), with Gitea CI
and a tag-triggered release job.

- **Batched cold sync + progressive first paint.** The envelope cache is
  populated one transaction per fetched page, and the newest page paints before
  the full population finishes, with an honest "still syncing" marker. A 10k
  mailbox populates in ~1.0s (down from ~19s per-row); migration `0005` adds the
  mailbox sync-state marker.
- **Per-user + per-mailbox IDLE.** The realtime watcher is keyed per user and
  mailbox (INBOX plus the currently viewed folder, cap 2, LRU eviction that
  never evicts INBOX), so changes in a watched non-selected folder push live.
- **On-screen delete and star actions.** Expunge-with-confirm delete
  (`POST /mail/message/delete`) and a `\Flagged` star toggle
  (`POST /mail/message/flag`), both behind `requireAuth` + CSRF; the `d`/`s`
  shortcuts now trigger real controls and are marked implemented in the `?`
  help surface.
- **Session key rotation.** A read-side keyring (active seals, retired
  decrypt-only) and an offline `webmail-rotate-key` CLI with idempotent resume;
  `[[session.retired_keys]]` config keeps old ciphertext readable.
- **CardDAV address book.** `emersion/go-webdav/carddav` against a Radicale
  server as the source of truth (no local contacts table); contacts list/search/
  edit plus compose autocomplete, authenticated with the session credential and
  CSRF-guarded writes. New `[carddav]` config.
- **Send-as identities.** Per-user identities (display name + From + optional
  Reply-To) in Postgres (migration `0006`); an identity drives `From`/`Reply-To`
  on draft and send, and reply/reply-all select the identity matching the
  address the message was received on. SMTP still authenticates with the session
  credential.
- **ManageSieve (RFC 5804) filter editing.** A client wrapper (TLS dial, SASL
  PLAIN/LOGIN, LISTSCRIPTS/GETSCRIPT/PUTSCRIPT/SETACTIVE/CHECKSCRIPT/DELETESCRIPT,
  reconnect handling) and a `[managesieve]` config section. The `/filters` page
  offers both a rules builder and a raw Sieve editor in one view; compile
  failures are surfaced, never silently dropped. All writes are `requireAuth` +
  CSRF. Config-gated and verified against an in-process fake; live Pigeonhole
  (port 4190) is not enabled on the reference server, so the dev-server
  integration test skips.
- **Hermetic in-process fake tier.** `tests/faketier` runs under plain
  `go test ./...` with no external services (`imapmemserver` + a `go-smtp`
  backend), covering auth, pool/IDLE, cold sync, delete, search, drafts/Sent,
  attachments, sanitization, and send. It is additive: `tests/integration`
  remains the pre-release real-stack gate for the three unfakeable paths
  (CONDSTORE `CHANGEDSINCE`, QUOTA, true SPECIAL-USE discovery).
- **Hosted Gitea CI + tag-triggered release.** The repo lives on
  `git.assilvestrar.club` with a `test -> build` CI workflow mirroring hivedav,
  and a separate, filter-free, tag-only release workflow that extracts the
  matching `## [vX.Y.Z]` CHANGELOG section, cross-builds the binary with the tag
  injected, and publishes it.

Accepted v0.2 limitations (see
[the v0.2 release notes](#release-v0.2)): **live QUOTA
verification is deferred** (graceful-unavailable path only), **live ManageSieve
verification is deferred** (config-gated + fake-verified only), **CardDAV
discovery needs an edge fix** on the reference nginx/Radicale deployment, and the
**compose identity picker** is an accepted extension of the send-as model, and
the **cap-2 IDLE policy** can churn watchers when two tabs view different
folders.

<!-- /release-body -->

## [v0.1] - 2026-10-08

<a id="release-v0.1"></a>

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

See [the v0.1 release notes](#release-v0.1) for the full
notes and the accepted v0.1 limitations.

<!-- /release-body -->
