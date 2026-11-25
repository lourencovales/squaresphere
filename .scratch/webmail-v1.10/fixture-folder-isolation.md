# Fixture folder isolation — done

Backlog item: [`backlog.md`](backlog.md) §1. Recon option 1 (folder isolation) of
[`recon-fixture-isolation.md`](recon-fixture-isolation.md), implemented. Commit
`2c24e57`, pushed to `origin/main` (`git ls-remote` matches).

## What changed

- **`scripts/seed-mail.sh` / `scripts/reset-mail.sh`** take an optional second
  argument, the mailbox (`${2:-INBOX}`). Default is unchanged, so
  `scripts/seed-mail.sh test1` is still the capture loader. The name must match
  `[A-Za-z0-9._-]+` (it goes straight into SELECT/CREATE/APPEND). A missing
  mailbox is created via LIST-then-CREATE; a refused CREATE exits non-zero with
  the server's response — there is no INBOX fallback. Output names the mailbox:
  `test1 FixtureCorpus: appended 50 fixture messages`.
- **`tests/integration/fixtures_test.go`**: `fixturesFolder = "FixtureCorpus"`.
  The fixture test passes it to both scripts, `selectInbox` became
  `selectMailbox(t, c, name)`, every exact-count assertion keeps its strength and
  now guards the suite's folder. `deleteFixtureFolder` registers cleanup that
  removes the folder over its own connection (`removeMailbox`), so `test1`'s
  folder list after a run is exactly the capture surface.
- **New regression test `TestFixtureCorpusResetLeavesInboxCorpus`**: seeds INBOX
  through the capture path (`seed-mail.sh test1`, no folder), records INBOX
  `EXISTS`, runs the suite's exact reset (`reset-mail.sh test1 FixtureCorpus`),
  and fails if INBOX's count moved. It doubles as a fixture restorer: a full suite
  run now leaves INBOX with its 50 corpus messages.
- **Docs corrected** (dated supersession notes, not silent rewrites):
  `docs/dev-environment.md` (trap bullet + warm-cache bullet; the re-seed protocol
  is deleted, not left to be obeyed), `docs/frontend.md` ("re-seed before you
  capture" → "know what is in the mailbox"), `tools/browser-smoke/README.md`,
  `tests/integration/README.md` lane table + a paragraph on why INBOX is off
  limits.

## Red → green

Red, against the old scripts (the folder argument is ignored, so the suite's
reset expunged INBOX):

```
seed-mail.sh [test1]: test1: already seeded (50 messages); nothing to do
reset-mail.sh [test1 FixtureCorpus]: test1: expunged 50 fixture messages
    resetting "FixtureCorpus" changed INBOX from 50 to 0 messages;
    the capture fixture must survive the suite
--- FAIL: TestFixtureCorpusResetLeavesInboxCorpus (0.91s)
```

Re-proved after implementation by setting `mailbox="INBOX"` in
`reset-mail.sh` again: same failure, `50 to 0`. Restored, re-seeded, green.

## Gate

| Command | Exit |
| --- | --- |
| `go test -count=1 ./tests/integration/` | 0 |
| `go test -count=1 ./internal/server/` | 0 |
| `gofmt -l .` | 0 (no output) |
| `go vet ./...` | 0 |
| `CGO_ENABLED=0 go build ./...` | 0 |
| `go test -count=1 ./...` (31 packages) | 0 |

IMAP `SELECT INBOX` on `test1` **after the full suite**: `MESSAGES = 50`, 50
corpus-marked, folder list back to `Sent/Trash/Junk/Drafts/INBOX` (the
`FixtureCorpus` folder is removed at cleanup). Human defaults verified live:
`scripts/reset-mail.sh test1` → `test1 INBOX: expunged 50` (then re-seeded to 50);
`scripts/reset-mail.sh test1 'bad name'` and `... test9` → usage, exit 2.

No credential value appears in the diff or in this file; `dev.env` is referenced
by path only. Nothing on `:8080` was restarted or reconfigured; no browser
capture was run.

## Residual risk

- The suite's folder shares `test1` with the capture fixture but never touches
  INBOX; the one thing that can still fail it is a manually half-seeded INBOX
  (1–49 corpus messages), which `seed-mail.sh` refuses by design.
- `TestFixtureCorpusResetLeavesInboxCorpus` seeds INBOX every run. That is
  idempotent and is the fixture restorer, but it does mean the suite can create
  the capture fixture where an operator deliberately emptied it.
