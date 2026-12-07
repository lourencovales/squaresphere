# Working with tickets and decisions

How work is filed and closed here, and what a decision has to become. The
engineering checks that go with it are in
[`engineering-lessons.md`](engineering-lessons.md); read that before implementing
a ticket that cites a measurement or writing a gate.

## Work is local, decisions are not

Tickets are **local working notes**. They live under `.scratch/<version>/issues/`
on the machine doing the work, they are gitignored, and they are never committed
([ADR-0028](../adr/0028-local-scratch-is-not-a-record.md)).

A decision that outlives the work becomes an **ADR** under `docs/adr/`, indexed
in the same commit. What was done is the code and the git history; the repository
publishes no second account of it.

The three tiers, in one line: operator documentation is minimal and current,
agent documentation is authoritative and reviewed, history is append-only and
never updated. What goes where, and every document's owner, is in
[`../README.md`](../README.md).

## Filing a ticket

`.scratch/<version>/issues/<slug>.md`, one file per ticket. Nothing constrains
the shape — no one else reads it — but three things earn their keep:

- **Status.** `**Status:** open | claimed | resolved`, plus `ready-for-human`
  when a finished piece awaits sign-off.
- **The symptom with its evidence.** What is wrong, and the command or file:line
  that shows it.
- **`## Done means`.** The checks that close it. A number in a ticket is a
  hypothesis until it reconciles with the render.

Append comments rather than rewriting the symptom; a ticket that changes its
story hides the finding that started it.

## Closing work

- **Resolved tickets are deleted, not archived.** There is no phase collapse and
  no `record.md`: the commit is the record.
- **A decision that matters is written up first.** If the work settled something
  — a frozen interface, a deployment shape, a rule a reader has to follow — it is
  an ADR, and it lands in the commit that implements it.
- **A correction to a decision** is a dated note in the ADR or a superseding ADR.
  Never an edit that leaves no trace of what was believed before.

## Evidence

- **Evidence a decision leans on is committed with it**, or not at all. A brief
  under `docs/research/` is verbatim primary-source evidence; a measurement
  belongs in `docs/benchmarks.md` with its command, machine and date.
- **`tools/browser-smoke/geometry-baseline.json` is committed** — the guard
  compares against it, so a change to rendered geometry shows up in the diff.
- **Bulk PNG dumps and recon notes stay local**, under `.scratch/`. Markdown that
  cites a shot names the tool and viewport instead of committing the image.

## When a skill says "publish to the issue tracker"

File it locally under `.scratch/<open-phase>/issues/` and give it the header
above. Nothing is published.

## When a skill says "fetch the relevant ticket"

Read the file at the referenced path. If it is gone, that is expected — tickets
are local and short-lived; look for the decision in `docs/adr/` and the change in
`git log`.
