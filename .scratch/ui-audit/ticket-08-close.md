# Ticket 08 — close-out pass: status resolved, checkpoint commit taken

Date: 2026-11-19. Tree: `/home/claude/webmail`, branch as-is, no push/tag/amend/
rebase/reset/stash. No server started, stopped or reconfigured; nothing seeded;
the suite was **not** re-run (gate already green after the final edit, and root
`go test ./...` expunges test1's INBOX for no evidence gain).

## 1. Ticket resolved

`.scratch/webmail-v1.10/issues/08-filters-coherence.md`:

- `**Status:** open` → `**Status:** resolved` (line 3).
- Appended a dated `### Close-out — 2026-11-19 (resolved)` block to
  `## Comments` with the eight required records:
  1. the state policy — one of three exclusive branches keyed on
     `filtersPage.Loaded` (set only by `reloadFilters`), and why `Loaded`
     rather than `Error` (a failed **save** also sets `Error`, but the store
     answered, so the list is known and the script still fixable);
  2. the four original contradictions are **structurally impossible** (picker,
     `(no scripts yet)`, `placeholder="vacation"`, `Server SIEVE:` cap are
     inside the `Loaded` branch only);
  3. geometry wins — 922/922 at 1440, 348/348 at 390 (were 475/1152), If/Then
     columns both x 82 at 390 (ticket 02's 47px hand-off → 0px), Scripts row
     922 of 948px, placeholders whole;
  4. the P1 — `beginFilterWrite` echoes the submitted content and stops before
     dialing the write when the load failed, rendering the draft branch; one
     dial per write on a dead store; the mid-request-recovery trade-off;
  5. the other four P2s and their landing (stale-error reset in
     `reloadFilters`, four dead error assignments deleted, test gaps closed,
     fixture PNGs in `ticket-08-shots/index.md`);
  6. `.filters-delete` by measurement (45.7 × 22.5 at y 183.1 →
     71.7 × 36 at y 176.4), recorded as **contradicting** the phase-0
     "REFUTED" verdict — direct measurement is the authority;
  7. the standing limit — the draft branch's pixels are **NOT MEASURED**, markup-
     test-pinned only;
  8. gate exit codes (server tests 0, gofmt 0, build 0, vet 0, `go test ./...` 0
     over 30 packages in 49.1s) and post-seed IMAP `SELECT INBOX` → 50 EXISTS.

Earlier `**Status:**` left `open` mentions in the pass and follow-up comments
were left intact — they record the state of those passes, and the close-out is
the supersession. My write went only to that one ticket file.

Pre-commit `git status --porcelain`: 6 modified tracked files plus untracked
audit docs and throws of PNGs (72 entries). The handler files in the change are
`internal/server/filters.go` (M, 77 lines: +1 `Loaded`, +1 `Submitted`,
`beginFilterWrite` rewrite, stale-error reset, four dead assignments deleted) and
`internal/server/filters_internal_test.go` (M, +226) — a behaviour change, not a
style change, alongside `static/app.css`, `templates/partials/filters.html` and
`internal/server/account_pages_css_test.go`.

## 2. Checkpoint commit

Staged by explicit pathspec (no globs, no `git add -A`):

- `internal/server/filters.go`, `internal/server/filters_internal_test.go`,
  `internal/server/account_pages_css_test.go`, `static/app.css`,
  `templates/partials/filters.html`
- `.scratch/webmail-v1.10/issues/08-filters-coherence.md`
- `.scratch/ui-audit/ticket-08-pass.md`, `ticket-08-followup.md`,
  `review-ticket-08-handler.md`, `review-ticket-08-css.md`,
  `review-ticket-08-followup.md`

Excluded deliberately: every `.png` (including the whole of
`.scratch/ui-audit/phase0-shots/`), `shots/`, `ticket-08-shots/` (binary
captures; `index.md` stays untracked with them), `tools/browser-smoke/shots`,
and this file (`.scratch/ui-audit/ticket-08-close.md`).

Staged-set verification, before committing:

- `git diff --cached --name-only | grep -i '\.png$'` → **no matches**.
- Every staged path run through `file -b` → **no ELF** (all text/markdown/Go).
- Secret scan of `git diff --cached` (1467 lines): no credential values. The
  only hits for `password|secret|token|key` are the word "token(s)" in the
  design-token sense and the Go `user.Password` field passes to the store; no
  env value, no PEM header, no `AKIA`/`ghp_`/`glpat-`/`xoxb-` match, no long
  high-entropy blob outside markdown prose, `dev.env` not referenced.

Commit: `4dbada3  v1.10: filters coherence (ticket 08)` — one commit, 11 files,
+1127/−44. Body states the behaviour change plainly (one truthful state keyed on
`Loaded`, the draft branch that preserves a submitted script when the store
cannot be read, the write short-circuit, the four deleted dead error
assignments) and the geometry wins (0px control columns, 922/922 and 348/348,
boxed Delete from measurement).

## 3. Post-commit verification

- `git log --oneline -3`: `4dbada3` (this commit), `5db6838` ticket 07,
  `a235705` ticket 06 — linear, no amend of prior commits.
- `git show --stat --oneline HEAD`: 11 files as listed above;
  `filters.go` +40/−28, `filters_internal_test.go` +226, `account_pages_css_test.go`
  +73, `static/app.css` +115, `templates/partials/filters.html` +27,
  ticket issue +214.
- `git status --porcelain`: 61 entries, **0** staged (`git diff --cached` empty),
  **0** modified tracked files — i.e. clean for source. Remaining dirty paths are
  all untracked and intentionally outside this lane's boundary: 50 PNGs under
  `.scratch/ui-audit/phase0-shots/` and `ticket-07-shots/`, `shots/`,
  `ticket-08-shots/`, `tools/browser-smoke/shots`, this close-out file, and the
  ticket-07 audit docs (`review-ticket-07-*.md`, `ticket-07-pass/followup/close.md`,
  `ticket-06-close.md`) that belong to the previous lane.

Boundary respected: no source, test, template, `static/`, `docs/`, `DESIGN.md`,
`.pi/`, `scripts/`, spec, other issue-file or `tools/browser-smoke/**` edits were
made; the only file edit was the ticket.
