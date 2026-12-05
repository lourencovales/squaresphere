# webmail-v0.1

Closed 2026-10-08: the v0.1 MVP shipped — the plan of record's eight phases, from the IMAP core and the
sanitizer seam through realtime, search, quota and the plugin seams — reviewed ticket by ticket and tagged
`v0.1`. Full ticket bodies are in git history under `.scratch/webmail-v0.1/`.

## Decisions

Dates are the phase's recorded dates; where a decision carries none of its own, the phase close date from
`CHANGELOG.md` is used.

- 2026-10-08 — The spec *is* the plan of record (`docs/blueprint.json`), with tickets one file per slice
  under `issues/`, numbered in dependency order.
- 2026-10-08 — Every implemented ticket takes an independent `reviewer` pass on a different model with fresh
  context, findings are fixed by a `worker` pass and re-verified, and exported interfaces are frozen per round
  so merges stay additive.
- 2026-10-08 — Tickets 37 (UX polish), 41 (plugin seams) and 42 (benchmarks) are non-blocking for the tag; the
  rest of 01–40 gate it.
- 2026-10-08 — Cold-cache population of a 10k mailbox is accepted at ~18–20 s (one `Upsert` per message)
  against a ~2.1 ms warm path, recorded in `docs/benchmarks.md` rather than redesigned.
- 2026-10-08 — Where the reference dev server cannot advertise a capability, the graceful-unavailable path is
  what is tested and the live check is deferred (QUOTA).
- 2026-10-08 — The realtime watcher stays keyed per user rather than per user+mailbox, accepting that two tabs
  on different folders churn one IDLE connection.

## Superseded

Nothing — v0.1 is the first phase, and its durable decisions are ADRs 0001–0009.

## Tickets

One line per ticket, taken from its own title, `Status:` and `Type:`. Full ticket bodies, the phase's spec/map/plan and its review notes are in git history under `.scratch/webmail-v0.1/`.

### 01-module-layout-config

**Status:** done — Shipped: module, project layout, and config.

### 02-http-htmx-skeleton

**Status:** done — Shipped: HTTP server, middleware, and htmx baseline.

### 03-dev-environment

**Status:** done — Shipped: dev environment: provided mail server and local Postgres.

### 04-dev-fixtures

**Status:** done — Shipped: dev fixtures: seed corpus into provided accounts.

### 05-schema-migrations

**Status:** done — Shipped: postgres schema, migrations, and migration runner.

### 06-user-session-store

**Status:** done — Store scaffolding plus the user and session repositories.

### 07-imap-client-wrapper

**Status:** done — Shipped: IMAP client wrapper on go-imap/v2.

### 08-session-password-vault

**Status:** done — Shipped: session password vault (AES-GCM, key id).

### 09-login-logout-flow

**Status:** done — Shipped: login/logout flow, auth guard, CSRF.

### 10-connection-pool

**Status:** done — Shipped: bounded per-user connection pool with reconnect.

### 11-folder-model-list

**Status:** done — Shipped: folder model and LIST discovery.

### 12-folder-tree-ui

**Status:** done — Shipped: folder tree UI.

### 13-cache-repositories

**Status:** done — Shipped: mailbox index and envelope cache repositories.

### 14-initial-sync

**Status:** done — Shipped: initial sync and paginated envelope fetch.

### 15-message-list-ui

**Status:** done — Shipped: message list UI with pagination.

### 16-incremental-sync

**Status:** done — Shipped: incremental sync: CHANGEDSINCE and flags.

### 17-deletes-expunge

**Status:** done — Shipped: deletes: UID EXPUNGE.

### 18-open-fetch-parse

**Status:** done — Shipped: message open fetch and streaming parse.

### 19-message-view-ui

**Status:** done — Shipped: message view UI (text).

### 20-mime-charset-headers

**Status:** done — Shipped: MIME robustness: charset, RFC 2047, content-type defaults.

### 21-mime-multipart-transfer

**Status:** done — Shipped: MIME robustness: multipart, transfer encodings, header safety.

### 22-mime-corpus-fuzz

**Status:** done — Shipped: MIME corpus and fuzz suite.

### 23-attachments

**Status:** done — Shipped: attachments: model, streaming download, cid mapping, UI.

### 24-bluemonday-css-policy

**Status:** done — Shipped: HTML sanitization: bluemonday + CSS policy.

### 25-remote-content

**Status:** done — Shipped: remote content blocking and cid resolution.

### 26-sandboxed-render-csp

**Status:** done — Shipped: sandboxed render, two-scope CSP, link interception.

### 27-sanitizer-probes-cache

**Status:** done — Shipped: sanitizer probe suite and render cache.

### 28-message-writer

**Status:** done — Shipped: message writer: MIME construction and injection guards.

### 29-compose-ui-draft

**Status:** done — Shipped: compose UI and draft save.

### 30-reply-forward

**Status:** done — Shipped: reply/forward: quoting and threading.

### 31-smtp-send

**Status:** done — Shipped: SMTP send path.

### 32-sent-copy-ux

**Status:** done — Shipped: sent copy and send failure UX.

### 33-idle-watcher-bus

**Status:** done — Shipped: IDLE watcher and update bus.

### 34-realtime-ui

**Status:** done — Shipped: realtime UI updates.

### 35-search

**Status:** done — Shipped: search over cached envelopes with IMAP fallback.

### 36-quota-display

**Status:** done — Shipped: quota display.

### 37-ux-polish

**Status:** done — Shipped: UX polish: keyboard, settings, themes, a11y.

### 38-security-hardening

**Status:** done — Shipped: security hardening pass.

### 39-integration-suite

**Status:** done — Shipped: integration test suite completion.

### 40-unit-coverage-ci

**Status:** done — Shipped: unit coverage and full CI.

### 41-plugin-seams

**Status:** done — Shipped: plugin seams: hook bus, retrofit, docs.

### 42-benchmarks

**Status:** done — Shipped: benchmarks and tuning docs.

### 43-deploy-tag

**Status:** done — Shipped: deployment docs, final review, v0.1 tag.

### 44-pool-registry

**Status:** done — Shipped: per-user IMAP pool registry (connection owner).

### 45-persisted-render-cache

**Status:** done — Shipped: persisted render cache and benchmarks (blueprint 5.5 follow-up).
