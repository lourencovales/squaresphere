# 03: CHANGELOG and tag-triggered release

**Type:** task
**Blocked by:** 02
**Status:** claimed

**What to do:** adopt hivedav's CHANGELOG-driven release job: a `CHANGELOG.md` whose `## [vX.Y.Z]` sections feed the release body, and a tag-triggered job that extracts the section, cross-builds, and publishes.

- [x] `CHANGELOG.md` seeded with the v0.1 entry (from `docs/release-notes-v0.1.md`)
- [x] `v*` tag triggers a `release` job that extracts the matching section
- [x] build version injected via ldflags
- [x] release job dry-run documented against a throwaway tag
- [ ] confirm the `paths-ignore` filter does not skip the `v*` release run (gitea#34223 — path filters are evaluated on tag pushes)
