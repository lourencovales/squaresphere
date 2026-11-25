# Recon — isolating the capture fixture from `go test ./...`

Read-only recon (no edits, no test runs, no mailbox commands). Backlog item:
[`backlog.md`](backlog.md) §1. Every claim below is a file read, not a run.

**One-line answer.** The destructive actor is one test
(`TestFixtureCorpusSeedAndReset`), and it destroys the capture fixture only because *the
fixture and the corpus are the same 50 messages, in the same mailbox* (`INBOX` of `test1`).
Separate those two — put the suite's corpus in its own IMAP folder on `test1` — and nothing
outside the repo has to change.

---

## Ranked recommendation

| # | Option | Repo cost | Outside-repo cost | Robustness |
| - | ------ | --------- | ----------------- | ---------- |
| **1** | **(b) Folder isolation** — fixture test seeds/resets a scratch folder, not `INBOX` | 2 scripts (`seed-mail.sh`, `reset-mail.sh` take a mailbox arg) + `fixtures_test.go` + `README`/dev docs | **nothing** | **High** — immune to stray mail and to ordering; the exact-count assertions keep their meaning inside a folder the test creates |
| 2 | (c′) Repoint the existing `WEBMAIL_FIXTURE_ACCOUNT` default from `test1` to `test3` | 1 line (`fixtures_test.go:76`) + lane table + dev docs | nothing | Medium — lane 3's tests already `APPEND` to that `INBOX` (`reply_test.go:75`, `send_test.go:97`), and the suite's exact-`INBOX`-count assertions then depend on their cleanups. Precedent for the failure: `.scratch/ui-audit/ticket-08-pass.md:135` ("`reset, want 0` … test1's INBOX held a stray …") |
| 3 | (a) Separate test account (`test4`) for the fixture test — the backlog's lever | `harness_test.go` lane const (optional), `dev_env_test.go:58` loop, `fixtures_test.go` default, lane table, dev docs | **mail-server account creation + one `dev.env` line** (see below) | High, and conceptually cleanest; *blocked on outside action* |
| 4 | (d) Opt-out guard (`INTEGRATION_RESET_MAIL=1`) | test body guard + docs | nothing | Low — trades a silent expunge for a gate that silently does not run, and `AGENTS.md` mandates the full suite, so in practice the guard would be unset and `reset-mail.sh` would never be exercised by the gate. It also hides a real regression class (reset stops matching) |
| 5 | (e) Distinguish the capture fixture by marker (e.g. `X-Webmail-Corpus: shots`) | `import-corpus.sh`/`seed-mail.sh`/`reset-mail.sh` marker plumbing + relax the `INBOX`-zero assertions | nothing | Low — two marker schemes for one corpus, `seed-mail.sh`'s partial-corpus guard must learn both, and the test still shares `INBOX` with the capture fixture |

Recommendation: **do (1) now**; take (3) if and when the operator can create the account,
because it subsumes (1) at the cost of one more account and no script contract change.

---

## 1. Who owns the accounts

**They are provisioned by the operator on a host outside the repo. Nothing in the repo
creates them, and a second account cannot be created from inside it.**

- `docs/dev-environment.md:71-84` — "**Mail server**: The user provides a live postfix +
  dovecot server; it replaces the earlier docker-compose dev stack." / "Three accounts are
  provisioned: `test1@assilvestrar.club`, `test2@assilvestrar.club`, and
  `test3@assilvestrar.club`. The passwords are in `/home/claude/webmail-dev/dev.env`."
  (No Stalwart anywhere; the ADR-era docker stack is gone.)
- `/home/claude/webmail-dev/dev.env` (read for names only; all values redacted) exports
  exactly: `WEBMAIL_IMAP_{HOST,PORT,TLS}`, `WEBMAIL_SMTP_{HOST,PORT,TLS}`,
  `WEBMAIL_TEST{1,2,3}_{USER,PASS}`, `WEBMAIL_POSTGRES_DSN` — **all set**. There is **no
  admin/root mail credential and no host control credential** in it, so nothing in the repo
  could provision an account even if it wanted to.
- The only per-account handles the repo knows are those env var names:
  `tests/integration/harness_test.go:73-74` (`WEBMAIL_TEST%d_USER/PASS`),
  `tests/integration/fixtures_test.go:186-189` (same, derived from the account name).
