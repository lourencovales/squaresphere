# 01: message view — one-line headers, one action row, a 72ch measure

**Type:** task
**Status:** resolved
**Blocked by:** —
**Read first:** [`../brief.md`](../brief.md) — file ownership, the `app.css` banner rule, gates.

## Context

`templates/partials/message.html` renders its headers as a four-row `<dl>` label stack
(`From`, `To`, `Cc`, `Date`, each label above its value) and puts the whole action row
*below* the body, so Reply / Forward / Delete are off-screen on a long message. The body
has no measure: a plain-text line runs the full pane width, and the sandboxed iframe is
`width: 100%` with no cap.

The review's P3 asks for one-line headers, collapsed recipients, a right-aligned date and a
single action row. The sheet's existing message rules end at `.message-invite-notice`
(`static/app.css` around line 335); new message rules go beside them, not at end of file.

## Work

**Markup (`templates/partials/message.html`)**

- Keep `<h2 class="message-subject" id="message-subject">` — tests and the fragment's
  `aria-labelledby` depend on it.
- Replace the label stack with compact rows: `From` value on one line; `Date` right-aligned
  on the same visual row; `To` and `Cc` inside a native `<details class="message-recipients">`
  whose `<summary>` says `To …` (and `Cc …` when present). The addresses must remain in the
  rendered HTML (tests assert them); native `<details>` keeps them accessible without JS.
  Use `<dl>` semantics if it stays honest, otherwise a list of labelled rows with
  visually-hidden labels — do not leave an unlabelled value.
- Move `<nav class="message-actions">` to just below the headers, before the body. Keep its
  `aria-label="Message actions"`, every `data-shortcut-action`, the flag form and the delete
  link to the existing confirm route.
- Give Reply `class="btn-primary"`, keep Forward/Reply-all as secondary links, and give the
  Delete link `class="btn-danger"` (the existing class is transparent ink on the surface, so
  it reads as destructive without competing with Reply).
- Do not change `message-body.html`: `TestMessageViewFrameFallback` / `frameOpenTag` assert
  the exact iframe opening tag.

**CSS (`static/app.css`, message region)**

- Under `/* == surface: message == */`, style `.message-headers`, `.message-meta`,
  `.message-recipients` and `.message-actions` as a single compact block: one line per row,
  date flush right, actions in one wrapping flex row with a gap.
- `.message-body` (the `<pre>`) gets `max-width: 72ch` and `overflow-x: auto`; it keeps
  `white-space: pre-wrap`. `.message-body.message-html` gets `max-width: 72ch` while
  keeping its current `width: 100%`, height and border.
- No rule may reach inside the iframe document; do not touch `srcdoc` or the sanitizer.

## Acceptance criteria

1. At 1440×900 a plain-text message's body is at most `72ch` and the action row is visible
   without scrolling; the iframe is also capped at `72ch`.
2. `From` is one line; the date is right-aligned; `To`/`Cc` are expandable and their
   addresses remain in the HTML.
3. At 390×844 the header and action row wrap without horizontal overflow and every control
   keeps a ≥3.0 boundary (`--border-control` on the surface).
4. With JS off the details still expand, Reply/Forward/Delete still work as links, and the
   delete link still reaches the server-rendered confirmation.
5. Existing tests that assert the subject, addresses, date, body and iframe tag still pass;
   new tests cover the one-line meta markup, the action-row position and the classes.
6. `gofmt -l .`, `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `go test ./...` pass; the
   contrast gate and accessibility tests are untouched and green.

## Tests (drive with `tdd`)

Seams: the rendered message fragment via `internal/server/message_internal_test.go` (server
render), and the served stylesheet via `internal/server/assets_test.go` (rule presence).
Write the failing assertion first. Test names should speak the domain: one-line headers,
actions before body, measure token.

## Evidence

After review, add a screenshot pair (1440×900 and 390×844) of an opened message with a long
plain body and one with an HTML body; reseed first (`scripts/seed-mail.sh test1`).
