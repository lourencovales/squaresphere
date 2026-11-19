# v1.10 checkpoint commit — report

## 1. Ignore policy: `.scratch/` is tracked, not ignored

- `git check-ignore -v .scratch` → exit **1** (no match): `.scratch/` is **not** gitignored.
- `git ls-files .scratch | wc -l` → **243** files already tracked.
- Conclusion: `.scratch/` is a tracked, version-scoped issue/audit tree. The new spec,
  issue and audit files are therefore committable as normal content. No force-add was
  needed or used.

## 2. Staging

Staged with an explicit pathspec so binaries stayed out:

```
git add -A -- . ':(exclude)*.png' ':(exclude)tools/browser-smoke/shots' \
               ':(exclude).scratch/ui-audit/checkpoint-commit.md'
```

Verification before commit:

- `git diff --cached --name-only | grep -i '\.png$'` → **no matches**.
- `git diff --cached --numstat | awk '$1=="-"'` → **no binary entries** (all text).
- Staged total: **46 files, 3645 insertions(+), 78 deletions(-)**.

### Second binary caught and excluded

`tools/browser-smoke/shots` is an **untracked 5.8 MB statically linked ELF binary**
(`ELF 64-bit LSB executable, Go BuildID ...`, dated Nov 19 08:24) — a build output of
`cmd/shots`. It was excluded from the commit and left in the tree.

Note for the record: the sibling binaries `tools/browser-smoke/minprobe` and
`tools/browser-smoke/smoke` **are already tracked** in history (pre-existing repo
practice, not introduced here). I did not touch or remove them — that is out of scope
for this checkpoint. The new `shots` binary was not added to match.

## 3. Commit

- Hash: **`ae86976`**
- Subject: `v1.10: page shell grammar and reader capture (tickets 01, 12)`
- Parent: `50f6856 v1.9: close the phase - outcome and follow-ups recorded`
- One commit. No push, no tag, no amend, no rebase, no reset, no stash.
- Branch state after: `## main...origin/main [ahead 1]` — **local only**.

Body records: the `.panel` + `--text-title` + page-column grammar across the eight
routes, the `search-toolbar` double-inset fix, the four P2 test pins, the
`openReaderStep` click fix with its first capture test, and the spec + 12 issue files
plus the ui-audit markdown set.

### Content committed (highlights)

- `static/app.css` — 108 lines changed (grammar + inset fix)
- `templates/partials/{compose,contacts,filters,search-page,settings}.html` — page-shell markup
- `internal/server/page_shell_css_test.go` — new, 169 lines
- 8 existing CSS/internal test files — the P2 pins
- `tools/browser-smoke/cmd/shots/{main.go,capture_test.go}` — `openReaderStep` fix + capture test
- `.scratch/webmail-v1.10/{spec.md,issues/01..12}` — 13 files
- `.scratch/ui-audit/*.md` — 15 review/gate/visual reports, plus
  `phase0-shots/{MANIFEST.md,index.md}`

## 4. Deliberately excluded

| Item | Count | Size |
| --- | --- | --- |
| `.scratch/ui-audit/phase0-shots/*.png` | **50** | `du -sh` → **5.6M** |
| `tools/browser-smoke/shots` (ELF) | 1 | 5.8M |

Screenshot sets belong outside the tree at `/home/claude/webmail-shots/`; binaries do
not belong in history.

## 5. Remaining working tree

```
?? .scratch/ui-audit/phase0-shots/*.png   (50 files)
?? tools/browser-smoke/shots              (5.8M ELF)
```

Nothing staged (`git diff --cached` empty). This report file was written after the
commit, so it is the only other untracked path at rest. Expected dirty set is exactly
the excluded PNGs plus the untracked build binary.

## 6. What was not done

No tests run — in particular root `go test ./...` was **not** invoked, because it
expunges test1's INBOX and would leave the capture fixture empty. `:8080` / `:8081`
untouched. No source, issue or spec file edited. Not pushed.
