# webmail-v0.9

Closed 2026-10-12: invitation-ledger correctness and retry UX were repaired, and the plan of record was made
to state that the MVP had shipped.
Full ticket bodies are in git history under `.scratch/webmail-v0.9/`.

## Decisions

Dates are the phase's recorded dates; where a decision carries none of its own, the date is
the phase close recorded in `CHANGELOG.md`.

- 2026-10-12 — Blueprint phases 1–8 gain an explicit `shipped` status: the canonical plan had carried no
  `status` field at all, so it never said the MVP shipped.
- 2026-10-12 — Offline queued actions stay `deferred`: they contradict ADR-0014 point 1 and need a superseding
  ADR before any implementation.
- 2026-10-12 — S/MIME-signed invitations, calendar sharing/ACLs, multi-writer scale-out and guaranteed
  background reminders remain inherent limitations and are not reopened.
- 2026-10-12 — Live QUOTA and ManageSieve verification stay deferred because they are blocked on the reference
  server, not on code.

## Superseded

The invitation retry form that was editable but ignored its own fields, the occurrence-delete path with no retry
affordance, and the unannotated plan of record.

## Tickets

One line per ticket, taken from its own title, `Status:` and `Type:`. Full ticket bodies, the phase's spec/map/plan and its review notes are in git history under `.scratch/webmail-v0.9/`.

### 01-reply-ledger-survives-edit

**Status:** resolved · **Type:** task — Shipped: reply ledger survives a whole-event edit.

### 02-invitation-retry-form

**Status:** resolved · **Type:** task — Shipped: invitation retry is an unambiguous, non-editable action.

### 03-occurrence-delete-and-cancel-identity

**Status:** resolved · **Type:** task — Shipped: occurrence-delete retry affordance and clear-all CANCEL identity.

### 04-hour-grid-cosmetics

**Status:** resolved · **Type:** task — Shipped: hour-grid retry re-render and DST axis cosmetics.

### 05-blueprint-status-annotation

**Status:** resolved · **Type:** task — Shipped: blueprint MVP status annotation.

### 06-docs-sweep-release

**Status:** resolved · **Type:** task — Shipped: docs sweep, release notes, and release.
