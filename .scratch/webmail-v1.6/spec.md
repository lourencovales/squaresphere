# webmail v1.6 — UX continuity and recovery

**Status:** resolved
**Source:** rendered UX/UI review of v1.5 at `66564d7`
**Test seams:** public HTTP/template routes and browser DOM/focus interactions, confirmed by the requester
**Direction:** preserve the everforest design language and server-rendered htmx architecture; no threading, Trash, or framework work

## Scope

1. Restore focus after swaps that replace their trigger; preserve browser history; return search-opened messages to their results.
2. Complete compose with explicit next actions and make saved drafts recoverable.
3. Expose `j`/`k` row navigation through DOM focus and appropriate semantics.
4. Confirm Sieve-script and calendar-event deletion using the existing confirmation pattern.
5. Reduce mobile message-action density, improve touch targets, remove duplicate calendar period labels, and eliminate raw calendar colours.
6. Integrate only independently reviewed lanes; update design/frontend documentation and run the full gate.

## Constraints

- Every change ships with red-green tests at the confirmed public seams.
- Each ticket receives a bounded independent `reviewer` pass; findings are fixed and re-verified.
- Go 1.27 style; `go build ./...`, `go vet ./...`, and `go test ./...` pass.
- Native HTML and htmx first; no new client state or dependencies without a demonstrated need.
- Preserve existing delete semantics, IMAP as source of truth, and both light/dark themes.
- Browser smoke remains in `tools/browser-smoke/` and outside the root module.

## Acceptance

The six issue files define ticket-level acceptance. Integrated acceptance includes keyboard-only message/search navigation, draft round-trip including attachments where supported by the existing draft representation, confirmed destructive actions, and 1440×900 / 390×844 rendering without horizontal page overflow.
