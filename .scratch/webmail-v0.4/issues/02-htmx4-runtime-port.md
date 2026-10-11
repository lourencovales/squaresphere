# 02: Port the vendored runtime to htmx 4.0.0 (parity release)

**Type:** task
**Blocked by:** 01
**Status:** open

**What to build:** swap the vendored htmx bundle from 2.0.4 to 4.0.0 and apply
the mechanical 4.0 renames, with behaviour held at 2.x parity so this ticket is
independently shippable. The deliberate behaviour change (swap-all error
responses) is ticket 04, not here.

1. **Vendor htmx 4.0.0.** Replace `static/htmx.min.js` with
   `htmx.org@4.0.0/dist/htmx.min.js` (no CDN at runtime, per ADR-0006). Fetch
   from `https://unpkg.com/htmx.org@4.0.0/dist/htmx.min.js` (or the jsdelivr
   equivalent) and verify against the published SRI for `htmx.min.js`:
   `sha384-BvJpBiO8Kh31EqtJe5DRIeWrHWnCGkwytKs9NKFi86Hhw96dEqdEMzZDeK9iEGTc`.
   Record the version, source URL, and sha256 in `docs/frontend.md`.
2. **Rename the attribute.** `hx-disabled-elt` → `hx-disable` in
   `templates/partials/compose.html` (2 occurrences; values `find button` and
   `this` are valid 4.0 `hx-disable` values). There is no suppression-role
   `hx-disable` in the tree to rename to `hx-ignore`. Update the assertion in
   `internal/server/compose_internal_test.go`.
3. **Rename events and rewire detail to `ctx`** (`htmx:phase:action`):
   - `static/compose.js`:
     - `htmx:configRequest` → `htmx:config:request`; set the composing header at
       `event.detail.ctx.request.headers["X-Webmail-Composing"]`.
     - `htmx:beforeRequest` → `htmx:before:request`; read the path from
       `event.detail.ctx.request.action` (normalise with
       `new URL(action, location.href).pathname`) and keep the cancel when it is
       `/compose/draft` and the form is marked sent.
     - `htmx:afterRequest` → `htmx:after:request` (both listeners); treat
       success as `event.detail.ctx.response.status < 400`, read the path from
       `ctx.request.action`.
   - `static/message-frame.js`: `htmx:afterSwap` → `htmx:after:swap`.
   - `static/keyboard.js`: no change.
4. **Remove the now-dead upload-progress listener.** `htmx:xhr:progress` is
   removed by the fetch port; under 4.0 it never fires. Delete the listener and
   the `<progress id="upload-progress">` wiring from `compose.js`. The UX
   replacement is ticket 03; leave the progress element/markup for 03 to replace
   so the diff stays attributable.
5. **Transitional parity config.** Add
   `<meta name="htmx-config" content='{"noSwap":[204,304,"4xx","5xx"]}'>` to
   `templates/base.html` with a `TODO(ticket 04)` note, so the plain-text
   `http.Error(403/500)` paths are not swapped into the UI before ticket 04
   converts them to fragments. 4.0's default is swap-all; this is the temporary
   2.x-parity setting and must be removed in 04.

Drive with the `tdd` skill. Add tests where the behaviour is testable in Go
(the renamed attribute is asserted today; event-listener behaviour is JS and
stays a smoke check until/unless a harness is added).

**Acceptance criteria:**

- [ ] `static/htmx.min.js` reports `version:"4.0.0"`; the SRI checks out; version/source/sha256 recorded in `docs/frontend.md`.
- [ ] No `hx-disabled-elt` remains (`grep -rn hx-disabled-elt templates/ static/ internal/`).
- [ ] No old camelCase htmx event names remain in `static/` (excluding the bundle).
- [ ] `npx htmx.org@4.0.0 upgrade-check -- .` reports no issues outside intentional ones.
- [ ] `gofmt -l .` empty; `go build ./...`, `go vet ./...`, `go test ./...` pass.
- [ ] Browser smoke: compose autosave/send guard still works, message pane rebinds frames after swap, compose disables its buttons in flight.

## Comments
