# Ticket 07 close-out and checkpoint commit

Date: 2026-11-19. VM shell access used for all observations below; nothing
installed, no test suite re-run (the gate had already run green after the final
edit and root `go test ./...` expunges test1's INBOX).

## Step 1 — ticket resolved

`/home/claude/webmail/.scratch/webmail-v1.10/issues/07-compose-completion.md`

- Line 3: `**Status:** open` → `**Status:** resolved` (verified: `grep -n '^\*\*Status' file` → `3:**Status:** resolved`).
- Appended `### Pass 3 (close-out, 2026-11-19) — resolved` to `## Comments`
  (+250/−? on that file; the ticket delta is 250 insertions), covering all nine
  required points:
  1. Triage as the headline — `.panel` DONE by 01, one `.field` placement / no
     128px label column DONE by 02, `:disabled` + boxed hover DONE by 06; the
     real remainder was a back link, the attachment inner frame, two tracks.
  2. Artifact table with verdicts: `review-ticket-07-templates.md` (Angle A,
     7 checks, Finding 1 the unverified footer claim, APPROVED),
     `review-ticket-07-css.md` (Angle B, CHANGES REQUESTED, 1 P1 + 2 P2),
     `ticket-07-followup.md` (fix pass), `review-ticket-07-followup.md`
     (closure: **APPROVE**, every item CLOSED).
  3. Double-frame fix and how it was reached: sizing could not remove the second
     frame; the chip's own 1px border *was* it (x 493, 498, 619, 946), so the
     border is removed — `::file-selector-button { padding: 0; background: none;
     border: 0; color: var(--text); font: inherit; cursor: pointer }`. One frame
     at x 493, 946; 37→36px at 1440, 37→46px at 390; input stayed native, no JS.
  4. The P1: UA paragraph margins on swapped children kept the reserved slot
     growing — measured **15px** (not ~32px; one 15px margin collapses through
     the borderless slot) — fixed by `#compose-status > * { margin: 0 }`, pinned
     by `TestAppCSSComposeReservedSlotsPinTheirChildren`.
  5. The self-correction recorded plainly: pass 1's "Δ 0px" was measured on the
     actions row *above* the slot and proved nothing; the shift showed below the
     form in document height (1262 → 1277 pre-fix).
  6. The two P2 decisions: phone height kept at 46px (token-derived, above the
     44px floor; forcing 44 needs a literal `2px`), and "accent-coloured" →
     "body-ink" to match `color: var(--text)` (`contrastPairs` has no
     accent-on-`--surface-muted` pair; measured 4.15:1 is under AA).
  7. Measurement method and honesty: loading state **synthesised**
     (`class="htmx-request"` + a real `<p class="saved">`), throwaway chromedp
     probe at `/tmp/t07probe` outside the repo; `grep htmx-request templates/`
     → no match, `static/compose.js` untouched.
  8. Backlog for ticket 10: the pin test's `margin: 0` check is a substring
     match, so `margin: 0 0 var(--space-1)` would pass it; ticket 10's
     positive-gate work should parse the declaration instead.
  9. Gate exit codes in the required order — `go test -count=1
     ./internal/server/` 0, `gofmt -l .` 0 (no output), `CGO_ENABLED=0 go build
     ./...` 0, `go vet ./...` 0, `go test -count=1 ./...` 0 (incl.
     `tests/integration`, 48.9s) — then `scripts/seed-mail.sh test1` →
     "appended 50 fixture messages", IMAP SELECT INBOX → **MESSAGES 50**.

Facts re-verified in the tree before writing, not taken on trust:
`static/app.css:3120` chip rule states `padding: 0; background: none; border: 0`
(plus `color: var(--text)`, `font: inherit`, `cursor: pointer`, `margin-right`);
`app.css:3165-3168` `#compose-status { min-height: var(--control-height);
margin: 0 }` and `:3177-3179` `#compose-status > * { margin: 0 }`;
`app.css:3054` `.compose > .section-back { display: inline-block;
margin-bottom: var(--space-2) }`; test functions
`TestAppCSSComposeFileControlIsAControl:102`,
`TestAppCSSComposeReservesTheStatusTrack:144`,
`TestAppCSSComposeReservedSlotsPinTheirChildren:172`,
`TestComposeCarriesTheSharedBackLink:349`. The three review artifact verdicts
were read from the artifact files themselves.

## Step 2 — checkpoint commit

Dirty state before staging (`git status --porcelain`): 6 tracked modifications —
the ticket file, `internal/server/compose_css_test.go`,
`internal/server/compose_internal_test.go`,
`internal/server/compose_login_grammar_css_test.go`, `static/app.css`,
`templates/partials/compose.html` — plus 59 untracked paths, almost all PNGs in
`.scratch/ui-audit/phase0-shots/`, `.scratch/ui-audit/ticket-07-shots/`,
`shots/` and `tools/browser-smoke/shots`, and six untracked markdown artifacts
(two ticket-07 reviews, the two ticket-07 pass/follow-up notes, one review
follow-up, `ticket-06-close.md`), plus this file.

Staged with an explicit pathspec — only those six tracked files. Excluded by
construction: every `.png`, `tools/browser-smoke/shots`, `shots/`,
`.scratch/ui-audit/ticket-07-shots/`, and `.scratch/ui-audit/ticket-07-close.md`.

Binary/secret verification:
- `git diff --cached --name-only | grep -i '\.png$'` → no output (exit 1).
- ELF scan over every staged path (`file -b` | grep ELF) → no matches.
- Secret scan of `git diff --cached` for
  `token|secret|password|passwd|api[_-]?key|BEGIN … PRIVATE KEY|AKIA…|ghp_…`:
  only prose matches — the words "token"/"tokens" in CSS comments and ticket
  text. No credential values.

Commit `5db6838` — `v1.10: compose surface completion (ticket 07)`, one commit,
no push/tag/amend/rebase/reset/stash. Body records the triage (three of four
already delivered by 01/02/06), the single-frame control via
`::file-selector-button` with the file input left native, the compose back link
matching the pinned markup, the two reserved tracks, and the
`#compose-status > *` reset with its measured 15px. All test changes, including
`TestAppCSSComposeReservedSlotsPinTheirChildren` inside the already-tracked
`compose_css_test.go`, are in the commit (no new test *file* was created, so
nothing was missed on that count).

## Step 3 — verification

```
$ git log --oneline -3
5db6838 v1.10: compose surface completion (ticket 07)
a235705 v1.10: state primitive (ticket 06)
719c032 v1.10: message-row legibility at 390px (ticket 05)

$ git show --stat --oneline HEAD | tail -20
5db6838 v1.10: compose surface completion (ticket 07)
 .../webmail-v1.10/issues/07-compose-completion.md  | 250 ++++++++++++++++++++-
 internal/server/compose_css_test.go                | 142 ++++++++++++
 internal/server/compose_internal_test.go           |  22 ++
 internal/server/compose_login_grammar_css_test.go  |   2 +-
 static/app.css                                     |  72 +++++-
 templates/partials/compose.html                    |   6 +
 6 files changed, 486 insertions(+), 8 deletions(-)

$ git status --porcelain   # 59 untracked only; 0 staged, 0 modified
```

The working tree is clean apart from untracked PNGs/shots and the untracked
audit markdown (the review artifacts, the two pass notes, `ticket-06-close.md`
and this file). Ticket 08 therefore starts from a clean diff boundary: no
tracked file is dirty and nothing is staged.

## Not done, deliberately

- No test run (gate already green; root suite would wipe test1's INBOX).
- No server start/stop/reconfigure, no seeding.
- No source, test, template, `static/`, `docs/`, `DESIGN.md`, `.pi/`,
  `scripts/`, spec, other issue file or `tools/browser-smoke/**` edit.

## Residual risks

- The close-out text trusts the recorded gate exit codes; it did not re-establish
  them, per instruction.
- The review artifacts referenced by the ticket (and this file) remain untracked,
  so a fresh clone would have the resolved ticket but not its review record.
  If that record should be durable, it needs its own commit.
