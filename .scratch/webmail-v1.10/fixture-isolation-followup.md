# Follow-up to the review of `2c24e57` — findings 1 and 2, and the reviewer's evidence gap

Base: `2c24e57` (`main`). One commit on top; two source files changed
(`scripts/reset-mail.sh`, `tests/integration/fixtures_test.go`).

## Task A — Finding 1: the marker-filtered, INBOX-scoped reset is under test again

New test `TestFixtureResetDefaultInboxKeepsNonCorpusMail` in
`tests/integration/fixtures_test.go`:

- **Account: `test3`, and why.** The assertion is "count unchanged", so the
  mailbox has to hold no corpus mail: a *correct* marker-filtered reset would
  expunge corpus messages and change the count. Over IMAP, `test1 INBOX = 50`
  (50 carrying both markers) and `test2 INBOX = 50` (50 carrying both markers) —
  both are capture corpora, so neither can carry an unchanged-count assertion.
  `test3 INBOX = 0` and lane 3 is the only account without the corpus.
- **Not assumed empty.** The test appends one probe message with no corpus
  header (`X-Fixture-Probe`-free, plain `Subject: Non-corpus probe`) to
  `test3 INBOX`, records its UID, and expunges exactly that UID in `t.Cleanup`.
  The guard is therefore non-vacuous: the mutated script has something to
  delete.
- It fails loudly if `test3 INBOX` ever holds corpus mail
  (`headerCount X-Webmail-Corpus v1 != 0`) instead of silently asserting the
  wrong thing.
- It runs `scripts/reset-mail.sh` twice — once with the mailbox omitted (the
  operator's default) and once with `inbox`, the case variant — and after each
  run asserts `SELECT INBOX` reports the same count as before.

### Red proof (TDD): the guard bites

Mutation applied to a scratch copy of the logic (edit-and-revert, `cp` backup
taken first): the two-header SEARCH replaced by an unconditional expunge —

```python
-    typ, data = conn.search(
-        None,
-        "HEADER", "X-Webmail-Corpus", "v1",
-        "HEADER", "X-Corpus-Case", "-",
-    )
+    typ, data = conn.search(None, "ALL")  # RED-PROOF MUTATION
```

`go test -count=1 ./tests/integration/ -run 'Fixture' -v`, red output:

```
=== RUN   TestFixtureCorpusSeedAndReset
--- PASS: TestFixtureCorpusSeedAndReset (7.05s)
=== RUN   TestFixtureCorpusResetLeavesInboxCorpus
--- PASS: TestFixtureCorpusResetLeavesInboxCorpus (1.13s)
=== RUN   TestFixtureResetDefaultInboxKeepsNonCorpusMail
    fixtures_test.go:213: reset-mail.sh [test3] changed INBOX from 1 to 0 messages; non-corpus mail must survive
--- FAIL: TestFixtureResetDefaultInboxKeepsNonCorpusMail (0.74s)
FAIL	git.assilvestrar.club/lourenco/webmail/tests/integration	8.936s
```

This is the review's Finding 1 reproduced as a failing test: both pre-existing
fixture tests stay green under the mutation, only the new one fails. Script
restored from the backup; `grep RED-PROOF scripts/reset-mail.sh` is empty and the
suite is green again.

## Task B — Finding 2: the resolved mailbox is unambiguous

`scripts/reset-mail.sh` now normalises a case variant of the literal INBOX and
echoes the resolved mailbox:

```bash
case "$mailbox" in
  [Ii][Nn][Bb][Oo][Xx]) mailbox="INBOX" ;;
esac
echo "${account}: resetting mailbox ${mailbox}"
```

- It normalises rather than rejects: `inbox` already selects INBOX, and the
  default argument is that same mailbox, so rejecting it would break the
  documented default.
- The `[A-Za-z0-9._-]+` gate above it is untouched and still runs first.
- The operator now sees `test1: resetting mailbox INBOX` before the IMAP work,
  and the existing summary line reports the same resolved name
  (`test1 INBOX: expunged 50 fixture messages`).

Red proof for the normalisation (edit-and-revert): with the case block disabled
to a never-matching pattern, the new test fails on the echoed name —

```
    fixtures_test.go:210: reset-mail.sh [test3 inbox] reported "test3: resetting mailbox inbox\ntest3 inbox: no fixture messages to reset", want the resolved mailbox INBOX named in it
--- FAIL: TestFixtureResetDefaultInboxKeepsNonCorpusMail (1.06s)
```

Restored; suite green.

## Task C — the reviewer's "every exact-count assertion keeps its strength" claim, verified against the diff

The reviewer had no shell, so it inferred this from a line map. `git show 2c24e57
-- tests/integration/fixtures_test.go` was read line by line; verdict per
assertion (before → after):

| # | Assertion | Before | After | Verdict |
| - | --------- | ------ | ----- | ------- |
| 1 | post-reset count | `got != 0` (t.Fatalf, INBOX) | `got != 0` (t.Fatalf, `FixtureCorpus`) | still exact |
| 2 | post-seed EXISTS | `int(got) != len(files)` | `int(got) != len(files)` | still exact |
| 3 | post-seed corpus header count | `int(got) != len(files)` | unchanged | still exact |
| 4 | per-case coverage | `headerCount(want) == 0` → Errorf | unchanged | still exact |
| 5 | cross-account untouched | `got != otherBefore` | unchanged | still exact |
| 6 | re-seed idempotency | `int(got) != len(files)` | `int(got) != len(files)` | still exact |
| 7 | post-reset count (end of test) | `got != 0` | `got != 0` | still exact |
| — | new INBOX precondition in `LeavesInboxCorpus` | — | `int(before) < len(files)` → Fatalf | added (strictly stronger) |

Nothing was loosened or removed, so nothing needed restoring: the reviewer's
inference was correct, and it is now a verified fact rather than an inference.
The only scope change is criterion 1's mailbox (`INBOX` → `FixtureCorpus`), which
is the point of the commit; the reset-to-zero precondition is preserved by the
explicit `reset-mail.sh … FixtureCorpus` + `deleteFixtureFolder` before it, so
the folder cannot be vacuously empty when `int(got) != len(files)` runs.

## Verification

- `go test -count=1 ./tests/integration/ -run 'Fixture' -timeout 180s` — ok (8.9–9.4s), three tests.
- After the run, IMAP `SELECT INBOX` on `test1` still reports `MESSAGES = 50`
  (checked with a direct imaplib probe, not `curl /mail`); `test3 INBOX` is back
  to 0, i.e. the probe was cleaned up.
- `go test -count=1 ./internal/server/` — ok.
- `gofmt -l .` — empty; `go vet ./...` — clean; `CGO_ENABLED=0 go build ./...` — exit 0.
- No credential value appears in any file, diff, or in this record.

## Not done (deliberate)

Findings 3 and 4 are accepted as documented limitations (single-run model; the
`len(files) < 40` sanity bound is harmless because every count assertion uses the
exact `len(files)`).
