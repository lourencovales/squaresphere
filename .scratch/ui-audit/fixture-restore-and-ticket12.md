# Fixture restore + ticket 12 outstanding check

Date: 2026-11-19
Runner: `worker` subagent (VM shell access)
Ticket resolved: `.scratch/webmail-v1.10/issues/12-reader-baseline-tooling.md`

## 1. Pre-restore state (observed, not assumed)

Live IMAP `STATUS INBOX (MESSAGES UIDNEXT)` for `WEBMAIL_TEST1_USER` (credentials
sourced from `/home/claude/webmail-dev/dev.env`, never printed):

```
('OK', [b'INBOX (MESSAGES 0 UIDNEXT 34368)'])
```

Fixture was destroyed, as reported.

## 2. Restore

```
scripts/seed-mail.sh test1        # exit 0
test1: appended 50 fixture messages
```

`test1` only; no other account touched, no new fixture created.

## 3. Post-restore verification

### IMAP level

```
('OK', [b'INBOX (MESSAGES 50 UIDNEXT 34418)'])
```

### Rendered level

Authenticated `curl /mail` against `:8081` (CSRF login via curl) read **0**
`.message-link` rows and rendered "No messages in this folder", even on three
retries ~3s apart — exactly the envelope-cache gotcha in the brief. So the harness
was used instead:

```
cd tools/browser-smoke && go run ./cmd/shots -base http://127.0.0.1:8081 -out /tmp/fixture-check -pages mail
```

- exit **0**, `captured 8 images, 0 failed`
- `mail-1440x900-light.png`, 372016 bytes, rendered 1440x2477
- the capture shows the list header **"50 messages"** and **50** `.message-link`
  rows (`Fixture message 049` … `Fixture message 000`)

So: rows render. The mailbox is not empty; the bare-curl zero was the cache.

## 4. The outstanding ticket-12 check

```
cd tools/browser-smoke && WEBMAIL_SMOKE_BASE=http://127.0.0.1:8081 go test -run TestCaptureComposeReply -v ./cmd/shots
```

Verbatim output:

```
=== RUN   TestCaptureComposeReply
     reader: click 1 on "/mail/message?back=%2Fmail%3Ffolder%3DINBOX%26page%3D1&folder=INBOX&page=1&uid=34417" (readyState=complete htmx=true links=50 powered=50 pane=45632)
     no horizontal overflow
--- PASS: TestCaptureComposeReply (2.83s)
PASS
ok  	git.assilvestrar.club/lourenco/webmail/tools/browser-smoke/cmd/shots	2.834s
```

- Exit code: **0**
- Duration: **2.83s** (Go-reported `PASS: 2.83s`; `ok … 2.834s`); outer wall clock 2.99s
- Run once. No retry needed, no test change made.

The step log is the evidence that matters: `links=50 powered=50` before the click and
`click 1 on "/mail/message?…&uid=34417"` — `openReaderStep()` ran against a populated
mailbox, so this is a real exercise of the fix, not a degenerate pass.

## 5. Ticket edit (allowed only because exit was 0)

`.scratch/webmail-v1.10/issues/12-reader-baseline-tooling.md`:

1. `**Status:** open` → `**Status:** resolved`
2. Appended `### 2026-11-19 — independent live re-run passes; ticket resolved` to
   `## Comments`, recording:
   - the reviewer's **APPROVED** verdict in
     `../../ui-audit/review-ticket-12.md` (and that its check 5, "live re-run",
     was the item this run closes);
   - this run's command, exit **0**, duration **2.83s**, and the step log;
   - the fixture restore (before: `MESSAGES 0 UIDNEXT 34368`; after: `MESSAGES 50
     UIDNEXT 34418`) and the rendered/browser check;
   - the earlier failed run at **exit 1 / 14.75s**
     (`../../ui-audit/ticket-12-independent-run.md`) whose cause was the empty
     fixture at the precondition — `openReaderStep()` never ran — not the fix;
   - the two carried-forward items (reviewer F3 band viewport; F2 / root
     `go test ./...` re-seed requirement).

No other file was edited.

## 6. Prohibitions observed

- No `go test ./...` at the repo root (that is what wipes `test1`'s INBOX).
  No `go test ./internal/server/` either — not needed here.
- `:8080` (maintainer dev server) neither stopped, restarted nor reconfigured;
  `:8081` likewise not restarted.
- `cmd/shots` run only for `-pages mail` and inside the nested test
  (`compose-reply`). No `compose-sent`, no `filters-confirm`. No mail sent, no
  Sieve touched.
- Nothing installed.

## 7. Final state

```
curl http://127.0.0.1:8080/login → 200
curl http://127.0.0.1:8081/login → 200
```

`git diff --cached --name-only` → 0 lines (nothing staged). Working-tree
modifications listed by `git status` are pre-existing from other tickets
(`internal/`, `static/`, `templates/`, `tools/browser-smoke/`, untracked
`.scratch/`); this run changed only the ticket file and this artifact.
