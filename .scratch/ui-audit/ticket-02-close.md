# Ticket 02 close-out and checkpoint commit

## 1. Ticket resolved

`.scratch/webmail-v1.10/issues/02-field-primitive.md`:

- `**Status:** open` → `**Status:** resolved` (line 3).
- Appended a `### Close-out (2026-11-19) — resolved` block to `## Comments`, in the requested
  order:
  1. The four review artifacts and their verdicts — `review-ticket-02-tests.md` (Angle A,
     APPROVED, 7/7, three P2), `review-ticket-02-css.md` (Angle B, CHANGES REQUESTED — one P1
     F1, two P2), `ticket-02-verify.md` (independent shell verification, all five measurable
     claims AGREE), `review-ticket-02-followup.md` (closure re-verify, all five items CLOSED, no
     regressions).
  2. F1 as reconciled, with the measured proof: compose pitch 82→74px at 1440 and 90→82px at
     390 (−8 = the removed gap, both landing on the predicted 74/82), the margin-less sibling
     `.compose-format` 53→57px (+4, 8→12px rung), images named
     (`compose-1440x900-light.png`/`-dark.png`, `compose-390x844-light.png`/`-dark.png`).
  3. The three P2 fixes and their tests: primitive singularity
     (`strings.Count(css, "\n.field {\n") == 1`, verified red with "declares the .field row 2
     times, want exactly 1"), login coverage
     (`TestAppCSSLoginFieldsTakeTheSharedControlBox`), boundary-aware
     `TestAppCSSComposeHasNoLabelColumn`.
  4. The one measurement recorded as not measured: `.search-more-body`'s wrapped-row rhythm —
     disclosure closed in every capture, structural coverage only.
  5. Explicitly left alone: F2 (cascade-inert phone `.field` rule, deliberately pinned) and F3
     (`.pi/skills/design/baseline-ui/SKILL.md:110` omits `0.9rem`; skill owner's file, not edited
     here).

Nothing else in the file was touched. Date taken from the host clock (`date -I` →
`2026-11-19`), not invented.

## 2. Repo state before staging

`git status --porcelain` at HEAD `ae86976` was: **18 modified** paths
(the ticket, `static/app.css`, eight `templates/partials/*.html`, eight
`internal/server/*_test.go`) plus **2 untracked code/doc additions**
(`internal/server/page_shell_field_internal_test.go`, the ui-audit markdown set), **50 untracked
PNGs** under `.scratch/ui-audit/phase0-shots/`, and **1 untracked 5.99 MB ELF** at
`tools/browser-smoke/shots` (`file` → `ELF 64-bit LSB executable, x86-64 … Go BuildID … with
debug_info, not stripped`, a `cmd/shots` build output). No staged changes existed beforehand.

## 3. Staging and binary exclusion

```
git add -A -- . ':(exclude)*.png' ':(exclude)tools/browser-smoke/shots' \
               ':(exclude).scratch/ui-audit/ticket-02-close.md'
```

Verification before commit:

- `git diff --cached --name-only | grep -i '\.png$'` → **no matches** (grep exit 1).
- `git diff --cached --numstat | awk '$1=="-"||$2=="-"'` → **no binary entries**; every staged
  path is text, and `file -b` over each staged path reported no `ELF`/`executable`/`binary`
  match.
- Staged total: **26 files, 1606 insertions(+), 283 deletions(-)**.

Binaries excluded: the 50 PNGs and the one ELF. This file
(`.scratch/ui-audit/ticket-02-close.md`) was also excluded, per the pathspec in the task, so the
commit boundary is the ticket-02 change only.

## 4. Commit

- Hash: **`34547e8`**
- Subject: `v1.10: the .field primitive (ticket 02)`
- Body covers: the seven deleted per-surface classes plus the two 7rem label-column grids
  replaced by `.field`/`.field--wide`; compose's eight label rows on one 493/494px edge from
  two edges 128px apart; the `.compose-grid`/`.search-form` margin-vs-gap rhythm reconciled to a
  single `--space-3` authority (with the 82→74 / 90→82 pitch figures); the singularity pin; the
  three P2 test additions. Screenshots noted as staying out of history, matching `ae86976`.

One commit only — no push, tag, amend, rebase, reset or stash was run.

## 5. Verification after commit

`git log --oneline -2`:

```
34547e8 v1.10: the .field primitive (ticket 02)
ae86976 v1.10: page shell grammar and reader capture (tickets 01, 12)
```

`git show --stat --oneline HEAD` — 26 files changed, 1606 insertions(+), 283 deletions(-);
the diff touches only `static/app.css`, the eight templates, the nine test files (one new:
`internal/server/page_shell_field_internal_test.go`), the ticket, and the ui-audit markdown.

`git status --porcelain` after the commit: **51 untracked paths, nothing modified, nothing
staged** — the 50 PNGs under `.scratch/ui-audit/phase0-shots/` and `tools/browser-smoke/shots`
(the ELF). Plus this report itself, written after that check. That is the expected remainder:
no source, template, test or doc path is dirty, so ticket 03 starts from a clean diff boundary.

## 6. Constraint audit

- Edited: the ticket-02 file and this report. No source, test, template, `docs/`, `DESIGN.md`,
  `.pi/`, spec, other issue file or `tools/browser-smoke/**` file was edited.
- No test was run (the gate passed after the final change: `go test ./internal/server/`,
  `gofmt -l .`, `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `go test -count=1 ./...`, the
  last at integration 48.016s). Deliberately not re-run: a root `go test ./...` would expunge
  test1's INBOX for no benefit. No gate run is needed to accept this change — it is a status
  flip plus a commit.
- `:8080` and `:8081` were not stopped, restarted or reconfigured; nothing was seeded.
