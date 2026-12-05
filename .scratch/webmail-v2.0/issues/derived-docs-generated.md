# Derived documentation sections are generated, not asserted

**Status:** resolved
**Type:** task
**Blocked by:** doc-tests-deleted

**Decision (grill, 2026-12-05).** Generate what is derivable; guard nothing.

## Symptom

Three facts were pinned by the deleted tests and would drift silently:
the registered route inventory, the `DESIGN.md` token frontmatter, and the
systemd unit snippet inside `docs/deployment.md`.

## Done means

- `cmd/docsgen` (Go, part of the module, vetted and tested) regenerates:
  - the route inventory in `docs/compatibility.md` from
    `internal/server/routes.go`, between `<!-- begin:routes -->` and
    `<!-- end:routes -->`, sorted, with an access column derived from whether
    the registration is wrapped in `requireAuth`;
  - the YAML frontmatter of `DESIGN.md` from the `:root` blocks of
    `static/app.css` (dark palette for colours, light `:root` for spacing,
    radius and the type rules) between `---` fences.
- `./scripts/docs.sh` runs the generator. There is no Makefile in this repo and
  this ticket does not add one.
- `docs/deployment.md` stops inlining the unit and names
  `systemd/webmail.service` as the file to install.
- `AGENTS.md` gains a working agreement: a change that moves a route or a design
  token runs `./scripts/docs.sh` in the same commit.
- The generator is idempotent: a second run produces no diff.
