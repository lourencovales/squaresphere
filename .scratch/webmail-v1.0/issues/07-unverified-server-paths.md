# 07: Resolve the unverified server paths (`v0.2-5`)

**Type:** task
**Blocked by:** 01
**Status:** resolved

## Context

Two blueprint tasks have sat `deferred` since v0.2:

- `v0.2-5.1` — live `QUOTA` verification;
- `v0.2-5.2` — live ManageSieve (Pigeonhole 4190) verification.

They are deferred **because of the reference server, not the code**: it exposes no
Dovecot quota plugin and refuses Pigeonhole on `4190`. The integration suite skips
the ManageSieve test for that reason, so quota display
(`internal/server/quota.go`) and the rules builder / raw Sieve editor have **never
run against a real server**.

**Decision (D9, settled during scoping).** The code **stays**. Pigeonhole and the
Dovecot quota plugin are standard on the postfix + dovecot stack v1.0 targets, so
deleting the features would remove working capability from deployments that have
them. Instead the paths are declared **untested and unsupported in 1.0**, and the
degradation path is what gets tested.

## Work

- Declare live `QUOTA` and ManageSieve **unsupported in 1.0** — in
  `docs/compatibility.md` (ticket `01`), in the deployment guide, and in the
  release notes. State plainly that the paths are untested against a real server
  and that a deployment which relies on them is on its own.
- Remove `v0.2-5.1`/`v0.2-5.2` from the `deferred` list in `docs/blueprint.json`
  (mark them unsupported), so "deferred" stops implying delivery.
- **Test the failure modes**, because that is what a real user hits:
  - a server without the quota plugin must produce a visible "unavailable"
    rather than an empty panel, a hang, or a request that blocks page load;
  - a server refusing `4190` must report the rules page as unavailable rather
    than appearing to have no scripts;
  - both must be bounded by a timeout.
- Make the skip **legible**: a reader of a CI run must be able to tell "skipped
  because the reference server lacks it" from "skipped because something broke".

## Acceptance criteria

- `v0.2-5.1`/`v0.2-5.2` no longer read as deferred; the docs and the plan of
  record both say *unsupported in 1.0*, with the reason.
- Degradation is tested for both features: no silent failure, no hang, bounded by
  a timeout.
- No `SKIP` remains that a reader could mistake for a broken test.

## Verification

- Red-green tests for the degradation paths, driven against a server that lacks
  the capability.
- Independent `reviewer` pass with a bounded prompt; `oracle` if the wording of
  the "unsupported" claim drifts from what the tests actually prove.

## Resolution

**Resolved — the code stays, the claim changes.**

Dovecot with the quota plugin and Pigeonhole on 4190 are both standard on the
postfix+dovecot stack v1.0 targets, so deleting the features would remove working
capability from deployments that have them. What changes is that they stop being
advertised as pending.

**The plan of record no longer says "deferred"**, which implied delivery was
planned. `v0.2-5.1` (live QUOTA) and `v0.2-5.2` (live ManageSieve) are now status
**`unsupported`**, with descriptions saying the code ships, the live path was
never verified against a server that provides it, and nothing is planned to close
it. They were the last two `deferred` tasks apart from `v0.6-2.1` (the offline
queue, which correctly stays deferred pending a superseding ADR-0014).

`docs/compatibility.md` already said so in the support envelope (ticket 01);
`docs/deployment.md` now tells the operator directly, with what is and is not
tested.

**What is tested is the degradation**, because that is what a deployment without
these capabilities actually hits:

```text
quota:  --- PASS: TestQuotaGracefulUnavailable   (against the real server, which has no QUOTA plugin)
        asserts the unavailable state with no error, so the folder pane degrades
        instead of failing to load

sieve:  --- PASS: TestFiltersPageReportsAnUnreachableServer   (NEW)
        a refused connection renders "could not be reached", not an empty script
        list — which would be indistinguishable from a working server with
        nothing configured

        --- SKIP: TestManageSieveFilterRoundTrip
        "ManageSieve at localhost:4190 is unavailable (the reference server's 4190
         status is unverified): ... connection refused"
```

The handler test closes a real gap: the existing filters tests covered only a nil
store and a server-side compile error, so the connection-refused path — the one
the support envelope is about — had no coverage at all.

**Review, and what it found.** The bounded `reviewer` pass confirmed the claim
is accurate, the ManageSieve degradation test is non-vacuous in both directions,
the QUOTA test asserts the unavailable state rather than merely "no error", the
skip is legible, and nothing was deleted. It then found a **P1 that was a real
bug, not a doc slip**:

> *"docs/deployment.md asserts the QUOTA path is bounded by a timeout; the code
> has no command-level bound there."*

The doc sentence — "Neither path hangs: both are bounded by a timeout" — was
false. `PoolFolderSource` called the raw `Client.QuotaRoot`, which blocks on bare
`.Wait()` calls with no socket deadline and no pool bound, and `ListFolders` did
the same. The folder pane renders both, so **a server that accepted the
connection and then stalled mid-LIST or mid-GETQUOTAROOT would hold the mailbox
page open forever** — and a stall, unlike a refusal, produces no error to time
out on. `boundedWait` already existed and every neighbouring pooled command used
it; these two calls simply bypassed it.

Fixed by giving `Conn` bounded `ListFolders(ctx)` and `QuotaRoot(ctx, mailbox)`
that run under the pool's command timeout *and* the caller's context, and routing
the folder source through them. Three tests added, verified red-green:

```text
with the bound:     --- PASS: TestConnListFoldersBounded, TestConnQuotaRootBounded
                    --- PASS: TestConnListFoldersSucceedsWhenTheServerAnswers
without it:         the suite HANGS for the full 600s go-test timeout
                    (conclusive: the unbounded version never returns)
```

The fake IMAP server gained `setStallList`, `setStallQuota` and `setQuota`, so
the stall is driven at the protocol level rather than simulated.

### And a data race underneath it

Writing those tests exposed a second, deeper defect. Under `-race` the new tests
failed, and the report named **my own new code**:

```text
WARNING: DATA RACE
Write at ... by goroutine 15:   (*Conn).ListFolders.func1()   folders.go:74
Previous read at ... by goroutine 9:  (*Conn).ListFolders()  folders.go:77
```

The cause is the shape of `boundedWait`: on timeout it returns while `fn`'s
goroutine is still running, so a closure that writes a captured variable which
the caller then reads races the abandoned goroutine — reachable precisely when a
server stalls, which is the case the bound exists for. **This was not my bug
alone**: `SearchUIDs`, `fetchBodyStructure`, `fetchOpenSections` and
`fetchPartStream` all had it, and the race detector had never seen it because no
test forced a timeout on a value-returning command.

Fixed with `boundedValue[T]`, which carries the value over a buffered channel so
the timeout path shares nothing with the caller, and by migrating all five
value-returning call sites to it. Verified: three consecutive `-race` runs of
`internal/imap` clean, where before the same configuration failed.

A P2 was also fixed: `v0.2-3.3`'s historical acceptance criterion still pointed at
"live Pigeonhole (4190) verification **deferred**" — the word this ticket set out
to purge, surviving in prose that now resolved to a phase titled "not deferred".
It reads "unsupported in 1.0" like the rest.

**This is the fourth false claim in my own work that a reviewer caught in this
effort**, and the third that turned out to be a real defect rather than wording.
The pattern is consistent: claims written from reading the code are the ones that
fail when someone checks the code.
