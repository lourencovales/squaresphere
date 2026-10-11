# 04: Adopt htmx 4 swap-all error responses

**Type:** task
**Blocked by:** 02
**Status:** resolved

**What to build:** htmx 4 swaps every response except 204/304, so 4xx/5xx bodies
now reach the DOM. Adopt that (drop the transitional `noSwap` parity config from
ticket 02) and make the error bodies correct swap content instead of plain text.

1. **Remove** the `TODO(ticket 04)` `htmx-config` `noSwap` meta from
   `templates/base.html`, returning to the 4.0 default.
2. **Render fragments, not plain text, on htmx-reachable error paths.** Audit
   the `http.Error(w, "...", 4xx/5xx)` sites and convert the ones an htmx
   request can reach to an error fragment. Existing fragment:
   `templates/partials/error.html` (`{{define "error"}}`). This includes the
   CSRF-failure 403s (`actions.go`, `calendar.go`, `compose.go`, `contacts.go`,
   `filters.go`, `settings.go`), the 500s, and the recover middleware
   (`internal/server/middleware.go`). Prefer a section-appropriate fragment
   where the generic error is wrong; the generic fragment is acceptable as a
   floor.
3. **Use `hx-status` where a code needs different targeting**, e.g.
   `hx-status:422="target:#..."` for validation errors, rather than one global
   behavior. Only add where a target genuinely differs; do not over-engineer.
4. **Verify the login-error path.** `loginError` renders the login fragment with
   a 4xx status; under htmx 2.0.4 it was not swapped, under 4.0 it is — confirm
   the rendered fragment is the intended swap target and add a regression test.
5. **Non-htmx requests unchanged**: they still get the full page with the error
   status.

Drive with the `tdd` skill. Tests: for an htmx request the response body is the
rendered fragment (not plain text) with the expected status; for a non-htmx
request the full layout is returned.

**Acceptance criteria:**

- [x] No `http.Error` plain-text body remains on an htmx-reachable error path
      (each remaining one — `part.go`'s browser resource fetches and the two
      render-failure fallbacks — is justified in a comment).
- [x] The `noSwap` meta is gone; `grep -rn noSwap templates/` returns nothing.
- [x] Login-error and CSRF-error paths have regression tests asserting the
      fragment body + status for htmx requests and the full page otherwise.
- [x] `gofmt -l .` empty; `go build ./...`, `go vet ./...`, `go test ./...` pass.
- [ ] Browser smoke — deferred to ticket 05.

## Resolution (2026-10-11)

Implemented in `e54c757` with P2 follow-ups in `6fd5d93`, merged to `v0.4` in
`54de8ed`. Removed the transitional `noSwap` meta and converted the
htmx-reachable `http.Error` bodies to rendered fragments: a new `renderError`
generic floor (`error.html` gained an optional `Message`), section-appropriate
fragments where clearer (`renderComposeStatus`, `renderMessageStatus` for the
load-images 403), and `part.go` left plain-text with a justifying comment
(browser `<img>`/download fetches, never htmx). `hx-status` deliberately not
added — no error path needs a target different from its success target.

Independent review (`glm-5.3-flash`, fresh context): **OK with notes** —
verified every htmx-reachable 4xx/5xx path renders a fragment (exhaustive over
`internal/server/`), the render-failure fallback is safe against
header-after-write, and the new tests exercise real handlers with inverse
assertions. Two P2s fixed in `6fd5d93` (add a positive render assertion so
`TestBaseDoesNotPinNoSwap` cannot pass vacuously; document `renderError`'s
pre-write contract) and **re-verified OK**.

Merged gate: `gofmt` clean, build/vet, full `go test ./...` (incl. integration)
green; `grep -rn noSwap templates/` empty. Browser smoke is ticket 05's.

## Comments
