# webmail v0.9 — invitation-ledger correctness, retry UX, plan-of-record truth

**Status:** open
**Plan of record:** `docs/blueprint.json` (a `v0.9-1` phase is added when the
work lands)

## Why

v0.8 closed the removed-attendee `CANCEL` ledger but recorded four follow-ups in
[`docs/release-notes-v0.8.md`](../../docs/release-notes-v0.8.md), and the
`v0.6-2` deferred phase still holds one genuinely buildable correctness gap. This
effort clears both, then repairs the plan of record: blueprint phases 1–8 (the
original 37-task MVP plan) carry **no `status` field at all**, so the canonical
plan never states that the MVP shipped.

Feasible, and in scope:

| From | Item |
| --- | --- |
| v0.6-2 | Reply ledger survives a whole-event edit (ticket `01`) |
| v0.8 | Invitation retry form is editable but ignores its fields (ticket `02`) |
| v0.8 | Occurrence-level delete surfaces no retry affordance (ticket `03`) |
| v0.8 | Retried clear-all `CANCEL` can differ in ORGANIZER/From and drops the `CN` (ticket `03`) |
| v0.8 | Hour-grid cosmetics: agenda re-render on retry, week DST axis drift, `America/Havana` midnight (ticket `04`) |
| — | Blueprint phases 1–8 status annotation and stale `AGENTS.md` pointer (ticket `05`) |

## Explicitly deferred: offline queued actions

**`v0.6-2` "queued actions and client-side calendar sync" is *not* attempted
here.** It contradicts [ADR-0014](../../docs/adr/0014-offline-service-worker.md)
point 1 — "no IndexedDB, no client renderer, **no queued actions**" — whose own
consequences say a client store "would be a new ADR". Writing offline mutations
and/or a `sync-collection`/`sync-token` client data layer is a design effort
first and code second, so it stays `deferred` in the blueprint and is recorded
here as needing a superseding ADR before any implementation.

## Out of scope, permanently

S/MIME-signed invitations, calendar sharing/ACLs, multi-writer scale-out and
guaranteed background reminders remain `inherent` limitations with recorded
reasons; nothing here reopens them. Live `QUOTA`/ManageSieve verification
(`v0.2-5`) stays deferred — it is blocked on the reference server, not on code.

## Tickets

| Ticket | Slice |
| --- | --- |
| `01` | Reply ledger survives a whole-event edit |
| `02` | Invitation retry is an unambiguous, non-editable action |
| `03` | Occurrence-delete retry affordance and clear-all `CANCEL` identity |
| `04` | Hour-grid retry re-render and DST axis cosmetics |
| `05` | Blueprint MVP status annotation and `AGENTS.md` pointer |
| `06` | Docs sweep, release notes, and release |

## Verification

Each ticket is implemented test-first and gets an independent `reviewer` pass
with a **bounded prompt** (artefact named, files listed, answer-and-stop); review
findings are fixed by a follow-up pass and re-verified. Before the release:
`gofmt`, `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `go test ./...`,
`./scripts/ci.sh`, and a browser-smoke run.
