# Release notes — v1.6

**UX continuity and recovery release.** No schema, protocol or delete-semantics
change. v1.6 makes the browser behave the way the app already looks: focus lands
where a swap happened, the Back button means something, search results lead back
to themselves, compose finishes instead of leaving a live form, and the saved
draft is a first-class object with an explicit discard.

## The short version

Through v1.5 the app looked settled and acted settled, but its seams showed under
use. Opening a message could drop focus to the page top. The browser Back button
restored whatever htmx happened to have in the pane, not a deliberate state. A
message found through search returned to the folder list, not to the results that
found it. A successful send re-rendered a status line inside the still-editable
form, so pressing Send again sent the message again. A saved draft existed on the
IMAP server but had no discoverable resume or discard. `j`/`k` painted a row but
left keyboard focus behind, and the row carried `aria-selected`, which an ordinary
table row does not support. Deleting a Sieve script or a calendar event happened
without the confirmation every other destructive action already had.

v1.6 closes those seams without a client router or new client state. Message
open, Previous/Next and Back push real history entries and answer a history
restore with a full page. The message URL carries a same-origin-validated `back`
parameter, so a search-opened message offers **Back to results** and walks
prev/next inside its results. Compose gains a sent-completion view and a
discoverable, resumable, discardable saved draft. `j`/`k` move DOM focus onto the
row's message link and drop the unsupported ARIA. Sieve-script and calendar-event
deletion ask first. And at phone width the message's lower-frequency actions fold
into a native disclosure while the calendar's period label appears once.

## What is different

**Focus survives a self-replacing swap.** `static/ui.js` already moved focus into
a fragment marked `data-focus-after-swap`; v1.6 lets that marker name an explicit
`data-focus-target`. The message view, the calendar section, the search results
and the two new delete confirmations focus their heading; the message list marks
itself as the focus target only when the request asks (`focus=list`), so Back and
paging land on the re-rendered list while a quick-filter swap keeps focus in the
filter input.

**Message open, prev/next and Back are deliberate history.** `hx-push-url` records
each step, Back pushes the full page URL of the origin, and
`HX-History-Restore-Request` is answered with a full page rather than a fragment.
The browser Back/Forward buttons therefore restore the list, message and
search-origin states the user actually visited. Pager and calendar controls carry
stable ids so htmx can restore focus to the equivalent control when the trigger
was replaced.

**Search-opened messages return to their results.** The origin travels in the
message URL as a `back` parameter, validated to a same-origin `/mail/` path so a
crafted link cannot send the reader elsewhere. A list origin keeps its quick
filter; a search origin keeps every criterion and scope and renders **Back to
results**; prev/next walk whichever origin the message came from.

**Compose finishes, and cannot resend.** A successful send replaces the editable
form with a `Message sent` summary, any `\Sent` filing warning, and two next
actions (compose another, back to Inbox). For an htmx submit the completion
retargets the enclosing `#compose` section, so the form and its Send button are
gone on both whole-page and in-pane compose; a failed send
still swaps only the status region, keeping typed content and chosen attachments.
A no-JavaScript form post gets the same completion as the whole page.

**The saved draft is discoverable, resumable and discardable.** Compose shows a
notice naming the saved draft, with **Resume draft** and **Discard draft**.
Resuming restores recipients, subject, body and format, send identity, threading
headers and attachments; a resumed draft's attachments travel as hidden fields
(a file input cannot be pre-filled) and rejoin newly chosen files under the same
count and size caps. The request budget accounts for the base64 expansion without
raising the message cap. Discard is a server-rendered confirmation that deletes
only the saved draft, leaving what is typed in the form untouched.

**`j`/`k` move focus to the row's message link.** The row keeps the visual
`.selected` treatment, DOM focus moves onto its `.message-link` so a screen reader
follows the cursor, and Enter activates the focused link natively. The
unsupported `aria-selected` attribute is gone from ordinary table rows. The
cursor clamps at both ends, and `x`/`o`, modal gating and text-field suppression
behave as before.

