# 02: A message document renders the mailbox shell

**Status:** resolved
**Type:** task
**Depends on:** [01](01-history-urls.md) for the URLs that make a restore land
on the right page; the render fix stands alone.

`GET /mail/message?…` without htmx headers currently answers `<main>` holding
only `<article class="message-view">` — no toolbar, no folder pane, no
`#mail-pane`, no keyboard-help dialog. v1.6 answers `HX-History-Restore-Request`
with a whole page and htmx swaps the whole body, so Forward, and any Back into a
message from another surface, replaces the application with a bare article.

## Acceptance

- A non-htmx message render (any status the message view renders with, 200
  included) answers with the mail shell: `mail-toolbar`, `.mail-body`, the
  folder pane showing the message's folder selected, and the message itself
  inside `#mail-pane` (`.message-view`), plus the keyboard-help dialog.
- The htmx message render is byte-for-byte unchanged: still only the
  `message` fragment, so `hx-target="#mail-pane"` behaves as before.
- The shell is built only on the whole-page path, so a fragment render does no
  extra folder/quota work.
- The renderer can produce a fragment as `template.HTML` for the shell to embed
  (a documented method on `internal/web.Renderer`), rather than the server
  concatenating strings.
- `TestMessageViewHistoryRestoreRendersAFullPage` is strengthened to assert
  `mail-toolbar`, `mail-body`, `folder-list` and `message-view`; a sibling test
  asserts the fragment path still carries none of the shell.
- Browser check: Forward into a message keeps the shell (`folder-list` present,
  rows in the sidebar), and the folder pane marks the message's folder.

## Answer

`internal/web.Renderer.Fragment` renders a named template as trusted
`template.HTML`; `mailPage` gained `Pane`/`PaneLabel`; `mail.html` renders the
pane content when `Pane` is set and skips the list, the quick filter and the
realtime poll. `renderMessageStatus` builds the shell through `mailShell` (now
shared with `handleMail`) only when `!web.IsHTMX(r)`, so the fragment path is
byte-for-byte unchanged and does no extra folder/quota work.

Tests: `TestMessageViewHistoryRestoreRendersAFullPage` now asserts
`mail-toolbar`, `mail-body`, `folder-list`, `#mail-pane` and the message view;
`TestMessageViewFragmentCarriesNoShell` asserts the fragment path carries none of
them. The `HISTORY` browser check asserts Forward restores the message with the
shell present.
