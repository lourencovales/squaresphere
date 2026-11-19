# Ticket 04 — close-out and checkpoint commit

Ticket 04 resolved and committed; ticket 05 starts from a clean diff boundary.
Nothing was rebuilt, reseeded, or served on `:8080` / `:8081` / `:8082`, and the
test suite was **not** re-run (the gate had already gone green after the final
change; re-running the root suite expunges `test1`'s INBOX for no benefit).

## Step 1 — the ticket

`.scratch/webmail-v1.10/issues/04-phone-density.md`

- `**Status:** open` → `**Status:** resolved` (line 3).
- Appended `### 2026-11-19 — close-out` at the end of `## Comments`, recording:
  1. **The four artifacts and verdicts** —
     `review-ticket-04-templates.md` (Angle A: **CHANGES REQUESTED**, 1 P1 + 3 P2),
     `review-ticket-04-css.md` (Angle B: **CHANGES REQUESTED**, 1 P1 + a wording P2),
     `ticket-04-followup.md` (the fix pass), and
     `review-ticket-04-followup.md` (closure: **APPROVE**, all six findings
     CLOSED, no regressions).
  2. **The six fixes, one line each, with where each landed** — the `matchMedia`
     `change` listener restoring the wide shape (`static/nav.js`); the
     `.folder-quota .quota-bar` flex geometry, `width: auto` + `max-width: 100%`
     (`static/app.css`); the dead `.search-filters` removal and corrected
     precedent text (`static/nav.js` + the above Pass comment); the ~107px phone
     load shift recorded, 307 open → 200 closed; the settle re-centring gated on
     `#folder-list`; the `~105px` → `~107px` wording correction at all three
     sites.
  3. **The measured outcome** — chrome above row 1 **295px → 200px**; rows in
     the fold **~11 → 13 fully visible (the 14th clipped 5px by the pinned footer
     band from ticket 03)**, raw fold 14; desktop 1440×900 unchanged.
  4. **The parent's ruling on the row count, verbatim**: "The acceptance asked
     for materially more than ~11 rows. 13 fully-visible rows (14th clipped by
     the sticky footer band from ticket 03) is accepted. The 5px clip is the
     pinned footer behaving as decided — tall content scrolls beneath it, and the
     full row is reachable at scroll end. Not a defect; not to be 'fixed' by
     shrinking chrome further."
  5. **The two honesty items** — browser rotation NOT exercised (structural
     verification only; `tools/browser-smoke` cannot resize a live page), and
     quota-present geometry NOT MEASURABLE (the reference server advertises no
     `QUOTA`, so no `<progress>` exists on any capture; geometry pinned
     structurally, no screenshot claimed).
  6. **Gate exit codes and the post-seed fixture** — `go test -count=1
     ./internal/server/`, `gofmt -l .`, `CGO_ENABLED=0 go build ./...`,
     `go vet ./...`, `go test -count=1 ./...` all **exit 0** (30 packages ok,
     `tests/integration` included); `scripts/seed-mail.sh test1` then appended
     50 and IMAP reported `MESSAGES 50`.

Only that one file was edited outside of git operations.

## Step 2 — the checkpoint commit

`git status --porcelain` before staging: 7 modified tracked files
(`.scratch/webmail-v1.10/issues/03-pinned-footer.md`,
`…/04-phone-density.md`, `internal/server/layout_grammar_css_test.go`,
`internal/server/mail_density_css_test.go`, `static/app.css`, `static/nav.js`,
`templates/partials/mail.html`), 1 untracked Go file
(`internal/server/mail_density_internal_test.go`), the untracked `.scratch/ui-audit/{ticket,review}-*`
markdown artifacts from tickets 02–04, 52 untracked `.png`s under
`.scratch/ui-audit/phase0-shots/`, the `shots/` PNG directory at the repo root,
and the ELF `tools/browser-smoke/shots`.

Staged by explicit pathspec — every tracked modification plus the untracked
`.go` and `.md` files, excluding all `.png`, `shots/`,
`tools/browser-smoke/shots` and this file (`ticket-04-close.md`).

Checks before committing:

- `git diff --cached --name-only | grep -i '\.png$'` → no output, exit 1.
- `file` on every staged path → no ELF (the only ELF in the tree,
  `tools/browser-smoke/shots`, is untracked and unstaged).
- Secret scan of the staged diff: 14 hits, all the word "token" in
  design-token prose — no credential, key or password.

Commit **`f1c5ac0` — `v1.10: phone density (ticket 04)`**, 20 files,
**+1977 / −21**, no push, tag, amend, rebase, reset or stash. The body carries
the mechanics (phone-only disclosure with the summary hidden above the
breakpoint; quota folded into the folder strip; 295→200px chrome and ~11→~13
rows; the `matchMedia` rotation guard; the dead `.search-filters` removal; the
~107px load shift recorded) plus one honest note that the checkpoint also
carries the pending ticket-02/03 audit notes, so ticket 05 inherits a clean
working tree.

## Step 3 — verification after the commit

- `git log --oneline -3` → `f1c5ac0` (this commit), `ff1efef`, `f450e04`.
- `git show --stat --oneline HEAD` → the 20 files above; `static/app.css` +78,
  `static/nav.js` +87, `templates/partials/mail.html` +10, the two new/edited
  Go test files, the ticket, and the audit markdown.
- `git status --porcelain` → untracked only: 52 PNGs under
  `.scratch/ui-audit/phase0-shots/`, `shots/`, `tools/browser-smoke/shots`
  (ELF), plus this excluded report. No modified or staged paths
  (`git diff --cached --name-only` empty).

## Residual notes for the parent

- This report is deliberately **not** in the checkpoint commit, per the
  instruction that excludes `.scratch/ui-audit/ticket-04-close.md`; if it should
  be tracked, it needs a follow-up add. `ticket-02-close.md`,
  `ticket-03-*.md`, `review-ticket-0{3,4}-*.md` and `smtp-cert-probe.md` **are**
  now tracked.
- The 52 untracked PNGs and the untracked `shots/` directory are still the only
  PNGs in the tree; nothing in `.gitignore` covers them, so they will keep
  showing up in `git status` (candidate: a `.gitignore` entry, not done here —
  outside this task's edit boundary).
