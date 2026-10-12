# Webmail v1.0 release notes

**v1.0 is a promise, not a feature count.** It adds no user-facing feature. It
freezes the interfaces, states how they may still change, makes the thing
operable, and writes down what its security rests on.

That reframing is the release. Everything below either serves it or was found
while doing it.

- [What v1.0 promises](#what-v10-promises)
- [What shipped](#what-shipped)
- [Bugs found on the way](#bugs-found-on-the-way)
- [Health and verification](#health-and-verification)
- [Known limitations](#known-limitations)
- [Upgrade notes](#upgrade-notes)
- [For the security reviewer](#for-the-security-reviewer)

## What v1.0 promises

1. **The interfaces are frozen.** Config keys, HTTP routes and the storage schema
   stop moving, with a written deprecation policy for what happens next. See
   [`docs/compatibility.md`](compatibility.md).
2. **An operator can run and upgrade it.** Health and readiness endpoints to
   probe, and a tested upgrade path with a stated downgrade story.
3. **Its security properties are known.** A threat model, an adversarial pass
   against every mitigation, and a brief ready for independent human review.

`docs/compatibility.md` is the contract. Everything else in `docs/` describes how
the software works; that file describes what you may rely on.

## What shipped

### The compatibility contract

`docs/compatibility.md` is new, and is the document the other v1.0 work is
measured against: the frozen configuration sections, HTTP routes and storage
schema; a deprecation policy (announce, keep working for at least one release,
remove only in a major); the support envelope (**Dovecot 2.3/2.4, Postfix 3.x,
Postgres 14+, evergreen browsers, and the bundled SQLite driver with its
single-writer limit stated**); **v0.9 as the only supported upgrade source**; and
an explicit list of what is deliberately not addressed.

Notably, **the plugin hook API is excluded from the frozen set.** It is an
internal seam, and [`docs/plugins.md`](plugins.md) is now labelled a design
document rather than a contract, so nobody builds against an interface that was
never promised.

### The threat model, and an adversarial pass

`docs/security/threat-model.md` names the assets, six trust boundaries, nine
adversaries, fourteen threats with the implementation and the test covering each,
and an accepted-risks table that says *what recorded* each risk. Four claims in it
were falsified by the adversarial pass and are corrected here rather than left to
flatter the code — see [Bugs found on the way](#bugs-found-on-the-way).

### Health and readiness

```text
GET /healthz   liveness:  200 whenever the process is serving; consults nothing
GET /readyz    readiness: 200 when the storage backend answers within 2s, else 503
```

Both are unauthenticated — a probe cannot sign in — and both answer a constant
body, so a driver error (which can carry a DSN or a host) goes to the log with its
request id and never to the response. Liveness deliberately does not touch the
database: a liveness probe that depends on a backing service turns that service's
outage into a restart loop. `docs/deployment.md` says what to wire each to, and
why not to restart on `/readyz`.

### A tested upgrade path, and a downgrade story

**v1.0 changes no schema.** The migration set is identical to v0.9, so the upgrade
is a binary replacement and the downgrade is a binary swap: a v0.9 binary reads a
v1.0 database as-is. `docs/deployment.md` §8 states this, names v0.9 as the only
supported source, and adds a tripwire test — `TestMigrationSetIsTheV1GoldenSet` —
that fails the moment a migration is added, because that would end the plain
binary-swap downgrade and the story would have to be rewritten first.

### Rotation gets a dry run

`webmail-rotate-key -dry-run` reports how many rows are sealed under each key id,
how many a rotation would rewrite, and — the point of it — how many rows the
configured keyring **cannot open**, exiting non-zero when any row is unreadable,
because a real rotation stops at the first one. Rotation itself shipped in v0.2;
the guarantees it has always claimed are now pinned by named tests and recorded in
ADR-0010. It is still an **offline** operation: stop the server first.

### The unverified paths are declared, not implied

Live `QUOTA` and live ManageSieve have never run against a server that provides
them. The code stays — the Dovecot quota plugin and Pigeonhole are standard, so a
deployment that has them can use them — but they are now **`unsupported`** in the
plan of record rather than "deferred", which implied delivery was planned. What is
tested is the degradation, because that is what a deployment without them meets: a
server without `QUOTA` shows an unavailable footer rather than failing the folder
load, and a refused ManageSieve port reports the rules page as unavailable rather
than appearing to have no scripts.

### The quality gate is enforced

`./scripts/ci.sh` now fails when module statement coverage drops below **80%**, and
when a package that ships Go code has no tests at all. Both were demonstrated
failing, because a gate that cannot fail is not a gate.

## Bugs found on the way

None of these were on the work list. All five were found by *running* something
the plan described rather than by reading it.

| Bug | How it surfaced | Impact |
| --- | --- | --- |
| **The Postgres upgrade segfaulted.** `openPostgres` never set the migration runner, so `webmail-migrate` panicked with a nil dereference. | Running the documented upgrade path against the dev database. | Every operator upgrading a Postgres deployment with the documented tool. Had existed since v0.2. |
| **The folder pane could hang forever.** `ListFolders` and `QuotaRoot` bypassed the pool's command timeout, so a server that accepted the connection and stalled held the page open with no error to time out on. | A review pointed out that the sentence claiming these were bounded was false. | Hung mailbox renders; the same in the draft-save and send paths. |
| **A data race the race detector had never seen.** `boundedWait` returns while its goroutine is still running, so a closure writing a captured variable the caller then reads races it. Four call sites had the shape. | Writing the test that forced a timeout. | Latent; reachable exactly when a server stalls. |
| **Click-to-load did nothing.** The frame CSP was built without the remote-content policy, so a remote image stayed blocked even after the user allowed it. | The adversarial security pass. | A user-facing feature was inert. Failed closed, so no security loss. |
| **Coverage was flaky.** Five statements varied between identical runs, because the render cache's replace-in-place path was only reached when a concurrency test happened to interleave that way. | The gate's numbers moving between runs. | Undermined the floor the same release introduced. |

## Health and verification

At the tag: `gofmt` clean, `CGO_ENABLED=0 go build ./...`, `go vet ./...`,
`go test ./...` and `./scripts/ci.sh` green; module coverage **80.6%** with the
floor enforced; the storage conformance suite passing on both Postgres and SQLite;
the browser smoke harness green. The release binary is verified CGO-free (`ldd`)
and reports `v1.0`.

## Known limitations

- **The independent security review is not finished.** An adversarial agent pass
  ran and found no P0/P1, but it could not execute anything, and the external
  human review is still outstanding — ticket `03` is open and `ready-for-human`,
  with a self-contained brief in
  [`docs/security/security-review-brief.md`](security/security-review-brief.md).
  Its open findings are ticketed in `.scratch/webmail-v1.0/issues/10-security-followups.md`.
- **Localization and WCAG conformance are not addressed.** The UI is English-only
  and accessibility beyond semantic markup and keyboard shortcuts is not claimed.
  This is a decision, recorded in the compatibility policy, not an oversight.
- **Prometheus and structured metrics do not ship.** Observability is the health
  endpoints plus `slog`.
- **Live `QUOTA`/ManageSieve are unsupported**, as above.
- **The scale envelope is unstated** — no user count, mailbox size or concurrency
  figure is promised.
- Unchanged from earlier releases: unsigned invitations (no S/MIME), calendar
  sharing/ACLs, plugin loading, and offline queued actions (which may not be added
  without superseding ADR-0014).

## Upgrade notes

### Migrations

**None.** v1.0 adds no migration; the set is identical to v0.9. Running
`webmail-migrate` against an up-to-date database is a no-op that succeeds and
writes nothing. **v0.9 is the only supported upgrade source** — anything older
upgrades through v0.9 first.

### Configuration

**No new keys, and no key removed.** The frozen set is listed in
`docs/compatibility.md`. Three keys that existed in the code but were missing from
`config.example.toml` were added so the example is exhaustive again:
`server.trusted_proxies`, `session.idle_ttl` and `session.max_per_user`.
`server.trusted_proxies` matters beyond config hygiene: it decides whose
`X-Forwarded-For` is believed for login rate limiting, and only a proxy you control
belongs there.

### Rollback

Put the v0.9 binaries back and restart. Because the schema did not change, there is
no schema rollback to perform. See `docs/deployment.md` §8 for the details and the
one caveat about rotated vault keys.

## For the security reviewer

If you are the human reviewer: start with
[`docs/security/security-review-brief.md`](security/security-review-brief.md). It
is written for you, not for the maintainer — it names the artefacts to read in
order, states what the two agent passes already found (including the four claims
they falsified, as reasons to distrust the remaining prose), lists the accepted
risks so you can disagree with the acceptance rather than discover it, and defines
what counts as a finding and who decides.
