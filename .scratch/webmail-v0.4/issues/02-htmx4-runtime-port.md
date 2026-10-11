# 02: Port the vendored runtime to htmx 4.0.0 (parity release)

**Type:** task
**Blocked by:** 01
**Status:** resolved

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

- [x] `static/htmx.min.js` is htmx 4.0.0; the SRI/sha256 check out; version/source/sha256 recorded in `docs/frontend.md` (the bundle reports `version="4.0.0"`).
- [x] No `hx-disabled-elt` remains.
- [x] No old camelCase htmx event names remain in `static/` (excluding the bundle).
- [x] `npx htmx.org@4.0.0 upgrade-check -- .` findings are all intentional or confirmed false positives (classified in Comments).
- [x] `gofmt -l .` empty; `go build ./...`, `go vet ./...`, `go test ./...` pass (supervisor-run after review).
- [ ] Browser smoke — deferred to ticket 05's smoke checklist.

## Comments

Implemented. Vendored htmx 4.0.0 (`static/htmx.min.js`; sha256
`e484d9171a9db30a39c8f16e3d709d4137f3211c659f8e6125816635033d593f`, SRI
verified). Note: the 4.0.0 bundle reports `version="4.0.0"` (equals, not the
`version:"4.0.0"` quoted in the acceptance criteria).

`npx htmx.org@4.0.0 upgrade-check -- .` findings (all classified):

- **Inheritance regression (fixed).** The checker found a real 4.0 inheritance
  break in `templates/partials/filters.html`: the `.filters-form`
  (`hx-target="#filters" hx-swap="outerHTML"`) has descendant submit buttons at
  lines 91/92/97 with `hx-post="/filters/build"` (×2) and
  `hx-post="/filters/check"` but no own target/swap, so they relied on 2.x
  implicit inheritance. htmx 4 defaults `implicitInheritance` to false, so under
  4.0 they would have swapped into the button. Fixed by adding the `:inherited`
  suffix on the form: `hx-target:inherited="#filters"
  hx-swap:inherited="outerHTML"`, plus a regression assertion in
  `internal/server/filters_internal_test.go`
  (`TestFiltersFormDeclaresInheritedTarget`). The form's own save request is
  unchanged (an element's own attribute still applies to itself).
- **8 inheritance false positives.** The checker heuristically flags any
  request descendant with no check for its own target/swap. In `calendar.html`
  (descendant line 105), `compose.html` (line 54), `contacts.html` (line 33) and
  `settings.html` (line 64) each descendant carries its own
  `hx-target`/`hx-swap`, so it never needed the ancestor's; left as-is.
- **2 intentional `[renamed-attr] hx-disable → hx-ignore`.** These are the
  compose form/Send button's deliberate 2.x-`hx-disabled-elt` → 4.0
  `hx-disable` rename (item 2). The checker cannot know the intended meaning and
  suggests the suppression-role rename; not applicable here.

## Resolution (2026-10-11)

Implemented in `e47f4b8` on `v0.4`; supervisor correction to the research
brief/map in `e375fa6`. Independent `reviewer` pass (`glm-5.3-flash`, fresh
context, different model from the implementer): **OK with notes** — no P0/P1.
The reviewer independently confirmed the 8 checker `[inheritance]` findings are
false positives (from the files, not the supervisor's spot check) and verified
the `compose.js` `ctx` rewiring against the 4.0 bundle internals
(`before:request` cancels via `preventDefault`, `after:request` uses
`ctx.response.status`, `config:request` mutates the live `ctx.request.headers`,
`after:swap` bubbles to `document.body`).

Gate run by the supervisor after review: `gofmt -l .` empty, `go build ./...`,
`go vet ./...`, `go test ./...` all green; `sha256sum static/htmx.min.js` =
`e484d917…d593f`, byte-identical to the `unpkg` 4.0.0 artifact.

One P2 from the review — `docs/frontend.md:26` still says "a stable 2.x line" —
is **dispositioned to ticket 05**, which already owns reconsidering that
rationale. Browser smoke is likewise ticket 05's.
