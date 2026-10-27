# webmail v1.4 — plan for phase D

**Status:** closed — all three lanes merged and reviewed; the version artefacts are in this
close
**Spec:** [`spec.md`](spec.md) · **Brief:** [`brief.md`](brief.md)

## Lanes

| Ticket | Surface | Blocked by | State |
| --- | --- | --- | --- |
| `01` `issues/01-chrome-colours.md` | `theme-color` in both documents, manifest colours | — | merged `e40bf9c`; review PASS with findings (one P2: supervisor to run the gate) |
| `02` `issues/02-icon-mark.md` | Icon mark recoloured, one-shot script on record | — | merged `0cbd518`, fix `f05de98`; review PASS with findings (one P3 fixed) |
| `03` `issues/03-queued-cleanups.md` | Sticky Save scroll clearance, duplicate doc comment | — | merged `91d13ed`, fix `b550259`; review PASS with findings (two P3s fixed) |
| `04` `issues/04-version-close.md` | Blueprint, ADR correction, changelog, release notes, DESIGN | `01`–`03` | this commit |

## Review outcomes worth carrying

- **`01`** — the reviewer has no shell, so it verified the commit by reading the working tree
  at the review HEAD rather than by `git show`. Its one finding (run the gate) is discharged
  by the close: the full gate ran on the merged branch. The two-meta order is the load-bearing
  part: an un-scoped dark meta first, the light override second — a browser that ignores
  `media` keeps the dark value rather than losing the meta entirely.
- **`02`** — the reviewer confirmed the pixels and the safe circle by inspection. Its P3, that
  byte-for-byte reproduction depends on the Pillow version, is fixed by printing the version
  the committed bytes were produced with. Reproducibility was checked the hard way: the
  pre-change icons from `0cbd518^` were restored, the script re-run, and the working tree
  matched the committed bytes exactly.
- **`03`** — two P3s fixed. The scroll margin is now scoped as `.settings .settings-field`
  under the settings banner, so the login panel — which reuses the field class — keeps its
  default scroll behaviour; and the stylesheet test fails on a missing or unparseable offset
  instead of silently skipping the comparison. The ticket's "at least the offset" wording was
  corrected to "larger than the offset", which is what the test has always required: a margin
  equal to the dock is no clearance at all.

## Blueprint statuses

`v1.0-2.1` moved to `shipped`: its issue file is resolved and every finding is fixed with a
test or accepted with a reason. `v1.0-1.3` keeps no status on purpose — parts 1 and 2 ran and
their findings are recorded under `v1.0-2.1`, but part 3 (the external human review) cannot
be performed in an agent environment, so the task stays visibly open rather than falsely
closed.

## Parallelism (as executed)

`01`, `02` and `03` owned disjoint files. They were implemented in one checkout rather than
three worktrees — the lanes are one commit each and share no file — and reviewed in parallel
by three `reviewer` children, each bounded to its commit, its acceptance criteria and a named
file list. `04` ran last.

## Verification

Full gate on the merged branch: `gofmt -l .` clean, `CGO_ENABLED=0 go build ./...`,
`go vet ./...`, `go test ./...` all green, including the v1.2 contrast gate,
`TestDesignMDMatchesAppCSS`, the accessibility tests and the four new chrome tests. A browser
screenshot was not captured: this version changes no rendered layout beyond the settings
scroll margin, and the icon was inspected directly as a PNG.
