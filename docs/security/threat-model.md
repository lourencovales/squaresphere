# Threat model

What this document is: the assets the webmail holds, the boundaries it crosses,
the abuse cases against it, and — for each mitigation claimed — where it lives in
the code and which test covers it. It exists because the v1.0 release blocker was
settled as *credential or mail-data compromise*, so the v1.0 release is gated on
these mitigations being attacked rather than asserted.

## Scope

**In scope:** the code and configuration as shipped — the HTTP surface, the
sanitizer and render boundary, the session/vault path, the mail clients (IMAP,
SMTP, ManageSieve), the DAV clients, the iMIP path, and the two storage backends.

**Out of scope** (not because it does not matter, but because the webmail does
not control it — the operator does):

- TLS termination and certificate management, and the reverse proxy itself.
- The Dovecot/Postfix configuration, including the operator's choice of
  authentication backend. `mail_max_userip_connections`, IDLE intervals and
  special-use folder configuration are the operator's to get right
  (`docs/deployment.md`).
- The DAV server's own authentication and authorization. The webmail authenticates
  to it with the user's mail credentials and trusts its authorization decisions.
- The browser, the operating system, and the user's device.
- Denial of service by resource exhaustion at the network/disk level (the app
  bounds what it can; it cannot bound what the kernel accepts).

## Assets

| Asset | Where it lives | Why it matters |
| --- | --- | --- |
| Mail content (bodies, attachments, envelopes) | IMAP server; envelope cache in Postgres/SQLite | The user's private correspondence |
| IMAP/SMTP credentials | AES-256-GCM sealed in `sessions.encrypted_password` | **Full mailbox access** if recovered — the primary asset |
| Vault encryption key | `WEBMAIL_SESSION_ENCRYPTION_KEY` (env) | Unseals every stored credential |
| Session cookie | Browser, HttpOnly | Impersonation for the session's lifetime |
| CSRF token | Server-side session row | Authorizes state-changing requests |
| Address book and calendar | DAV server; calendar prefs in the DB | Personal data, and an invitation is a social-engineering vector |
| The database itself | Postgres or SQLite | Everything above, except the vault key |

## Trust boundaries

```text
  browser ──(1)── reverse proxy ──(1)── webmail ──(2)── IMAP / SMTP / ManageSieve
                                          │
                                          ├──(3)── CardDAV / CalDAV
                                          │
                                          └──(4)── Postgres | SQLite
```

1. **Browser ↔ app.** Mail HTML, MIME parts, attachment filenames and calendar
   payloads are attacker-controlled and cross here. Every inbound byte is
   untrusted; this is the busiest boundary.
