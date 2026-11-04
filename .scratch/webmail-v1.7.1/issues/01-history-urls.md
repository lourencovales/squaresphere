# 01: The mailbox writes page URLs and history entries

**Status:** resolved
**Type:** task
**Depends on:** the audit in [../review-navigation-history.md](../review-navigation-history.md)

Selecting a folder, paging the list and filtering it must leave the address bar
naming the surface the user is looking at, and must be restorable: a reload, a
bookmark, or a browser traversal into that URL renders the shell with that
folder, page and filter.

## Acceptance

- `folder-list.html` folder anchors push their page URL: `hx-push-url="true"`
  (the `href`/`hx-get` is already `/mail?folder=…`). After a folder click the
  location is `/mail?folder=<name>`, and Back from a message opened in that
  folder returns to that folder, not INBOX.
- The pager keeps its fragment request (`hx-get="/mail/messages?…"`,
  `hx-target="#message-list"`, `hx-swap="outerHTML"`) but its `href` and
  `hx-push-url` are the full page URL (`/mail?folder=…&page=…` plus the active
  filter). The no-JS path therefore renders a page, not a bare fragment.
- The quick filter keeps its fragment request and replaces the current entry
  with the full page URL (`hx-replace-url="{{…}}"`), never `/mail/messages?…`.
- `MessagePage` grows the exported URL accessors the templates need
  (`PrevPageURL`/`NextPageURL`/`FilterURL` or equivalent), each documented as a
  page URL, so the templates cannot reach for the fragment route by mistake.
- Tests: rendered-markup tests for the folder anchor, both pager links and the
  quick filter; a browser check (`tools/browser-smoke/cmd/smoke`) that walks
  folder → message → Back and asserts the URL and the folder's rows.
- No change to routes, handlers, swap targets or the fragment render path.

## Answer

Folder anchors now push `hx-push-url="true"` (their href was already
`/mail?folder=…`). The pager's `href` and `hx-push-url` are `PrevPageURL`/
`NextPageURL` (the mail page) while `hx-get` stays `/mail/messages…`.
`handleMailMessages` answers a `refine=1` request with
`HX-Replace-Url: <the mail page>` (`MessagePage.FilterURL`), so a quick-filter
change replaces the entry with a page URL and a pager request is untouched.

Tests: `internal/server/history_urls_internal_test.go` (rendered markup plus the
handler header), updated `TestMessageListPagerPreservesFilter` and
`TestMailPageHeaderRendersTheQuickFilter`, and the `HISTORY` browser check in
`tools/browser-smoke/cmd/smoke` which passes on the dev stack.
