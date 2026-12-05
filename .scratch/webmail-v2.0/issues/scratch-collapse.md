# .scratch collapses to one record per closed version

**Status:** resolved
**Type:** task
**Blocked by:** adr-documentation-doctrine

**Decision (grill, 2026-12-05).** 455 files and 46k lines of history become one
templated record per closed version. The open phase keeps its directory; v2.0
collapses at tag time.

## Symptom

`.scratch/` holds 32 version directories plus `ui-audit/`, `recon/`,
`multi-account/` and the `aerion-*` research files. It is four times the size of
`docs/` and is read by nobody: the durable decisions are in ADRs and the working
rules in `AGENTS.md`.

## Done means

- One record per closed version, in one shape: outcome, dated decisions taken,
  what it superseded, and one heading per ticket so inbound links have somewhere
  to land. A non-version effort directory gets no record: it is deleted, and the
  evidence an ADR leans on is inlined into that ADR first (operator decision).
- Full ticket bodies are not copied; git history is the archive, and the record
  says so.
- 21 links from ADRs and `CHANGELOG.md` into `.scratch/.../issues/*.md` are
  rewritten to record anchors. ADR-0016 and ADR-0019 inline the evidence they
  lean on and drop links into the deleted directories.
- `.scratch/webmail-v2.0/` is left intact until v2.0 tags.
