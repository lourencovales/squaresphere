# webmail v1.8 — post-v1.7 screenshot review fixes

**Status:** in progress
**Source:** a rendered-UI review of the v1.7-final screenshots in
`~/webmail-shots/webmail-shots-final/` (12 screens, light/dark × desktop/phone)
by an independent vision-capable reviewer. Three of its ranked findings are
product defects this pass fixes; two are explicitly out of scope (see below).
**Direction:** template/CSS/server-render fixes within the existing stack —
no new dependency, no templating-language change, no route or schema change
beyond what each ticket names. The v1.7 layout grammar and both palettes are
untouched.

## In scope

1. **Calendar month/week grid is unreadable on narrow widths** (review rank 1):
   at 390px the seven-column grid clips event times and hides titles, and
   event-heavy cells overflow at desktop too. Ticket 01.
2. **Navigation back to mail is inconsistent** (rank 3): mail has the app bar,
   the search page has `Back to mail`, but calendar, settings, contacts and
   filters full pages show no route back. Ticket 02.
3. **Empty search state reads as an error** (part of rank 4): an empty query
   renders the red `role="alert"` "Enter a search term." message instead of a
   neutral empty state. Ticket 03.

## Out of scope

- **Desktop sparseness on login/mail/search/contacts** (rank 4, remainder): a
  deliberate density/branding decision, not a defect; needs maintainer design
  input before any ticket.
- **Test-data look of the captures** (rank 5): artifact of the probe account
  (`shots sent-view probe` subjects, duplicate contacts), not a product issue.
- **Filters "server could not be reached"** (rank 2): dev-environment
  ManageSieve availability; the error presentation itself is already covered by
  v1.7.3 ticket 01 tests.

## Verification

Per repo working agreements: every ticket is implemented by a `worker`
subagent test-first (tdd + use-modern-go + baseline-ui/fixing-accessibility
skills as applicable), gated by `go build ./...`, `go vet ./...`,
`go test ./...`, and independently reviewed by the `reviewer` subagent with
fresh context against the ticket's acceptance criteria before it counts as
done. Findings are fixed by a follow-up worker pass and re-verified.
