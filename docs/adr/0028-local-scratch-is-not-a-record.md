# Local scratch is not a published record

**Status:** accepted (v2.0). Supersedes the "one record per closed phase" clause
of [ADR-0027](0027-documentation-is-generated-or-pruned.md) and its consequence
that forward state lives in the open phase's issue directory.

## Context

`.scratch/` was tracked: 87 files and roughly 6,850 lines across 26 phase
directories, 25 `record.md` files, and 60 tickets in the open phase of which 39
were already resolved and waiting for the phase to close.

It was a **published second account** of work whose outcome is the code and the
git history. Nothing read it: the operator and agent tiers never point at it
except as evidence citations, and no gate opened it. What it cost was the
opposite of what it gave:

1. **It could not be corrected.** The append-only rule (ADR-0027, and lesson 8 of
   `docs/agents/engineering-lessons.md`) forbids editing a record, so a ticket
   that described a test which had since been deleted stayed wrong forever. The
   doctrine was right; the artefact it governed was the problem.
2. **It grew without a reader.** Every closed phase added a document nobody
   opened, and the open phase accumulated tickets for work already done.
3. **It duplicated the diff.** A commit already says what changed. A ticket
   restated it in prose that could drift from the change it described.

The alternative the repository had considered — keep it and index it — was
rejected in ADR-0027 on the grounds that 455 files with no reader are not made
readable by an index. The same reasoning applies one step further: files with no
reader are not made useful by being published.

## Decision

**`.scratch/` is local only.** It is gitignored and untracked. Tickets, phase
records, recon notes and screenshot dumps stay on the machine that produced them.

- **A decision that outlives its work becomes an ADR.** That is the only durable
  record, and it has to be written when the decision is made, because nothing
  else survives to explain it later.
- **What was done is the code and the git history.** The repository does not carry
  a prose account of it.
- **The history tier is what ships**: `CHANGELOG.md`, `docs/benchmarks.md`,
  `docs/research/`, and the git log. It stays append-only and is never updated.
- **`.scratch/` is not a tier.** `docs/README.md` stops listing it as one.

## Considered Options

- **Keep it tracked and index it.** Already rejected in ADR-0027, and the index
  would be a third place to keep current.
- **Keep it tracked but stop adding phase records.** Rejected: "no new records"
  is a boundary nothing re-reads (lesson 9), and the tickets that remain are the
  ones that drift.
- **Keep it local, decisions in ADRs.** Chosen.

## Consequences

- **The ADR index is now load-bearing.** `TestADRIndexListsEveryDecision` was
  deleted under ADR-0027, so nothing checks the index; an unindexed ADR is a
  review finding rather than a build failure. With ADRs the only committed
  decision record, that review duty matters more than it did when a ticket
  carried the same information.
- **The bar on writing an ADR rises.** A decision made in conversation and never
  written up now leaves no trace at all. Where a ticket used to be the cheap
  record, the ADR is the only one.
- **A contributor on another machine has no ticket history.** The ADRs and the
  CHANGELOG have to stand alone. This is a review question on every ADR, not
  something a gate can enforce.
- **Four `CHANGELOG.md` entries cite `.scratch/...` paths** — in the v2.0,
  v1.11, v1.10.0 and v1.0.1 sections — and resolve only in git history. They are
  history tier and are left as written; the v0.2 research briefs already use that
  phrasing ("in git history under `.scratch/webmail-v0.2/`"), so the arrangement
  is consistent. The citations name their release rather than a line number,
  because a line number in an append-only document is stale the next time an
  entry is added above it.
- **Lesson 8's motivation narrows.** "The only account of how the error survived"
  is no longer a published artefact. The append-only discipline still governs
  what ships, and how an error survived is now recorded in an ADR or a dated
  `CHANGELOG` note or not at all.
- **The directory is unaffected on disk.** Only its tracking changes, which is
  what makes this reversible: the operator can untrack nothing and re-track it
  later if the trade turns out wrong.
