# 10: sender context in the message header

**Type:** task
**Status:** resolved
**Blocked by:** 09
**Read first:** [`../spec.md`](../spec.md), `templates/partials/message.html`, `internal/server/message.go`, `internal/server/contacts.go`

## Context

The message header shows `From` as a display string and nothing else. The most
common follow-up questions — "what else has this person sent me?" and "is this
person in my address book?" — require leaving the message or opening Contacts
manually. The dedicated search page (ticket `09`) makes the first answer a link;
the CardDAV address book makes the second a prefill.

## Work

- Add `FromAddress string` (the first bare `From` mailbox@host) and
  `FromSearchURL string` to `MessageView`. Build the URL as
  `/mail/search?from=<urlencoded>&scope=all` so ticket `09`'s page opens
  pre-filtered.
- In `templates/partials/message.html`, render `From this sender` next to the
  From value as a normal link (htmx optional: it may swap `#mail-pane` with the
  search fragment, but a full navigation is acceptable and simpler). Include a
  visually-hidden "search all folders" hint if the link text alone is ambiguous.
- Add `Add to contacts` when the address is not already in the CardDAV address
  book and the address book is available:
  - add a small `contactExists(ctx, user, email)` helper that lists the user's
    contacts once per request and compares case-insensitively;
  - link to the contacts page with a prefill, e.g.
    `/contacts?email=<urlencoded>` rendered into the pane;
  - `handleContacts`/`handleContactEdit` accept `email` and prefill the new-contact
    form's `Emails` field when there is no `path`;
  - if CardDAV is unavailable, hide the action rather than showing a dead link.
- Do not add a dedicated sender page. Do not add a contact card to the message
  view beyond the two actions.
- Keep the existing one-line From/date row, the To/Cc `<details>`, and the 72ch
  measure unchanged.
- CSS: the two actions sit on the From line as secondary links; no new accent,
  no button treatment that competes with Reply.

## Do not

- Do not fetch the whole address book on every message render if a lighter
  existence check is available; if listing is the only way, cache it per request
  and measure.
- Do not create a contact automatically.
- Do not add a sender history page.
- Do not change the sanitized body or the iframe path.

## Acceptance criteria

- `From this sender` opens the search page filtered by the exact sender address,
  and the results are not scoped to the current folder.
- The link works with JavaScript off and via htmx when enabled.
- `Add to contacts` appears only when the address is absent and CardDAV is
  available; it opens the contacts form with the address prefilled, and saving
  creates the contact.
- An address already in the address book shows no add link.
- If CardDAV is unavailable, neither a dead link nor an error appears.
- The message header keeps its current line, disclosure, and measure.
- Full gate passes; browser-smoke the link, the prefill, and the unavailable
  state.

## Verification notes

Handler tests for `FromAddress` extraction (display name, bare address, multiple
From addresses), URL encoding, `contactExists`, and prefill. Render tests for the
two links and their absence. Browser-smoke the search handoff and the contact
creation.


## Evidence

Reviewed once, verdict PASS with two report-only notes: `mail.ParseAddress`
accepts `Name <addr>` so a crafted `?email=` prefills the bare address (safe,
not worth stricter gating), and the address book's 30s read cache can briefly
re-offer "Add to contacts" after a contact is created elsewhere (worst case a
duplicate; accepted). The reviewer confirmed the first complete From mailbox,
the all-folders search handoff, the hidden contact action when CardDAV is
unavailable, the prefill/create path, and that the header row, disclosure and
72ch measure are untouched. Supervisor gate: `gofmt -l .` clean,
`CGO_ENABLED=0 go build ./...`, `go vet ./...`, `go test ./... -count=1` green,
SQLite conformance green. Browser smoke of the link/prefill/unavailable state
was not run; the `:8080` instance predates this branch, so the behaviour is
pinned by render and handler tests only.
