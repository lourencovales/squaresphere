# Ticket 05 close-out and checkpoint commit (2026-11-19)

Outcome: ticket 05 **resolved**, checkpoint commit **719c032**
`v1.10: message-row legibility at 390px (ticket 05)`. No source, test,
template, stylesheet, doc, spec or other issue file was touched in this pass;
the only edit was the ticket's own status line and a `## Comments` close-out
block (`### Pass 3 — close-out (2026-11-19)`), recording:

1. The four artifacts and their verdicts — Angle A `review-ticket-05-templates.md`
   (CHANGES REQUESTED, 1 P1 + 3 P2), Angle B `review-ticket-05-css.md`
   (APPROVED, 9/9, 2 P2 comment-level), `ticket-05-followup.md` (fix pass),
   `review-ticket-05-followup.md` (APPROVE, all six CLOSED, no regressions).
2. The measured outcome — subject lane 96 → 124px; sender "Dev Fixture" whole
   (11 chars, was 7 + "…"); subject 10 → 13 visible characters; no-attachment
   gap 58 → 14px; desktop 1440 unchanged (0 differing row pixels).
3. The ADR-0018 resolution — reservation holds above 48rem via the
   `display: contents` wrapper, yields below it through one `auto` glyph cell.
4. The recorded trade and its limits — 0 / 16 / 36px subject-origin drift; the
   both-glyph lane 88px pinned as a >=88 floor, still below the 96px the audit
   called unreadable. Both parked on the backlog line.
5. The corrected records — the `title`-on-touch claim superseded (hover-only;
   touch recovery is opening the row); "up to 1rem" raggedness corrected to 36px.
6. Gate exit codes (all 0, incl. `go test -count=1 ./...`) and the post-seed
   IMAP count (INBOX 50).
7. The backlog line verbatim, naming both levers (hide the always-on 28px
   selection column at phone width; or move glyphs trailing).

## Staging discipline

Staged by explicit pathspec: `static/app.css`,
`templates/partials/message-list.html`, the four `internal/server` tests, the
ticket, and six UI-audit records (`ticket-05-pass.md`, `ticket-05-followup.md`,
`review-ticket-05-templates.md`, `review-ticket-05-css.md`,
`review-ticket-05-followup.md`, plus the still-uncommitted `ticket-04-close.md`).

Excluded: no `.png` is staged (`git diff --cached --name-only | grep -i '\.png$'`
returned nothing); `shots/` and `tools/browser-smoke/shots` (an ELF binary, not a
directory) are untracked; this file is untracked by instruction.

Checks on the staged set: no staged blob is ELF (typed each staged blob);
secret scan `grep -iE 'password|secret|token=_|BEGIN .*PRIVATE KEY'` returned
only the word "token" in design-token prose — no credential, key or password.

## Verification

`git log --oneline -3` → 719c032, f1c5ac0, ff1efef. `git show --stat --oneline
HEAD` → 13 files changed, 949 insertions(+), 47 deletions(-). `git status
--porcelain` → 52 entries, all excluded artefacts: 50 untracked phase0 PNGs,
`shots/`, `tools/browser-smoke/shots`, and this file. No push, tag, amend,
rebase, reset or stash; the test suite was not re-run (green after the final
edit per the gate record).
