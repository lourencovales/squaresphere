# Ticket 12 — independent live re-run of the new nested-module test

Date: 2026-11-19
Runner: `worker` subagent (VM shell access)
Ticket: `.scratch/webmail-v1.10/issues/12-reader-baseline-tooling.md`
Review under verification: `.scratch/ui-audit/review-ticket-12.md` (verdict APPROVED, check 5 "NOT VERIFIED")

## Result: FAILED — exit 1 — 14.75s

Environment pre-check (observed):

- `curl http://127.0.0.1:8081/login` → **200** (server `webmail-shots`, pid 173657, cwd `/tmp`)
- `curl http://127.0.0.1:8080/login` → **200** (maintainer dev server `v19d`, pid 127071; untouched)

Command (run once, from repo root's nested module):

```
cd tools/browser-smoke && WEBMAIL_SMOKE_BASE=http://127.0.0.1:8081 go test -run TestCaptureComposeReply -v ./cmd/shots
```

Verbatim output:

```
=== RUN   TestCaptureComposeReply
    capture_test.go:37: capture compose-reply: no message row appeared in /mail after reloads
--- FAIL: TestCaptureComposeReply (14.75s)
FAIL
FAIL	git.assilvestrar.club/lourenco/webmail/tools/browser-smoke/cmd/shots	14.755s
FAIL
```

- Exit code: **1**
- Wall clock: **14.755s** (Go-reported test time; the outer `bc` duration helper was unavailable in the VM)

## Why it failed — observed, not assumed

The failure is at the test's **precondition**, before the click fix is ever exercised:
`capture()` found no `.message-link` in `/mail` after 6 reload cycles
(`tools/browser-smoke/cmd/shots/main.go:236-259`), so `openReaderStep()` never ran.

Checks made (all read-only; nothing seeded, restarted, or reconfigured):

1. Authenticated `GET /mail` against `:8081` (CSRF login via curl, `:8081` only):
   `200`, 13897 bytes, **0** occurrences of `message-link` or `message-subject`;
   the page renders **"No messages in this folder."**
2. Live IMAP `STATUS INBOX (MESSAGES UIDNEXT)` for `WEBMAIL_TEST1_USER`:
   `* STATUS INBOX (MESSAGES 0 UIDNEXT 34318)` → **test1's INBOX is empty**.
3. Postgres `mailbox_index` for that user (`user_id 1`, `test1@assilvestrar.club`):
   `exists_count = 0` (consistent with the live folder). `user_id 174`
   (`test2@assilvestrar.club`) shows `INBOX exists_count = 50`, which is a separate
   account and is **not** the account this test logs in with (it uses
   `WEBMAIL_TEST1_USER/PASS` from `dev.env`).

So the 50-row fixture referenced by the ticket is present for `test2`, while the
test's account (`test1`) has 0 messages — matching the fixture trap already
recorded in ticket 12's Comments: a root `go test ./...` run
(`tests/integration`) resets `test1`'s INBOX. This run could not distinguish the
fix's behaviour from that missing fixture.

## Consequences for the ticket

- Per the assigned protocol (non-zero exit → no ticket edit), **the ticket was not
  modified**: `**Status:**` still reads `open`, and `## Comments` gained nothing.
- Check 5 of the review is therefore still **NOT VERIFIED**, but now with a known
  cause: the environment lacks the fixture, not (on this evidence) a defect in
  `openReaderStep()`.
- No re-seed was performed: `scripts/seed-mail.sh` was explicitly prohibited, and
  `:8081` / `:8080` were left running and answering 200.

## Recommended next step

Restore `test1`'s INBOX fixture (50 messages) by whatever mechanism the supervisor
sanctions — the automated run in this session was not authorised to seed — then
repeat exactly the same one command. Expect a fast (~3s) exit 0 before setting
`**Status:** resolved` and appending the Comments record.

## Files touched by this run

- This artifact only. No repo source, ticket, `tools/browser-smoke/`, `static/`,
  `templates/`, `internal/`, `docs/`, or `go.mod` change was made.
- `git status --porcelain`: `.scratch/ui-audit/` remains untracked (pre-existing);
  no new tracked-file modifications from this run.
