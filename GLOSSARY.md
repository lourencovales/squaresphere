# Webmail

A self-hosted IMAP/SMTP webmail client in Go + htmx, built to sit on an existing postfix + dovecot + postgres stack.

## Language

### Sync and cache

**Envelope cache**:
Per-message list metadata (decoded headers, flags, internal date, size) cached in Postgres so a message list renders without contacting IMAP.
_Avoid_: message cache, header cache, index.

**Mailbox index**:
Per-mailbox sync bookkeeping — UIDVALIDITY, UIDNEXT, HIGHESTMODSEQ, EXISTS — that decides whether the envelope cache can be trusted.
_Avoid_: mailbox state, folder metadata, cache index.

**Sync validation ladder**:
The ordered checks (HIGHESTMODSEQ unchanged → valid; UIDNEXT + EXISTS append-only → patch; else rebuild; UIDVALIDITY change → wipe) that decide how much of the envelope cache survives a reconnect.
_Avoid_: cache check, consistency check, full resync.

**UID**:
The stable per-message identifier within a mailbox, valid only for one UIDVALIDITY. Cache keys use UID; they never use the sequence number, which is session-scoped and reshuffles on every EXPUNGE (RFC 2683).
_Avoid_: message number, index. _See also_: sequence number (the position-based number, never a key).

### Credentials and sessions

**Session**:
The server-side record identified by an HttpOnly cookie that holds the authenticated user and their password vault.
_Avoid_: login, cookie.

**Password vault**:
The AES-GCM-encrypted copy of the user's IMAP/SMTP password held inside the session, per the Roundcube model.
_Avoid_: credential store, secret, token. _See also_: ADR-0003.

**Keyring**:
The set of vault keys a running server can decrypt with: one active key that seals, plus retired keys that only open.
_Avoid_: key list, key store.

**Key rotation**:
Re-encrypting every vault row under a new active key, returning the previous key to the keyring as decrypt-only so an interrupted rotation leaves every row readable.
_Avoid_: rekey, key change.

### Identities and address book

**Identity**:
A per-user send-as record (display name, From address, optional Reply-To) that supplies the outgoing headers; it never carries a second mail credential.
_Avoid_: alias, persona, account, profile.

**Address book**:
The user's contacts, held on an external CardDAV server that is the source of truth; the webmail keeps no local contacts table.
_Avoid_: contact list, address store, address list.

**Contact**:
A single vCard entry in the address book, surfaced in the contacts page and in compose autocomplete.
_Avoid_: lead, person, recipient.

### Calendar

**Calendar**:
A CalDAV collection of events, held on an external CalDAV server that is the source of truth; the webmail keeps no local event table.
_Avoid_: schedule, agenda store, calendar list.

**Event**:
A single VEVENT: title, time window, all-day flag, timezone, location, notes, and an optional recurrence rule. A calendar resource is one event and, for a series, its overrides.
_Avoid_: appointment, entry, item.

**Agenda**:
The upcoming-events view: events over a fixed window, grouped by day with per-calendar colour dots. A list, not a grid; the day/week/month views and the day/week hour grid are separate views.
_Avoid_: calendar view, schedule, month view. _See also_: hour grid.

**Hour grid**:
The day/week calendar view that positions each event by its start and end on a real-hour axis. Each event is one anchor over its whole box: a press anywhere in it opens the edit form, and so do Tab and Enter, with no script involved. It is an enhancement over the create/edit form, not a replacement — the form and cell-click paths still work, and it degrades without JavaScript.
_Avoid_: time grid, timeline, day view.

**Occurrence**:
One concrete instance of a recurring event, identified by its original start time (`RECURRENCE-ID`). Editing or deleting one occurrence writes an override and leaves the series intact.
_Avoid_: instance, repetition, event copy.

**Recurrence rule**:
The `RRULE` (with `RDATE`/`EXDATE`) that generates a series' occurrences; it is authored verbatim and preserved by unrelated edits.
_Avoid_: repeat, schedule, pattern.

**Series**:
A recurring event's master occurrence together with its overrides, treated as one calendar resource; a series edit rewrites the master (and a series delete removes it).
_Avoid_: recurring event instance, group, batch.

**Scope**:
Which instances a recurring edit or delete applies to: `occurrence` (one instance, written as a `RECURRENCE-ID` override) or `series` (the whole master). A recurring event must state a scope; "this and future" is deliberately out of scope (ticket 04).
_Avoid_: range, target, selection.

### Filtering

**Sieve script**:
A server-side mail-filtering program stored on the mail server and edited through ManageSieve; one script is active at a time.
_Avoid_: filter, rule, rule set.

**Rules builder**:
The structured form that generates Sieve for the baseline case and hands the result to the raw editor for anything outside it.
_Avoid_: rule editor, form, GUI.

