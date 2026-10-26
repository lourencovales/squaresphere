# Release notes — v1.3

**Surface release.** The palette, the mobile shell, the contrast gate and the accessibility
mechanism shipped in v1.2 and are unchanged. v1.3 finishes the work that v1.2 deliberately
stopped: the four remaining surfaces and the login page get their structure.

## The short version

v1.2 made the app look right and announced its changes. It left four surfaces carrying the
pre-review structure — a label stack and a bottom action row in the message view, a flush form
in compose, two form idioms in settings, and a calendar toolbar that wrapped into three visual
rows. `/login` was the one page with no panel at all: fields bounded only by a border on the
workspace.

v1.3 is five tickets, one per surface plus the close. There is no new framework, no new build
step, and no server protocol change except one deliberate move: reminder consent now lives in
Settings and the calendar opens on the month view.

## What is different

**The message view reads like a message.** `From` and the date share one line with the date
flush right; `To` and `Cc` sit behind a native `<details>`, so they stay keyboard- and
no-JS-accessible. The action row moved above the body: Reply is the accent-filled primary,
Forward and Reply-all stay secondary, Delete keeps its danger ink and still goes through the
server-rendered confirmation. The body is capped at `72ch` — on the plain-text `<pre>` and on
the iframe element. Nothing is injected into the sandboxed document, so quoted replies keep
their own inline styles and the sanitizer seam is untouched.

**Compose is a real form.** To/Cc/Bcc/From share a label column, Subject and the message take
the full width, and the message box is at least `40vh` tall. The attachment input is styled
from the control tokens and `static/compose.js` lists the chosen names beside it — still a
native multiple file input, no drag-and-drop. Save draft is the secondary action and comes
first in both DOM and visual order; Send is the accent-filled primary to its right. That
ordering is deliberate: implicit submission (pressing Enter in a field) activates the first
submit button, and it must save a draft, never send the message. It also keeps the keyboard
focus order identical to the screen.

**Settings has one idiom.** Preferences, each send-as identity and the add-identity form are
fieldsets with legends and labels above their fields. Each section keeps its own Save inside
its fieldset — the endpoints already posted separately — and the preference Save is the only
primary and stays sticky within its section. Identity errors keep their `aria-describedby` and
`aria-invalid` association, and the delete path still asks first.

**The calendar is one toolbar row and opens on the month.** Period navigation, the view
switcher and New event share a three-column grid at desktop and wrap into two deliberate rows
at phone width. Month is now the default view; Agenda, Day and Week remain explicit choices.
CalDAV event colours are left exactly as the user chose them upstream — recorded in the
stylesheet and in `DESIGN.md` as the one surface with third-party colour.

**Reminder consent moved to Settings.** The “Enable reminders” control and its current state
now live in a Settings section. The pending-alarm list and the scheduler stay on the calendar,
where alarms are computed, so reminders still fire the same way once permission is granted.
The client finds consent and scheduling independently and never posts an empty schedule, so
opening Settings cannot cancel the calendar’s alarms.

**Login is a panel.** `/login` is now a centred, measured panel with a visible `surface` /
`border` boundary in both themes, labels above its fields and a primary Sign in. The panel is
the element the htmx request replaces, so an error swap cannot nest a second one. The single
generic error remains by design: per-field markup there would become a username oracle.

**Help and prose have a measure.** Prose is capped at `72ch`, and the stacking scale is
documented once in the stylesheet without changing a value.

## What did not change

- No palette or control token changed. `TestAppCSSTokenContrast` still asserts both themes,
  and `TestDesignMDMatchesAppCSS` still pins the dark block to `DESIGN.md`.
- The accessibility mechanism from v1.2 is intact: persistent polite/assertive regions,
  server-rendered confirmations, `data-error-for` field errors and focus after the measured
  swap cases. Every changed fragment keeps its hooks, and the tests still pass.
- Mail, calendar data, filters, contacts, storage and the plugin seams are untouched.

## Accepted limitations

- **No measure inside the sandboxed iframe.** The `72ch` cap applies to the frame element;
  HTML mail and quoted replies keep their own layout inside the document. Injecting CSS into
  `srcdoc` would reopen a security-reviewed surface for a cosmetic gain.
- **Compose has no drop zone.** The native input is styled and its files are listed; drag-and-
  drop was not asked for and would add handlers and failure modes.
- **To/Cc are announced twice when the disclosure is open** — once in the summary and once in
  the expanded list. This is the cost of a summary that names the recipients without opening.
- **CalDAV colours are not remapped.**

## Upgrade notes

- **The calendar opens on Month.** Users who prefer Agenda can select it from the toolbar; the
  URL carries the view.
- **Reminders are enabled from Settings.** Existing users who already granted notification
  permission need do nothing. Users who had not now find the control in Settings rather than
  on the calendar page.
- **Pressing Enter in a compose field saves a draft.** It never sends; Send is an explicit
  click (or keyboard activation of the Send button).
- **No database or configuration change.** No migration is required.

## Verification

`gofmt -l .`, `CGO_ENABLED=0 go build ./...`, `go vet ./...` and `go test ./...` pass on the
merged branch, including the real-stack integration suite, the contrast gate and the
accessibility tests. Each ticket was reviewed by an independent reviewer against its acceptance
criteria; the findings that were fixed are recorded in `.scratch/webmail-v1.3/plan.md`. The
browser-smoke probe follows the reminder control into Settings; tagging is the maintainer’s
call.
