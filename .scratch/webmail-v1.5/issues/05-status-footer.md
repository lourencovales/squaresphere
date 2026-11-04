# 05: minimal online/offline status footer

**Type:** task
**Status:** resolved
**Blocked by:** —
**Read first:** [`../spec.md`](../spec.md), `templates/base.html`, `static/ui.js`, `static/pwa.js`

## Context

Sync and send are asynchronous, but the only status surfaces are per-pane:
`Loading messages…`, `Syncing… N of M`, and the compose status. When the network
drops, the page looks normal until a request fails. The PWA already has an
offline shell (`static/offline.html`, `static/sw.js`) but the document does not
say whether the browser is online.

v1.5 keeps this deliberately small: one footer line, online/offline only. Last
sync and pending sends are v1.6.

## Work

- Add a footer to `templates/base.html` after `</main>` and outside every htmx
  target, so a swap cannot remove it:
  `<footer class="app-footer"><p id="connectivity" class="connectivity" role="status" aria-live="polite">Online</p></footer>`.
- Add the smallest possible script in `static/ui.js` (preferred over a new file):
  read `navigator.onLine` on load, listen for `online` and `offline`, and set the
  text to `Online` / `Offline`. Do not poll, do not fetch, do not add an endpoint.
- Style the footer from tokens: `surface-muted` or `bg`, a one-pixel `border`
  top, `text-muted`, small type, and a safe-area inset. It is in normal flow, not
  fixed; the mobile action bar from ticket `03` is the only fixed bottom layer,
  so the footer must not compete with it.
- Do not announce every page load; the status text changes only on a
  connectivity transition. `role="status"` is enough.

## Do not

- Do not add last-sync time, pending-send counts, or a new endpoint.
- Do not use colour alone; the words carry the state.
- Do not make the footer fixed, sticky, or a toast.
- Do not intercept requests or claim offline support beyond what the service
  worker already provides.

## Acceptance criteria

- Every page renders exactly one footer outside `#main` with the current
  connectivity text.
- Toggling the browser offline updates the text to `Offline` and back to
  `Online` without a reload; the state is announced once per transition.
- The footer is readable in both themes, uses tokens, and does not overlap the
  mobile action bar or the skip link.
- No new network request is made by the footer.
- Full gate passes.

## Verification notes

Assets test: footer exists exactly once, after `#main`, and carries
`role="status"`. Browser-smoke with DevTools offline/online and a screen-reader
spot check that the change is announced once. Check the 390×844 action-bar
interaction.


## Evidence

Reviewed once. The reviewer returned PASS with two P2 notes: the ui.js test did
not assert the initial `showConnectivity()` call, and the shared smartphone
`--bulk-bar-height` reserve can under-cover if the action bar wraps taller than
3.25rem. The test gap was closed by adding the call to the assertion list; the
wrap-height risk is recorded here as a report-only follow-up shared with ticket
03 (observe it in a browser before changing the token). Supervisor gate:
`gofmt -l .` clean, `CGO_ENABLED=0 go build ./...`, `go vet ./...`,
`go test ./... -count=1` green, SQLite conformance green. The DevTools
offline/online spot check and the 390x844 screenshot were not run in the agent
VM; the wiring is pinned by tests, not by a committed browser check.
