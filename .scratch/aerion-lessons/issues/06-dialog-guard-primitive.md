# 06: Dialog guard primitive

**Status:** open
**Type:** task
**Blocked by:** (none)

Our key handling has one guard and it is the wrong shape: `isTyping(el)`
(`static/keyboard.js:37-42`) checks whether focus is in a text field, and the dispatcher
returns early only when *the help dialog specifically* is open
(`keyboard.js:244-250`, via `helpDialog()`). Nothing else in the app knows a modal is
open. Consequences:

- a confirm dialog, a picker or a menu opened from the mail surface does not stop the
  page-level shortcuts underneath it;
- background refreshes (the realtime long-poll swap, `templates/partials/realtime.html`)
  keep replacing rows underneath an open dialog, so the dialog acts on a stale target;
- each new dialog that cares has to add its own `if (dialog && dialog.open) return`,
  which is the per-component `stopPropagation` chain we specifically do not want
  (`../../aerion-ui-verification.md` §D5).

Aerion has the primitive: a counter of open dialogs (`lib/stores/dialogGuard.ts`) that
gates **both** key handling (`App.svelte:897`) and background reloads, plus a
`[role="menu"]` portal check. Their version also queries the DOM on every keystroke
(`App.svelte:889`) — that part is a defect, not a lesson; ours should be a counter the
callers increment, not a per-keystroke selector scan.

## Acceptance

- New `static/dialog-guard.js` (loaded with `keyboard.js` from `templates/base.html`)
  exposing one global object, e.g. `window.webmail.dialogs`, with
  `open(el)` / `close(el)` / `active()` returning a boolean and `count()`. It keeps a
  numeric counter plus the set of open elements, and dispatches a
  `webmail:dialog-count` CustomEvent on `<body>` when the count crosses 0 either way, so
  other scripts (the realtime poller) can pause without polling the DOM.
- `static/keyboard.js` uses it in place of the ad-hoc help-dialog early return: when
  `active()`, only `Escape` and `?`-equivalent dismissal keys pass (the behaviour the
  current comment at `:245-250` documents), and the check runs once per event, not per
  branch.
- Every `<dialog>` in `templates/` that is a real modal opens/closes through it — the
  mail confirmations, the help dialog, the folder picker — by a small `data-dialog-guard`
  attribute that the script binds on `DOMContentLoaded` plus htmx `afterSwap`, so newly
  swapped dialogs register without template-specific JS.
- The realtime poller (`templates/partials/realtime.html` / its script) listens for
  `webmail:dialog-count` and does not apply a swap while a dialog is open: it defers
  until the count returns to zero. Recorded in `## Comments` if the long-poll
  implementation makes deferral impractical — the fallback is to re-request, never to
  swap under a modal.
- Tests, given there is no JS test harness: `internal/server/assets_test.go`-style source
  assertions that (a) `dialog-guard.js` is served and contains the Counter + event, (b)
  `keyboard.js` calls `webmail.dialogs.active()` and no longer contains the bespoke
  `dialog.open` early return, (c) every `<dialog` in `templates/` carries
  `data-dialog-guard`, in a template-parse test rather than a grep of the rendered page.
  State the limitation honestly in `## Comments`: the runtime behaviour is browser-only
  and unproven by `go test`; a `tools/browser-smoke` check is the follow-up if the
  maintainer wants it proven.
- `go build ./... && go vet ./... && go test ./...` pass.

## Files likely touched

`static/dialog-guard.js` (new), `static/keyboard.js`, `templates/base.html`,
`templates/partials/*.html` (dialogs gain the attribute),
`templates/partials/realtime.html`, `internal/server/assets_test.go` or a new
`internal/server/dialog_guard_internal_test.go`.
