# 03: Independent security review

**Type:** task
**Blocked by:** 02
**Status:** ready-for-human
**Why not resolved:** part 3 requires a human; an agent VM cannot perform it.

## Context

Ticket `02` writes the threat model. This ticket is the check on it, and it has
**three parts** (decision D6, settled during scoping), because the release blocker
was named as credential/mail-data compromise and an external reviewer is not
available inside this environment:

1. an **`oracle` consistency pass** — proving the threat model, the ADRs and the
   code tell one story, and surfacing drift;
2. an **adversarial pass** — a separate agent whose brief is explicitly *break
   these mitigations*;
3. the **external human review**, which cannot happen here and must not be
   silently skipped or falsely claimed.

`oracle` is a **read-only** agent (no write tools; `read`, `bash` for inspection),
described by its own definition as a "high-context decision-consistency oracle"
oriented to drift and contradictions. That is why it is pair *1*, not the whole
review: it will catch a threat model that disagrees with the code far better than
it will find a sanitizer bypass. Part 2 exists to cover that gap, and part 3 is the
only one that truly discharges a security blocker.

## Work

**Part 1 — `oracle` consistency pass.** Give `oracle` the threat model, the ADRs it
cites and the frozen-interface document from ticket `01`, and ask it to find
contradictions, drift and hidden assumptions. Its findings are tickets or explicit
acceptances, not prose.

**Part 2 — adversarial pass.** A separate agent, briefed to attack rather than
audit:
- the **sanitizer** (`internal/sanitize`, bluemonday policy) with hostile HTML;
- the **render boundary** — `sandbox=""` iframe, CSP, remote-content blocking;
- the **session/vault** path (`internal/session/vault.go`) — CSRF, session
  fixation, vault confidentiality;
- the **iMIP path** — a hostile `text/calendar` part;
- the **auth path** — `internal/auth`, rate limiting (`internal/store/ratelimit.go`).
Every claimed mitigation in the threat model should be attacked at least once, and
each result recorded as broken or not-broken with the evidence.

