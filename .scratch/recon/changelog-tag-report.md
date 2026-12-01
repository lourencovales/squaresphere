# v1.11 tag + CHANGELOG reconciliation report

**Date:** 2026-12-01
**Backlog item:** `v1.10` backlog, item 3 ("tag v1.11 and bring CHANGELOG.md up to date").

## The task's premise was partly stale

The brief said "tags stop at `v1.7`; `CHANGELOG.md` stalls at v1.7.1". Half true:

- **Tags:** correct. `git tag --list` ends at `v1.7` (v1.0.1, v1.0.2, v1.2, v1.3,
  v1.6, v1.7 are the post-v1.0 tags; v1.1, v1.4, v1.5, v1.7.1-v1.7.3, v1.8-v1.10
  were never tagged, and nothing after v1.7 is).
- **CHANGELOG:** not correct. `## [v1.8.0]`, `## [v1.9.0]` and `## [v1.10.0]` are
  already written and match their `.scratch/webmail-v1.{8,9,10}` specs. The file
  does **not** stall at v1.7.1 for those versions.

What actually stalled was narrower and needed two extra sections the brief did not
name: **v1.7.2** and **v1.7.3**, both resolved on 2026-11-04 (commits `9ec847f`,
`05c36db`..`7112843`) with `.scratch/webmail-v1.7.x/spec.md` marked resolved and no
changelog heading. Since the stated goal is "covering every intermediate version"
and the operator's belief that the file stalls at v1.7.1 is consistent with those
two being the real gap, both were added.

## Version → commits → tickets map

| Version | Changelog before | Grounding | Action |
|---|---|---|---|
| v1.7.1 | present | `.scratch/webmail-v1.7.1/` | none |
| v1.7.2 | **missing** | `9ec847f`; `.scratch/webmail-v1.7.2/issues/01-coverage-floor.md` | added |
| v1.7.3 | **missing** | `05c36db`, `7dc24e7`, `8e85064`, `7112843`; `.scratch/webmail-v1.7.3/issues/01-server-error-branches.md` | added |
| v1.8.0 | present | `.scratch/webmail-v1.8/` | none |
| v1.9.0 | present | `.scratch/webmail-v1.9/` | none |
| v1.10.0 | present | `.scratch/webmail-v1.10/` | none |
| v1.11 | **missing** | `85fc007`, `1b96eab`, `fdfb1ed`, `242ce57` on `main`; `.scratch/webmail-v1.11/spec.md` + 20 tickets | added |

`docs/blueprint.json` status agrees: phases `v1.6-1` … `v1.11-1` are all
`shipped`.

## The v1.11 section

Grounding for every claim was read from the ticket `## Resolution` / `## Comments`
sections rather than from commit subjects, because seven tickets were
reproduce-first and two were measured tickets whose report numbers were explicitly
not evidence:

- **09** — index *shipped*; the `EXPLAIN (ANALYZE, BUFFERS)` capture on a 60 000-row
  INBOX is quoted in `migrations/postgres/0012_date_index.sql` (1681 buffers /
  22.5 ms → 6 buffers / 0.06 ms).
- **10** — the settings read traced at exactly **one** per authenticated request,
  below the two-read threshold, so **no memoisation** was added; the changelog says
  so instead of claiming a win.
- **12** — the ≥20% ns/op threshold held: 78.5% on the cache hit (98.02 → 21.08 ms).
- **09/18** — one migration pair drops seven columns; stated as the set's first
  non-additive migration.
- No ticket closed `wontfix`, so the section claims no unreproduced defect.

Grouping follows the brief: user-visible fixes, performance (each measured),
schema/dead-code lean sweep, sync/realtime, gates.

## Tag

- Existing tags are **annotated** (`git cat-file -t v1.7` → `tag`, with a message
  such as `v1.7 — visual density and layout`). `v1.11` was created the same way.
- Target: the commit that carries the changelog update, i.e. the tag points at the
  tree that documents it.
- **v1.8, v1.9 and v1.10 were deliberately not tagged** — the operator asked for
  v1.11 only. That leaves a tag gap at v1.7 → v1.11, which is a recorded decision
  rather than an oversight.

## Heading form

The release workflow (`/.gitea/workflows/release.yaml`) extracts the section with
`awk "/^## \[${RELEASE_TAG}\]/"`, an **exact** match on the pushed tag. A tag
`v1.11` therefore needs `## [v1.11]`, matching the `v1.7` → `## [v1.7]` precedent,
even though the recent headings (v1.8.0/v1.9.0/v1.10.0) carry a third component.
Verified by running the workflow's own `awk` with `RELEASE_TAG=v1.11`: it extracts
68 non-empty lines.

## Validation

`gofmt -l .` clean, `CGO_ENABLED=0 go build ./...`, `go vet ./...` and
`go test ./...` all clean (exit 0), including `TestBlueprintMDMatchesJSON`.
