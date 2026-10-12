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
3. **App ↔ DAV servers.** The app sends the user's mail credentials to a
   configured endpoint, discovered via `/.well-known/` and principal redirects.
   **A redirect chain is an SSRF surface**, and the endpoint URL comes from
   configuration.
4. **App ↔ database.** If an attacker reaches the DB they hold the envelope
   cache and calendar data in plaintext, and the vault in ciphertext only.
5. **The sandboxed message frame.** Sanitized mail HTML is rendered into an
   opaque-origin `<iframe sandbox="">`, the boundary that makes a sanitizer
   bypass non-exploitable (T1). It is a boundary, not just a mitigation: nothing
   inside it may reach the parent document.
6. **The service worker.** `static/sw.js` caches **rendered mail pages** in its
   page cache and serves them on same-origin navigation. That cache holds
   message content on the client, so it is a boundary with its own rule: it is
   **purged when the session ends**, so a second user on the same browser
   profile cannot be served the first user's pages. Mutations are never cached
   or replayed.
   **Unstated assumption, since the v1.0 adversarial pass:** that purge is driven
   entirely client-side, by the logout message and by navigations returning a
   redirect or the login page. A session that ends *server-side* (TTL expiry)
   with no such navigation leaves the previous user's pages in the cache, and the
   offline fallback can then serve them to a second user of the same profile. It
   is a privacy-of-cache issue rather than a credential one (mutations still fail
   CSRF), and it is a tracked follow-up.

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
  and delivered via `srcdoc` to `<iframe sandbox="">` — the empty sandbox token
  list, so no scripts, no forms, no same-origin access — with its own stricter
  CSP (`default-src 'none'; img-src <request origin> data:; style-src
  'unsafe-inline'`, `sanitize.MessageScopeCSP`). The origin is named explicitly
  rather than `'self'` because an **opaque origin never matches `'self'`**, and
  when it is empty the policy allows `data:` images only and is never widened.
  It is unaffected by the parent response's frame policy.
  `internal/server/message.go`, ADR-0005, ADR-0009.
  Covered by `TestMessageViewRendersSandboxedFrame`,
  `TestMessageFrameRemovesJavascriptLinks`, `TestMessageScopeCSPNamesRequestOrigin`,
  `TestMessageScopeCSPEmptyIsDataOnly`.

The outer document is additionally covered by the app-global CSP
(`default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline';
script-src 'self'; worker-src 'self'; manifest-src 'self'; frame-ancestors 'none'`,
`internal/server/middleware.go`), so even a sanitizer bypass cannot load a script
from elsewhere.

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
built without knowing the policy, so it named only the request origin and
`data:` even under `RemoteAllow` — the body kept the remote `src` while the policy
forbade fetching it, making click-to-load a no-op. Security *held* (it failed
closed), but the feature was dead and this paragraph described behaviour that did
not happen. `MessageScopeCSP` now takes the policy and widens `img-src` to
`http:`/`https:` only when the user has allowed remote content, pinned by
`TestMessageScopeCSPWidensOnlyWhenRemoteIsAllowed`.
`TestSanitizeRemoteImageBlocked` (`tests/integration/sanitize_test.go`).

### T3 — Cross-site request forgery

A hostile page submits a state-changing request using the user's ambient session:
send mail, delete mail, cancel a calendar event, RSVP.

**Mitigation.** For **authenticated** routes the token is a **synchronizer
token**: random, minted per login, stored in the session row server side, and
compared in **constant time** — never a cookie, so it cannot be fixed by the
client. Only the anonymous login form uses a double-submit cookie, because no
session exists yet to hold one. Every mutation route is `requireAuth` **and**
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
with the header fails closed rather than selecting the wrong key. The key comes
from the environment, never the database. Plaintext never leaves the process: no
error or log path includes the password. Rotation re-encrypts rows under a new
active key while retired keys stay decryption-only, so an interrupted rotation
leaves every row readable. `internal/session/vault.go`,
`internal/session/rotate.go`, ADR-0003, ADR-0010.
Covered by `TestVaultEncryptUsesFreshNoncePerRecord`,
`TestVaultDecryptRejectsWrongKeyMaterial`, `TestVaultDecryptRejectsRewrittenEnvelopeKeyID`,
`TestVaultDecryptRejectsUnknownKeyID`, `TestVaultDecryptsRowsSealedUnderRetiredKey`,
`TestRotateKeySkipsRowsAlreadyUnderActiveKey`,
`TestRotateKeyLeavesVaultReadableAfterPartialFailure`.

**Residual:** the envelope protects the password, not the mailbox. Anyone who
obtains the vault key *and* the database recovers every credential — which is why
the key is separate from the store and why rotation exists.

### T6 — Login brute force and user enumeration

Unlimited login attempts turn a weak password into a mailbox; a
different error for unknown users enumerates accounts.

