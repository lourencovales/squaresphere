# 03: CHANGELOG and tag-triggered release

**Type:** task
**Blocked by:** 02
**Status:** resolved

**What to do:** adopt hivedav's CHANGELOG-driven release job: a `CHANGELOG.md` whose `## [vX.Y.Z]` sections feed the release body, and a tag-triggered job that extracts the section, cross-builds, and publishes.

- [x] `CHANGELOG.md` seeded with the v0.1 entry (from `docs/release-notes-v0.1.md`)
- [x] `v*` tag triggers a `release` job that extracts the matching section
- [x] build version injected via ldflags
- [x] release job dry-run documented against a throwaway tag
- [x] confirm the `paths-ignore` filter does not skip the `v*` release run (gitea#34223 — path filters are evaluated on tag pushes)

## Resolution (2026-10-10)

Shipped: `cmd/webmail` version var + `-version`/`--version` flag (with tests); `CHANGELOG.md` seeded; a tag-only, filter-free `.gitea/workflows/release.yaml`; and the dry-run procedure in `docs/deployment.md` §10. Independent `reviewer` passes returned OK; the P2s (tag-name guard, explicit commit-before-tag) were fixed by a `worker` and re-verified.

**Dry run performed and passed (2026-10-10):** throwaway `v0.0.0-dryrun` triggered `Release` (proving tags are not path-filtered), the release body matched the `## [v0.0.0-dryrun]` CHANGELOG section, and the published `webmail-linux-amd64` reported `v0.0.0-dryrun` via `-version`. Release and tag deleted; temporary CHANGELOG section reverted.

**Bug the dry run caught:** the workflow used `$GITEA_REF_NAME`, which does not exist (Gitea exposes `GITHUB_REF`/`GITHUB_REF_NAME` and `${{ gitea.ref_name }}`), so notes extraction produced an empty file and the non-empty gate failed. Fixed to a job-level `RELEASE_TAG: ${{ gitea.ref_name }}`.
