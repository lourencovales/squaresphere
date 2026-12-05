# CHANGELOG absorbs the nineteen release-notes files

**Status:** resolved
**Type:** task
**Blocked by:** none

**Decision (grill, 2026-12-05).** One record per release. `CHANGELOG.md` is the
shipped-entry list, the release-body source and the narrative that used to live
beside it.

## Symptom

`CHANGELOG.md` and `docs/release-notes-v*.md` (19 files) describe the same
releases; CHANGELOG cross-links them ~40 times for detail, and nothing states
which is the record. The release workflow extracts the whole `## [vX.Y.Z]`
section as the release body, so the merged narrative needs a bound.

## Done means

- Each release-notes file's content lands under its version's CHANGELOG section,
  below an `<!-- /release-body -->` marker.
- The ~40 links to `docs/release-notes-vX.Y.md` become links to the version
  anchor in `CHANGELOG.md`.
- The `docs/release-notes-v*.md` files are deleted, and `README.md` /
  `docs/README.md` stop listing them.
- `release-notes-extraction-is-untested.md` lands with it: the awk one-liner
  becomes `scripts/release-notes.sh` honouring the marker, with a test, and the
  workflow calls the script.
