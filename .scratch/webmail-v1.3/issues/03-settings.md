# 03: settings — one form idiom, section fieldsets, per-section Save

**Type:** task
**Status:** resolved
**Blocked by:** —
**Read first:** [`../brief.md`](../brief.md) — file ownership, the `app.css` banner rule, gates.

## Context

`templates/partials/settings.html` mixes two idioms: the preferences form is a flat list of
`<p class="settings-field">` rows with one Save at the bottom, while each identity is its own
form with the label wrapping the input and a separate `fieldset`-free block for "Add
identity". The save scope is unclear — a reader cannot tell whether "Save settings" also
saves the identities (it does not). The identity errors already carry
`aria-describedby`/`aria-invalid` from v1.2/04 and must keep doing so.

The decision (spec decision 3) is **per-section Save**: the preferences form and each
identity form keep their own submit button inside its fieldset. No endpoint changes.

## Work

**Markup (`templates/partials/settings.html`)**

- Preferences: wrap the preference rows in `<fieldset><legend>Preferences</legend>`; keep
  every `id`, `name`, `value`, `required`, the timezone `<datalist>` and the existing
  `Saved`/`Error` status nodes. The submit stays inside the fieldset and reads
  "Save preferences".
- Identities: wrap each existing identity form in `<fieldset>` with a legend naming the
  address (fall back to "Send-as identity" while it has no address). Keep the hidden
  `identity_id`, every `name=`, `ErrorAttr`, the error node's `id` and the delete-confirm
  link. The submit reads "Save identity".
- Add-identity: same fieldset shape, legend "Add a send-as identity", submit "Add identity".
- Use consistent label placement within settings: labels above their fields (the
  `.settings-field` column already does this); stop wrapping inputs in the identity labels
  so the error association stays explicit via `aria-describedby`.
- Preserve `hx-post`/`hx-target="closest .settings"`/`hx-swap="outerHTML"` on every form and
  `data-focus-after-swap` on the outer section; the v1.2 focus and announcement hooks must
  still fire.

**CSS (`static/app.css`, settings region)**

- Under `/* == surface: settings == */` beside `.settings-field`: style
  `.settings fieldset` as a panel (surface, `1px solid var(--border)`, radius, padding) with
  a real legend; give each section form a `max-width` of about `30rem`; keep the primary
  action to one per section. Make the preferences Save sticky at the bottom of its section
  (`position: sticky; bottom: 0.5rem`) so it stays reachable on a tall form, and give it
  `class="btn-primary"`; identity Save buttons stay secondary.
- Do not restyle `.confirm-delete` or the delete link; v1.2 owns that fragment.

## Acceptance criteria

1. Every group is a `fieldset` with a non-empty `legend`; the page reads as one form idiom
   with labels above fields.
2. Each section saves independently: saving preferences does not post identities and vice
   versa; the preference Save is sticky within its section and is the only primary button.
3. Identity validation still associates its error with the right field (`aria-describedby`,
   `aria-invalid`), and the delete-confirm link still reaches the confirmation fragment.
4. The page still announces a save into the polite region and moves focus after a swap where
   the trigger was replaced (v1.2/04 tests pass).
5. New render tests assert the fieldsets/legends, the button labels and their order; the
   existing identity and settings tests pass with the new markup.
6. `gofmt -l .`, `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `go test ./...` pass; the
   contrast gate stays green and no palette token changes.

## Tests (drive with `tdd`)

Seams: the rendered settings fragment via `internal/server/settings_internal_test.go` and
`internal/server/identity_internal_test.go`; the served stylesheet via
`internal/server/assets_test.go` for the settings section. Write the failing assertion first.

## Evidence

Screenshot pair (1440×900, 390×844) of the settings page scrolled to show two sections and a
section Save.
