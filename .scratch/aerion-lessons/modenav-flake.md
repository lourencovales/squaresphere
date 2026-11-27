# MODE-NAV's intermittent failure: diagnosis

**Status:** the check's readiness rule is fixed in
`tools/browser-smoke/cmd/smoke/main.go` (`checkModeNav`). A product-level window
of the same shape is recorded below and deliberately **not** changed.

## Symptom

`MODE-NAV` fails, intermittently, on the mode leg whose page the browser was
about to leave — observed on ticket 23's, ticket 26's and this closing pass's
runs. The evidence row is always the same shape:

```
FAIL MODE-NAV  clicking mail-calendar left the address bar at "/calendar" with
"mail" rendered (want "/calendar" showing "calendar"); on the page: url
"/calendar", #mail-pane holds "list-header", mode-naming elements
[mail on div#message-list.message-list]
```

The address bar names the surface that was just clicked; the pane still holds
the **mail list** — not the previous mode page, which is what a click that
never landed would leave.

## Repro

- Bare cycle, `chrome-headless-shell` on `127.0.0.1:8090` (this tree, seeded
  `test1` INBOX, 50 fixtures): login → `/mail` → for each mode link: click, wait
  for URL+mode, Back, wait for `/mail` + toolbar, repeat. **10 cycles, 0
  failures** — the race window is a single network round trip, so an unloaded
  local server almost never loses it.
- Deterministic repro: a reverse proxy in front of the app that delays **only**
  the history restore (`HX-History-Restore-Request: true`) by 500 ms, and the
  same cycle with the check's readiness rule taken at its word (click the next
  mode as soon as the URL is `/mail` and the toolbar is present). **6/6 cycles
  stuck** with `url="/calendar" mode="mail"` after waiting 1.5 s — the exact
  suite evidence.

## Cause

htmx 4's traverse handler (`static/htmx.min.js`, the `#ze` popstate/navigation
intercept) does not restore from a cache: it awaits one tick, then issues
`GET <path>` with `HX-History-Restore-Request: true` and swaps the answer into
`document.body` **asynchronously**. Meanwhile:

1. `history.back()` puts `/mail` in the address bar and the click both move.
2. `.mail-toolbar` sits **outside** `#mail-pane` (`templates/partials/mail.html`),
   so it never left the DOM when the mode link swapped the pane.
3. The check's predicate was therefore satisfied *before* the restore landed:
   `url == "/mail" && shell` was already true with the previous mode page still
   in `#mail-pane`.
4. The next click issued `GET /calendar`, which swapped the calendar into
   `#mail-pane` and pushed `/calendar`.
5. The restore's answer arrived later and swapped the whole `document.body` with
   the `/mail` page — overwriting the calendar while the address bar kept
   `/calendar`. Nothing recovers, so the check waits out its 15 s and fails.

Which request finishes last decides the outcome, so the failure needs the mail
page's own render to be slower than the clicked mode's — an IMAP-backed `/mail`
render (list page + sync/STATUS) against a CalDAV-backed `/calendar` render is
exactly that on a cold or loaded server, hence "intermittent".

## Fix (in the check)

`checkModeNav`'s Back leg now requires the **restored surface**, not just the
address bar and the shell:

```go
waitMode(ctx, 20*time.Second, func(st modeState) bool {
    return st.URL == "/mail" && st.Shell && st.Mode == "mail"
})
```

`#main [data-mode]` names the surface on screen, and before the restore lands it
is the mode page that was just left — so `mode == "mail"` is only true once the
restore has swapped. Re-run against the 500 ms-delaying proxy: **6/6 cycles
pass**. Nothing in the product changed.

## Residual product window (not fixed here)

The same ordering is reachable by a person: Back, then a mode link within the
restore's round trip. The result is the address bar naming a surface the page is
not showing, which then survives a reload only by accident (the URL is the newer
one). It is a narrow window — bounded by one `/mail` render — and it needs a
product-level decision, not a harness one: either htmx's restore request must be
aborted by a newer htmx request on the same target, or the mode links must not
push a path while a restore is in flight. Recorded here so the next pass can
choose; the check now waits for the restore instead of racing it.
