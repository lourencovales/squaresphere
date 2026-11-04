# Release notes — v1.7.1

**Navigation and history patch.** No schema, route, palette, geometry or
client-script change. v1.7.1 makes the address bar and the browser's Back and
Forward buttons agree with the page: selecting a folder, paging the list and
filtering it now write page URLs, and a whole-page message renders the mailbox
shell around the message instead of the bare article. The audit behind it, with
the defects it deliberately leaves alone, is
[`.scratch/webmail-v1.7.1/review-navigation-history.md`](../.scratch/webmail-v1.7.1/review-navigation-history.md).

## The short version

v1.6 promised deliberate history: message open, Previous/Next and Back push real
entries, and a history restore is answered with a whole page. It only wired the
messages, and the "whole page" it answered with was not the mailbox. So the flow
a maintainer tries first — open Archive, read a message, press Back — restored
the last URL the browser had, `/mail`, and therefore INBOX. A folder selection
never became a history entry, the pager never wrote a page URL, a filter wrote
the fragment route into the address bar, and Forward into a message replaced the
application with a single `<article>`.

v1.7.1 closes those four, and nothing else. Which pane a surface shows is still
the server's answer; no client router, no new script and no new route.

## What is different

**Folder selection pushes its page URL.** The anchor's `href` was already
`/mail?folder=…`; it now carries `hx-push-url="true"`, so the entry names the
folder and Back from a message opened there returns to that folder. Attention
folders share the same anchor and the same behaviour.

**The pager keeps two URLs.** `hx-get` stays the `/mail/messages` fragment the
swap needs, while `href` and `hx-push-url` are the mail page
(`MessagePage.PrevPageURL`/`NextPageURL`). The href is also the no-JavaScript
path, which previously followed the fragment route and rendered a bare list with
no shell.

**A quick-filter refinement replaces its entry with a page URL.** The form sends
a `refine=1` marker, and the list route answers with
`HX-Replace-Url: /mail?folder=…&page=…&q=…`. htmx would otherwise take the
replacement from the response URL — the fragment route — and the address bar
would hold a URL that reloads as a shell-less list. The marker itself never
appears in the URL.

**A whole-page message is the mailbox page.** `handleMailMessage` rendered the
`message` template for both the fragment and the document. A history restore
replaces the whole body, so a Forward, or a Back into a message from another
surface, landed on a page with no toolbar, no folder tree and no `#mail-pane`.
The renderer can now produce a fragment as `template.HTML` (`Renderer.Fragment`),
`mailPage` gained `Pane`/`PaneLabel`, and a non-htmx message render composes the
same shell the list uses (`mailShell`) with the message in the pane. The htmx
path is unchanged: it still receives only the message fragment, so
`hx-target="#mail-pane"` behaves exactly as before.

## Testing

- `gofmt -l .`, `CGO_ENABLED=0 go build ./...`, `go vet ./...` and
  `go test ./...` are clean, including the fake tier and the Postgres/SQLite
  conformance suites.
- New rendered-markup tests pin each URL decision: the folder anchor's
  `hx-push-url` and page href, the pager's page `href`/`hx-push-url` against its
  fragment `hx-get`, and the quick filter's refusal to let htmx take the
  response URL. Handler tests pin the `HX-Replace-Url` header and prove a pager
  request does not get one.
- The message-restore guard
  (`TestMessageViewHistoryRestoreRendersAFullPage`) now asserts what its comment
  always claimed — `mail-toolbar`, `mail-body`, `folder-list`, `#mail-pane` and
  the message view — and a sibling test
  (`TestMessageViewFragmentCarriesNoShell`) proves the fragment path still
  carries none of it.
- Two existing tests encoded the old address-bar behaviour and were updated with
  the contract they now pin: `TestMessageListPagerPreservesFilter` (the pager's
  href is a page URL, `hx-get` the fragment) and
  `TestMailPageHeaderRendersTheQuickFilter` (the refinement marker replaces
  `hx-replace-url="true"`). `TestMessageViewActionEmphasis` now measures the
  message surface, because a whole-page render legitimately carries the shell's
  Compose button as a second primary control.
- `tools/browser-smoke/cmd/smoke` gains a `HISTORY` check that walks the reported
  flow with real clicks and real browser traversal: select a non-INBOX folder,
  open a message, Back (asserting that folder's URL and its rows), Forward
  (asserting the message comes back inside the shell). It passes on the dev
  stack; the nested module builds and vets, and stays out of CI.

## Not in this release

No URL or history entry for the pane surfaces (Compose, Settings, Filters,
Contacts, Calendar, Help), which still render into `#mail-pane` and whose
whole-page renders remain shell-less; no calendar deep links; no change to the
service worker (the offline banner is still lost after a body swap) or to
`static/nav.js` running once per document load. The audit records each of these
with the reason it is not in scope.
