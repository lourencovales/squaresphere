# Issue tracker: Local Markdown

Issues and specs for this repo live as markdown files in `.scratch/`.

## Conventions

- One feature per directory: `.scratch/<feature-slug>/`
- The spec is `.scratch/<feature-slug>/spec.md`
- Implementation issues are one file per ticket at `.scratch/<feature-slug>/issues/<NN>-<slug>.md`, numbered from `01`, never a single combined tickets file
- Lifecycle state is recorded as a `**Status:** open | claimed | resolved` line near the top of each issue file. `ready-for-human` marks work that is done by an agent but awaiting maintainer sign-off, and legacy tickets in `v0.1` still say `done` for what is now `resolved`
- `Blocked by:` lists ticket numbers; `Type:` records a wayfinding type (`research`/`prototype`/`grilling`/`task`)
- A phase's `spec.md` carries its own `**Status:** open` while in progress and is flipped to `**Status:** resolved` in the commit that closes the phase; legacy `v0.1` uses `done` there too
- Comments and conversation history append to the bottom of the file under a `## Comments` heading

## After a phase closes

- **Post-close notes** live beside the spec, not in a new ticket: `.scratch/<version>/<topic>.md` records a later verification, correction or review pass against the closed phase (e.g. `.scratch/webmail-v1.10/geometry-lane-followup.md`). They are dated records and may be superseded by a later note; never rewrite an earlier one.
- **The backlog** is `.scratch/<version>/backlog.md`: the debts a phase found and deliberately did not pay, each with a lever and a done-criterion, and each marked resolved with the commit that closed it and the check that verified it. A resolved item keeps its original text.
- **UI audit evidence** lives under `.scratch/ui-audit/`: pass reports, two-angle reviews, closure checks and the phase-0 screenshot baseline (`phase0-shots/` with its `MANIFEST.md`).

## Evidence policy

Evidence is committed with the ticket, so a verdict can be re-read without the machine that produced it:

- **Markdown notes are committed** — audits, pass reports, review findings, follow-up notes.
- **`tools/browser-smoke/geometry-baseline.json` is committed** — it is data the guard compares against, so a change to rendered geometry shows up in the diff.
- **Bulk PNG dumps are gitignored** — `.scratch/**/*shots/` and `.scratch/**/*.png` are ignored, because a phase produces dozens of captures and they are re-derivable from the harness. Markdown that cites a shot names the tool and viewport instead of committing the image.

## When a skill says "publish to the issue tracker"

Create a new file under `.scratch/<feature-slug>/` (creating the directory if needed).

## When a skill says "fetch the relevant ticket"

Read the file at the referenced path. The user will normally pass the path or the issue number directly.

## Wayfinding operations

Used by `/skill:wayfinder`. The **map** is a file with one **child** file per ticket.

- **Map**: `.scratch/<effort>/map.md` (the Notes / Decisions-so-far / Fog body).
- **Child ticket**: `.scratch/<effort>/issues/NN-<slug>.md`, numbered from `01`, with the question in the body. A `Type:` line records the ticket type (`research`/`prototype`/`grilling`/`task`); a `Status:` line records `claimed`/`resolved`.
- **Blocking**: a `Blocked by: NN, NN` line near the top. A ticket is unblocked when every file it lists is `resolved`.
- **Frontier**: scan `.scratch/<effort>/issues/` for files that are open, unblocked, and unclaimed; first by number wins.
- **Claim**: set `Status: claimed` and save before any work.
- **Resolve**: append the answer under an `## Answer` heading, set `Status: resolved`, then append a context pointer (gist + link) to the map's Decisions-so-far in `map.md`.
