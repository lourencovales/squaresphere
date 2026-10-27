# 05: login and prose — a panel, a measure, and a note on z-index

**Type:** task
**Status:** resolved
**Blocked by:** —
**Read first:** [`../brief.md`](../brief.md) — file ownership, the `app.css` banner rule, gates.

## Context

`/login` is the one surface with no panel: `--control-bg` equals `--bg`, so a field is bounded
only by its border and the page reads as floating inputs on the workspace. The form also has
no measure — lines run the full window width. Help/prose has no measure either. Three stray
`z-index` values (skip link 10, grid event 5/2, offline banner 100) are unexplained magic
numbers; the review's C8 also asked for the tracked-out `letter-spacing` to go, but those
declarations live in the calendar region and ticket `04` owns them.

`templates/partials/login.html` is rendered both as a full page and as an htmx fragment
(`hx-target="#login" hx-swap="outerHTML"`), so any wrapper must keep the `#login` id and the
`aria-labelledby` contract.

## Work

**Login (`templates/partials/login.html`, `static/app.css` login region)**

- Wrap the form in a panel (surface, `1px solid var(--border)`, `var(--radius)`, padding)
  centred with a readable measure (~`26rem`), keeping `id="login"` on the element the htmx
  target replaces and `aria-labelledby="login-title"`.
- Put labels above fields on the shared `.settings-field` rhythm (or a local equivalent),
  make the submit the primary action (`class="btn-primary"`), and keep the generic
  `role="alert"` error node exactly as it is (anti-enumeration design: no per-field
  `aria-invalid` on login).
- The panel must not appear twice when the fragment is swapped, and at 390×844 it must keep
  a comfortable inset without horizontal overflow.

**Prose (`static/app.css` base region, `templates/partials/help.html` markup only)**

- Give prose surfaces (`.help`) a `max-width: 72ch` measure; keep the shortcut table
  readable. No prose colour/typography change beyond the measure.

**z-index comment (`static/app.css`)**

- Add one short comment near the top of the sheet (with the layout note) documenting the
  stacking scale: skip link `10` above content, grid event handles `2`/`5` inside the grid,
  offline banner `100` above everything. No value changes unless a comment reveals a real
  collision; if it does, report instead of redesigning.

## Acceptance criteria

1. `/login` renders a single panel with a visible boundary on both themes; the form is
   centred with a measure, labels sit above fields, and Sign in is the primary action.
2. The htmx error path still swaps the `#login` fragment in place, announces through the
   persistent alert region, and does not nest a second panel.
3. At 390×844 the login panel fits with no horizontal overflow; at 1440×900 it does not
   stretch across the window.
4. Help text is capped at `72ch`; the shortcut table remains legible.
5. The z-index scale is documented once, and no value changed without a stated reason.
6. Login and help render tests pass; a new test asserts the panel markup and the primary
   class. `gofmt -l .`, `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `go test ./...` pass;
   the contrast gate stays green and no palette token changes.

## Tests (drive with `tdd`)

Seams: `internal/server/login_internal_test.go` (rendered login fragment) and
`internal/server/assets_test.go` (served stylesheet/help page). Write the failing assertion
first.

## Evidence

Screenshot pair (1440×900, 390×844) of `/login` in both themes, plus the help page.
