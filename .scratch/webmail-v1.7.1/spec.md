# webmail v1.7.1 — navigation and history

**Status:** resolved
**Source:** maintainer report after the v1.7 merge — "go to archive, open a
message, go back and I'm in the inbox"; the audit in
[`review-navigation-history.md`](review-navigation-history.md) widens it to the
URL/history contract of every mailbox control.
**Test seams:** rendered markup (template and handler tests, internal/server), a
real-browser history walk in `tools/browser-smoke/cmd/smoke`, and the existing
CSS seam tests, which must stay untouched and green.
**Direction:** behaviour only. No colour, no geometry, no new route, no new
client state, no change to the fragment/native/script split of ADR-0006.
Htmx 4.0.0's `hx-push-url` and `hx-replace-url` accept an explicit URL, so the
fix is markup plus the view-model URLs the server already knows how to build.

## Scope

1. **Ticket 01 — URL and history contract for the mailbox.** Folder selection
   pushes its page URL; the list pager's `href` and pushed URL are the full page
   URL while `hx-get` stays the fragment route; the quick filter replaces with
   the full page URL.
2. **Ticket 02 — a message document is the mailbox.** A non-htmx message render
   answers with the mail shell and the message in `#mail-pane`, so a history
   restore lands on the composition the user left. The guard test is
   strengthened to assert the shell it documents.

## Constraints

- `hx-target`, swap styles, handlers, routes and fragment shapes are unchanged;
  every existing behaviour test stays green unmodified (except the
  message-restore guard, which is the point of ticket 02).
- A URL the app writes must be one the server answers as a page, never a
  fragment route (`MessagePage.fullURL` is the existing statement of this rule).
- Whole-page renders must keep working with JavaScript off: a pager `href` the
  browser follows is a page URL.
- No new client script; `static/*.js` is unchanged.
- Go 1.27 style; `gofmt`, `CGO_ENABLED=0 go build ./...`, `go vet ./...`,
  `go test ./...` pass; the nested browser-smoke module still builds and vets.

## Acceptance

- With a browser: login → click a non-INBOX folder → open a message → Back
  restores that folder's list (URL and rows), Forward restores the message
  *inside the shell*, and a reload of either URL renders the same composition.
- A filtered list's address-bar URL is `/mail?folder=…&page=…&q=…`, not
  `/mail/messages?…`; reloading it renders the shell with the filtered list.
- The pager renders `href`/`hx-push-url` as full page URLs and `hx-get` as the
  fragment route.
- `GET /mail/message?…` without htmx headers contains `mail-toolbar`,
  `folder-list`, `mail-body` and the message view.
- Every package keeps tests; coverage floor and the CSS seam tests unchanged.
