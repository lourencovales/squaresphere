# Architecture decisions

Every durable decision this project has taken, in the order it was taken. Each
file records the decision, the options considered and the consequences; this
index is the map, not the record.

## How to read these

| Status | Meaning |
| --- | --- |
| `accepted` | In force. The decision governs the code today. |
| `accepted (vX.Y)` | In force, and taken in that release. |
| `accepted, refined by ADR-N` | In force, with one clause changed by a later ADR; read both. |
| `superseded by ADR-N` | Replaced. Kept because the reasoning that lost is still the reason the replacement exists. |
| `rejected (vX.Y)` | Considered and declined, with the premise that would reverse it recorded. A rejected ADR is not a TODO. |

A decision that is superseded moves to [Superseded decisions](#superseded-decisions);
it does not leave the index. The ADR's own file keeps its original text — the
status here and the status line at the top of the file are the two places a
change of status is recorded.

## Index

| # | Decision | Status |
| --- | --- | --- |
| [0001](0001-mail-library-stack.md) | Build on emersion's go-imap/v2, go-smtp and go-message stack rather than go-imap v1. | accepted |
| [0002](0002-envelope-cache-in-postgres.md) | Cache envelope metadata in Postgres, keyed by `(user, mailbox, UIDVALIDITY, UID)` — never by sequence number or bare UID. | accepted |
| [0003](0003-session-password-vault.md) | Keep the IMAP/SMTP password AES-GCM-encrypted in the server-side session (the Roundcube model), not re-prompted per action. | accepted |
| [0004](0004-plugin-seams-not-plugins.md) | Ship no plugin loading, but build the plugin seams and a hook bus now. | accepted |
| [0005](0005-two-csp-scopes.md) | Keep two distinct CSP scopes: a `'self'` app document and a stricter, sandboxed message iframe. | accepted, refined by [ADR-0009](0009-message-frame-csp-origin.md) |
| [0006](0006-htmx-server-rendered.md) | Server-render with Go `html/template` plus vendored htmx; no SPA framework. | accepted |
| [0007](0007-sync-changedsince-qresync-deferred.md) | Sync incrementally with UID ranges plus CONDSTORE `CHANGEDSINCE`; defer QRESYNC. | accepted |
| [0008](0008-multipart-alternative-plain-preference.md) | In `multipart/alternative`, prefer `text/plain` whenever present, else render the last part — the reverse of RFC 2046, deliberately. | accepted |
| [0009](0009-message-frame-csp-origin.md) | Build the sandboxed frame's `img-src` from the request's concrete origin, because `'self'` matches nothing in an opaque origin. | accepted |
| [0010](0010-session-key-rotation-keyring.md) | Rotate the vault key with an offline re-encrypt CLI over a read-side keyring, so retired keys stay decrypt-only. | accepted |
| [0011](0011-carddav-address-book.md) | Make the address book a CardDAV client, not a local contacts table. | accepted |
| [0012](0012-htmx-4-runtime.md) | Upgrade the vendored htmx runtime from 2.0.4 to 4.0.0 and adopt its explicit-inheritance and swap-all semantics. | accepted (v0.4) |
| [0013](0013-imip-invitations.md) | Carry calendar invitations as `text/calendar` over SMTP/IMAP (iMIP), not CalDAV scheduling. | accepted |
| [0014](0014-offline-service-worker.md) | Provide offline support through a service worker caching rendered pages. | accepted (v0.6) |
| [0015](0015-sqlite-storage-backend.md) | Add SQLite as a second storage backend, selected at startup. | accepted (v0.7) |
| [0016](0016-ui-design-direction.md) | Adopt everforest as the design language and ship dark first. | accepted |
| [0017](0017-v1.5-interaction-model.md) | Make the message list a keyboard-first triage surface, with the server as the source of truth. | accepted (v1.5) |
| [0018](0018-design-language-evolution.md) | Evolve the design language with state glyphs, chips, depth and a mode bar, keeping ADR-0016's everforest palette. | accepted (v1.9) |
| [0019](0019-multi-account.md) | Reject multi-account support: the reference implementation does not have it. | rejected (v1.12) |
| [0020](0020-one-composition.md) | One composition: every surface is a page, and the fragment is an optimisation of it. | accepted (v2.0) |
| [0021](0021-severity-ink-taxonomy.md) | Split the palette's four ink roles into severity text, advisory text, state glyph and focus ring. | accepted (v2.1) |
| [0022](0022-login-lockout-policy.md) | Lock out logins with two counters (keyed 5, coarse 50) in one carried 15-minute window, not configurable. | accepted (v2.1) |
| [0023](0023-beta-dependency-upgrades.md) | Treat a beta dependency bump as a reviewed commit with its own procedure, not a `go mod tidy`. | accepted |
| [0024](0024-server-package-split.md) | Stop the `internal/server` split at step 0: keep `internal/mailbox` as the handler vocabulary, extract neither `internal/mailstore` nor `internal/calendarview`, and export no production type for a test. | accepted |
| [0025](0025-geometry-baseline-tolerances.md) | Pin the geometry baseline's tolerances at 2px, 2 percentage points and 0px, each for a stated failure it prevents. | accepted (v1.10) |
| [0026](0026-envelope-cache-date-index.md) | Carry the envelope list order in one composite date index (`internaldate DESC` nulls-last plus a `uid` tiebreak) and drop the seven columns nothing read, rather than add a sort-date column or a functional index. | accepted (v1.11) |
| [0027](0027-documentation-is-generated-or-pruned.md) | Generate documentation from code or leave it to review — never test prose; three tiers with declared precedence, one record per release. | accepted, refined by [ADR-0028](0028-local-scratch-is-not-a-record.md) |
| [0028](0028-local-scratch-is-not-a-record.md) | Keep `.scratch/` local only: decisions become ADRs and what was done is the code and the git history, so the repository publishes no second account of its work. | accepted (v2.0) |
| [0029](0029-quota-and-managesieve-are-not-in-the-2.0-surface.md) | Remove quota and ManageSieve from the 2.0 surface rather than gate them: neither path had ever run against a server that provides it, and nothing gated them. | accepted (v2.0) |
| [0030](0030-require-condstore-and-uidplus.md) | Require CONDSTORE and UIDPLUS, checked at login, rather than carry fallbacks for servers the envelope never tested; the draft path's unconditional UID EXPUNGE is guaranteed by the gate. | accepted (v2.0) |
| [0031](0031-v2-contract-reset.md) | Replace the v1.0 contract with the v2.0 contract — capability probing with defined degradation, modern submission, SSE realtime, Web Push — and record what is not adopted with revisit criteria. | accepted (v2.0) |

## Superseded decisions

None today. A decision that is superseded gets a row in the table above with the
replacing ADR named, and a line here saying what it replaced and why.

## Keeping this index current

**Adding an ADR means adding its row in the same commit.** The row is the number,
one sentence stating the decision, and the status. Nothing checks this index: the
documentation doctrine ([ADR-0027](0027-documentation-is-generated-or-pruned.md))
tests code, not prose, and the index was the last bookkeeping test standing. An
unindexed ADR is now a review finding. A superseded or rejected decision changes
its status in the same commit that changes its own status line.
| [0032](0032-manual-theme-preference.md) | Make the interface theme a per-account preference rendered server-side as `data-theme` on the document root, with the empty default still following `prefers-color-scheme`; each palette is restated once under its override and a sync test keeps the copies identical. | accepted (v2.0) |
| [0033](0033-startup-auto-migrate.md) | Have the server apply its pending Postgres migrations at startup through the shared runner (advisory-locked, idempotent), with `storage.auto_migrate = false` to keep the DDL step an explicit `webmail-migrate` run; a deployment is one binary again. | accepted (v2.0) |
| [0034](0034-product-name-and-public-release.md) | Rename the product to squaresphere — module path, binaries, `SQUARESPHERE_` env prefix with a one-release `WEBMAIL_` fallback, deployment surfaces, script namespace — and take the repository public on the strength of the 964-commit credential audit. | accepted (v2.0) |
