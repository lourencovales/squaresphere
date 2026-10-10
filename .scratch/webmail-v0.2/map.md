# Map: Webmail v0.2

**Label:** wayfinder:map

## Destination

v0.2 closes the v0.1 debt ledger: cold sync becomes fast (batched Upsert + progressive first paint), the IDLE watcher is keyed per user+mailbox, delete/star keyboard shortcuts ship, session-key rotation is implemented, and CI proves the client's protocol paths hermetically through in-process fakes (ticket 23), with the real-stack integration suite retained as the pre-release gate. It adds three named features — **address book**, **identities/aliases**, and **ManageSieve filter editing** (config-gated and fake-verified; live Pigeonhole deferred). It runs its CI on `git.assilvestrar.club`, mirroring hivedav's workflow, and ships as tag `v0.2`. Live QUOTA verification is deferred (see Out of scope).

## Notes

- **CI runner is Host mode, no Docker.** `services:` is unavailable, so the hosted workflow runs gofmt/build/vet/race only; hermetic protocol coverage is ticket 23 (in-process fakes), and the real-stack integration suite is the pre-release gate.
- **Domain:** self-hosted IMAP/SMTP webmail in Go + htmx on postfix + dovecot + postgres. Read `GLOSSARY.md` and the `docs/adr/` touching the area before starting.
- **Skills every session consults:** `use-modern-go` (module targets Go 1.27), `tdd`; plus by ticket type — `research`, `grilling` + `domain-modeling`, or `prototype`.
- **Reference CI:** hivedav at `git.assilvestrar.club/lourenco/hivedav` — `.gitea/workflows/ci.yaml` + `Makefile`. Mirror its `test → build → release-on-tag` shape, folding webmail's own gofmt/build/vet/race/integration steps in.
- **Standing:** every implementation ticket gets an independent `reviewer` pass (different model, fresh context) before it counts done; findings are fixed by a `worker` pass and re-verified (see `AGENTS.md`).
- **This map carries execution** (implementation tickets with `Status:` lines), like v0.1. A `Type: grilling` ticket resolves before the implementation ticket it feeds.
- **Effort override (2026-10-10):** the wayfinder one-ticket-per-session default is lifted here. Design tickets are grilled in one batch; once decided, implementation is fanned out as isolated lanes — one writer per managed worktree, sequential merges, a fresh `reviewer` per lane.
- **Parallel lanes vs the shared dev stack:** worktree isolation stops file collisions but not shared-test-account collisions. Lane workers run `go test -short ./...` (the integration suite skips under `-short`); integration runs once, serially, after merges. Unsetting the dev env vars does NOT skip it — the suite loads `/home/claude/webmail-dev/dev.env` from disk.
- **Secrets never enter the repo.** Dev credentials stay in `/home/claude/webmail-dev/dev.env` (chmod 600).
- **Plan of record:** `docs/blueprint.json`, rendered to `docs/BLUEPRINT.md` by `scripts/render-blueprint.py`.
- **Research output** lands in `docs/research/` (v0.1 convention). Hivedav-style throwaway `research/*` branches are not used: the repo has no remote until ticket 02.

## Decisions so far

