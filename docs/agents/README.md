# Working with this repo's issue record

How work is filed, tracked and closed here. The engineering checks that go with
it — re-derive a ticket's numbers, every green claim carries its command, never
rewrite a record — are in [`engineering-lessons.md`](engineering-lessons.md);
read that before implementing anything that cites a measurement or writes a gate.

## The three tiers, in one line

Operator documentation is minimal and current, agent documentation is
authoritative and reviewed, history is append-only and never updated. What goes
where, and every document's owner, is in [`../README.md`](../README.md).

## Filing work

- **The open phase** is the only directory with live tickets:
  `.scratch/<version>/issues/<slug>.md`, one file per ticket. Every other phase
  directory holds a `record.md` and nothing else.
- **The ticket header** carries `**Status:** open | claimed | resolved` (plus
  `ready-for-human` when a finished piece awaits maintainer sign-off),
  `**Type:** research | prototype | grilling | task`, and `**Blocked by:**` with
  ticket slugs or `none`.
- **The body** states the symptom with its evidence, then `## Done means` with
  the checks that close it. A number in a ticket is a hypothesis until it
  reconciles with the render.
- **Comments** append under `## Comments`; nothing above them is rewritten.

## Closing a phase

- The phase's tickets collapse into one `.scratch/<version>/record.md` in the
  commit that closes it, in the same shape as every earlier record: outcome,
  dated decisions, what it superseded, and one `### <ticket-slug>` heading per
  ticket so inbound links land. Full ticket bodies are not copied — git history
  is the archive.
- **Post-close notes** are dated corrections appended to that record, never
  edits to it. A later note may supersede an earlier one; the earlier one stands.
- **The backlog** is a section of the record: the debts the phase found and
  deliberately did not pay, each with a lever and a done-criterion, and each
  marked resolved with the commit that closed it and the check that verified it.

## Evidence policy

Evidence is committed with the ticket, so a verdict can be re-read without the
machine that produced it:

- **Markdown notes are committed** — audits, pass reports, review findings.
- **`tools/browser-smoke/geometry-baseline.json` is committed** — the guard
  compares against it, so a change to rendered geometry shows up in the diff.
- **Bulk PNG dumps are gitignored** — a phase produces dozens of captures and
  they are re-derivable from the harness. Markdown that cites a shot names the
  tool and viewport instead of committing the image.

## When a skill says "publish to the issue tracker"

Create a file under `.scratch/<open-phase>/issues/` (creating the directory if
needed) and give it the header above.

## When a skill says "fetch the relevant ticket"

Read the file at the referenced path, or the heading of that name inside a
`record.md`. The maintainer will normally pass the path directly.
