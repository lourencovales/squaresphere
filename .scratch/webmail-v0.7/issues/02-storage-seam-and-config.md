# 02: Storage seam, config selection, and ADR-0015

**Type:** task
**Blocked by:** 01
**Status:** open

Give the app a storage boundary so a second backend can exist at all. Today
`cmd/webmail` opens one `*pgxpool.Pool` and hands it to `store`, `session`,
`cache`, and `imap`, each of which queries it directly; the server's narrow
interfaces exist but the pool is what is threaded through.

## Work

- Introduce the smallest seam that lets the driver be chosen at startup, without
  turning every query into an interface: a constructor/selector that returns the
  repositories the app already consumes, implemented for Postgres as today.
- Config: select the backend explicitly (Postgres remains the default). Shape is
  an open decision — a `storage.driver` switch or sibling `[postgres]`/`[sqlite]`
  blocks — with validation and an example in `config.example.toml`.
- `docs/adr/0015-sqlite-storage-backend.md`: record the dual-backend decision,
  the CGO-free driver choice and its cost, the single-writer/local-disk limits,
  and the "Postgres is the default" rule. The study is the evidence base.
- No behaviour change for a Postgres deployment.

## Acceptance criteria

- The server builds and runs unchanged against Postgres (the full existing test
  suite passes).
- `config.example.toml` documents both backends; an invalid selection fails
  validation with a clear message.
- ADR-0015 exists and matches the shipped seam.

## Verification

- Config validation tests; the existing suite; an independent `reviewer` pass.
