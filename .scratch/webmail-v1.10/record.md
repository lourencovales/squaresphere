# webmail-v1.10

Closed 2026-11-19: one page-shell grammar and one field primitive replaced eight surfaces' local page anatomy,
and the CSS gate gained the positive half it lacked.
Full ticket bodies, the pixel audits, the review notes and the backlog are in git history under
`.scratch/webmail-v1.10/` (the `ui-audit/` artefacts they cite are in git history too).

## Decisions

Dates are the phase's recorded dates; where a decision carries none of its own, the date is
the phase close recorded in `CHANGELOG.md`.

- 2026-11-19 — The primitives come first and the surfaces are then rewritten to consume them; this is not a
  papercut sweep and not shell-last.
- 2026-11-19 — The footer is pinned to the viewport bottom on every page, closing the measured 388 px
  (contacts), 529 px (search) and 552 px (login) voids below short pages.
- 2026-11-19 — The static CSS audit is a hypothesis set, not a work list: six of its claims are refuted by the
  pixels and the remainder are distributed to the ticket that owns the surface.
- 2026-11-19 — The reader view is out of scope for visual review until `cmd/shots -pages compose-reply` works,
  so reader tickets are pinned structurally instead of visually.
- 2026-11-19 — Tagging v1.8–v1.10 is declined: a phase close is not a release, and a tag would promise a
  compatibility guarantee the project has not made. Any later tag must write the three changelog sections
  first, because the release workflow publishes the `## [vX.Y.Z]` section as the body.
- 2026-11-19 — The design rules moved out of the gitignored `.pi/skills/design/baseline-ui` into the committed,
  test-guarded `DESIGN.md`, leaving the skill a pointer.
- 2026-11-19 — The integration suite owns a `FixtureCorpus` folder, so the capture fixture survives the
  `go test ./...` that `AGENTS.md` mandates and the re-seed protocol is deleted rather than obeyed.
- 2026-11-19 — Recorded and not paid: the phone subject origin still drifts 0/16/36 px with the glyph slots,
  the phone keyboard selection path is real but untested, and no automated lane guards rendered pixels.

## Superseded

Four `.field` implementations and two 7 rem label-column grids, `.search-field`, the three deleted empty-state
classes (`.message-empty`, `.search-empty`, `.folder-empty`), and the negative-only `*_css_test.go` gate.

## Tickets

One line per ticket, taken from its own title, `Status:` and `Type:`. Full ticket bodies, the phase's spec/map/plan and its review notes are in git history under `.scratch/webmail-v1.10/`.

### 01-page-shell-grammar

**Status:** resolved · **Type:** task — Shipped: page shell grammar.

### 02-field-primitive

**Status:** resolved · **Type:** task — Shipped: the `.field` primitive.

### 03-pinned-footer

**Status:** resolved · **Type:** task — Shipped: pinned footer.

### 04-phone-density

**Status:** resolved · **Type:** task — Shipped: phone density.

### 05-row-legibility-phone

**Status:** resolved · **Type:** task — Shipped: message-row legibility at 390px.

### 06-state-primitive

**Status:** resolved · **Type:** task — Shipped: state primitive.

### 07-compose-completion

**Status:** resolved · **Type:** task — Shipped: compose surface completion.

### 08-filters-coherence

**Status:** resolved · **Type:** task — Shipped: filters coherence.

### 09-calendar-desktop-cells

**Status:** resolved · **Type:** task — Shipped: calendar desktop cells.

### 10-positive-structural-gate

**Status:** resolved · **Type:** task — Shipped: positive structural gate.

### 11-docs-blueprint-ci

**Status:** resolved · **Type:** task — Shipped: documentation, blueprint and CI bookkeeping.

### 12-reader-baseline-tooling

**Status:** resolved · **Type:** task — Shipped: reader baseline tooling.