- [Gitea runner service capability and hivedav action pinning](issues/01-gitea-runner-service-capability.md): hivedav pins verified (`checkout@v1` + `REPO_SECRET`; `release@05a2a1fb…` + `RELEASE_SECRET`); runner 3.x supports `services:` when a Docker daemon is present — the runner's own mode is still to check in ticket 02.
- [Host webmail on Gitea and mirror hivedav CI](issues/02-host-gitea-mirror-hivedav-ci.md): repo `lourenco/webmail` created; `main`, `v0.1-integration`, and `v0.2` pushed (tag `v0.1`); hosted CI mirrors hivedav's `test → build` shape and runs green on the host runner. Integration-in-CI re-scoped to hermetic in-process fakes (ticket 23); the real-stack suite is the pre-release gate.
- [CHANGELOG and tag-triggered release](issues/03-changelog-tag-release.md): version injection + `-version` flag, `CHANGELOG.md`, and a tag-only filter-free `.gitea/workflows/release.yaml`. Dry run passed end-to-end (release body matched; binary reported the tag) and caught that `GITEA_REF_NAME` does not exist.
- [go-imap/v2 QRESYNC upstream status](issues/04-qresync-upstream-status.md): no upstream client QRESYNC; latest release is `beta.8` (the repo pin); ADR 0007 deferral stands, a fork implements it out-of-tree.
- [Batched sync and progressive first paint (design)](issues/05-sync-batch-progressive-design.md): cold sync writes one transaction per fetched page (additive `UpsertBatch` seam); first paint is newest-page-first with a background fill on a request-independent context; the mailbox index gains a sync-state marker plus a per-user+mailbox single-flight coordinator; the gate becomes time-to-first-page p95 < 500ms with measured full-population throughput.
- [Batched sync and progressive first paint](issues/06-sync-batch-progressive-impl.md): one transaction per fetched page (`UpsertBatch`), newest-page-first with a detached background fill (`context.WithoutCancel`), a `syncing` marker (migration `0005`) and a per-user+mailbox single-flight; reviewed OK, CI `-race` green. Full 10k population ~1.0s vs ~19s per-row.
- [Per-user+mailbox IDLE policy](issues/07-idle-per-mailbox-design.md): live watcher on INBOX + the currently selected folder, cap 2 per user; manager keyed per user+mailbox with LRU eviction.
- [Per-user+mailbox IDLE](issues/08-idle-per-mailbox-impl.md): watcher manager keyed per user+mailbox; INBOX plus the viewed folder, cap 2, LRU eviction that never evicts INBOX; one bus per user; reviewed OK.
- [Session key rotation](issues/11-key-rotation-design.md): offline `webmail-rotate-key` re-encrypts all vault rows under a new key id, with a read-side keyring for retired keys; the vault stays (master-user/OAuth2 deferred).
- [Session key rotation](issues/12-key-rotation-impl.md): read-side keyring (active seals, retired decrypt-only) + an offline `webmail-rotate-key` CLI with idempotent resume; `[[session.retired_keys]]` config; reviewed OK.
- [On-screen delete + star actions and their shortcuts](issues/13-delete-star-shortcuts.md): expunge-with-confirm delete + `\Flagged` star via new routes/handlers (auth+CSRF) and an `imap.Flagger` STORE wrapper; `d`/`s` now trigger real controls; v0.1 release-notes claim corrected. Reviewed OK.
- [Address book protocol and client options](issues/14-addressbook-research.md): `emersion/go-webdav/carddav` is a maintained read+write Go CardDAV client; JMAP Contacts is RFC 9610 / JSContact RFC 9553+9982; recommendation is a local Postgres table for v0.2 with CardDAV as a later sync source.
- [Address book design](issues/15-addressbook-design.md): **CardDAV is the source of truth** — `emersion/go-webdav/carddav` client against `dav.assilvestrar.club/radicale/` (Radicale), reusing the vault password; optional read cache for autocomplete; no local contacts store.
- [Implement address book](issues/16-addressbook-impl.md): CardDAV client (`emersion/go-webdav/carddav`) as the source of truth, session-credential auth, contacts UI + compose autocomplete, CSRF writes; reviewed OK. **Deployment note:** nginx's `/radicale` redirect breaks go-webdav discovery — the endpoint fallback serves `List`; fix the edge or point `carddav.url` at the collection.
- [Identities and aliases](issues/17-identities-design.md): per-user send-as identities (display name + From + optional Reply-To) in Postgres; SMTP uses the session credential; no second mailbox.
- [Implement identities and aliases](issues/18-identities-impl.md): migration `0006`; identity drives `From`/`Reply-To` on draft and send; reply/reply-all select on the received address; SMTP session credential unchanged; reviewed OK.
- [ManageSieve filter editor prototype](issues/20-managesieve-prototype.md): decision — build **both** a rules builder and a raw Sieve editor in one UI, the builder handing off to raw for anything outside the baseline (mock: `prototypes/managesieve-editor.html`).
- [ManageSieve client library and server support](issues/19-managesieve-research.md): `migadu/go-managesieve` (MIT, Go 1.25) is the best-maintained client/server; the reference server's 4190 listener + LMTP delivery are still unverified and gating.
- [Implement ManageSieve filter editing](issues/21-managesieve-impl.md): RFC 5804 client behind an interface, `[managesieve]` config, CSRF-guarded routes, and one view with both a rules builder and a raw editor (builder hands Sieve to the editor); reviewed OK. **Live 4190 is refused** — Pigeonhole provisioning checklist is in the ticket.
- [In-process protocol fakes for hermetic CI](issues/23-in-process-protocol-fakes.md): `imapmemserver` covers IDLE, UIDPLUS expunge, SASL, append/copy/move and fetch/search, but **not** CONDSTORE `CHANGEDSINCE`, QUOTA, or true SPECIAL-USE discovery; SMTP needs a small `emersion/go-smtp` backend. Hermetic CI covers all but those three, which stay in the real-stack pre-release suite (implementation: ticket 24).
- [CardDAV discovery via RFC 6764 .well-known](issues/25-carddav-well-known-discovery.md): `.well-known` probing with method-preserving redirects, Radicale `Depth:1` fallback, and create-if-missing via Extended MKCOL; live-proven against Radicale; reviewed OK.
- [v0.2 closeout — docs, blueprint, tag](issues/22-v0.2-closeout.md): CHANGELOG + release notes + README + GLOSSARY + blueprint + ADRs 0010/0011; whole-release review OK; `CI OK`; **tag `v0.2` pushed and released** (run 599, asset `webmail-linux-amd64`).
- [In-process fake tier for hermetic CI](issues/24-in-process-fake-tier.md): `tests/faketier` runs hermetically (imapmemserver + go-smtp) for auth/pool/IDLE/sync/delete/search/drafts/attachments/sanitize/send; additive to the real-stack suite; reviewed OK.

