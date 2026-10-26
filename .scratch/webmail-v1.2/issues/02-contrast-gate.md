# 02: contrast gate and DESIGN.md drift check

**Type:** task
**Status:** resolved
**Blocked by:** —
**Read first:** [`../brief.md`](../brief.md) — constraints and parallel-work rules.

## Context

ADR-0016 §"Consequences" recorded that the palette is a contract expressed in prose, and that
"a follow-up ticket parses `static/app.css` and asserts the pairs, at which point the numbers
stop being prose". This is that ticket: the v1.1 numbers were measured by hand, three times,
and nothing stops a future edit from dropping `--text-muted` to 4.1.

`internal/server/assets_test.go` already fetches the stylesheet over the mux and asserts
structural properties (`:root`, the dark query, `:focus-visible`, `@media (max-width: 48rem)`),
so the gate belongs beside them — it tests the CSS as served, not a file read off disk.

## Work

Two tests in `internal/server/assets_test.go` (or one file-level addition to it):

1. **`TestAppCSSTokenContrast`** — parse both `:root` blocks out of the served stylesheet (the
   light block and the one inside `@media (prefers-color-scheme: dark)`), then assert an
   explicit role table:
   - text roles ≥ 4.5: `--text` on `--surface`, `--text` on `--bg`, `--text-muted` on
     `--surface`, `--accent` on `--surface`, `--accent-contrast` on `--accent`, `--text` on
     `--selected`, `--danger` on `--surface`;
   - boundary roles ≥ 3.0: `--border-control` on `--surface` and on `--bg`;
   - `--border` is the **only** exempt token, asserted to be decorative by checking it is not
     referenced by any border rule on an interactive element — if that is impractical, assert
     the exemption exists with a comment naming it, and require any new exemption to be added
     to the same list;
   - a pair whose tokens are absent from a palette is skipped, so the light legacy theme passes
     without gaining dark-only tokens.
   Use WCAG 2.1 relative luminance (sRGB, `c/12.92` below `0.04045`, else
   `((c+0.055)/1.055)^2.4`). Do not round before comparing; report two decimals on failure with
   the pair, both hex values and the measured ratio.

2. **`TestDesignMDMatchesAppCSS`** — read `DESIGN.md`, hand-parse the flat `key: "#hex"` lines in
   the YAML frontmatter `colors` mapping (no YAML dependency; `go.mod` must not change), and
   assert every colour equals the dark `:root` block. Ignore comments and blank lines; normalise
   hex case. Fail with the token name and both values.

Both tests must be idiomatic for this repo: `t.Context()`, table-driven where it reads better,
`t.Errorf` with the offending pair, no new module dependencies.

## Do not

- Do not change any token value, the light block, or the dark block. If a pair fails, the test
  is right and something else is wrong — report it, do not adjust the threshold.
- Do not touch any template, `static/nav.js`, or `static/app.css` (ticket `01` owns them).
- Do not add a YAML parser, a CSS parser dependency, or a build step.

## Acceptance criteria

- `go test ./internal/server/ -run 'TestAppCSSTokenContrast|TestDesignMDMatchesAppCSS' -v`
  passes on the current tree, printing the ratio per pair (or a summary table).
- Mutating a value proves the gate bites: change the dark `--text-muted` to `#6b746e` (≈4.0 on
  the panel), confirm `TestAppCSSTokenContrast` fails with that pair and ratio, then revert.
  Report the failure output in the ticket.
- Mutating `DESIGN.md` (e.g. `text-muted` to `#9da9a1`) makes `TestDesignMDMatchesAppCSS` fail;
  revert afterwards.
- `gofmt -l .`, `CGO_ENABLED=0 go build ./...`, `go vet ./...` pass; `go test ./...` passes with
  the full suite.
- `go.mod`/`go.sum` unchanged.

## Verification notes

The full suite needs Postgres on `127.0.0.1:55432` and `/home/claude/webmail-dev/dev.env`; see
`docs/dev-environment.md` for the `pg_ctl` invocation.
