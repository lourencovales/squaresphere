# 02: density preference and the "Earlier" divider

**Type:** task
**Status:** ready-for-agent
**Blocked by:** —
**Read first:** [`../spec.md`](../spec.md), `.scratch/webmail-v1.5/map.md`, `DESIGN.md`

## Context

The list's shape is chosen by the viewport: a table above `48rem`, two-line
cards below it (`static/app.css`, `@media (max-width: 48rem)`). There is no
server-side preference, so a wide-screen user who wants cards cannot have them,
and a phone user who wants a dense list cannot have that. `store.UserSettings`
carries page size, body preference, remote policy, and timezone; `mailPage` and
`MessagePage` carry no density.

Read and unread rows interleave in date order. HEY's "Previously Seen" grouping
is not portable as a reorder, but a divider is: it tells the user where the
unread run ends without falsifying the sort.

## Work

### Settings and storage

- Add `ListDensity` to `store.UserSettings`, default `"auto"`, allowed
  `"auto" | "compact" | "comfortable"`.
- Add migration `migrations/postgres/0008_user_density.sql` and
  `migrations/sqlite/0009_user_density.sql`:
  `ALTER TABLE user_settings ADD COLUMN list_density text NOT NULL DEFAULT 'auto'`.
- Update `GetUserSettings` / `SaveUserSettings` SQL in `internal/store/settings.go`
  and any SQLite settings implementation. Update the migration-name expectations
  in `migrations/schema_test.go`.
- Validate the value in `parseSettingsForm`; reject anything else with a clear
  message. Add the select to `templates/partials/settings.html` in the
  Preferences fieldset, labelled `List density` with options Auto, Compact,
  Comfortable.
- Load it onto `AuthUser` in `applyUserSettings` so the mail page does not do a
  second read.

### List rendering

- Add `Density string` to `mailPage` and `MessagePage`. The list partial is
  rendered from both `mail.html` and `realtime.html`, so the value must travel on
  `MessagePage`.
- Render `data-density="{{.Density}}"` on the `.message-list` root (and on the
  realtime list fragment). `auto` keeps the current CSS behaviour; `compact` and
  `comfortable` force the corresponding shape at every width.
- CSS: express `auto` with the existing `@media (max-width: 48rem)` rules, and
  make `compact`/`comfortable` selectors win over them. Comfortable desktop rows
  are two-line cards: sender + date on line 1, subject + indicators on line 2.
  Compact phone rows stay one dense line; do not simply reuse the table with a
  horizontal scroll.
- Keep the shared `message-rows` partial as the single source for the list,
  search, and realtime paths. Do not duplicate row markup.

### Earlier divider

- Add `Earlier bool` to `MailMessage`. In `messagePage`, only on page 1 and only
  when not filtering, set it on the first read row that follows at least one
  unread row. Do not reorder.
- Render a full-width divider row before that message:
  `<tr class="message-divider"><td colspan="3">Earlier</td></tr>` in the table
  shape, and a block divider in the card shape. Keep it out of the accessibility
  tree as a redundant separator if the same text would be announced twice; a
  plain text cell is acceptable, a decorative `role="presentation"` row is not.
- Hide the divider when the page has no unread, when the page is not page 1, or
  when a quick filter is active.

## Do not

- Do not add a header density toggle; D27 puts the control in Settings.
- Do not add a client-side preference or localStorage.
- Do not reorder rows to group unread; the divider is the whole pattern.
- Do not change the search-result layout; density applies to the folder list and
  the realtime list only.

## Acceptance criteria

- `auto` at 1440×900 is the current table; `auto` at 390×844 is the current
  two-line card; `compact` and `comfortable` override at both widths.
- The preference survives logout/login and is stored in `user_settings`.
- The divider appears exactly once, after the last unread row on page 1 when a
  read row follows; it is absent on page 2, when filtering, and when every row is
  unread or every row is read.
- The realtime list swap keeps the chosen density.
- The settings page validates and reports an unknown density without saving.
- Both database backends migrate and round-trip the value.
- Full gate passes.

## Verification notes

Migration tests on fresh Postgres and SQLite. Handler/render tests for the three
densities and the divider boundaries (0 unread, all unread, all read, page 2,
filtered). Browser-smoke the table/card switch at both widths and one realtime
swap.
