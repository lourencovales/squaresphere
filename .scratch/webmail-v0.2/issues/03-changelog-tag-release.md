# 03: CHANGELOG and tag-triggered release

**Type:** task
**Blocked by:** 02
**Status:** open

**What to do:** adopt hivedav's CHANGELOG-driven release job: a `CHANGELOG.md` whose `## [vX.Y.Z]` sections feed the release body, and a tag-triggered job that extracts the section, cross-builds, and publishes.

- [ ] `CHANGELOG.md` seeded with the v0.1 entry (from `docs/release-notes-v0.1.md`)
- [ ] `v*` tag triggers a `release` job that extracts the matching section
- [ ] build version injected via ldflags
- [ ] release job dry-run documented against a throwaway tag
