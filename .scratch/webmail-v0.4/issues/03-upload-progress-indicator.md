# 03: Replace compose upload progress with an htmx indicator

**Type:** task
**Blocked by:** 02
**Status:** open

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

- [ ] `grep -rn upload-progress` returns nothing.
- [ ] The compose form shows an in-flight indicator while a multipart
      draft/send request is running.
- [ ] Rendered-markup test updated/added.
- [ ] `gofmt -l .` empty; `go build ./...`, `go vet ./...`, `go test ./...` pass.
- [ ] Browser smoke: composing with an attachment shows the indicator, then it
      clears on response.

## Comments