**Part 3 — external human review.** Prepare a self-contained brief so a human can
start immediately: the threat model, the frozen interfaces, the sanitization policy
and CSP, the vault/keyring code (now including rotation, ticket `08`), the iMIP
path, and the known accepted risks — so the reviewer is not told the system is
clean. State the scope and non-goals (code and configuration as shipped, not the
operator's TLS/Dovecot/Postfix deployment). Define the exit condition: what a
finding is, where it is recorded, and who decides whether it blocks the release.
Mark this ticket `ready-for-human` (see `docs/agents/triage-labels.md`) and record
in the resolution that the agent VM **cannot** perform it.

## Acceptance criteria

- `oracle` has run and its findings are ticketed or explicitly accepted.
- The adversarial pass has attacked every mitigation the threat model claims, and
  each result is recorded with evidence; anything broken becomes a ticket.
- The human-review brief exists, is self-contained, and names scope, non-goals and
  the exit condition.
- The ticket carries `ready-for-human` and says plainly that an agent cannot
  execute part 3; the release ticket lists it as a precondition.

## Verification

- Parts 1 and 2 produce verdicts quoted in the resolution; a finding is not
  closed without a test.
- The brief is checked against the threat model for completeness (every asset and
  boundary appears).
- Until a human confirms the brief is actionable, this ticket stays open.

## Resolution

**Parts 1 and 2 are done; part 3 needs a human, so this ticket stays open and is
marked `ready-for-human`.**

### Part 1 — decision-consistency pass (oracle): no contradictions

All 32 test names the threat model cites exist at the cited locations; the cited
symbols (the constant-time CSRF compare, the rate-limit key folding the username,
the app-global CSP string, `MessageScopeCSP`, the vault AAD) match the source; the
ADR chain is consistent; and the v1.0 code changes invalidated **no** claim. It
found one P2 and three P3s:

- **P2:** one forwarded-header policy is documented, two exist —
  `X-Forwarded-For` is gated behind `server.trusted_proxies`, but the frame origin
  honours `X-Forwarded-Proto` ungated. Blast radius is small and commented, but
  the asymmetry was undocumented.
- **P3:** a stalled mail server is neither a named threat nor a claimed
  mitigation, though the bound now exists (drift in the code's favour); the
  follow-ups table's "Ticketed" rows had shipped; and the service-worker purge
  depends on client-side cooperation, unstated.

### Part 2 — adversarial pass: no P0/P1, four claims falsified

A separate agent, briefed to attack rather than audit, attacked all fourteen
mitigations across five areas. **The release-blocker class held:** no script
execution in a rendered message, no reach from the frame to the parent, no vault
tamper or key-id downgrade, no auto-applied invitation, no unauthenticated
mutation route, no lockout-key bypass for the modelled attacker.

It falsified four claims, and one of them was a **dead feature**:

| Claim | Result |
| --- | --- |
| T2: click-to-load loads remote images | **Broken** — the frame CSP ignored the policy, so a remote image was blocked even after the user allowed it. Fails closed, so no security loss; the feature did nothing. |
| T13: an attacker behind a trusted proxy cannot bypass the limiter by rotating the header | **False** — rotation yields a fresh `(ip, username)` counter. The username folding defends lockout-detonation, not this. |
| T8: a replayed REQUEST cannot overwrite newer reply state | **False without a DTSTAMP** — `staleRevision` treats equal SEQUENCE + missing stamp as not-stale, deliberately. |
| Boundary 6: the page cache is purged when the session ends | **True only for SW-visible endings** — a server-side TTL expiry with no navigation leaves the previous user's pages cached. |

Plus four P3s (the `image(` style token, `image/svg+xml` served inline, the
check-then-act lockout, the fixed-window boundary, and the vault AAD not binding
row identity).

### What was fixed in v1.0

- **Click-to-load now works.** `MessageScopeCSP` takes the remote policy and
  widens `img-src` to `http:`/`https:` only when the user has allowed it — never a
  wildcard, so the frame still cannot reach `file:`, `blob:` or a `data:`
  document. Pinned by `TestMessageScopeCSPWidensOnlyWhenRemoteIsAllowed`.
- **`image(` added to the forbidden style tokens.** A scheme-less argument
  (`image(//host/a.png)`) carried no `http:`/`https:` token for the scheme check to
  catch.
- **Three false claims corrected in the threat model** (T2, T8, T13) and the
  service-worker boundary's client-cooperation assumption stated, rather than left
  for a reader to infer.
- The remaining findings are in ticket `10`, with dispositions.

### Part 3 — the human brief

[`docs/security/security-review-brief.md`](../../../docs/security/security-review-brief.md)
is self-contained: scope and non-goals, the eight artefacts to read in order, what
both agent passes did (including the four falsified claims, as reasons to distrust
the remaining prose), the accepted risks stated so they can be disagreed with, the
exit condition (what a finding is, where it is recorded, who decides), and the
commands to reproduce locally.

**An agent VM cannot perform this part.** The environment has no shell for the
review agents, so every verdict above is reasoned from source and nothing was
executed; the brief says so plainly at the top, and names the two probes worth
running first. A finding is closed only by a human, and the ticket stays open
until one confirms the review.

## Comments

### v1.0 executing security re-audit (2026-10-13)

The two agent passes above were read-only — "nothing was executed". This pass
closes that gap. The parent session has a shell, so it executed the probes and
tests and fed the raw evidence to three fresh-context `reviewer` agents (one
model, three disjoint lanes). The reviewer is read-only and judged; it did not
execute anything.

- Target: commit `d26f4679587a0b013fe605ddae58d3a888067678` (`v1.0-2-gd26f467`).
- Evidence: [`security-audit-v2/EVIDENCE.md`](../security-audit-v2/EVIDENCE.md)
  (commands, raw outputs, and the probes that were *not* run).
- Executed: `go build ./...`, `go vet ./...`, `go test ./...` (30 packages ok,
  0 FAIL); all 47 sanitizer hostile probes; a direct `image(`/`url(`/`image-set(`
  probe; a seeded browser smoke (exit 0 — CSP, CSRF-failure, login-failure,
  service worker, offline page, iMIP, search, realtime and keyboard PASS).
- Lanes: (A) sanitizer / render boundary / T7 / T9; (B) session / vault / auth /
  T13; (C) iMIP / T10 / T11 / T14 / health.
- Verdicts: **A `OK with notes`, B `OK with notes`, C `OK with notes`. No P0/P1.**
  The release-blocker class held again, this time under execution-backed review.

Findings — all P2, all report-only by the reviewers' merge verdicts:

- **F1 (P2) prose drift, T1.** `docs/security/threat-model.md` says an empty
  origin "allows `data:` images only and is never widened"; `MessageScopeCSP`
  (`internal/sanitize/render.go`) widens `img-src` to `http: https:` under
  `RemoteAllow` even when `origin == ""` — and the function's own doc comment
  repeats the drift. Not reachable (`requestOrigin` always returns
  `scheme://host`), so the boundary holds; the sentence does not.
- **F2 (P2) hygiene.** `internal/server/message.go:105-108,435`: `HTMLBody
template.HTML` is not rendered by any template — `SRCDoc` is the render path
  and `HTMLBody` is the sanitized payload the cache tests assert on. No exposure
  today; a future template rendering it would put mail HTML in the outer document.
- **F3 (P2) prose drift, T12.** The claim says panics render "with the request
  id"; the id is in the `X-Request-Id` header and the log, not the response body.
- **F4 (P2) prose drift, T5.** "The key comes from the environment" — it may also
  be `session.encryption_key` in TOML. The load-bearing property (never the
  database) holds.
- **F5 (P2) login CSRF.** The anonymous login form's double-submit cookie
  (`internal/server/login.go:494-514`) can be fixated by an attacker controlling
  a sibling subdomain of the same registrable domain. Not claimed as defended,
  and absent from the accepted-risks table — a gap by the model's own rule.
- **F6 (P2) path shaping.** iMIP `storeAttendeeResponse` builds a DAV path from
  the sender-controlled `inv.master.UID` via `url.PathEscape`
  (`internal/server/invitation.go:304`); `../../victim` becomes
  `..%2F..%2Fvictim.ics`, which a DAV server that decodes `%2F` could read as
  traversal. Impact is bounded by the DAV server's authorization (out of scope),
  but the webmail should not emit a separator-bearing UID. (`calendar.go:1082`
  uses a generated UID and is not affected.)
- **F7 (P2) prose drift, T10.** The claim names only the FTS5 match as dynamic
  SQL; `internal/storage/migratestore` also assembles SQL from table/column-name
  constants. Values are bound and identifiers are constants, so the property
  holds; the wording is too narrow.
- **F8 (P3) note.** The username-folded rate-limit key adds little against a
  target whose webmail username is a known e-mail address. No drift; recorded so
  the mitigation is not over-read.

Not attacked — named probes, no claim rests on them:

- **T2 click-to-load end-to-end in a browser** — no smoke check exists and
  `SANDBOX-IFRAME` SKIPped (no HTML message on the seeded page). Probe: seed an
  HTML message with a local-origin remote image, assert no fetch while blocked
  and a fetch inside the frame after the click-to-load POST.
- **T7 per-part bounds** — only the global `http.MaxBytesReader` cap was verified;
  `readBytesBounded`/`maxPartBytes` in `internal/mailparse` need a review plus a
  bomb/nesting/oversize-part test.
- **T6 concurrent lockout wave and fixed-window boundary burst.**
- **T13 `X-Forwarded-For` rotation behind a trusted proxy** (needs a configured
  `server.trusted_proxies` prefix).
- **T8 DTSTAMP-stripped REQUEST replay** (needs a calendar/iMIP harness).

Triage: F1, F3, F4, F7 are documentation corrections; F6 is a contained
input-validation fix; F5 is a cookie-binding fix. Each gets a worker pass with a
test, then a fresh reviewer re-check. Part 3 (human review) remains open and
unchanged.

### Fix pass and re-verification (2026-10-13)

A `worker` pass addressed F1-F7 (F2 comment-only, F8 accepted). The login-CSRF
fix binds the anonymous cookie as `__Host-webmail_csrf`; the iMIP fix adds
`calendarUIDComponent`, which refuses a separator, a leading dot, an empty UID
or a control character before the DAV path is built. Both ship with tests
(`TestLoginCSRFCookieIsHostBound`, `TestLoginIgnoresLegacyCSRFCookie`,
`TestCalendarUIDComponent`, `TestStoreAttendeeResponseRefusesHostileUID`).

The parent independently re-ran `go build ./...`, `go vet ./...` and
`go test ./...`: 30 packages ok, 0 FAIL. A fresh-context `reviewer` then
re-verified the uncommitted diff against F1-F7: **every finding `ADDRESSED`, no
new finding, merge verdict `OK`** — including that the tests fail if the fixes
are reverted and that no unprefixed `webmail_csrf` reference survives.

One caveat, stated rather than hidden: the `__Host-` cookie's browser-level
acceptance over `http://127.0.0.1` was not exercised, because the live dev app
predates the change; the integration login/logout flow passed with the new name.
The fixes are uncommitted on branch `v1.0`. Part 3 (external human review) is
still the only open part of this ticket.

### Hardening round from ticket 10 (2026-10-13)

The remaining fixable items in [`10-security-followups.md`](10-security-followups.md)
were worked in three worker passes, each re-verified by a fresh-context
`reviewer` against the exact delta, and each `OK`/`OK with notes`:

- **Fixed - inline SVG (T9).** `safePartContentType` demotes `image/svg+xml`
  (case-insensitive, parameters and surrounding whitespace ignored) to
  `application/octet-stream`, so it takes the attachment path; other `image/*`
  stay inline. Pinned by `TestPartHandlerRefusesInlineSVG` (including the
  whitespace variant) and `TestPartHandlerKeepsOtherImagesInline`.
- **Fixed - ungated `X-Forwarded-Proto` (T13).** `requestOrigin` is now a
  `*Server` method that honours the header only through the shared
  `peerIsTrustedProxy` rule (`X-Forwarded-For`'s rule); host still from `r.Host`.
  All seven call sites converted; `TestRequestOrigin` pins trusted/untrusted peers.
- **Fixed - login lockout race and window (T6).** The counter is now reserved
  atomically before authentication (`reserveAttempt` using the upsert's returned
  count), the previous window is counted so a boundary burst cannot spend the
  threshold twice, the reservation is released when the mail server is
  unreachable, and cleared on success. `ReleaseFailure` was subsequently made a
  single atomic guarded decrement on both backends. Pinned by
  `TestLoginConcurrentBurstRespectsLockoutThreshold`,
  `TestLoginCountsPreviousWindowAcrossBoundary`,
  `TestLoginUnreachableServerDoesNotAccrueFailuresOrLockOut`, and the shared
  conformance case `rate_limit_release_is_atomic`.
- **Corrected - stalled-mail-server claim (boundary 2).** The paragraph had
  overclaimed that *every* pooled command is bounded. It now claims only the
  commands that run through `boundedWait`/`boundedValue`/`runBounded`, and names
  the four unbounded `Capability().Wait()` probes (`supportsCondStore`,
  `SupportsUIDPlus`, `supportsSort`, `searchUIDs`).
- **Added - T7 per-part bounds test** (`TestParseBombPartIsCappedAndPartErrorsCollected`),
  alongside the existing nesting/truncation tests.

**Deferred here, then all closed in v1.0.2** (a later worker/reviewer pass made
each change; each is described in the threat model and ticket 10):

- The **four unbounded CAPABILITY probes** — now routed through the pool's
  `boundedWait`/`boundedValue` helper with the caller's context threaded through
  (the internal `SupportsUIDPlus`/`ListUIDs` interfaces carry it).
- **Service-worker page cache** surviving a server-side session expiry — now
  carries a cached-at stamp and is not served offline past the 12h idle TTL; the
  residual (no client contact) is bounded, not eliminated.
- **Vault AAD** not binding row identity — new rows are envelope v2 with the
  session's user id authenticated as additional data; v1 rows stay readable and
  rotation re-seals them.
- The **DTSTAMP-stripped replayed REQUEST** — an equal-`SEQUENCE` `REQUEST` with a
  missing incoming `DTSTAMP` is now refused, after a deliberate policy decision
  (RFC 5545 requires `DTSTAMP`).

**Verification.** Every pass ran `gofmt`, `go build ./...`, `go vet ./...` and
`go test ./...` (30 packages, 0 FAIL); the lockout/store changes also ran
`go test -race ./internal/server ./internal/store` and a DSN-enabled
`go test ./internal/storage/...` (including
`TestConformancePostgres/rate_limit_release_is_atomic`). The `__Host-` caveat
above is now closed: the dev app was rebuilt and restarted with the new binary,
and the seeded browser smoke passed end to end — `LOGIN` PASS with the
`__Host-webmail_csrf` cookie over `http://127.0.0.1`, `SANDBOX-IFRAME` PASS
(previously SKIPped), `CSRF-FAILURE` PASS, `SW-REGISTERED` PASS, `OFFLINE-PAGE`
PASS, exit 0. This hardening round shipped in v1.0.2 (tag `v1.0.2`, commit
`95174a6`); part 3 stays open.