**Sieve and calendar deletion ask first.** `GET /filters/delete/confirm` names the
script and whether it is the active one; `GET /calendar/delete/confirm` names the
event and its time, states the permanent effect and the cancellation email
attendees receive, and re-asks occurrence-or-series for recurring events. Both
carry CSRF, submit to the unchanged delete POSTs, restore the origin on Cancel,
and render as a full page without JavaScript.

**Mobile actions fold behind a native disclosure.** At phone width Reply stays
primary and Reply all/Forward/Flag/Delete fold into a native
`<details class="message-actions-more">` disclosure with `2.75rem` touch targets;
above `48rem` the same markup flattens with `display: contents` and the summary is
hidden, so the desktop row is unchanged. The disclosure works with JavaScript off
and every action keeps its shortcut marker.

**Calendar period appears once, and reminder colours are tokens.** Month, Week
and Day keep the grid's accessible `<caption>` and drop the duplicate visible
label; Agenda, which has no grid to caption, keeps its visible label. The
reminder strip's raw amber colours are replaced with the `--surface-muted` and
`--border` tokens, so both themes stay in palette.

## What an operator must do

Nothing. There is no configuration change, no migration, and no dependency
change. The saved draft is the same marker-tagged message in `\Drafts` the compose
form has written since v1.0, so an existing draft is picked up as-is.

## Accepted limitations

- **No real assistive-technology (AT) pass.** Browser checks cover DOM focus,
  keyboard operation and accessible markup, but NVDA, JAWS and VoiceOver remain
  unverified.
- **A no-JavaScript refresh can still re-send.** A no-JavaScript sent form is
  answered with the completion page, but refreshing that POST re-submits the
  send. This is the pre-existing browser behaviour for a `POST` result page, not
  new in v1.6, and it is not changed here.
- **One draft per account.** Saving replaces the previous marker-tagged draft, so
  there is no draft list and no way to keep two drafts at once.
- **Browser smoke remains outside CI.** The nested `tools/browser-smoke` module
  (headless Chrome + chromedp) is not wired into `go test` or CI, so its checks
  are run at close-out rather than on every commit.

## Testing

- `gofmt -l .`, `CGO_ENABLED=0 go build ./...` and `go vet ./...` are clean on the
  merged branch.
- `go test ./... -count=1` is green, including the fake tier, the Postgres and
  SQLite conformance suites, the contrast gate (`TestAppCSSTokenContrast`), the
  `DESIGN.md` drift check (`TestDesignMDMatchesAppCSS`), and the accessibility
  assertions. Focused tests pin the new behaviour: message Back/search-origin and
  history restore, compose completion and draft round-trip (including
  near-cap resumed attachments), keyboard cursor focus and the absence of
  `aria-selected`, the filter/calendar delete confirmations, the mobile disclosure
  and the calendar period label.
- Focused real-Chrome release checks pass for keyboard navigation, desktop/mobile
  message actions (including hit-testing), calendar create/confirm/delete,
  focus/Back/search origin, draft resume, and `COMPOSE-SEND`: one real SMTP POST,
  a non-editable completion, working next action, and mailbox cleanup. A combined
  legacy smoke run still has its known `SEARCH` failure and cross-check timing
  interference; those are not claimed green.
- The nested `tools/browser-smoke` module builds and vets; `chromedp` stays out of
  the root module. Its `KEYBOARD` check drives the `j`/`k` cursor, selection,
  modal and input gates in real Chrome and absorbs realtime out-of-band list
  refreshes; the calendar-views probe reads the period label from the grid caption
  (month/week/day) or the agenda's visible label. Browser smoke is run at
  close-out at desktop and phone widths, outside CI by design.

## Not in this release

Conversation threading; Trash semantics or undoable delete; undo for flag/move or
draft discard; a draft list (the model stays one draft per account); address
verification before send; a client-side router; and bringing browser smoke into
CI.
