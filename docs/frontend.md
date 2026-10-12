# Frontend: htmx, not datastar

The UI is server-rendered with Go's `html/template` plus htmx 4.0.0, vendored
under `static/htmx.min.js` (no CDN). The server detects fragments by the
`HX-Request` header (`internal/web.IsHTMX`) and returns either a full page or
just the fragment a handler swapped in. This note records why htmx was chosen
over datastar; the decision itself is
[ADR-0006](adr/0006-htmx-server-rendered.md).

## Requirements that decide it

1. **The whole application is Go.** No client-side template engine owns state.
   The server remains the source of truth for every region of the page.
2. **Untrusted message HTML stays sandboxed.** Message bodies render inside a
   sandboxed iframe (`templates/partials/message-body.html`) with the
   message-scope CSP ([ADR-0005](adr/0005-two-csp-scopes.md),
   [ADR-0009](adr/0009-message-frame-csp-origin.md)). The less client-side
   templating the app has, the smaller the surface that can ever interpolate
   message content.
3. **Roundcube-class interactions, no SPA.** Folder switching, message-list
   pagination, search, compose status, settings, and realtime updates are all
   partial swaps or out-of-band updates — not a client-side router.
4. **Vendored, auditable, small.** The asset tree ships with the binary; there
   is no build step for the frontend and no npm dependency.

## htmx

- Fits all four: attributes on server-rendered HTML, fragment responses, OOB
  swaps, and `HX-Trigger` for client events. `HX-Request` alone distinguishes
  full page from fragment.
- The app already leans on the exact features htmx documents: `hx-get` folder
  and pagination links, `hx-post` compose/settings, `hx-swap-oob` for realtime
  mailbox changes, and a long-poll endpoint (chosen over SSE because htmx does
  not own an EventSource transport; see the note in `internal/server/realtime.go`).
- Large corpus of mail/admin-shaped examples. This note reflects the
  **2.x-era** choice; the runtime was upgraded to htmx **4.0.0** in v0.4
  ([ADR-0012](adr/0012-htmx-4-runtime.md)) with upstream declaring 2.x support
  indefinite, so the corpus rationale still holds.
- Cost: hypermedia attributes are a smaller mental model than a reactive
  runtime, but the app needs nothing more.

## Vendored runtime

- **Version:** htmx 4.0.0.
- **Source URL:** <https://unpkg.com/htmx.org@4.0.0/dist/htmx.min.js>.
- **sha256:** `e484d9171a9db30a39c8f16e3d709d4137f3211c659f8e6125816635033d593f`.
- **SRI (sha384):**
  `sha384-BvJpBiO8Kh31EqtJe5DRIeWrHWnCGkwytKs9NKFi86Hhw96dEqdEMzZDeK9iEGTc` —
  verified against the published SRI for `htmx.min.js` when vendoring.

The file ships with the binary (ADR-0006); no CDN is referenced at runtime.

## datastar

- A viable alternative: server-sent events for updates, signals for client
  state, `data-*` attributes for bindings. Its SSE model would map naturally
  onto the realtime update bus.
- Rejected for v0.1 because it is younger and has a thinner corpus of
  mail-client-shaped examples, and its signal model invites client-side state
  that this app deliberately keeps on the server. The realtime path here is a
  long poll precisely because it needs no client runtime beyond htmx.
- Revisit if the realtime surface grows past what a long poll plus OOB swaps
  handles cleanly; the server-rendered fragments would carry over either way.

## Service worker

The client is otherwise deliberately thin (ADR-0006), but v0.6 adds one
browser-side component: a service worker (`static/sw.js`, see
[ADR-0014](adr/0014-offline-service-worker.md)). It precaches the shell and
whole-page navigations so a visited page stays readable offline; it never
intercepts htmx fragments or mutations, because a fragment is an interactive
answer and a cached one would show the previous result for every click. A failed
fragment therefore surfaces as a network error, not a stale pane.

## Consequence for plugins

Because the transport is HTML fragments, a plugin contributes UI by serving a
server-rendered partial into a named container slot rather than by shipping a
client-side component. That keeps plugin UI inside the trusted server layer and
matches Roundcube's `template_container` model. See
[docs/plugins.md](plugins.md#ui-extension-design).