2. **App ↔ mail servers.** The app holds the user's credentials and speaks IMAP
   and SMTP. Server responses are untrusted input too (a hostile or compromised
   mail server is a real, if lesser, adversary).
   **A stalled mail server is a named threat here.** One that completes the TLS
   handshake and then never answers would otherwise hold a pooled connection, a
   semaphore token, and the requesting render open forever — a failure mode a
   refused connection does not have. Every command that runs through the bounded
   helpers is covered: `boundedWait`/`boundedValue` (and `runBounded`, which
   wraps them) return as soon as the command finishes or the context — capped by
   the pool's command/probe timeout — is done, and on timeout the client is
   closed to unblock the in-flight read, which IMAP cannot cancel any other way
   (`internal/imap/pool.go`). That is LOGIN and the NOOP health probe, the
   CAPABILITY probes (below), SELECT (and the reconnect SELECT), LIST,
   GETQUOTAROOT, FETCH, SEARCH/SORT, STORE
   (`\Deleted`, `\Flagged`), EXPUNGE/UID EXPUNGE and APPEND: the pooled paths
   reached through `Conn.Select`, `Conn.ListFolders`, `Conn.QuotaRoot`, and the
   draft, flag, part, quota, sync and incremental helpers. Covered by
   `TestPoolAcquireBoundsStalledLogin`, `TestConnSelectBounded`,
   `TestConnListFoldersBounded`, `TestConnQuotaRootBounded`, and
   `TestReplaceDraftBoundedWhenListStalls`.
   **The four CAPABILITY probes that gate those commands are bounded too**, as
   of the v1.0 follow-up pass. `supportsCondStore` (`internal/imap/pool.go`,
   issued before SELECT's own wait), `SupportsUIDPlus` (`internal/imap/delete.go`),
   `supportsSort` (`internal/imap/sync.go`, reached through `ListUIDs`) and the
   ESEARCH probe inside `searchUIDs` (`internal/imap/search.go`) each run through
   the same bound, and the two interfaces that expose a probe —
   `SupportsUIDPlus` (`delete.go:65`) and `ListUIDs` (`sync.go:101`) — carry the
   caller's context where the path has one, so a server that answers LOGIN and
   then stalls on CAPABILITY can no longer hold its pooled connection, or the
   render or sync that borrowed it. Two of those paths, `FetchListMetadata` and
   `SearchMessages`, carry no caller context at all, so the pool's command
   timeout is their only bound, exactly as for the FETCH and SEARCH they
   accompany. Covered by `TestConnCapabilityProbesBoundedWhenCapabilityStalls`,
   which drives all four probes against a server that answers LOGIN and stalls
   on CAPABILITY; the search subtest answers the SORT probe's CAPABILITY first,
   so the probe that stalls there is the ESEARCH one. No connection read
   deadline is set anywhere: the bound plus the close on timeout is what ends a
   stalled exchange.
3. **App ↔ DAV servers.** The app sends the user's mail credentials to a
   configured endpoint, discovered via `/.well-known/` and principal redirects.
   **A redirect chain is an SSRF surface**, and the endpoint URL comes from
   configuration.
4. **App ↔ database.** If an attacker reaches the DB they hold the envelope
   cache and calendar data in plaintext, and the vault in ciphertext only.
5. **The sandboxed message frame.** Sanitized mail HTML is rendered into an
   opaque-origin iframe under `sandbox="allow-popups
   allow-popups-to-escape-sandbox"`, the boundary that makes a sanitizer bypass
   non-exploitable (T1). It is a boundary, not just a mitigation: nothing inside
   it may reach the parent document, and the two popup tokens are the only
   capability it carries — a message's links are rewritten to the same-origin
   leave warning, so the popup can only ever open that page (or, on the reader's
   own click there, the host it validated).
6. **The service worker.** `static/sw.js` caches **public static assets only** —
   the CSS, the scripts, the icons and `static/offline.html`. It does not store a
   navigation response at all, so no rendered page, no message text and no CSRF
   token ever reaches Cache Storage. A navigation prefers the network and falls
   back to `static/offline.html`, which says the user is offline; offline reading
   of mail is deliberately not offered. Mutations are never cached or replayed.
   **Corrected after finding 15** of the v2.0 review: the worker used to cache
   rendered pages network-first, stamped each one with when it was stored, and
   aged them out at `PAGE_CACHE_MAX_AGE_MS` (12h). That bound only *limited* the
   window in which a second user of the same browser profile could be served the
   first user's mail offline, because a session ending server-side (idle TTL,
   default 12h in `internal/server/auth.go`) fires no event the worker can see;
   and a cached login page carried a CSRF token minted for a session that no
   longer existed, which is both useless and a leak. Caching nothing
   authenticated removes the window instead of bounding it: the residual is now
   only the public shell, which is identical for every user.
   Caches an older version filled (`webmail-pages-*`) are deleted on activate and
   on every session-end signal, so an upgrading browser drops what the previous
   contract stored. The signal is sent by `static/pwa.js` on a sign-out submit
   **and whenever a sign-in form appears** — the moment a previous session
   demonstrably ended, including an htmx swap with no navigation. Pinned by
   `TestServiceWorkerCachesNoAuthenticatedPages` and
   `TestServiceWorkerPurgesLegacyPageCaches`.
   **Not covered by automation:** whether Cache Storage is actually empty in a
   real browser. `go test` reads the shipped `sw.js` and can only assert its
   structure — there is no JavaScript engine in the suite and the browser smoke
   harness (`tools/browser-smoke/`, a separate module) is not wired into CI. The
   manual check is: sign in, open a message, sign out, then inspect
   Application → Cache Storage and confirm no `webmail-pages-*` entry and no
   cached document remains; then reload `/login` and confirm the same.

   **Asset caching contract.** `internal/server/routes.go` serves the embedded
   static tree with a content-addressed validator: a file's `ETag` is the SHA-256
   of its bytes, computed in `assetCache.load` and nowhere else, so there is no
   version string in the templates to forget to bump. Static responses are
   `Cache-Control: no-cache` — stored, then revalidated on every use, which makes
   a repeat visit a `304` rather than another ~280 KB. Text assets are gzipped by
   the same handler for a client that sends `Accept-Encoding: gzip`, with a
   distinct ETag per representation and `Vary: Accept-Encoding`; no compression
   middleware exists in this server and none is assumed from the reverse proxy,
   so the bytes are compressed exactly once. Content-hashed URLs
   (`/static/<hash>/app.css`, which would allow `immutable`) are the follow-up:
   the URLs are emitted by `templates/base.html` and making them hashed needs a
   template function in `internal/web`, a change outside this fix's scope.

## Adversaries

Who the threats below are written against, so that "mitigated" is not read as
"mitigated against everyone":

| Adversary | Capability | Mostly relevant to |
| --- | --- | --- |
| **Unauthenticated remote attacker** | Sends HTTP to the login page and any unauthenticated route | T3, T6, T13, T14 |
| **Malicious mail sender** | Fully controls the HTML, MIME structure, filenames and headers of a delivered message | T1, T2, T7, T9 |
| **Malicious iMIP sender** | Can forge a `text/calendar` part claiming any organizer (the invitations are unsigned) | T8 |
| **Malicious recipient / other party** | Receives an invitation or calendar object and can reply to it | T8 |
| **Hostile or compromised mail/DAV server** | Controls every byte the client parses, and can redirect discovery | T7, T10, T11 |
| **Local user on the host** | Can read the process environment and any file the process can read | T5 (this is why the vault key is separate from the store) |
| **Thief of a database dump** | Holds every table, but not the vault key | T5 |
| **Thief of a session cookie** | Impersonates the user until expiry | T3, T4 |
| **Compromised dependency** | Ships code into the binary | T14 |

Explicitly **not** modelled: an attacker with root on the host (they hold the key
and the plaintext), and an attacker who can run script in the browser origin (T1
exists to prevent exactly that, and the whole model assumes it holds).

## Threats and mitigations

Each entry names the abuse case, the mitigation, its implementation, the test
that covers it, and the residual risk. "Covered by" is a real test in the tree;
the accepted risks are collected separately below.

### T1 — Script execution in mail HTML (XSS)

Untrusted email HTML reaches the DOM on every message open. Executing script
there would expose the session, the CSRF token, and the mailbox through the
user's own authenticated session.