**Mitigation.** Per-IP failed-attempt accounting with a bounded lockout, and a
**single generic error for every credential failure**, so a wrong password and an
unknown user are indistinguishable. `internal/store/ratelimit.go`,
`internal/server/login.go` (`genericLoginError`).
Covered by `TestIncrementFailureAccumulatesWithinWindow`,
`TestPurgeStaleFailuresKeepsActiveLockout`, `TestPurgeStaleFailuresIsBounded`.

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
`internal/server/middleware.go` (`BodyLimit`).
Covered by `TestBodyLimitRejectsOversizedBody` and the MIME corpus tests.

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

**Limit, corrected after the v1.0 adversarial pass.** The earlier claim that "a
replayed old REQUEST cannot overwrite a newer reply state" is only true when the
reply carries a proof-bearing DTSTAMP. `staleRevision` treats an equal SEQUENCE
as **not stale** when *either* side has no DTSTAMP — deliberately, since a
missing stamp cannot prove staleness — so a sender can strip DTSTAMP from a
re-delivered REQUEST and, if the user confirms again, overwrite newer reply
state. This is not auto-apply (it needs a fresh user click) and the reply ledger
keeps the organiser's ordering correct afterwards, but it is a real gap and is
tracked as a follow-up rather than claimed as covered.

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
part to a script type. Nothing is written to a user-controlled path — parts are
addressed by index into the message, not by filename.
`internal/server/part.go`, `internal/server/middleware.go`.
Covered by the part/attachment handler tests and `TestSecurityHeadersStrictSet`.

### T10 — Injection into the store

Search terms, folder names, UIDs and calendar identifiers reach SQL.

**Mitigation.** All persistence goes through the `internal/storage` seam with
parameterized statements; the only dynamically-built SQL is a fixed FTS5 match
against a bound parameter (SQLite) or a scan (Postgres), never interpolated user
text. Both backends are validated by one shared conformance suite. ADR-0015.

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
in log records; panics are recovered and rendered as a generic error with the
request id, not a stack trace. `internal/server/middleware.go` (`Recover`,
`renderError`), `internal/dav/url.go`.

### T13 — Client-IP trust

Rate limiting keys on the client IP. If the app believes a client-supplied
`X-Forwarded-For`, an attacker rotates the header and defeats the lockout
entirely.

**Mitigation.** The forwarded header is honoured **only** when the transport peer
is inside a network listed in `server.trusted_proxies`; with the default (empty)
list the peer address is always used. The counter key then folds in the
**submitted username** as well as the address, so an attacker cannot detonate the
limiter against a victim's address alone.

**One thing this does NOT defend, corrected after the v1.0 adversarial pass.** An
attacker *inside* a trusted-proxy prefix can rotate `X-Forwarded-For` and get a
fresh counter per value, brute-forcing one fixed username at full speed. The
username folding defends lockout-detonation against a victim, not this; the
earlier claim of immunity here was false. The precondition is the configuration
error below, which is where the residual risk belongs.
`internal/server/login.go` (`clientIP`, `ipInPrefixes`, `failureKey`),
`internal/config/config.go` (`TrustedProxyPrefixes` parses the list),
`internal/store/ratelimit.go` (the counter store itself).
Covered by `TestCreateStoresNullIPForZeroAddress` and the proxy-prefix tests.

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
| T8 claimed a replayed REQUEST cannot overwrite newer reply state; false without a DTSTAMP | P2 | **Claim corrected in v1.0**; the code change is a follow-up |
| Service-worker page cache survives a server-side session expiry with no SW-visible navigation (boundary 6) | P2 | **Follow-up**, documented above |
| `image(//host/…)` passed the inline-style token allowlist | P3 | **Fixed in v1.0** — `image(` added to the forbidden tokens |
| `image/svg+xml` parts are served inline; held only by the global CSP + nosniff | P3 | **Follow-up** — exclude from the inline list and inherit the attachment path |
| Login lockout is check-then-act; a concurrent wave reads pre-increment counts | P3 | **Follow-up** |
| Fixed-window limiter permits ~2×(N−1) attempts across a window boundary | P3 | **Follow-up** |
| Vault envelope AAD does not bind row identity, so a DB-*write* attacker could relocate a sealed envelope between sessions of one key | P3 | **Follow-up**; no claim falsified (the modelled thief is read-only) |
| T13 documented one forwarded-header policy but the frame origin honours `X-Forwarded-Proto` ungated | P2 (consistency pass) | **Follow-up** — gate it, or state the host-only constraint as the reason |
| A stalled mail server was neither a named threat nor a claimed mitigation, though the bound now exists | P3 (consistency pass) | **Follow-up** — name the threat and claim the bound |

## How this model is attacked

This document is the input to the v1.0 security work, not its conclusion: a
decision-consistency pass checks it against the ADRs and the code, a separate
adversarial pass attacks each mitigation claimed above, and a self-contained
brief is prepared for the external human review that this environment cannot
perform. Every mitigation claimed here is expected to be attacked at least once,
and anything broken becomes a ticket rather than a footnote.
