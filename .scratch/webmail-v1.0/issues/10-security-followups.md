# 10: Security follow-ups from the v1.0 adversarial pass

**Type:** task
**Blocked by:** —
**Status:** resolved
**Triage:** ready-for-agent

## Context

The independent security review (ticket `03`) ran two passes against the v1.0
tree: a decision-consistency pass (`oracle`) and a separate adversarial pass. **No
P0/P1 was found — the release-blocker class held** (no script execution, no parent
reach, no vault tamper path, no auto-applied invitation, no unauthenticated
mutation route, no lockout-key bypass for the modelled attacker).

Four claims were falsified and fixed in v1.0; the findings below are the ones left
open, recorded rather than quietly dropped. They are ordered by what they protect,
not by severity label.

## Work

Each item below now carries its disposition: **Fixed** with the test that pins it,
or **Deferred** with the reason no code changed. Nothing is left silently open.

- **The frame origin honours `X-Forwarded-Proto` ungated** (`internal/server/message.go`,
  `requestOrigin`). `X-Forwarded-For` is gated behind `server.trusted_proxies`;
  this header is not, so a reader of T13 concludes forwarded headers are uniformly
  gated when they are not. The blast radius is small and the code comments the
  reason — only `http`/`https` are accepted and the host always comes from the
  request, so a spoof cannot point the policy at another host — but the asymmetry
  is undocumented. Either gate it on the same trusted-proxy check, or state the
  host-only constraint as the reason it is safe ungated.
  **Fixed — gated.** `requestOrigin` is now a method (`func (s *Server) requestOrigin`)
  that honours `X-Forwarded-Proto` only when `peerIsTrustedProxy` reports the
  transport peer inside `server.trusted_proxies` — the same rule `clientIP` uses
  for `X-Forwarded-For`; only `http`/`https` are accepted and the host always
  comes from `r.Host`. Callers in `message.go`, `invitation.go` and `actions.go`
  updated. Test: `TestRequestOrigin` (untrusted peer + `X-Forwarded-Proto: https`
  → the request's own scheme; trusted peer → honoured).
- **A stalled mail server is neither a named threat nor a claimed mitigation**
  (threat model, boundary 2). The bound now exists on the pooled commands that
  go through `boundedWait`/`boundedValue` (including the v1.0
  `ListFolders`/`QuotaRoot`/`specialUseFolder` work), so this is drift in the
  code's favour: name the threat and claim the mitigation.
  **Fixed — documented.** Trust boundary 2 in `docs/security/threat-model.md`
  now names the stalled mail server and claims the `boundedWait`/`boundedValue`
  bound for exactly the commands that run through the bounded helpers (LOGIN,
  the NOOP health probe, SELECT, LIST, GETQUOTAROOT, FETCH, SEARCH/SORT, STORE,
  EXPUNGE/UID EXPUNGE, APPEND), citing `internal/imap/pool.go` and the existing
  tests (`TestPoolAcquireBoundsStalledLogin`, `TestConnSelectBounded`,
  `TestConnListFoldersBounded`, `TestConnQuotaRootBounded`,
  `TestReplaceDraftBoundedWhenListStalls`). Code unchanged.
- **The CAPABILITY probes are outside that bound** (boundary 2; surfaced by the
  reviewer re-check of the fix pass). Four `Capability().Wait()` calls are made
  with no `boundedWait`/`boundedValue` around them and no connection read
  deadline anywhere in `internal/imap`: `supportsCondStore` (`pool.go:163`,
  called before SELECT's bound at `pool.go:149`), `SupportsUIDPlus`
  (`delete.go:161`, called at `delete.go:95`), `supportsSort` (`sync.go:421`,
  reached through `ListUIDs` at `sync.go:411`) and the ESEARCH probe inside
  `searchUIDs` (`search.go:222`). A server that answers LOGIN and then stalls on
  CAPABILITY holds its pooled connection, and the render or sync that borrowed
  it, for as long as it likes. The earlier wording — "every pooled command is
  bounded" — was false, so boundary 2 was corrected to name the commands that
  are bounded and to record the gap; this pass closes it.
  **Fixed.** All four probes now go through one bounded helper,
  `Conn.capability`, which runs `Capability().Wait()` under `boundedValue` with
  the pool's command timeout and the caller's ctx, closing the client on timeout
  like every other bound. `supportsCondStore` takes its ctx from `Conn.Select`
  (`FetchListMetadata`, which has no caller context, passes
  `context.Background()` exactly as its own bounded FETCH already did),
  `supportsSort` takes it from `Conn.ListUIDs`, and `SupportsUIDPlus` from
  `Delete`. The two interfaces carry the ctx —
  `DeleteConn.SupportsUIDPlus(ctx)` and `MailboxConn.ListUIDs(ctx)` — with the
  production `*Conn` and every test fake updated. Test:
  `TestConnCapabilityProbesBoundedWhenCapabilityStalls` drives all four probes
  against a fake server that answers LOGIN and then stalls on CAPABILITY and
  asserts each returns an error inside the command timeout, and that the server
  read exactly the probes under test (one each; two for the search path, which
  answers the SORT probe so the ESEARCH probe is the one that stalls); with the
  unbound probe restored the same test hangs until the test binary's timeout,
  which is the regression it pins. Boundary 2 now claims the bound for the four
  probes.
- **A replayed REQUEST without a DTSTAMP can overwrite newer reply state** (T8).
  `staleRevision` treated an equal SEQUENCE as not-stale when either side lacks a
  DTSTAMP — deliberately, since a missing stamp proves nothing — so a sender
  could strip DTSTAMP from a re-delivered REQUEST and, once the user confirmed
  again, overwrite newer reply state. The claim was corrected in the threat model
  and the code change was deferred, the reason being that refusing an unstamped
  equal-SEQUENCE REQUEST would also refuse a legitimate server that omits
  DTSTAMP.
  **Deferred deliberately, then reversed.** The deferral traded a real false
  positive (a working server rejected) for a click-gated, ledger-corrected
  overwrite. **Fixed in the v1.0 follow-up pass.** The trade was decided the
  other way: `staleRevision` now reports stale when the SEQUENCE is equal and the
  incoming revision carries no DTSTAMP while the stored copy has one — with no
  stamp there is no revision evidence that the re-delivery is newer, so the
  stamped stored copy wins. RFC 5546 §3.2.2 requires DTSTAMP, so the sender that
  loses is a malformed one, not a working server. A missing *stored* DTSTAMP
  still proves nothing (not stale) and everything else still goes through
  `calendar.Event.Newer`, so a stamped replay with a later DTSTAMP still applies.
  The CANCEL gate (`removeCancelled`) shares the helper and inherits the rule.
  Tests: `TestStaleRevision` (all three tie-break shapes) and
  `TestInvitationReplayWithoutDTStampIgnored` (an unstamped equal-SEQUENCE
  replay is refused with nothing written; a later-DTSTAMP replay applies; an
  unstamped stored copy still accepts). T8 records the refusal.
- **The service-worker page cache survives a server-side session expiry**
  (`static/sw.js`) with no SW-visible navigation, so a second user of the same
  browser profile can be served the first user's rendered pages offline. Purge on
  a successful login navigation too, or key the page cache by session.
  **Fixed — bounded age.** The worker cannot read the HttpOnly session cookie and
  cannot verify a session offline, so it cannot key the cache by session; it
  bounds the window instead. A page stored in the page cache is stamped with the
  time it was cached (`X-Webmail-Cached-At`), and the offline fallback checks the
  age before serving: a page older than `PAGE_CACHE_MAX_AGE_MS` (12h, aligned to
  the default 12h idle TTL and deliberately independent of server configuration)
  is not served — the stale entry is deleted and the navigation falls through to
  `static/offline.html`, then `plainResponse(503, ...)`. The cache-first shell
  path is untouched; only the page cache is aged. The existing purge signals were
  kept and pinned: the `session-ended` message on the login and logout submits, a
  redirected navigation, and a `/login` response already cover every *online*
  path where the worker reaches the server (an expired session is a 303 to
  `/login`, which `fetch` follows so `response.redirected` fires, or a `/login`
  document), so no further signal was added. Test:
  `TestServiceWorkerBoundsPageCacheAge` pins the constant, the stamp, the age
  check, and the `offline.html` fallback on expiry; the browser smoke harness's
  `OFFLINE-PAGE` check is the behavioural guard (a just-cached page is served
  offline, an expired one is not), and the existing purge assertions in
  `TestServiceWorkerPurgesPageCacheOnSessionEnd` still pass. Threat-model
  boundary 6 and its follow-up row now state the bounded age and the remaining
  residual — the offline window in which the worker has no client contact.
- **`image/svg+xml` parts are served inline** (`internal/server/part.go`), held
  only by the global CSP `script-src 'self'` plus `nosniff`. Exclude it from the
  inline list and let it take the attachment path.
  **Fixed.** `safePartContentType` now demotes `image/svg+xml` (case-insensitive,
  ignoring any `; charset=…` parameter) to `application/octet-stream`, so it
  takes the attachment path; every other `image/*` stays inline. Tests:
  `TestPartHandlerRefusesInlineSVG`, `TestPartHandlerKeepsOtherImagesInline`.
- **Login lockout is check-then-act** (`internal/server/login.go`): a concurrent
  wave reads the pre-increment count, so N simultaneous attempts all reach the
  mail server before the lock engages.
  **Fixed.** `reserveAttempt` reserves the slot atomically before `Authenticate` —
  `IncrementFailure` advances the counter and returns the count in one statement,
  so only the threshold's worth of requests get a count at or below it and every
  later one is refused first. A reservation for an unreachable server is released
  (`releaseAttempt`), so an outage neither counts toward nor triggers a lockout;
  a success clears the client's failures as before. Tests:
  `TestLoginConcurrentBurstRespectsLockoutThreshold` (a 32-request burst lets at
  most the threshold through to a fake authenticator that counts the reaches),
  `TestLoginUnreachableServerDoesNotAccrueFailuresOrLockOut`.
- **The limiter is fixed-window**, so ~2×(N−1) attempts are possible across a
  window boundary in a short burst. A sliding window would close it.
  **Fixed.** The lockout decision sums the current window's reserved count with
  the previous window's count (`FailureReader`), so a burst straddling the
  boundary cannot spend the threshold twice. Tests:
  `TestLoginCountsPreviousWindowAcrossBoundary`. The new store support
  (`ReleaseFailure`, added to the `FailureCounter`/`storage.FailureStore` seam and
  both backends) is covered by `TestReleaseFailureUndoesOneReservation`
  (Postgres and SQLite) and the shared `rate_limit_windows_and_concurrency`
  conformance case, which now exercises release on both drivers.
- **Vault AAD does not bind row identity** (`internal/session/vault.go`): the
  version and key id are authenticated, but not the session or user id, so an
  attacker with database *write* access (not the modelled read-only dump thief)
  could relocate a sealed envelope between two sessions sealed under the same key.
  No claim is falsified; it is a hardening step.
  **Fixed — envelope v2.** `Encrypt(password, binding)` now seals a version-2
  envelope whose GCM additional data is the version/key-id header *followed by*
  the binding, the stable string form of the session's user id
  (`strconv.FormatInt`); the binding is authenticated but not embedded, so the
  caller must supply it from the row. `Decrypt(ciphertext, keyID, binding)`
  opens a version-2 envelope only under the right binding (wrong binding →
  `ErrDecrypt`, never garbage) and still opens a version-1 envelope under the
  header-only rule, so existing rows keep working with no migration. Every call
  site passes the row's user id: `createSession` (`internal/server/login.go`),
  `loadUser` (`internal/server/auth.go`), and rotation
  (`internal/session/rotate.go`), which re-seals a version-1 row as version 2
  using its user id and leaves a version-2 row already under the active key
  untouched, so an interrupted rotation still leaves every row readable. The
  dry run still counts the rows the keyring cannot open. The binding is now
  required rather than merely expected: `Encrypt` and `Decrypt` refuse an empty
  one with `ErrEmptyBinding`, because an empty binding authenticates nothing
  about the row and would make the relocation defence vacuous. Tests:
  `TestVaultRejectsEmptyBinding`,
  `TestVaultDecryptsVersion1EnvelopeLiteral` (a fixed version-1 literal opens),
  `TestVaultEncryptSealsVersion2BoundToBinding`, `TestVaultDecryptRejectsVersion2WrongBinding`,
  `TestVaultDecryptRejectsTamperedVersion2Header`,
  `TestRotateKeyConvertsVersion1RowToVersion2`,
  `TestRotateKeyReencryptsVersion2RowUnderRetiredKey`, and the existing
  `TestRotateKeyLeavesVaultReadableAfterPartialFailure`. ADR-0010 carries the v2
  note.

## Acceptance criteria

- Each item is either fixed with a test, or explicitly accepted with the reason
  recorded — none left silently open.
- Whatever is fixed has its claim updated in `docs/security/threat-model.md`, so
  the document and the code cannot drift apart again.

## Verification

- The adversarial pass's method is recorded in ticket `03`: attacks reasoned from
  source, not executed, because the agent VM has no shell. **Anything fixed here
  must be verified by execution**, not by a second reading.
- Fixed items were verified by execution: `gofmt -l`, `go build ./...`,
  `go vet ./...`, `go test ./...`, and `go test -race ./internal/server
  ./internal/store`.
- The later follow-up pass (the four CAPABILITY probes; the unstamped replay)
  was verified the same way — `gofmt -l` (empty), `go build ./...`,
  `go vet ./...`, `go test ./...` — and both fixes were shown to fail before the
  change: with the unbounded probe restored,
  `TestConnCapabilityProbesBoundedWhenCapabilityStalls` hangs to the test
  binary's timeout; with the old `staleRevision`, `TestStaleRevision` and
  `TestInvitationReplayWithoutDTStampIgnored` fail.
- The service-worker page-cache pass was verified by the same gate: `gofmt -l`
  (empty), `go build ./...`, `go vet ./...`, `go test ./...`. It changed
  `static/sw.js` and the string assertions in `internal/server/pwa_test.go` and
  no Go production code. There is no JS unit runner in the repo, so the age cap
  is pinned by those assertions and, behaviourally, by the browser smoke
  harness's `OFFLINE-PAGE` check.
