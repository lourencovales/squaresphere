# 02: compose — a field grid, a real primary action, a styled attachment input

**Type:** task
**Status:** resolved
**Blocked by:** —
**Read first:** [`../brief.md`](../brief.md) — file ownership, the `app.css` banner rule, gates.

## Context

`templates/partials/compose.html` is a flush vertical form: every label sits above its field
with the same weight, Subject is as narrow as To, the textarea is `rows="12"` with no visual
dominance, and both submit buttons are bare `<button>` elements — Save draft comes first and
so reads as the primary action. The attachment input is an unstyled
`<input type="file" multiple>`.

The autosave contract is not up for change: `hx-trigger="submit, input delay:3s"`, the
`compose.js` before/after request guards, the `X-Webmail-Composing` header, every `name=`
and the `formaction="/compose/send"` on Send. The v1.2 field-error reflection
(`data-error-for` on `#compose-error`) must keep working.

## Work

**Markup (`templates/partials/compose.html`)**

- One form idiom with a label/field grid: To / Cc / Bcc / From rows on a shared column
  rhythm; Subject spans the full width; the message textarea spans the full width with a
  minimum height of `40vh` (keep `rows="12"` as the no-CSS fallback).
- Keep the `compose-format` radio `fieldset`/`legend`.
- Attachments: keep `<input type="file" multiple>` and its label/hint. Mark the input
  `data-compose-files` and add an empty `<ul class="compose-file-list" data-compose-file-list>`
  after it.
- Actions: Send becomes the primary (`class="btn-primary"`), Save draft becomes secondary
  (a real class, not inline styling). **Save draft comes first in DOM and visual order; Send
  sits to its right with the accent fill.** That keeps implicit submission (Enter in a field)
  on Save draft instead of sending the message, and keeps the keyboard focus order identical
  to the visual order. Keep the posting targets, `formaction`, `hx-disable` and the status
  region exactly.

**Script (`static/compose.js`)**

- On `change` of `[data-compose-files]`, render the selected names into
  `[data-compose-file-list]` as `<li>` rows, with the count when more than one. Guard for
  the element's absence (the script is loaded on every page) and use DOM construction, not
  `innerHTML`. No drag-and-drop handlers.

**CSS (`static/app.css`, compose region)**

- Under `/* == surface: compose == */` beside the existing compose rules: the grid, the
  full-width subject and textarea, the attachment control styled from
  `--surface-muted`/`--border-control`/`--radius`, and `::file-selector-button` styled as a
  secondary control. The file list is a compact list of file names with muted metadata.
- Leave the shared `input`/`button` element rules alone apart from what the compose section
  needs; do not change the palette or `--border-control`.

## Acceptance criteria

1. At 1440×900 the fields align on a shared label/field grid, Subject and the textarea are
   full width, and the textarea is at least `40vh` tall.
2. Save draft is visibly secondary and comes first in both DOM and visual order; Send is the
   accent-filled primary to its right. With CSS off both still post to their existing routes,
   and Enter in a field still activates Save draft (never Send).
3. Choosing one or more files lists their names; choosing none leaves the list empty. With
   JS off the native input still works.
4. Autosave still fires on input after 3s, Send still prevents a later draft save, and the
   composing header is still sent.
5. Existing compose render tests pass; new tests cover the actions' classes/order, the
   attachment hooks and the file-list markup; `compose.js` is not inlined.
6. `gofmt -l .`, `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `go test ./...` pass; the
   contrast gate stays green.

## Tests (drive with `tdd`)

Seams: the rendered compose fragment via `internal/server/compose_internal_test.go`, and the
served script/stylesheet via `internal/server/assets_test.go` (presence of the compose
section and the file-list hook). Write the failing assertion first.

## Evidence

Screenshot pair (1440×900, 390×844) of a reply draft with a subject, body and two chosen
files. Reseed INBOX first if the suite ran.
