# webmail-v0.2

Closed 2026-10-10: the v0.1 debt ledger was paid — batched sync with progressive first paint, per-user+mailbox
IDLE, session-key rotation and hermetic protocol fakes — and three features shipped: an address book,
identities/aliases and config-gated ManageSieve editing. It also moved CI onto Gitea, mirroring hivedav.
Full ticket bodies are in git history under `.scratch/webmail-v0.2/`.

## Decisions

Dates are the phase's recorded dates; where a decision carries none of its own, the date is
the phase close recorded in `CHANGELOG.md`.

- 2026-10-10 — CI runs on the Gitea host runner in Host mode with no Docker `services:`, so the hosted workflow
  runs gofmt/build/vet/race only and hermetic protocol coverage comes from in-process fakes, with the real-stack
  integration suite kept as the pre-release gate.
- 2026-10-10 — The wayfinder one-ticket-per-session default is lifted: design tickets are grilled in one batch,
  then implementation fans out as isolated worktree lanes with sequential merges and a fresh reviewer per lane.
- 2026-10-10 — Lane workers run `go test -short ./...` and the integration suite runs once, serially, after
  merges, because worktree isolation does not isolate the shared test accounts.
- 2026-10-10 — Cold sync writes one transaction per fetched page (`UpsertBatch`), paints the newest page first
  and fills the rest on a request-independent context (`context.WithoutCancel`), gated at time-to-first-page
  p95 < 500 ms.
- 2026-10-10 — The watcher manager is keyed per user+mailbox with INBOX pinned, a cap of 2 and LRU eviction,
  replacing the per-user key v0.1 deferred.
- 2026-10-10 — CardDAV is the source of truth for contacts with no local contacts store; identities are per-user
  send-as records in Postgres with no second credential; ManageSieve ships one view holding both a rules builder
  and a raw editor.
- 2026-10-10 — Session-key rotation is an offline `webmail-rotate-key` that re-encrypts the vault under a new key
  id, with retired keys kept decrypt-only (ADR-0010).
- 2026-10-10 — Live QUOTA and live ManageSieve verification are deferred: the operator does not enable the
  Dovecot quota plugin and the reference server has no Pigeonhole on 4190.
- 2026-10-10 — Dovecot master-user and OAuth2 credential models are deferred; the session password vault
  (ADR-0003) stays for this release.

## Superseded

The v0.1 debt ledger the release opened with — cold-sync cost, per-user IDLE churn, the delete/star shortcuts
missing their handlers, and unrotatable session keys — plus the per-user watcher keying v0.1 recorded as a
deferral. ADRs 0010 and 0011 are new here.

## Tickets

One line per ticket, taken from its own title, `Status:` and `Type:`. Full ticket bodies, the phase's spec/map/plan and its review notes are in git history under `.scratch/webmail-v0.2/`.

### 01-gitea-runner-service-capability

**Status:** resolved · **Type:** research — Answered: gitea runner service-container capability and hivedav action pinning.

### 02-host-gitea-mirror-hivedav-ci

**Status:** resolved · **Type:** task — Shipped: host webmail on Gitea and mirror hivedav CI.

### 03-changelog-tag-release

**Status:** resolved · **Type:** task — Shipped: CHANGELOG and tag-triggered release.

### 04-qresync-upstream-status

**Status:** resolved · **Type:** research — Answered: go-imap/v2 QRESYNC upstream status.

### 05-sync-batch-progressive-design

**Status:** resolved · **Type:** grilling — Decided: batched sync and progressive first paint (design).

### 06-sync-batch-progressive-impl

**Status:** resolved · **Type:** task — Implemented batched sync and progressive first paint.

### 07-idle-per-mailbox-design

**Status:** resolved · **Type:** grilling — Decided: per-user+mailbox IDLE policy (design).

### 08-idle-per-mailbox-impl

**Status:** resolved · **Type:** task — Implemented per-mailbox IDLE.

### 09-dev-quota-server

**Status:** resolved · **Type:** task — Shipped: QUOTA-capable dev dovecot.

### 10-quota-live-verify

**Status:** resolved · **Type:** task — Shipped: live QUOTA verification test.

### 11-key-rotation-design

**Status:** resolved · **Type:** grilling — Decided: session key rotation (design).

### 12-key-rotation-impl

**Status:** resolved · **Type:** task — Implemented session key rotation.

### 13-delete-star-shortcuts

**Status:** resolved · **Type:** task — Shipped: on-screen delete + star actions (expunge-with-confirm) and their shortcuts.

### 14-addressbook-research

**Status:** resolved · **Type:** research — Answered: address book protocol and client options.

### 15-addressbook-design

**Status:** resolved · **Type:** grilling — Decided: address book design.

### 16-addressbook-impl

**Status:** resolved · **Type:** task — Implemented address book.

### 17-identities-design

**Status:** resolved · **Type:** grilling — Decided: identities and aliases (send-as) design.

### 18-identities-impl

**Status:** resolved · **Type:** task — Implemented identities and aliases.

### 19-managesieve-research

**Status:** resolved · **Type:** research — Answered: manageSieve client library and server support.

### 20-managesieve-prototype

**Status:** resolved · **Type:** prototype — Prototyped: manageSieve filter editor prototype.

### 21-managesieve-impl

**Status:** resolved · **Type:** task — Implemented ManageSieve filter editing.

### 22-v0.2-closeout

**Status:** resolved · **Type:** task — Shipped: v0.2 closeout — docs, blueprint, tag.

### 23-in-process-protocol-fakes

**Status:** resolved · **Type:** research — Answered: in-process protocol fakes for hermetic CI.

### 24-in-process-fake-tier

**Status:** resolved · **Type:** task — Shipped: in-process fake tier for hermetic CI.

### 25-carddav-well-known-discovery

**Status:** resolved · **Type:** task — Shipped: cardDAV discovery via RFC 6764 .well-known, Radicale-compatible.