**Mitigation is two independent layers, per ADR-0005** — the sanitizer is *not*
the authority:

- **Sanitize.** bluemonday with a custom EMAIL policy: UGCPolicy plus document
  and table structure, an `http`/`https`/`mailto` scheme allowlist requiring
  parseable URLs, **no `<style>` element**, never `AllowUnsafe`, and an inline
  style property allowlist that excludes the CSS trust-transition primitives
  (`url()`, `image-set()`, `var()`, `env()`, positioning escapes).
  `internal/sanitize/policy.go`, `internal/sanitize/css.go`.
  Covered by `TestHostileProbes`, `TestHostileProbesThroughRenderBody`,
  `TestInlineStyleRejectsPositioning`, `TestNoSrcsetOrPing`.
- **Render in an opaque-origin sandbox.** The body is wrapped in its own document
  and delivered via `srcdoc` to an iframe whose sandbox token list is exactly
  `allow-popups allow-popups-to-escape-sandbox` — no scripts, no forms, no
  same-origin access, no top-level navigation — with its own stricter
  CSP (`default-src 'none'; img-src <request origin>; style-src
  'unsafe-inline'`, `sanitize.MessageScopeCSP`). The origin is named explicitly
  rather than `'self'` because an **opaque origin never matches `'self'`**.
  The policy names only sources the sanitizer can emit — the same origin for
  `cid:` part URLs, and `http:`/`https:` under `RemoteAllow` — so the frame CSP
  is never looser than the sanitizer. When the origin is empty no same-origin
  source is named and the list falls back to `img-src 'none'` (an empty source
  list is not valid CSP); under `RemoteAllow` it still widens to
  `http:`/`https:`, exactly as it otherwise does. The origin is the request's
  `Host` taken verbatim, with no allowlist: a client reaching the server
  directly can make *its own* frame CSP name a host of its choosing, which is
  self-inflicted only — that CSP governs the requester's own document, the body's
  root-relative part URLs still resolve against the real page origin, so its own
  inline images are the ones blocked, and the render cache key includes the
  origin, so no other user's render is affected. It is unaffected by the parent
  response's frame policy.
  `internal/server/message.go`, ADR-0005, ADR-0009.
  Covered by `TestMessageViewRendersSandboxedFrame`,
  `TestMessageFrameRemovesJavascriptLinks`, `TestMessageScopeCSPNamesRequestOrigin`,
  `TestMessageScopeCSPEmptyFailsClosed`.

  **Why the popup allowance, and why it is the only relaxation.** Under
  `sandbox=""` a message's `target="_blank"` links did nothing at all, and the
  "warn before the user leaves" behaviour the old `static/message-frame.js`
  claimed was dead code (the review's P2-3). `sanitize.MessageDocument` now
  rewrites every sanitized http(s) anchor to `GET /leave?url=…`, the app's own
  leave warning, and deletes the marker that nothing read. The warning page names
  the host, offers "Go back" to the message and "Continue to <host>" as a plain
  link, and never redirects: the destination is navigated to only by the reader's
  click, so an open redirect cannot occur. `handleLeave` still validates fail
  closed (absolute http/https, non-empty host, no userinfo, no backslash, no
  control bytes) and refuses anything else with the 400 error page.
  Because every rewritten href is confined to that same-origin route, an
  escaping popup can only open the warning (or the host it validated). Pinned by
  `TestMessageFrameRewritesExternalLinks`, `TestLeaveTargetValidation`,
  `TestLeaveBackValidation`, `TestLeaveWarningPage`,
  `TestLeaveWarningPageEscapesAHostileDestination`,
  `TestLeaveRefusesAnInvalidDestination`, `TestLeaveRouteRequiresAuth`, and
  `TestMessageDocumentRewritesRemoteLinksToTheLeaveWarning`.

The outer document is additionally covered by the app-global CSP
(`default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline';
script-src 'self'; worker-src 'self'; manifest-src 'self'; form-action 'self';
base-uri 'none'; object-src 'none'; frame-ancestors 'none'`,
`internal/server/middleware.go`), so even a sanitizer bypass cannot load a script
from elsewhere.

`form-action`, `base-uri` and `object-src` are named even though `default-src`
is set, because those three directives do not inherit from it: without
`form-action 'self'` a bypass could repoint a form and post what the reader typed
to another origin, and without `base-uri 'none'` an injected `<base href>` would
retarget every relative URL on the page. The login form, the compose form and
htmx's same-origin requests all post to `'self'`, so the policy costs the app
nothing. One consequence is deliberate and worth stating: **htmx's
evaluating forms are blocked by design** — `hx-on:`, `js:` values (in `hx-vals`,
`hx-headers`, hx-trigger filters) and any `eval` path need `'unsafe-eval'`,
which `script-src 'self'` does not carry. A feature written that way fails at
runtime with a CSP violation and no error page; use server-rendered attributes
and the event listeners in `static/` instead. Pinned by
`TestCSPNamesTheDirectivesThatDoNotInherit`.

**Residual:** see *Known gaps* — an SVG-wrapper stripping gap is accepted because
the render boundary blocks what survives it.

### T2 — Remote content as a tracking or exfiltration channel

A remote image in a message reports to the sender that the mail was opened, from
the reader's IP, and can be used as a beacon.

**Mitigation.** Remote images are blocked by default and rewritten to a
same-origin placeholder; loading them is an explicit per-message user action
(`POST /mail/message/images`) that re-renders the message under
`sanitize.RemoteAllow`. Inline `cid:` references resolve to internal part URLs,
and a part URL is refused unless it is same-origin.
`internal/sanitize/remote.go`, `internal/server/message.go`.
Covered by `TestRenderBodyBlocksRemoteImagesByDefault`,
`TestRenderBodyRefusesOffOriginPartURL`, `TestRenderBodyStripsSrcset`,
`TestRenderBodyUnknownCIDIsBlocked`, and the integration test

**A defect the v1.0 adversarial pass found here, now fixed.** The frame's CSP was
built without knowing the policy, so it named only the request origin even under
`RemoteAllow` — the body kept the remote `src` while the policy forbade fetching
it, making click-to-load a no-op. Security *held* (it failed closed), but the
feature was dead and this paragraph described behaviour that did not happen.
`MessageScopeCSP` now takes the policy and widens `img-src` to `http:`/`https:`
only when the user has allowed remote content, pinned by
`TestMessageScopeCSPWidensOnlyWhenRemoteIsAllowed`. That policy also carried a
`data:` `img-src` source, which the sanitizer strips from every URL: an
unreachable allowance that would have pre-approved a later loosening of the
policy. The token is gone, so the CSP names no source the policy cannot emit and
falls back to `img-src 'none'`, pinned by `TestMessageScopeCSPEmptyFailsClosed`.
`TestSanitizeRemoteImageBlocked` (`tests/integration/sanitize_test.go`).

### T3 — Cross-site request forgery

A hostile page submits a state-changing request using the user's ambient session:
send mail, delete mail, cancel a calendar event, RSVP.

**Mitigation.** For **authenticated** routes the token is a **synchronizer
token**: random, minted per login, stored in the session row server side, and
compared in **constant time** — never a cookie, so it cannot be fixed by the
client. Only the anonymous login form uses a double-submit cookie, because no
session exists yet to hold one; that cookie is named `__Host-webmail_csrf`, and
the `__Host-` prefix binds it to the exact origin (Secure, `Path=/`, no Domain),
so a sibling subdomain can no longer plant or overwrite it. Every mutation route
is `requireAuth` **and**
CSRF-checked. Both cookies are `HttpOnly; Secure; SameSite=Lax`, so `SameSite` is
an additional, independent layer under the token.
`internal/server/login.go` (`validCSRF`, `ensureCSRFCookie`), used at e.g.
`internal/server/compose.go`. Covered by the compose/settings/calendar handler
tests that assert a 4xx on a bad token.

### T4 — Session theft and fixation

A stolen cookie impersonates the user; a pre-set fixed id would let an attacker
choose the identifier that later guards an authenticated session.

**Mitigation.** Opaque, server-side sessions: the id is random and is not derived
from anything the client controls, and an unknown id is simply not found rather
than trusted. `rotateSession` **destroys whatever cookie was presented before the
authenticated session is minted**, so the id guarding the anonymous login form
never guards the authenticated session. Sessions have both an absolute TTL and an
idle TTL, and concurrent sessions per user are capped.
`internal/server/login.go` (`rotateSession`, `createSession`,
`setSessionCookie`).
Covered by `TestGetUnknownSessionIsNotFound`, `TestGetExpiredSessionIsNotFound`,
`TestPurgeExpiredRemovesOnlyExpired`, `TestCapSessionsPerUserKeepsMostRecent`.

**Residual:** a stolen cookie is valid until it expires; there is no
device-fingerprint binding and no per-session revocation UI in 1.0.

### T5 — Credential compromise at rest

The vault holds credentials that grant full mailbox access. A database dump — a
backup, a replica, a SQL-injection elsewhere — must not yield the passwords.

**Mitigation.** AES-256-GCM, a fresh random nonce per record, and an envelope
whose version and key id are **authenticated as additional data**, so tampering
with the header fails closed rather than selecting the wrong key. A **version-2
envelope also authenticates the row's identity** — the session's user id, bound
as additional data alongside the header — so an attacker with database *write*
access who relocates a sealed password to another user's session under the same
key gets a decryption failure, not that user's mail. The binding is required:
`Encrypt` and `Decrypt` refuse an empty one (`session.ErrEmptyBinding`) rather
than sealing an envelope that binds nothing. Version-1 envelopes
predate the binding and stay readable with the header-only rule, so old rows
open until a rotation re-seals them. The key comes
from operator configuration (the environment or `session.encryption_key`), never
the database. Plaintext never leaves the process: no
error or log path includes the password. Rotation re-encrypts rows under a new
active key while retired keys stay decryption-only, and re-seals version-1 rows
as version 2, so an interrupted rotation leaves every row readable.
`internal/session/vault.go`,
`internal/session/rotate.go`, ADR-0003, ADR-0010.
Covered by `TestVaultEncryptUsesFreshNoncePerRecord`,
`TestVaultDecryptRejectsWrongKeyMaterial`, `TestVaultDecryptRejectsRewrittenEnvelopeKeyID`,
`TestVaultDecryptRejectsVersion2WrongBinding`, `TestVaultDecryptRejectsTamperedVersion2Header`,
`TestVaultRejectsEmptyBinding`, `TestVaultDecryptsVersion1EnvelopeLiteral`,
`TestVaultDecryptRejectsUnknownKeyID`, `TestVaultDecryptsRowsSealedUnderRetiredKey`,
`TestRotateKeySkipsRowsAlreadyUnderActiveKey`, `TestRotateKeyConvertsVersion1RowToVersion2`,
`TestRotateKeyLeavesVaultReadableAfterPartialFailure`.

**Residual:** the envelope protects the password, not the mailbox. Anyone who
obtains the vault key *and* the database recovers every credential — which is why
the key is separate from the store and why rotation exists. A row still sealed
with a version-1 envelope is not bound to its user id until a rotation re-seals
it as version 2.

### T6 — Login brute force and user enumeration

Unlimited login attempts turn a weak password into a mailbox; a
different error for unknown users enumerates accounts.

**Mitigation.** Per-IP failed-attempt accounting with a bounded lockout, and a
**single generic error for every credential failure**, so a wrong password and an
unknown user are indistinguishable. The attempt is **reserved atomically before
the mail server is touched** (`IncrementFailure` advances the counter and returns
the count in one statement), so a concurrent burst cannot all read the same
pre-increment count and each reach IMAP: only the threshold's worth of requests
get a count at or below it, and every later one is refused first. The **previous
window is counted too**, so a burst straddling a fixed-window boundary cannot
spend the threshold twice. A reservation is **released** when the mail server is
unreachable, so an outage neither counts toward nor triggers a lockout, and
cleared on success. `internal/store/ratelimit.go`,
`internal/storage/sqlite/store.go`, `internal/server/login.go`
(`reserveAttempt`, `releaseAttempt`, `failureKey`, `genericLoginError`).
Covered by `TestLoginConcurrentBurstRespectsLockoutThreshold`,
`TestLoginUnreachableServerDoesNotAccrueFailuresOrLockOut`,
`TestLoginCountsPreviousWindowAcrossBoundary`, `TestLoginLockoutAfterThreshold`,
`TestIncrementFailureAccumulatesWithinWindow`, `TestPurgeStaleFailuresKeepsActiveLockout`,
`TestPurgeStaleFailuresIsBounded`, and the shared
`rate_limit_windows_and_concurrency` conformance case (both backends).

**Residual:** rate limiting is per client IP, so a distributed attempt is not
stopped — and the client IP is only as trustworthy as `server.trusted_proxies`
(see T13). Login latency still differs between a local check and a remote IMAP
round trip.

### T7 — Hostile MIME

Decompression bombs, deeply nested multiparts, malformed boundaries, and long or
hostile header values are all cheap to send and expensive to process.

**Mitigation.** Bounded reads while parsing, a per-part byte cap, per-part MIME
failures collected rather than failing the whole message, and a global
request-body cap (`http.MaxBytesReader`) so no route can be streamed an unbounded
body. `internal/mailparse/parse.go` (`readBytesBounded`, `maxPartBytes`),
`internal/mailparse/walk.go` (`maxPartDepth`, per-part `PartError` collection),
`internal/server/middleware.go` (`BodyLimit`).
Covered by `TestBodyLimitRejectsOversizedBody`,
`TestParseBombPartIsCappedAndPartErrorsCollected` (an encoded part capped and a
malformed sibling reported per part while the message still parses),
`TestParseTruncatesLargeBody` (the plain-body cap),
`TestParseDeepMultipartNestingBounded` (the nesting bound),
`TestParseMissingBoundaryNotFatal`, and the MIME corpus tests.

### T8 — Spoofed calendar invitations

iMIP invitations are **unsigned**. Anyone who can send mail can forge a
`text/calendar` part claiming to be from an organizer, and a reply leaks the
recipient's participation.

**Mitigation.** Invitations are never applied silently: the message carries an
explicit prompt, the attendee must confirm, and the intent is derived from the
payload rather than trusted from the subject. Revision handling rejects stale
requests by revision sequence and DTSTAMP.
`internal/server/invitation.go`, ADR-0013.
Covered by the invitation tests including
`TestCalendarEditKeepsReplyLedgerRejectsSupersededReply` and the stale-revision
tests.

**Limit, closed after the v1.0 adversarial pass.** The earlier claim that "a
replayed old REQUEST cannot overwrite a newer reply state" was only true when
the re-delivery carries a proof-bearing DTSTAMP: `staleRevision` treated an
equal SEQUENCE as **not stale** when *either* side had no DTSTAMP, so a sender
could strip DTSTAMP from a re-delivered REQUEST and, once the user confirmed
again, overwrite newer reply state. The same helper gates CANCEL, so the change
applies there too: an equal-SEQUENCE CANCEL with no DTSTAMP no longer removes a
stamped stored copy, it is reported as an older revision.

**Fixed.** `staleRevision` now refuses an equal-SEQUENCE incoming revision that
carries no DTSTAMP while the stored copy has one: with no stamp there is no
revision evidence that the re-delivery is newer, so the stamped stored copy
wins. The other two cases are unchanged — a missing *stored* DTSTAMP still
proves nothing and so cannot make the incoming copy stale, and everything else
still goes through `calendar.Event.Newer` (a higher SEQUENCE wins; at equal
SEQUENCE the later DTSTAMP wins), so a stamped re-delivery that is genuinely
newer is still applied. Refusing an unstamped replay costs a server that omits
DTSTAMP from an otherwise current re-delivery a repeat confirmation; RFC 5546
§3.2.2 requires the property, so that is a malformed sender rather than a
working one. Covered by `TestStaleRevision` (all eight rows) and
`TestInvitationReplayWithoutDTStampIgnored` (the replay is refused with no write;
a later-DTSTAMP replay still applies; an unstamped stored copy still accepts).
`internal/server/invitation.go`, ADR-0013.

**Residual — accepted:** without S/MIME, an unsigned invitation can be forged.
This is recorded in ADR-0013 and is why the flow confirms rather than
auto-applies. The user must exercise judgement about the sender.

### T9 — Attachment handling

A hostile `Content-Disposition` filename or a sniffed content type could write a
path, escape the download directory, or be rendered inline as active content.

**Mitigation.** Attachments are served with an explicit
`Content-Disposition: attachment` built by `mime.FormatMediaType` (so a non-ASCII
or adversarial filename is encoded, not concatenated), and responses carry
`X-Content-Type-Options: nosniff` globally so a browser cannot upgrade a served
part to a script type. The inline part endpoint renders a part inline **only when
its declared type is an image other than `image/svg+xml`**: an SVG is a
scriptable document, so it is demoted to `application/octet-stream` and takes the
same attachment path as `text/html` and `application/javascript` (matched
case-insensitively and ignoring any `; charset=…` parameter). Nothing is written
to a user-controlled path — parts are addressed by index into the message, not by
filename.
`internal/server/part.go` (`safePartContentType`, `isSVGMediaType`),
`internal/server/middleware.go`.
Covered by `TestPartHandlerRefusesInlineSVG`,
`TestPartHandlerKeepsOtherImagesInline`, `TestPartHandlerRefusesActiveContent`,
the part/attachment handler tests, and `TestSecurityHeadersStrictSet`.

### T10 — Injection into the store

Search terms, folder names, UIDs and calendar identifiers reach SQL.

**Mitigation.** All persistence goes through the `internal/storage` seam with
parameterized statements. Some statements are indeed assembled as strings, but
**only from compile-time literal fragments**: a WHERE predicate list is a slice
of constant clauses joined with `AND`, and an `IN` list is a run of generated
`?` placeholders — a placeholder count and a fixed clause list are the only
dynamic parts. **Every value is bound as a parameter; no external data ever
reaches the statement text.** The FTS5 match is a fixed statement against a
bound parameter (SQLite) or a scan (Postgres);
`internal/storage/migratestore` assembles statements from table- and
column-name constants, while every value stays bound. Both backends are
validated by one shared conformance suite. ADR-0015.

Evidence: `internal/storage/sqlite/cache.go` (`listFilterConds` and its callers
`ListFiltered`/`CountFiltered` at `:200,233,264,327,360`; the `IN`-list builder
at `:470`), `internal/cache/search.go:161`.

### T11 — SSRF through DAV discovery

The DAV endpoint is discovered by following `/.well-known/` and principal
redirects. A malicious or compromised server could redirect the app — which
sends the user's **mail credentials** — to an arbitrary host.

**Mitigation.** Cross-origin redirects are refused; every request runs under a
bounded timeout; URLs are redacted before they reach a log line.
`internal/dav/discovery.go` ("refusing cross-origin redirect"),
`internal/addressbook/addressbook.go` (`defaultTimeout`), `dav.RedactedURL`.

**Residual:** the initially-configured endpoint is operator-supplied and is
trusted by definition. A deployment that points `[carddav].url` at a hostile host
has made that choice.

### T12 — Information disclosure in logs and errors

Credentials, vault material and session ids must not reach logs; internal errors
must not be reflected to the user.

**Mitigation.** Generic user-facing errors on credential failure and on internal
errors; the vault's error paths never include the password; DAV URLs are redacted
in log records; panics are recovered and rendered as a generic error — the
request id appears in the `X-Request-Id` response header and in the server log,
never in the response body, and never as a stack trace. `internal/server/middleware.go` (`Recover`,
`renderError`), `internal/dav/url.go`.

### T13 — Client-IP trust

Rate limiting keys on the client IP. If the app believes a client-supplied
`X-Forwarded-For`, an attacker rotates the header and defeats the lockout
entirely.

**Mitigation.** The forwarded headers are honoured **only** when the transport
peer is inside a network listed in `server.trusted_proxies`; with the default
(empty) list the peer address is always used. This covers both
`X-Forwarded-For` (the rate-limit key) and `X-Forwarded-Proto` (the scheme named
in the sandboxed frame's CSP origin), which share one `peerIsTrustedProxy` rule,
so a direct client cannot spoof either. The counter key then folds in the
**submitted username** as well as the address, so an attacker cannot detonate the
limiter against a victim's address alone.

**One thing this does NOT defend, corrected after the v1.0 adversarial pass.** An
attacker *inside* a trusted-proxy prefix can rotate `X-Forwarded-For` and get a
fresh counter per value, brute-forcing one fixed username at full speed. The
username folding defends lockout-detonation against a victim, not this; the
earlier claim of immunity here was false. The precondition is the configuration
error below, which is where the residual risk belongs.
`internal/server/login.go` (`clientIP`, `peerIsTrustedProxy`, `ipInPrefixes`,
`failureKey`), `internal/server/message.go` (`requestOrigin`),
`internal/config/config.go` (`TrustedProxyPrefixes` parses the list),
`internal/store/ratelimit.go` (the counter store itself).
Covered by `TestCreateStoresNullIPForZeroAddress`, `TestRequestOrigin`,
`TestClientIPUsesForwardedForFromTrustedProxy`,
`TestClientIPIgnoresForwardedForFromUntrustedPeer`, and the proxy-prefix tests.

**Residual:** trusting a proxy you do not control is a configuration error with a
security consequence; `docs/compatibility.md` calls the key out for that reason.

### T14 — Supply chain and build integrity

A compromised dependency, or a build that silently gains a CGO requirement,
weakens every promise above.

**Mitigation.** Dependencies are pinned in `go.mod`/`go.sum`; the shipped binary
must be **CGO-free**, enforced on the release build so the static-binary property
cannot regress silently; and the dependency choices are recorded with their
rationale (ADR-0001, ADR-0015). CI checks out with a repository secret rather
than ambient credentials.

## Accepted risks

Stated as accepted rather than omitted, each with its reason:

| Risk | Why accepted | Recorded in |
| --- | --- | --- |
| Unsigned invitations can be forged (T8) | No S/MIME in 1.0; the flow confirms rather than auto-applies | ADR-0013 |
| A stolen session cookie is valid until expiry (T4) | Short TTLs and a per-user cap bound it; no device binding in 1.0 | this document (the v1.0 threat model) |
| Distributed password guessing is not stopped (T6) | The key is address + username, so it is not per-IP alone; the operator's perimeter is the real control | this document |
| The v1.0 scale envelope is unstated | Better measured under real users than guessed | [`docs/compatibility.md`](../compatibility.md) |
| Live `QUOTA`/ManageSieve are untested | No server in this environment exposes them; declared unsupported with the degradation tested | [`docs/compatibility.md`](../compatibility.md) |
| Calendar sharing/ACLs absent | The reference DAV server exposes no `access-control` | ADR-0013, `docs/compatibility.md` |

Every row is a decision with a name against it, not an unexamined default. A risk
with no row here is a gap, not an acceptance.

## Known gaps

- **SVG descendant survival.** Removing a disallowed `<svg>` container leaves its
  allowed `<img>` child in place, so a remote image element survives raw
  sanitization. This is *accepted* because the sanitizer is not the boundary: the
  sandboxed frame's CSP blocks the load and the render path rewrites the remote
  image to the same-origin placeholder anyway. Two tests pin this —
  `TestSVGDescendantSurvivalDocumentedGap` records the raw policy output so a
  policy change shows up as a visible diff, and
  `TestSVGDescendantSurvivalBlockedByRenderBody` proves the render path blocks it.
  **It is safe only because of T1's second layer**; if the frame ever gains
  script or origin access, this gap becomes live.

## Follow-ups

The model is worth little if it does not change what gets built, so every item it
surfaced has a destination:

| Surfaced | Disposition |
| --- | --- |
| `internal/dav` measured **5.5%** coverage while carrying the T11 SSRF boundary | **Shipped in v1.0** — it is now 95.9%, and the module floor is enforced at 80% |
| Live `QUOTA`/ManageSieve carry untested code paths | **Shipped in v1.0** — declared unsupported, degradation tested |
| A stolen session cookie stays valid until expiry; no per-session revocation or device binding (T4) | **Accepted**; a candidate for 1.x |
| The SVG descendant-survival gap is safe *only* because of the frame CSP (Known gaps) | **Accepted and pinned** by two tests; revisit if the frame ever gains script or origin access |
| Unsigned invitations can be forged (T8) | **Accepted**, ADR-0013; S/MIME is the 1.x path |
| The scale envelope is unstated | **Deferred to 1.x**, recorded in `docs/compatibility.md` |

### From the v1.0 adversarial pass

A separate adversarial pass attacked all fourteen mitigations. **No P0/P1: the
release-blocker class held.** It did falsify four claims and find four further
gaps, all recorded here rather than quietly closed:

| Finding | Severity | Disposition |
| --- | --- | --- |
| Frame CSP ignored the remote policy, so click-to-load was a **no-op** (T2) | P2 | **Fixed in v1.0** — `MessageScopeCSP` takes the policy; feature works, fails closed before |
| T13 claimed immunity to `X-Forwarded-For` rotation behind a trusted proxy; false | P2 | **Fixed in v1.0** — the false sentence is replaced with what is actually defended |
| T8 claimed a replayed REQUEST cannot overwrite newer reply state; false without a DTSTAMP | P2 | **Fixed in the v1.0 follow-up pass** — `staleRevision` now refuses an equal-SEQUENCE re-delivery that carries no incoming DTSTAMP when the stored copy is stamped; pinned by `TestStaleRevision` and `TestInvitationReplayWithoutDTStampIgnored` (see T8) |
| Service-worker page cache survives a server-side session expiry with no SW-visible navigation (boundary 6) | P2 | **Fixed in the v1.0 follow-up pass** — a stored page is stamped with when it was cached (`X-Webmail-Cached-At`), and the offline fallback refuses one older than `PAGE_CACHE_MAX_AGE_MS` (12h, aligned to the default idle TTL), dropping it and serving the offline document instead; the worker still cannot verify a session offline, so the residual is the bounded window, not elimination. Pinned by `TestServiceWorkerBoundsPageCacheAge`; see ticket 10 |
| `image(//host/…)` passed the inline-style token allowlist | P3 | **Fixed in v1.0** — `image(` added to the forbidden tokens |
| `image/svg+xml` parts are served inline; held only by the global CSP + nosniff | P3 | **Fixed** — `image/svg+xml` is demoted to an octet-stream attachment (`safePartContentType`); pinned by `TestPartHandlerRefusesInlineSVG`, `TestPartHandlerKeepsOtherImagesInline` |
| Login lockout is check-then-act; a concurrent wave reads pre-increment counts | P3 | **Fixed** — the attempt is reserved atomically before authenticating (`reserveAttempt`); pinned by `TestLoginConcurrentBurstRespectsLockoutThreshold` |
| Fixed-window limiter permits ~2×(N−1) attempts across a window boundary | P3 | **Fixed** — the previous window is counted in the lockout decision; pinned by `TestLoginCountsPreviousWindowAcrossBoundary` |
| Vault envelope AAD does not bind row identity, so a DB-*write* attacker could relocate a sealed envelope between sessions of one key | P3 | **Fixed** — the envelope gained a version 2 that authenticates the row's user id as additional data; version-1 rows stay readable and a rotation re-seals them (`internal/session/vault.go`, `internal/session/rotate.go`); pinned by `TestVaultDecryptRejectsVersion2WrongBinding`, `TestVaultDecryptRejectsTamperedVersion2Header`, `TestVaultDecryptsVersion1EnvelopeLiteral`, `TestRotateKeyConvertsVersion1RowToVersion2`. See ticket 10 |
| T13 documented one forwarded-header policy but the frame origin honours `X-Forwarded-Proto` ungated | P2 (consistency pass) | **Fixed** — `requestOrigin` honours it only from a trusted peer (`peerIsTrustedProxy`); pinned by `TestRequestOrigin` |
| A stalled mail server was neither a named threat nor a claimed mitigation, though the bound now exists | P3 (consistency pass) | **Fixed** — named under trust boundary 2 with, and pinned by, the `boundedWait`/`boundedValue` tests |
| The stalled-server paragraph claimed the bound for *every* pooled command; four CAPABILITY probes ran outside it — `supportsCondStore` (`internal/imap/pool.go`), `SupportsUIDPlus` (`internal/imap/delete.go`), `supportsSort` (`internal/imap/sync.go`), `searchUIDs`' ESEARCH probe (`internal/imap/search.go`) — and no connection read deadline exists | P1 (re-check) | **Fixed in the v1.0 follow-up pass** — all four probes now run through the pool's command timeout and the caller's ctx via `Conn.capability`, and the two interfaces that expose a probe (`SupportsUIDPlus`, `ListUIDs`) take a ctx; pinned by `TestConnCapabilityProbesBoundedWhenCapabilityStalls`. No connection read deadline is set: the bound and the close on timeout are the mechanism (see boundary 2) |

### From the v1.0 executing security re-audit

The agent passes above reasoned from source. A later pass executed the probes and
tests and had the results reviewed; every finding was P2 and report-only. Each is
closed here by a claim correction or a code fix, so none is left as an unstated
gap:

| Finding | Disposition |
| --- | --- |
| T1 said an empty origin "allows `data:` images only and is never widened"; `MessageScopeCSP` widens `img-src` to `http:`/`https:` under `RemoteAllow` even with an empty origin | **Claim corrected** (T1); the boundary held because `requestOrigin` always returns `scheme://host` |
| T1's frame CSP named a `data:` `img-src` source the sanitizer policy never emits — a CSP looser than the sanitizer, so a later policy loosening would have been pre-approved | **Fixed** — the token is dropped; the empty-origin fallback is `img-src 'none'` rather than an empty source list, pinned by `TestMessageScopeCSPNamesRequestOrigin`, `TestMessageScopeCSPWidensOnlyWhenRemoteIsAllowed` and `TestMessageScopeCSPEmptyFailsClosed` |
| T12 said panics render "with the request id"; the id is in the `X-Request-Id` header and the log, not the body | **Claim corrected** (T12) |
| T5 said the vault key "comes from the environment"; it may also be `session.encryption_key` in TOML | **Claim corrected** (T5) |
| T10 named only the FTS5 match as dynamic SQL; `internal/storage/migratestore` also assembles SQL from table/column-name constants | **Claim corrected** (T10) |
| The anonymous login form's double-submit CSRF cookie could be fixated by an attacker controlling a sibling subdomain | **Fixed** — the cookie is now `__Host-webmail_csrf`, bound to the exact origin; T3 updated, pinned by `TestLoginCSRFCookieIsHostBound` and `TestLoginIgnoresLegacyCSRFCookie` |
| iMIP `storeAttendeeResponse` built a DAV path from the sender-controlled `inv.master.UID` via `url.PathEscape`, so `../../victim` became `..%2F..%2Fvictim.ics` | **Fixed** — `calendarUIDComponent` refuses a separator, a leading dot, an empty UID or a control character before the path is built; pinned by `TestCalendarUIDComponent` and `TestStoreAttendeeResponseRefusesHostileUID` |
| `MessageView.HTMLBody` (`template.HTML` of untrusted-derived bytes) was rendered by no template; a future `{{.HTMLBody}}` would have put mail HTML in the outer document, outside the frame's `default-src 'none'` | **Fixed — the field is gone.** `SRCDoc` is the only render path, it is a plain `string`, so it carries no pre-authorized trust marker, and the render-cache tests assert on it instead |
| T7 per-part bounds were verified only at the global body cap; `readBytesBounded`/`maxPartBytes` had no bomb/nesting/oversize-part test | **Test added** — `TestParseBombPartIsCappedAndPartErrorsCollected` pins the per-part cap and per-part error collection beside the existing nesting and single-part-cap tests |
| The username-folded rate-limit key adds little against a target whose webmail username is a known e-mail address | **No drift**; recorded so the mitigation is not over-read |

## How this model is attacked

This document is the input to the v1.0 security work, not its conclusion: a
decision-consistency pass checks it against the ADRs and the code, a separate
adversarial pass attacks each mitigation claimed above, and a self-contained
brief is prepared for the external human review that this environment cannot
perform. Every mitigation claimed here is expected to be attacked at least once,
and anything broken becomes a ticket rather than a footnote.
