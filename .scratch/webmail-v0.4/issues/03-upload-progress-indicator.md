# 03: Replace compose upload progress with an htmx indicator

**Type:** task
**Blocked by:** 02
**Status:** resolved

**What to build:** the granular upload `<progress>` bar cannot survive the move
to htmx 4 (`htmx:xhr:progress` is gone with the fetch port; 4.0 has no drop-in
progress event, and browsers expose no upload-progress event for `fetch`).
Decision taken: **drop granular progress** and show an indeterminate request
indicator instead.

- Remove the `<progress id="upload-progress">` element from
  `templates/partials/compose.html` and any leftover markup/ARIA in
  `static/app.css`.
- Add an htmx indicator to the compose form (e.g. a
  `<p class="compose-uploading htmx-indicator" role="status">Sending…</p>`)
  shown while the multipart compose request is in flight, using the existing
  `htmx-indicator`/`htmx-request` mechanism. The form already posts
  `enctype="multipart/form-data"`, so attachment uploads are covered by the same
  request lifecycle.
- Add the minimal CSS needed; reuse the existing indicator pattern in
  `static/app.css` (`htmx-request .htmx-indicator`).

Drive with the `tdd` skill. Assert the rendered compose markup in
`internal/server/compose_internal_test.go` (or the relevant test): the progress
element is gone and the indicator is present.

**Acceptance criteria:**

- [x] `grep -rn upload-progress templates/ static/ internal/` returns nothing.
- [x] The compose form shows an in-flight indicator while a multipart
      draft/send request is running (verified from the htmx 4 bundle's `:inherited`
      resolution and the existing `htmx-request`/`htmx-indicator` CSS).
- [x] Rendered-markup test updated/added.
- [x] `gofmt -l .` empty; `go build ./...`, `go vet ./...`, `go test ./...` pass.
- [ ] Browser smoke — deferred to ticket 05.

## Resolution (2026-10-11)

Implemented in `c59b4a3`, merged to `v0.4` in `7149a3b`. Replaced the inert
`<progress id="upload-progress">` with
`<p id="compose-uploading" class="compose-uploading htmx-indicator" role="status">Sending…</p>`
plus `hx-indicator:inherited="#compose-uploading"` on the form, so the Send
button (which owns its own `hx-post`) also shows it — the explicit-inheritance
pattern from ticket 02's `filters.html`. `static/app.css` reuses the existing
indicator rules; the test asserts the new markup and the absence of `<progress`.

Independent review (`glm-5.3-flash`, fresh context): **OK with notes** — the
reviewer verified `hx-indicator:inherited` self-application and descendant
resolution against the vendored 4.0 bundle's `#E` resolver, and confirmed the
CSS selector geometry. Two P2s: (1) the "Sending…" copy also fires on the 3s
draft autosave — **accepted as-is**, the ticket's example markup specifies that
copy; (2) ticket status bookkeeping — resolved here.

Merged gate: `gofmt` clean, build/vet, full `go test ./...` (incl. integration)
green; `grep -rn upload-progress templates/ static/ internal/` empty. Browser
smoke is ticket 05's.

## Comments