## Not yet specified

<!-- v0.2 fog graduated: autocomplete ships; the sent path is unchanged and identities carry no credentials; the benchmark gate is redefined in docs/benchmarks.md. -->

- The dev-stack reset story now that migrations may break without an upgrade path (deferred until an upgrade path is actually required).

## Out of scope

- **Dovecot master-user and OAuth2 credential models** — deferred to a later effort (operator decision 2026-10-10); the session password vault (ADR-0003) stays for v0.2.
- **Live QUOTA verification** (tickets 09/10) — the operator does not run the Dovecot quota plugin and defers enabling it; the graceful-unavailable path (unit-tested) stays. Revisit as its own effort.
- **Live ManageSieve verification** — Pigeonhole / port 4190 is not enabled on the reference server. The client and UI ship config-gated and fake-verified only; live Pigeonhole verification is deferred.

## Next effort (v0.3)

- **Calendar / CalDAV** — deferred; not started (0% integrated). v0.2 shipped the CardDAV **address book** only; calendar was explicitly out of scope. When it is picked up: the `caldav` client/server package already ships in the `github.com/emersion/go-webdav v0.7.0` dependency, Radicale already serves `/.well-known/caldav` alongside carddav, and ticket 25's `.well-known` + principal-discovery wrapper generalises to it (shared config/auth via the session vault). Scope sketch: a `internal/calendar` client mirroring `internal/addressbook`, an event/iCalendar model, and the calendar UI (month/week/agenda) — the UI is the bulk of the work. Chart a fresh wayfinder map when the time comes (do not extend this one).

- **Plugin loader** (ADR 0004) — a platform effort; it returns as its own destination, not a debt line.
- **Application-UI internationalisation** — primary user is a single English-speaking self-hoster.
- **Live-browser E2E smoke** — a new capability, not a v0.1 debt line.
- **Prometheus / structured metrics** beyond `slog` + request IDs — an ops nicety.