- No seed file, no IaC, no `useradd`/`doveadm` invocation exists in the tree:
  `git grep -n "doveadm\|useradd\|provision" -- ':!.scratch'` returns only doc prose.

**Answer to the key question:** a second account requires **administrative action on
`mail.assilvestrar.club`** (create the mailbox/password) plus one added line in
`dev.env` — both outside the repo. **NOT DETERMINED:** whether this agent has access to that
host at all (no SSH/admin credential is documented or present in `dev.env`). To determine it
I would need the operator to say so, or an admin credential outside the repo.

Structural note in the repo's favour: `users` rows are created on first login
(`internal/store/users.go:12-27`, `EnsureUser` upsert on `username`), so a new mail account
needs **no app-side or DB provisioning**.

## 2. Coupling — the file:line map

`git grep -l test1 ':!.scratch'` = **37 tracked files**; including `.scratch` = 102.

**Live / load-bearing (would need editing):**

1. `tests/integration/fixtures_test.go` — `:1-11` docstring ("APPENDs it into one account's
   INBOX idempotently … expunges it again"), `:76` `account := cmp.Or(os.Getenv("WEBMAIL_FIXTURE_ACCOUNT"), "test1")`,
   `:77-81` `other` derivation, `:83` `runFixtureScript(t, root, "reset-mail.sh", account)`,
   `:86-87` "INBOX has %d messages after reset, want 0", `:95` seed, `:98-110` counts and
   per-case `headerCount`, `:116-119` idempotent re-seed, `:121-124` final reset.
   **`:210-217` `selectInbox`** (hard-codes `SELECT "INBOX"`) and `:221-231` `headerCount`
   — both bound to whatever `selectInbox` selected. Helpers: `runFixtureScript`
   `:169-180`, `dialFixturesAccount` `:182-208`, `fixturesRequireEnv` `:137`.
2. `scripts/reset-mail.sh` — `:4,:14,:16` accept only `test1|test2|test3`; `:47`
   `conn.select("INBOX")`; `:52-56` SEARCH `HEADER X-Webmail-Corpus v1` + `HEADER X-Corpus-Case -`;
   `:63-68` `+FLAGS \Deleted` then `EXPUNGE`.
3. `scripts/seed-mail.sh` — `:5,:16,:18` same allow-list; `:60` `conn.select("INBOX")`;
   `:65-79` idempotency guard; `:87` `conn.append("INBOX", …)`.
4. `scripts/import-corpus.sh:131-132` — stamps `X-Webmail-Corpus: v1` and `X-Corpus-Case: <case>`
   on every corpus message (`:10-11` explains why).
5. `tests/integration/README.md:48-55` — the lane table: lane 1 = "fixture corpus seed/reset,
   folder discovery, quota".
6. `docs/dev-environment.md:82-85` (accounts) and `:249-262` (the trap bullet + re-seed
   protocol).
7. `docs/frontend.md:298-305` — "re-seed before you capture".
8. `tools/browser-smoke/README.md:119` — the same warm-cache/re-seed note.

**Names `test1` but is not affected by any account change (hermetic fakes):**

9. `internal/server/*_internal_test.go` — 15 files; `test1` is a fake `Username`
   (e.g. `internal/server/messages_internal_test.go:90` `Username: "test1@example.test"`).
   No dev server, no `dev.env`.
10. `internal/addressbook/discovery_test.go:153,178,237` — `/radicale/test1/` in an
    `httptest` DAV payload.

**Pins the capture account (must stay `test1` unless capture moves too):**

11. `tools/browser-smoke/cmd/smoke/main.go:89,688,947` and `:987,1042` (guard on
    `WEBMAIL_TEST1_PASS`), `:1202` (error text naming `scripts/seed-mail.sh test1`).
12. `tools/browser-smoke/cmd/diag/main.go:1615` (+ same `WEBMAIL_TEST1_*` lookups).
13. `tools/browser-smoke/cmd/shots/capture_test.go:32` and `cmd/shots/main.go:114` —
    every screenshot logs in as `WEBMAIL_TEST1_*`.
14. `tools/browser-smoke/smoke` — a committed **ELF binary** that also contains the string.

**Uses `test1` credentials but does not write its INBOX:** `folders_test.go:13,24-25`
(IMAP LIST), `quota_test.go:42` (`QuotaRoot("INBOX")`, read-only), `login_test.go:217`,
`carddav_test.go:12,26`, `caldav_test.go:36`, `managesieve_test.go:18,40`,
`pool_test.go:27,36` (lane 2, read-only select). These survive any option above.

## 3. What `reset` actually destroys

**Not a whole-mailbox wipe, and not a mailbox delete.** Both scripts `SELECT "INBOX"` and act
only on messages carrying **both** `X-Webmail-Corpus: v1` and `X-Corpus-Case` —
`reset-mail.sh:48-56` says so explicitly ("Only messages carrying BOTH … so any other mail in
the account is left untouched"), then `+FLAGS \Deleted` + `EXPUNGE` (`:63-68`). `seed-mail.sh`
only `APPEND`s (`:81-88`) and refuses a partial corpus (`:75-79`).

**Why the capture fixture dies anyway:** the fixture *is* the corpus. `seed-mail.sh` is both
the capture-fixture loader (`docs/dev-environment.md:257`) and the suite's seeder, and
`import-corpus.sh:131-132` marks every message it writes. So the reset is "surgical" and still
removes 100 % of the capture fixture.

**Is there a safely-destroyable subset?** Yes — a folder. The scripts' selector is
`conn.select(...)` at `reset-mail.sh:47` and `seed-mail.sh:60`, so a mailbox argument is a
two-line change, and the suite already proves the accounts allow arbitrary folder creation and
removal: `tests/integration/harness_test.go:113-127` (`scratchMailbox`) creates and deletes
named mailboxes on these same accounts today (`Create`/`Delete` succeed against the live
server per the lane design). Untagged mail in `INBOX` is already safe from reset — nothing
else needs protecting.

## 4. Options, with costs

**(a) Separate test account (`test4`) — the backlog's preferred shape.**
Provisioning: an account on `mail.assilvestrar.club` (outside the repo) and one
`export WEBMAIL_TEST4_USER/PASS` block in `dev.env` (outside the repo). Repo: default in
`fixtures_test.go:76` → `test4`, add `lane4` in `harness_test.go:44-48` (or leave the fixture
test on its ad-hoc client path), extend `dev_env_test.go:58-71` if the new account should be
in `TestDevEnvironment*`, add the lane-table row (`tests/integration/README.md:52-56`), update
`reset-mail.sh:14` / `seed-mail.sh:16` allow-lists (they reject anything but `test1..3`), and
the two docs bullets. Keep `test1` as the capture account (5 tool files above pin it).
*Blocked on the host action.*

**(b) Folder isolation — recommended.**
`seed-mail.sh` / `reset-mail.sh` gain an optional mailbox argument (`${2:-INBOX}` fed to
`conn.select`, and to `conn.append`), plus allow-list/usage text; `fixtures_test.go` creates
`scratchMailbox(t, acct1, "FixtureCorpusTest")` (pattern already at `harness_test.go:113-127`),
passes it to both scripts, and changes `selectInbox` to select that folder. The corpus then
never touches `INBOX`, so `scripts/seed-mail.sh test1` (the capture loader) stays valid after
`go test -count=1 ./...` — the backlog's "done looks like" verbatim. Cost: 2 scripts, 1 test
file, 2 doc bullets; ~1 hour with tests. Trade-off: the test no longer exercises the *literal*
`INBOX` path end to end, so pair it with one cheap assertion that `reset-mail.sh` defaults to
`INBOX` when no argument is given (or keep a `INBOX`-targeted no-op reset assertion).

**(c) Opt-out guard.** `INTEGRATION_RESET_MAIL=1` gating the reset/seed calls. Cheapest code,
but honest cost: the mandated gate would then never exercise `reset-mail.sh`, so a future
break in the searcher silently passes; and `AGENTS.md` requires the full suite *and* every
change ships with tests. It converts a loud, visible failure (empty mailbox) into a quiet,
invisible gap. Not recommended as the primary mechanism, but acceptable as a *secondary*
belt on top of (b) for an operator who needs the fixture left alone mid-session.

**(d) Cheaper things the code already offers.**
- `WEBMAIL_FIXTURE_ACCOUNT` **already exists** (`fixtures_test.go:76`) and selects the fixture
  account's credentials by name (`:186-189`). Pointing its default at `test3` (lane 3's tests
  use scratch or uid/subject-scoped cleanup, `reply_test.go:75-76`, `sent_copy_test.go:282`)
  moves the destruction off `test1` with a one-line diff — this is option (c′) above: cheapest
  real fix, weakest guarantee (exact-`INBOX`-count assertions now depend on lane 3's cleanups).
- `scratchMailbox`/`removeMailbox` already exist and already tear a mailbox down over its own
  connection, so (b) reuses proven machinery rather than inventing any.

## 5. Risk of each option

- **Does any app state pin the account name?** No. `users` is upserted on first login
  (`internal/store/users.go:12-27`); sessions store the password encrypted per session;
  `mailbox_index` / `envelope_cache` are keyed `(user_id, mailbox[, uidvalidity, uid])`
  (`migrations/postgres/0001_init.sql:8-25,37-50`). A second account gets its own `user_id` and
  its own cache rows automatically — no migration, no config entry. Identities/settings are
  per `user_id` too (`0006_identities.sql`, `0003_user_settings.sql`).
- **Does the suite assert on account identity?** Only in the sense that each test picks a lane
  (`harness_test.go:60-95`) and a few tests read `WEBMAIL_TEST1_USER` directly (folders, quota,
  login, carddav, caldav, managesieve). None asserts "the fixture account is `test1`"; the
  fixture test's only identity coupling is the `test<N>` naming convention used to derive
  credential variable names (`fixtures_test.go:186-189`) and the `other`-account check
  (`:77-81`, `:106-111`) — so a `test4` works, but reset/seed's allow-list must learn it.
- **(b) risk:** a folder-scoped reset could mask a regression where reset defaults to the wrong
  mailbox (mitigated by the default-`INBOX` assertion above); dovecot could auto-delete the
  emptied scratch folder (harmless — `scratchMailbox` recreates it at the start of each run).
- **(c′) risk:** shared `INBOX` with lane-3 traffic; the exact-count assertions fail if a lane-3
  cleanup leaves a message behind (already observed once, `ticket-08-pass.md:135`), turning a
  fixture-isolation fix into a new flake source.
- **(a) risk:** lowest technical risk; the real risk is process — a fourth account that only
  exists on this machine makes `tests/integration` fail (not skip) elsewhere when
  `WEBMAIL_FIXTURE_ACCOUNT=test4` is set but `WEBMAIL_TEST4_*` is absent. Default it to `test4`
  only inside this environment, or keep the default at whichever account exists and let the
  env var opt in.
- **(d) risk:** the gap described above — a gate that appears to pass while the reset path is
  never exercised.
- **Cross-cutting:** the capture fixture must remain in `test1`'s `INBOX` for screenshots
  (`shots/capture_test.go:32`, `smoke/main.go:89`), so *every* option must leave `test1`'s
  `INBOX` alone. (b) and (a) both do.

## What has to change outside the repo

- **Option (b), (c′), (d), (e): nothing.**
- **Option (a):** (i) create the account on the mail host (`test4@assilvestrar.club` + password)
  — requires admin access that is **not** present in `dev.env` and not documented; (ii) add
  `export WEBMAIL_TEST4_USER=…` / `WEBMAIL_TEST4_PASS=…` to
  `/home/claude/webmail-dev/dev.env`; (iii) if screenshots should support a second account,
  nothing — they stay on `test1`.

## NOT DETERMINED

- Whether this agent/operator has administrative access to `mail.assilvestrar.club` (no admin
  credential in `dev.env`, none documented). Needed to price option (a) at zero; without it (a)
  is blocked indefinitely and (b) is the only complete in-repo fix.
- Whether dovecot on that host restricts folder creation for these accounts beyond what
  `harness_test.go:113-127` already proves (the suite creates/deletes mailboxes today, so the
  risk is small, but folder *count* limits were not probed).
- The real `INBOX` message count of `test2`/`test3` right now — not measured, because any IMAP
  probe of a mailbox was out of scope for this read-only pass. It matters for (c′) only.
