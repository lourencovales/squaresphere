# 04: Adopt htmx 4 swap-all error responses

**Type:** task
**Blocked by:** 02
**Status:** open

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

- [ ] No `http.Error` plain-text body remains on an htmx-reachable error path
      (or each remaining one is justified in a comment/test).
- [ ] The `noSwap` meta is gone; `grep -rn noSwap templates/` returns nothing.
- [ ] Login-error and CSRF-error paths have regression tests asserting the
      fragment body + status for htmx requests and the full page otherwise.
- [ ] `gofmt -l .` empty; `go build ./...`, `go vet ./...`, `go test ./...` pass.
- [ ] Browser smoke: trigger a login failure and a CSRF failure; the UI shows
      the error fragment rather than raw text or a blank pane.

## Comments