### Realtime

**IDLE watcher**:
A dedicated IMAP connection per watched mailbox that issues IMAP IDLE and reports mailbox changes onto the update bus. Watchers are keyed per user + mailbox — INBOX pinned plus the viewed folder, capped at two per user.
_Avoid_: listener, poller, notifier.

**Update bus**:
The in-process publish/subscribe channel carrying mailbox-change events from the IDLE watcher to the HTTP layer.
_Avoid_: event bus, notification service.

### Extensibility

**Seam**:
A compile-time Go interface at which behaviour can be substituted; the only extension point in v1.
_Avoid_: hook, plugin point. _See also_: hook bus.

**Hook bus**:
Runtime dispatch of typed hooks to registered plugins, retrofitted in Phase 8. A seam's dynamic counterpart; hooks do not exist in v1.
_Avoid_: plugin system, event bus.

### Rendering

**Render cache**:
The cached sanitized HTML body of a message, keyed to the message and the sanitization policy version.
_Avoid_: body cache.

**Remote content**:
Images and other resources a message references by URL, blocked by default behind a click-to-load placeholder.
_Avoid_: external images, trackers.

### Design system and layout grammar

**Page shell**:
The one page anatomy every route composes from: the capped, centred `#main` column, the surface heading at `--text-title`, the back-nav anchor above it, and the `body` → `#main` → footer column that lets a short page end on the footer. A surface says only how its own panels sit inside the shell; it does not restate the shell.
_Avoid_: layout template, page frame, chrome. _See also_: panel.

**Panel**:
The one box primitive, `.panel` — `surface` fill, `border` edge, `rounded.base` and the middle rung of the padding ladder, with no position and no stacking level. Every surface that is a box names the class instead of restating the paint; three mailbox surfaces compose it and override only their inset.
_Avoid_: card, container, box, section wrapper.

**Field**:
The one form-row primitive, `.field` — a label above its control, the smallest ladder rung between them, the middle rung below, capped at `--measure-form`; `.field--wide` releases the cap for a control that is the panel's own content. Every form names it rather than placing labels locally.
_Avoid_: form group, input row, label column.

**Empty state**:
The one notice for "there is nothing here", `.panel.empty-state`: a muted line of text plus at most one next action, occupying the pane it replaces. Unavailable states are a different slot (`.calendar-unavailable`, `.filters-unavailable`), not empty states.
_Avoid_: blank slate, zero state, placeholder.

**Mode bar**:
The keyboard: a band inside the status footer, above the connectivity line, holding a mode badge and that mode's clickable key/label pairs. Hidden below `48rem`, where there is no keyboard to describe.
_Avoid_: shortcut bar, hotkey bar, status bar.

**Pinned footer**:
The status footer as the last in-flow element on every page, outside `#main` and every htmx target, carrying the one `role="status"` connectivity word. `position: sticky; bottom: 0` so a short page ends on it and a tall page scrolls beneath it, without taking a layer.
_Avoid_: sticky bar, bottom bar, footbar.

**Selection column**:
The leading `1.75rem` track in the message-row grid that holds the bulk-selection checkbox, always rendered above `48rem`. Below `48rem` it is not rendered, and the width goes to the subject lane.
_Avoid_: checkbox column, bulk column.

**Subject lane**:
The flexible `minmax(0, 1fr)` track in the message-row grid that carries the subject (and snippet); the widest lane on a phone, where it is the line the list is read by. Its left edge is the subject origin, which the glyph cell used to shift by 0/16/36px at phone width; since v2.0 that cell is a fixed `--glyph-cell`, so the origin is the same in every row.
_Avoid_: subject column, subject area, title lane.

**Geometry baseline**:
`tools/browser-smoke/geometry-baseline.json` — the committed set of 356 rendered measurements (chrome heights, row pitches, lane widths, subject origin drift, alignment edges, horizontal overflow) across 10 routes × 4 viewports × 2 colour schemes, each with a tolerance. `cmd/geometry -base <url> -check` fails when a number moves past it; `-update` regenerates it deliberately, reviewed in the diff.
_Avoid_: screenshot diff, visual snapshot, pixel baseline.

### Development

**Dev mail stack**:
The provided postfix + dovecot server (mail.assilvestrar.club) plus a local Postgres cluster on 127.0.0.1:55432 that integration tests and manual smoke tests run against. No Docker is involved.
_Avoid_: test environment, mock server, docker-compose stack.

**Fake tier**:
The in-process IMAP and SMTP servers that let the client's protocol paths run with no external services, under a plain `go test`.
_Avoid_: mock layer, stub server, test double.

**Hermetic test**:
A test that needs nothing outside the process — no dev stack, no network, no shared account — so it can run in the hosted CI runner.
_Avoid_: isolated test, offline test, unit test.
