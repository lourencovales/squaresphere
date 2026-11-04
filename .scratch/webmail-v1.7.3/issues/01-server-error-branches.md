# 01: Cover the server's handler failure branches

**Status:** resolved
**Type:** task

`internal/server` carried the module's largest uncovered block, and it was
mostly error handling rather than dead code: the pages rendered when CalDAV,
CardDAV or ManageSieve refuses, confirmations that cannot name their object, and
the sent-copy filer's failure contract.

## Acceptance

- Calendar: a failed event/delete read reports the reason; a malformed
  `recurrence_id` is refused rather than widening the scope; the delete
  confirmation requires an event path; an incomplete visibility post saves
  nothing.
- Contacts: a failed confirmation read, delete and save are reported; a failed
  save keeps the typed values; the per-contact email cap, the email search
  match, the display-name fallback and autocomplete's bound/failure tolerance
  are pinned.
- Filters: the `/filters/script` route is tested (previously 0%); the delete
  confirmation handles a missing, unloadable and unknown script; a plain store
  failure is distinguished from a Sieve compile error; the builder rejects an
  unknown action.
- Sent copies: a failed `\Sent` filing still clears the draft with both errors
  joined; a borrow failure is reported; one mutex per account and concurrent
  copies run clean under `-race`.
- The pooled-connection adapters (`pool_message`, `pool_part`, `pool_folders`,
  `pool_drafts`) are reachable from an in-package test through a narrow borrower
  seam, with production still wrapping `*imap.Registry`: select-on-difference,
  release on every path, the shared download cap, the folder tree mapping, the
  attention-folder create, the quota read, and the draft marker/lock are pinned.
- `docs/coverage.md` carries the re-measured table and names what is left.

## Answer

Five new test files (`calendar_errors_`, `contacts_errors_`,
`filters_script_`, `pool_sent_`, `helpers_internal_test.go`) plus a
zero-value-safe `writeErr` on the contacts fake. `internal/server` 80.0% (915
uncovered) → 82.1% (820 uncovered), module 80.7% → 81.6%, `./scripts/ci.sh` CI
OK. The baseline was re-measured on `9ec847f` in a clean worktree. The pool adapters over the
concrete `*imap.Registry` remain out of reach in-package and are recorded in
`docs/coverage.md` rather than hidden.
