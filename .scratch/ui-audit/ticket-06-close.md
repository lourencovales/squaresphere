# Ticket 06 — close-out and checkpoint commit

Date: 2026-11-19. Run scope: resolve ticket 06, take a checkpoint commit so ticket
07 starts from a clean diff boundary. No source, test, template, stylesheet, docs,
spec, script or other issue file was edited; only
`.scratch/webmail-v1.10/issues/06-state-primitive.md` and git commands.

## 1. Ticket resolved

- `**Status:** open` → `**Status:** resolved` (line 3).
- Appended `### Pass 3 — close-out (2026-11-19)` to `## Comments` (+367/−… on the
  file), recording: the four artifacts and verdicts; the seven defects and where
  each landed; the two P1-class hover gaps and how they closed; the measured
  contrast work with the reviewer's inset-ring design verdict; the
  outline-vs-focus distinction; the honesty item that hover and focus are NOT
  MEASURED visually; the `.grid-event` backlog line; and the gate exit codes plus
  the post-seed IMAP count.

### One correction against the brief

The close-out brief said "one `.empty-state` primitive across **ten** template
sites". The tree renders **nine**:

```
$ grep -ro 'panel empty-state' templates/ | wc -l
9
```

`search.html` ×2, `message-list.html` ×2, `folder-list.html`, `realtime.html`
(OOB folder-list swap), `contacts.html`, `calendar.html` ×2 — six partials. The
ticket's own Pass 1 enumerated the same nine, and Pass 2's "eight templates" is
the same imprecision. Written as **nine** in the close-out, with the count
command and the discrepancy stated inline; "ten" would have been a false record.

## 2. Checkpoint commit

Pre-commit `git status --porcelain` (abridged): 12 modified tracked paths — the
ticket file, `static/app.css`, six template partials, `internal/server/messages.go`
and four `*_internal_test.go`; untracked: `internal/server/state_css_test.go`, the
five ticket-06 audit artifacts plus `ticket-05-close.md`, 50
`.scratch/ui-audit/phase0-shots/*.png`, a stray `shots/` directory of PNGs, and
`tools/browser-smoke/shots` (a 5.9 MB executable binary, not a directory).

Staged with an explicit pathspec (20 paths). Excluded: every `.png`
(`.scratch/ui-audit/phase0-shots/**`, `shots/**`), `tools/browser-smoke/shots`,
and `.scratch/ui-audit/ticket-06-close.md` (this artifact).

Checks before committing:

| check | result |
| --- | --- |
| `git diff --cached --name-only \| grep -i '\.png$'` | no output |
| ELF scan of staged paths (`file -b`) | no ELF |
| `git diff --cached` secret scan (`secret\|token\|password\|api_key\|PRIVATE KEY\|ghp_\|gitea_\|AKIA…`) | only the word "token" in design-token prose (`--accent`, `--border`, `TestAppCSSTokenContrast`); no credential, key or password |

Commit: **`a235705` — `v1.10: state primitive (ticket 06)`**, 20 files changed,
+1312 / −63. `internal/server/state_css_test.go` (209 lines, new) is included. No
push, tag, amend, rebase, reset or stash.

## 3. Verification

```
$ git log --oneline -3
a235705 v1.10: state primitive (ticket 06)
719c032 v1.10: message-row legibility at 390px (ticket 05)
f1c5ac0 v1.10: phone density (ticket 04)

$ git show --stat --oneline HEAD | tail -20
 … 20 files changed, 1312 insertions(+), 63 deletions(-)

$ git status --porcelain   # filtered below
?? .scratch/ui-audit/phase0-shots/*.png   (50 captures)
?? .scratch/ui-audit/ticket-06-close.md   (this artifact)
?? shots/
?? tools/browser-smoke/shots

$ git diff --cached --name-only
(empty — nothing left staged)
```

Remaining dirty paths are untracked binary/capture artifacts only; no tracked file
is modified, so ticket 07 starts from a clean diff boundary.

## 4. Not done, by instruction

No `go build` / `go vet` / `go test` was run (the gate ran green after the final
edit and a root run would expunge test1's INBOX). The gate exit codes and the
`MESSAGES 50` post-seed count recorded in the close-out are transcribed from the
ticket's Pass 2 section, not re-measured in this run. No server was stopped,
started or reconfigured, and nothing was seeded. Nothing was installed.
