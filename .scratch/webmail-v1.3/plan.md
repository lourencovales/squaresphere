# webmail v1.3 — plan for phase C

**Status:** planned — five surface tickets plus the version close
**Spec:** [`spec.md`](spec.md) · **Brief:** [`brief.md`](brief.md)

## Lanes

| Ticket | Surface | Blocked by | State |
| --- | --- | --- | --- |
| `01` `issues/01-message-view.md` | Message view: one-line headers, one action row, `72ch` | — | open |
| `02` `issues/02-compose.md` | Compose: field grid, primary Send, styled attachment input | — | open |
| `03` `issues/03-settings.md` | Settings: one idiom, section fieldsets, per-section Save | — | open |
| `04` `issues/04-calendar.md` | Calendar: one toolbar row, month default, reminder consent in settings | `03` | open |
| `05` `issues/05-login-and-prose.md` | Login panel/measure, prose measure, z-index note | — | open |
| `06` `issues/06-version-close.md` | Blueprint, changelog, release notes, DESIGN | `01`–`05` | open |

## Parallelism

`01`, `02`, `03` and `05` can run in separate worktrees off `v1.3`; each owns its template and
inserts CSS beside its own surface's rules. `04` runs after `03` merges because it edits the
settings reminder section. The orchestrator merges one lane at a time and resolves
`static/app.css` by keeping both sections; no lane writes `app.css` at end of file.

## What is deliberately not parallel

- `01` and `05` both touch the message/prose measure if the prose rule is `body`-wide; the
  tickets keep `05` at `.help` and `01` at `.message-body`, so they stay disjoint. If a worker
  finds they are not, `05` waits for `01`.
- `04`'s reminder move and `03`'s settings restructure both edit `settings.html`; serial.
- The version close (`06`) is never parallel with a lane.

## Reporting

Each lane reports: the commit hash, the ticket id, the gate results, the review verdict, and
the evidence path (screenshots or tests). The orchestrator updates this table and the ticket
`Status:` lines as each lane lands, and keeps the todo list in step.
