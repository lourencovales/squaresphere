# 06: Dialog guard primitive

**Status:** resolved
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

## Comments

**Premise re-derived against the templates: there is exactly one `<dialog>`.** A parse-tree walk of
every template finds one `<dialog>` start tag, the help dialog
(`templates/partials/keyboard-help-dialog.html`). The ticket also names "the mail confirmations, the
folder picker"; neither is a dialog in this app. The confirmations (contact, filter, calendar, message,
bulk, settings, identity, compose discard) are `<section class="confirm-delete">` views that *replace*
what they act on through an htmx swap, and `DESIGN.md` ("Confirmation view") says so deliberately: "It
is a view, not a dialog: no overlay, no focus trap, and the same links work with JavaScript disabled."
The folder picker is `<form class="filters-picker">` inside `templates/partials/filters.html`. There is
also no `[role="menu"]` portal to port Aerion's second check for. So the *primitive* is generic
(attribute-driven; it counts any marked element) while the *attribute* appears on the one real modal
today — converting the confirmation views into modals would be a redesign of DESIGN.md's stated
interaction model, and is not built here. `TestEveryDialogInTemplatesIsGuarded` (a walk of the parsed
template trees, not a grep of the rendered page) makes the second dialog to arrive fail `go test`
instead of slipping through review; the entry point for a non-native modal is
`window.webmail.dialogs.open(el)` / `close(el)`, since a plain element fires no `toggle` event.

**"Background reloads" in this app is one thing: the htmx long poll.** `templates/partials/realtime.html`
renders `#realtime` with `hx-trigger="load"`, `hx-swap="outerHTML"`, and the server answers a mailbox
change with a re-armed poller plus out-of-band swaps of `#message-list` and `#folder-list`. That is the
only background refresh (there is no polling fallback: the request blocks until an event, the timeout,
or disconnect), and the compose case is already gated server-side through `X-Webmail-Composing`. It is
also the swap the ticket is worried about: it replaces rows far from the poller while a modal is open.

**Deferral is not possible after the response arrives, so the ticket's fallback was implemented.**
htmx applies an answer by swapping the poller element; there is no "hold this response" hook. The
poller therefore default-prevents `htmx:before:swap` for its own answer while the count is non-zero —
which cancels the whole answer, out-of-band tasks included — and re-issues the same request (through
`htmx.ajax`, against the poller's own markup) when the count returns to zero. Cost, stated honestly: an
event that arrives while a modal is open is not queued; the answer is dropped, and because the swap
was cancelled no poll is left in flight, so nothing can re-arm it on its own — the list stays stale
until a dialog closes and `rearm()` re-issues the request through `htmx.ajax`. The server has already
reconciled its cache before rendering the answer, so the cache stays right — it is the render that is
held back. This is the same trade the existing compose path makes.

**The runtime behaviour is unproven by `go test`.** There is no JS harness in this repo, so the tests
are source assertions over the bytes the server serves plus one template parse: they pin the counter,
the event, the attribute, the keyboard gate and the poller's cancel-then-re-request, not that a modal
really stops a key or really holds a swap. A `tools/browser-smoke` check (open the help dialog, publish
a change, assert the list did not re-render under it) is the follow-up if the maintainer wants it
proven rather than wired.

**One scope note for the maintainer, not widened here.** `static/sw.js`'s `SHELL_ASSETS` precache list
does not carry `dialog-guard.js` (it already omits `selection.js`, `ui.js`, `nav.js` and `toast.js`).
`static/keyboard.js` reads a missing guard as "no dialog open", which is exactly the pre-ticket
behaviour, so an offline cached page is no worse than it was; adding the script to the shell list is a
one-line follow-up if that matters.

## Implementation

- `static/dialog-guard.js` (new): `window.webmail.dialogs` with `open(el)`, `close(el)`, `active()`,
  `count()`; a `Set` of open elements that doubles as the counter (idempotent, so it cannot go
  negative); `webmail:dialog-count` dispatched on `<body>` with `{count}` when the count crosses zero
  in either direction; `[data-dialog-guard]` binding on `DOMContentLoaded` and `htmx:after:swap`,
  driven by the native `toggle` event (the browser's own open/close report for every way in and out, so
  no element method is patched), and a `sync()` that re-derives the count from the document at load and
  after each swap, so a dialog that arrives open or leaves without closing cannot leave the counter
  stuck.
- `static/keyboard.js`: `dialogsActive()` asks the guard; the keydown gate is now asked once per event
  (`if (dialogsActive() && key !== "Escape" && key !== "?") return;`) in place of the help-dialog-only
  early return, and `destructiveRefused()` consults the same counter instead of scanning
  `dialog[open]`, so the file holds no per-keystroke DOM scan. The Escape ladder's first rung is still
  keyed to the help dialog itself (another modal owns its own Esc). Header comment updated.
- `templates/partials/keyboard-help-dialog.html`: the `<dialog>` carries `data-dialog-guard`.
- `templates/base.html`: loads `/static/dialog-guard.js` before `keyboard.js` and `/static/realtime.js`
  after it.
- `static/realtime.js` (new): listens for `webmail:dialog-count`, default-prevents the poller's own
  `htmx:before:swap` while a modal is open, records that an answer was cancelled, and re-requests it
  once the count is back to zero. No template change was needed: the poller is its own marker
  (`#realtime`) and the re-request reads its own `hx-get`.
- `internal/server/dialog_guard_internal_test.go` (new): `TestDialogGuardScriptServesTheCounter`
  (served bytes, load order, zero-crossing both ways, no per-key scan), `TestKeyboardScriptUsesTheDialogGuard`
  (the counter is asked, the bespoke gate is gone, the gate precedes the switch and does not
  preventDefault, Esc keeps its help rung), `TestEveryDialogInTemplatesIsGuarded` (parse-tree walk over
  every template, failing if the walk finds nothing), `TestRealtimePollerHoldsSwapsWhileADialogIsOpen`.
- Updated the two existing pins this supersedes: `TestKeyboardScriptYieldsToOpenHelpDialog` →
  `TestKeyboardScriptYieldsToOpenDialog` (new gate string), and `TestKeyboardScriptRefusesDestructiveKeysWhileOwned`
  (`dialogsActive()` in place of `querySelector("dialog[open]")`); `TestMailPageRendersShortcutHelpDialog`
  gained the new attribute in its pinned start tag.

Scoped gate (per the lane brief; the parent runs the full serial suite):
`go build ./... && go vet ./... && go test ./internal/server/ ./internal/web/` — all pass. Two
mutations were checked red: dropping `data-dialog-guard` from the dialog template, and restoring the
old help-dialog-only gate.

