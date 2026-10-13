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
  bounded" — was false, so boundary 2 now names the commands that are bounded
  and states this gap instead.
  **Deferred.** The fix is to wrap the four probes or to give the connection a
  read deadline; both change the shape of the two interfaces those probes serve
  (`SupportsUIDPlus`, `delete.go:65`; `ListUIDs`, `sync.go:101`), so it is a
  separate change with its own review rather than a rider on the wording fix. No
  `internal/imap` code changed in this pass; boundary 2 and the *Follow-ups*
  table record it.
- **A replayed REQUEST without a DTSTAMP can overwrite newer reply state** (T8).
  `staleRevision` treats an equal SEQUENCE as not-stale when either side lacks a
  DTSTAMP, deliberately, since a missing stamp proves nothing. The claim is
  corrected in the threat model; the code change — reject an equal-SEQUENCE
  REQUEST whose incoming DTSTAMP is missing — is not made, because a legitimate
  server that omits DTSTAMP would then be refused. Worth deciding deliberately.
  **Deferred deliberately.** Rejecting an equal-SEQUENCE REQUEST with no incoming
  DTSTAMP would refuse a legitimate server that omits the stamp from an otherwise
  current REQUEST. A missing stamp proves nothing either way, so refusing on it
  trades a real false positive (a working server rejected) for a click-gated,
  ledger-corrected overwrite. T8 records the decision. No code change.
- **The service-worker page cache survives a server-side session expiry**
  (`static/sw.js`) with no SW-visible navigation, so a second user of the same
  browser profile can be served the first user's rendered pages offline. Purge on
  a successful login navigation too, or key the page cache by session.
  **Deferred.** Closing it needs a client-visible session identity to key the
  page cache, which the service worker does not have today; a purge alone is
  racy against the offline fallback. Threat-model boundary 6 records it. No code
  change.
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
  **Deferred.** Binding row identity needs an envelope-version bump and a
  migration to keep existing rows readable; the modelled adversary is read-only,
  so no claim is falsified. Recorded in the threat model. No code change.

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
