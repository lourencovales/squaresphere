# 04: accessibility mechanism

**Type:** task
**Status:** open
**Blocked by:** `03` (both edit `static/app.css`; 03 moves the control rules)
**Read first:** [`../brief-phase-b.md`](../brief-phase-b.md) — decisions 1–4, 6, 7.

## Context

The review's B1 was overstated and this ticket works from the corrected version: **24
`role="status"`/`role="alert"` nodes already exist** (`message-list.html:8-10`,
`settings.html:5`, `calendar.html:4-6`, `filters.html:9-11`, `contacts.html:4-5`,
`compose.html:55-66`, `login.html:4`). What is missing is a region that exists *before* the
content changes, which is what the live-region spec asks for; everything else relies on a
freshly inserted node.

Genuinely absent, verified by grep: `aria-describedby`, `aria-invalid`, `aria-expanded`,
`aria-busy` (zero occurrences). Focus loss is narrower than reported — htmx 4 restores focus to
an element whose `id` survives a swap, so it breaks only where the **trigger itself** is inside
the replaced fragment (pager links, settings save, filters save, search submit).

Three destructive actions are unguarded: message `Delete` (`message.html`), contact `Delete`
(`contacts.html:32`), send-as identity `Delete` (`settings.html:64`).

## Work

1. **Persistent announcer.** In `templates/base.html`: one polite region and one assertive
   region, both present from first paint and empty. New `static/ui.js` (deferred, beside
   `nav.js`): on `htmx:after:swap`, find `[role="status"]`, `[role="alert"]` and `.saved` nodes
   in the swapped content and mirror their text into the right region, then clear it on the next
   swap. Skip the announcer's own children. No server changes; no `HX-Trigger`.
2. **Confirmations, server-rendered.** Add `GET` confirm routes returning a fragment into the
   pane — `/mail/message/delete/confirm`, `/contacts/delete/confirm`,
   `/settings/identities/delete/confirm` — each showing what will be deleted with a Confirm
   button (the existing `POST`) and a Cancel link. The current `Delete` buttons become links to
   the confirm route; with JS off they still work as plain links. Confirm headings get the
   focus hook from item 3.
3. **Focus after a swap that replaces its trigger.** Give swapped targets a
   `data-focus-after-swap` marker and have `ui.js` move focus to the region's heading (or `#main`)
   on `htmx:after:swap` when the trigger is no longer connected. Do **not** add a global hook to
   every swap — measure first and fix the four known cases.
4. **Field-level errors where identifiable.** `aria-describedby` + `aria-invalid` on: identities
   (display name / from address), compose recipients, search dates, contact fields. Login keeps
   its single generic `role="alert"` — no per-field association there, by design.
5. **Calendar colour filter** (`calendar.html`): wrap the checkbox in `<fieldset><legend>`, keep
   the dot as decoration, give the checkbox a text label.
6. **Remove the duplicate "Keyboard shortcuts" `<details>` block** at the bottom of the mail
   surface; the app-bar link to `/help` stays.
7. **ADR-0016 correction section**: B5 retracted (controls had no border rule at all; the UA
   border passes), B1 restated (24 nodes exist; persistence is what is missing), B2 narrowed
   (htmx 4 restores focus by id).

## Do not

- Do not add `aria-busy` (decision 4), and do not add `aria-expanded` where the control is a
  native `<details>` — the disclosure exposes its own state.
- Do not change the palette, the contrast gate, `manifest`, `theme-color` or icons.
- Do not touch `compose.html` layout, `settings.html` layout, or `calendar.html` layout beyond
  the fieldset in item 5 — those are phase-C tickets.

## Acceptance criteria

- With `prefers-color-scheme` either way and at 390×844 and 1440×900: deleting a message,
  a contact and an identity each lands on a confirm view first; cancelling returns without
  deleting; the same links work with JavaScript disabled (checked by loading the confirm route
  directly).
- Announcing: a settings save, a search with no results, a filter save and a delete each put
  their message text into the persistent polite region (assert by reading the region's
  `textContent` in the browser after the swap), and an error lands in the assertive region.
- Each of the four focus-loss cases lands focus on the swapped region's heading; a folder switch
  does **not** move focus (the trigger survives).
- Identity, compose-recipient, search-date and contact-field errors expose
  `aria-describedby` pointing at the message id, and `aria-invalid="true"` on the field; login's
  alert is unchanged.
- The calendar colour filter is a `fieldset` with a `legend` and a text label.
- "Keyboard shortcuts" appears once on `/mail`.
- ADR-0016 carries the corrections section.
- `gofmt -l .`, `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `go test ./...` pass, with new
  handler tests for the three confirm routes.

## Verification notes

No axe-core in this repo (no npm); the checklist above is the gate, plus the browser assertions
by `textContent`/`document.activeElement`. Reseed INBOX after `go test ./...`.
