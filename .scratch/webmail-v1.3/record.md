# webmail-v1.3

Closed 2026-10-26: phase C rebuilt the four remaining surfaces and the login panel on the v1.2 tokens — message
view, compose, settings, calendar, login and prose.
Full ticket bodies are in git history under `.scratch/webmail-v1.3/`.

## Decisions

Dates are the phase's recorded dates; where a decision carries none of its own, the date is
the phase close recorded in `CHANGELOG.md`.

Grill, 2026-10-26.

- 2026-10-26 — The message measure is a container rule only: `72ch` on the plain-text `<pre>` and on the iframe
  element, with no CSS injected into the sandboxed document and quoted replies keeping their inline styles.
- 2026-10-26 — Compose attachments stay a styled native file input (`::file-selector-button` plus a file-name
  list); no drag-and-drop handlers.
- 2026-10-26 — Settings keeps per-section Save, because identities already post separately and a page-level
  Save would have to rework them.
- 2026-10-26 — Reminder consent moves to settings while the pending-alarm list and the scheduler stay on the
  calendar, and the consent control must never post an empty schedule.
- 2026-10-26 — The calendar defaults to month and its toolbar is one row at desktop, wrapping deliberately at
  phone width; the agenda stays an explicit view.
- 2026-10-26 — CalDAV event colours are left as the user chose them upstream, documented as the one surface
  with third-party colour and not remapped.
- 2026-10-26 — The phase reopens neither the palette nor the control tokens: the contrast gate must stay green
  untouched.

## Superseded

The pre-review label stacks and bottom action rows, the staircase compose form, the two settings form idioms
and the calendar toolbar that wrapped into three visual rows.

## Tickets

One line per ticket, taken from its own title, `Status:` and `Type:`. Full ticket bodies, the phase's spec/map/plan and its review notes are in git history under `.scratch/webmail-v1.3/`.

### 01-message-view

**Status:** resolved · **Type:** task — Shipped: message view — one-line headers, one action row, a 72ch measure.

### 02-compose

**Status:** resolved · **Type:** task — Shipped: compose — a field grid, a real primary action, a styled attachment input.

### 03-settings

**Status:** resolved · **Type:** task — Shipped: settings — one form idiom, section fieldsets, per-section Save.

### 04-calendar

**Status:** resolved · **Type:** task — Shipped: calendar — one toolbar row, month by default, reminder consent in settings.

### 05-login-and-prose

**Status:** resolved · **Type:** task — Shipped: login and prose — a panel, a measure, and a note on z-index.

### 06-version-close

**Status:** resolved · **Type:** task — Shipped: close v1.3 — plan of record, changelog, release notes, DESIGN.
