# 04b: The contacts list route is the contacts page

**Status:** ready-for-agent
**Type:** task
**Lane:** 2.0 thesis — "One composition: every surface is a page."
**Blocked by:** 04 (`mail`: the list route is the mailbox page)
**Scope doc:** `.scratch/recon/one-composition-scope.md` §2.2 #7 (the
divergence) and §3.3 (swaps that must stay narrow). The doc is a recon artefact
and is not committed; this issue is what is committed.

## Brief

`GET /contacts/list` is the contacts search field's htmx target. Today it renders
the bare `contacts-list` fragment — `div#contacts-list` and nothing else — so a
plain GET, a reload or a history restore of that URL gives the reader a list with
no contacts surface around it and no app bar. It is the same "the page is the
region's content" defect v2.0 ticket 04 just fixed for `/mail/messages`, and the
one-composition table records it as diverging on all three entry paths with no
ticket assigned (§7 names the mailbox list and search but never this route).

The contacts surface is further along than the mailbox was: `templates/partials/
contacts.html`'s `contacts` template already renders the search form, the contact
form and `{{template "contacts-list" .}}` inside
`section.contacts#contacts`, so the fix is a handler rewrite plus the measured
swap contract, not a layout change. **Do not touch the contacts layout.**

## The invariant it must satisfy

The one defined in `internal/server/composition_internal_test.go`
(`oneComposition`/`documentProblems`, v2.0 ticket 01): one `main#main`, one
`header.app-bar`, one `footer.app-footer`, no duplicate ids, a well-formed
document on the plain GET, the htmx swap and the history restore; the restore
renders the same skeleton as the page; and the swap, applied where the page's
markup says it lands, gives the page back.

Its row in `compositionSurfaces` currently records three divergences
(`entryPlain`, `entrySwap`, `entryRestore`) whose ticket reads "unassigned — §7
names no ticket for the contacts list". Those records are the assertion, and the
suite fails the day the route stops diverging: deleting them is the expected way
to notice the fix landed.

## What lands

- `internal/server/contacts.go` — `handleContactList` renders the `contacts`
  surface, not the `contacts-list` fragment: it builds the `contactsPage` (query,
  rows, list error) it already builds and renders `contacts` through
  `Renderer.RenderPage` (added by ticket 04), so every entry path — plain GET,
  `HX-Request`, history restore — is answered with the one document. The
  `contacts-list` template stays the region inside it.
- `templates/partials/contacts.html` — the search field's swap site gains the
  measured contract (v2.0 ticket 02):
  `hx-select="#contacts-list" hx-target="#contacts-list" hx-swap="outerHTML"`.
  It must stay narrow: widening it to `#contacts` or `#main` replaces the field
  that started the search, which is the failure that reads as "search is
  broken".
- `internal/server/composition_internal_test.go` — the `/contacts/list` row's
  region becomes `#contacts-list` `outerHTML` with `swap: swapDocument`, and its
  three divergence records are deleted. The row must then pass on all three entry
  paths through `oneComposition`, which models the browser's `hx-select` for a
  converted surface.
- `internal/server/render_golden_internal_test.go` +
  `internal/server/testdata/golden/contacts-list.html` — a plain-GET golden for
  `/contacts/list`, captured deliberately with `-update-render-baseline`, the
  same way ticket 04 pinned `/mail/messages`. Confirm the capture touched only
  the new file.
- `tools/browser-smoke/cmd/smoke/main.go` — a caret probe for
  `#contacts-query`, mirroring `FILTER-CARET`: real `chromedp.Click`/`SendKeys`,
  the list node marked before typing, then assert the swap landed, the address
  bar is a `/contacts?…&q=…` page, and `value`, `document.activeElement` and the
  caret position are unchanged with exactly one `main#main` and one
  `#contacts-list`. Prove it red first by widening the swap temporarily and
  restore before committing.

## Acceptance

- A plain GET of `/contacts/list?q=…` renders the same composition as
  `/contacts?q=…` with that filter: one app bar, one `main#main` holding
  `section.contacts#contacts`, one `#contacts-list` with the filtered rows, no
  duplicate ids.
- The htmx swap is answered with that document and lands on `#contacts-list`
  alone (`hx-select` + `outerHTML`), so typing in `#contacts-query` keeps its
  value, its DOM focus and its caret, and the page still has exactly one
  `main#main` and one `#contacts-list` afterwards.
- The history restore renders the same document as the page.
- `compositionSurfaces` has no divergence record for `/contacts/list`; the
  divergent-row count drops by one and no other row changes.
- `gofmt -l` clean in both modules; `go build ./...`, `go vet ./...`,
  `go test -count=1 ./...` green with `WEBMAIL_POSTGRES_DSN` read from
  `/home/claude/webmail-dev/dev.env` by path; the nested browser module builds,
  vets and its smoke suite passes; `./geometry -check` unchanged.
- No change to `templates/partials/contacts.html`'s layout, `static/`, or
  `/contacts/list`'s membership of the contacts surface. No `t.Skip` and no
  weakened assertion.

## Files touched

`internal/server/contacts.go`,
`internal/server/composition_internal_test.go`,
`internal/server/render_golden_internal_test.go`,
`internal/server/testdata/golden/contacts-list.html` (new),
`templates/partials/contacts.html`,
`tools/browser-smoke/cmd/smoke/main.go`,
`.scratch/webmail-v2.0/issues/04b-contacts-list-page.md` (this file).

## Notes

The contacts search form does not carry a `refine` marker or a `HX-Replace-Url`
header today, and this ticket does not add one: adding a history behaviour to the
search is a product decision, not part of making the route a page. If the address
bar's behaviour on search is wrong, that is its own ticket.
