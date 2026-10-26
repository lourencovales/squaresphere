# webmail v1.3 — phase C: the four surfaces and the login panel

**Status:** agreed — decisions grilled 2026-10-26, tickets written, implementation next
**Plan of record:** `docs/blueprint.json` phase `v1.3-1` (added when this spec was written)
**Predecessor:** v1.2 is closed; nothing here reopens the palette (tickets `v1.2/03`) or the
control rules (`v1.2/04`).

## Why

v1.2 fixed the palette, the mobile shell, the contrast gate and the accessibility mechanism,
and deliberately stopped before the four remaining surfaces. They still carry the pre-review
structure: a label stack and a bottom action row in the message view, a flush form with no
field grid in compose, two form idioms and a save button of uncertain scope in settings, and a
calendar whose toolbar wraps into three visual rows. `/login` is the one surface with no panel
and therefore no visual boundary around its fields.

This is the last structural phase before branding (phase D). It is a UI release: no server
protocol, storage or security behaviour changes except where the reminder-consent move
requires it.

## What v1.3 does

| Ticket | Surface | Content |
| --- | --- | --- |
| `01` | Message view | One-line header rows, one action row (Reply primary, Forward/Flag secondary, Delete danger), `72ch` measure on the plain-text and iframe container |
| `02` | Compose | Label/field grid, full-width subject and textarea, Send primary / Save draft secondary, styled native attachment input with a file-name list |
| `03` | Settings | One form idiom, `fieldset`/`legend` grouping, per-section Save, sticky save where it saves |
| `04` | Calendar | One toolbar row, month is the default view, reminder consent moves to settings, letter-spacing overrides removed; CalDAV event colours untouched |
| `05` | Login and prose | Login gets a panel and a measure, prose gets a measure, the stray z-index values get a comment |
| `06` | Close | Blueprint, CHANGELOG, release notes, `DESIGN.md`, plan status |

## Decisions (grill, 2026-10-26)

1. **Message measure is a container rule only.** `72ch` applies to the plain-text `<pre>` and
   to the iframe element. No CSS is injected into the sandboxed `srcdoc`; quoted replies keep
   their own inline styles. The iframe's document stays untouched, so the security-reviewed
   sanitizer seam is not reopened.
2. **Compose attachments stay a styled native input.** `::file-selector-button` is styled
   from the control tokens, and `compose.js` renders the chosen names into a small list. No
   drag-and-drop handlers.
3. **Settings keeps per-section Save.** The preferences form and each identity form keep
   their own submit button inside its fieldset. This matches the existing endpoints: identities
   already post separately, and a page-level Save would have to rework them.
4. **Reminder consent moves to settings.** The "Enable reminders" control becomes a settings
   row; the pending-alarm list and the scheduler stay on the calendar, where alarms are
   computed. `calendar-alarms.js` gains a consent control separate from the scheduling
   container and must never post an empty schedule.
5. **Calendar default becomes month.** `parseCalendarView` falls back to `viewMonth`; the
   toolbar is one row at desktop and wraps deliberately at phone width. The agenda stays an
   explicit view.
6. **CalDAV event colours are left as the user chose them upstream.** Documented as the one
   surface with third-party colour; no remap.
7. **T10 rides along.** Login panel/measure, prose measure, z-index comment. The three
   `letter-spacing` overrides live in the calendar CSS region, so ticket `04` owns them, not
   `05` — one writer per region.

## Not in v1.3

| Item | Position |
| --- | --- |
| Branding (`theme-color`, manifest, icon mark) | Phase D, ticket `v1.3/07`-class work; still hardcodes `#2b6cb0` |
| Drag-and-drop compose attachments | Not asked for; the native input is the accessible baseline |
| CalDAV colour remapping | Left to the user's upstream choice |
| Theme switcher | Inherent: the app follows `prefers-color-scheme` with no JavaScript |
| Message measure inside the sandboxed document | Security-reviewed surface; deliberately not injected |
| Any palette or control-token change | v1.2 owns them; the contrast gate must stay green untouched |

## Constraints

- Phase C must not reopen the palette or the control rules (`v1.2/03`, `v1.2/04`).
- Anything that adds a script lives in `static/` and is registered in `base.html`, never inline.
- `go build ./...`, `go vet ./...`, `go test ./...` and `gofmt -l .` must pass before a ticket
  is called done; the contrast gate and the accessibility tests must stay green.
- Independent review per ticket by the `reviewer` subagent (different model), bounded to the
  commit, the ticket's acceptance criteria and a named file list, with a stop instruction.
