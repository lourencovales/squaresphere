# webmail-v0.4.1

Closed by 2026-10-11, first released inside v0.5: one bug fix — the realtime long poll reconciles the watched
folder once when it arms, so mail delivered while no watcher was live no longer leaves a stale page.
Full ticket body is in git history under `.scratch/webmail-v0.4.1/`.

## Decisions

The date is the phase-close convention: v0.4.1 has no `CHANGELOG.md` entry of its own — its fix
is first released inside v0.5 — so its notes are dated that release.

- 2026-10-11 — Reconcile once at arm time rather than poll: `SyncFolder` reports whether the branch is valid so
  a still-filling cold folder does not make the poll re-arm and hot-loop.
- 2026-10-11 — The fix ships without a release of its own; its notes are carried in the v0.5 release.

## Superseded

Nothing.

## Tickets

One line per ticket, taken from its own title, `Status:` and `Type:`. Full ticket bodies, the phase's spec/map/plan and its review notes are in git history under `.scratch/webmail-v0.4.1/`.

### 01-stale-mailbox-after-restart

**Status:** resolved · **Type:** task — Reconciled a warm mailbox when the realtime poll arms.
