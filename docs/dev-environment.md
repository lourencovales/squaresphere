# Dev environment

How the webmail is exercised against real services during development: the
provided IMAP/SMTP server and a local Postgres cluster. No Docker is involved
anywhere in the build or the tests.

## Shared credentials file

Secrets live **outside the repository** in `/home/claude/webmail-dev/dev.env`
(`chmod 600`). It is referenced by path only — its values are never copied into
a committed file, printed, or logged. The integration probe reads it directly
and only reports non-secret connection coordinates.

Source it in a shell with:

```sh
set -a; . /home/claude/webmail-dev/dev.env; set +a
```

The file exports `WEBMAIL_IMAP_*`, `WEBMAIL_SMTP_*`, `WEBMAIL_TEST1_*`,
`WEBMAIL_TEST2_*`, `WEBMAIL_TEST3_*`, and `WEBMAIL_POSTGRES_DSN`. These names
match the `WEBMAIL_*` overrides understood by `internal/config` (see
`docs/configuration.md`).

## Repository credentials (outside the repo)

The Gitea credentials for this repo live outside the repo in
`/home/claude/webmail-dev/` (mode 600). Reference them by path only — never
print, copy into the repo, or log the values.

| File | Purpose |
| --- | --- |
| `gitea.token` | Gitea **granular** user token with `write:repository` for this repo only (repo-scoped, short expiry). Push over HTTPS with username `lourenco` and this token as the password. It is *only* for pushes: no workflow reads it, so rotating it cannot break CI. |

The CI workflows need **no repository secret**. Both check out and the release
job publishes with the job's built-in `GITEA_TOKEN` (`${{ secrets.GITEA_TOKEN }}`),
which Gitea scopes to the job's repository and expires with the job; the
workflows declare what it may do with `permissions:` (`contents: read` in CI,
`contents: write` for the release). Earlier revisions used hand-made personal
access tokens stored as `REPO_SECRET` / `RELEASE_SECRET`; those are gone on
purpose — such a token outlives the job and reaches every repository the user
can see, and deleting it takes CI down with it with the misleading error
`could not read Username for 'https://git.assilvestrar.club'` (the checkout's
basic-auth header is rejected, git falls back to an interactive prompt, and a
headless runner has no TTY). If you ever see that error again, the credential
being fed to git is gone or lacks `code: read`.

Push without exposing the token, using a throwaway askpass helper:

```sh
cat > /tmp/git-askpass.sh <<'EOF'
#!/bin/sh
case "$1" in
  Username*) printf '%s' lourenco ;;
  Password*) printf '%s' "$(cat /home/claude/webmail-dev/gitea.token)" ;;
esac
EOF
chmod 700 /tmp/git-askpass.sh
GIT_ASKPASS=/tmp/git-askpass.sh GIT_TERMINAL_PROMPT=0 \
  git push origin refs/heads/v0.4:refs/heads/v0.4
rm -f /tmp/git-askpass.sh
```

`v0.4` is both a branch and a tag, so use explicit refspecs. Pushing a `v*` tag
triggers the tag-only Release workflow, which extracts the `## [vX.Y.Z]`
CHANGELOG section and publishes the cross-built binary.

## Mail server

The user provides a live postfix + dovecot server; it replaces the earlier
docker-compose dev stack.

| Service | Endpoint | Notes |
| --- | --- | --- |
| IMAP | `mail.assilvestrar.club:993` | Implicit TLS. Port 143 is closed. |
| SMTP submission | `mail.assilvestrar.club:587` | STARTTLS. Ports 465/25 are also open. |

SMTP authentication uses the same credentials as IMAP.

### Test accounts

Three accounts are provisioned: `test1@assilvestrar.club`,
`test2@assilvestrar.club`, and `test3@assilvestrar.club`. The passwords are in
`/home/claude/webmail-dev/dev.env`.

Use **one account per parallel test lane** so IDLE/EXPUNGE traffic in one lane
does not disturb another. `INBOX` is empty on all three: tests must `APPEND`
their own corpus. The special-use mailboxes `\Sent`, `\Drafts`, `\Trash`, and
`\Junk` already exist.

### Recorded capabilities

Post-login `CAPABILITY` for the account (captured by the probe below):

```text
IMAP4rev1 SASL-IR LOGIN-REFERRALS ID ENABLE IDLE SORT SORT=DISPLAY
THREAD=REFERENCES THREAD=REFS THREAD=ORDEREDSUBJECT MULTIAPPEND URL-PARTIAL
CATENATE UNSELECT CHILDREN NAMESPACE UIDPLUS LIST-EXTENDED I18NLEVEL=1
CONDSTORE QRESYNC ESEARCH ESORT SEARCHRES WITHIN CONTEXT=SEARCH LIST-STATUS
BINARY MOVE REPLACE SNIPPET=FUZZY PREVIEW=FUZZY PREVIEW SPECIAL-USE STATUS=SIZE
SAVEDATE COMPRESS=DEFLATE INPROGRESS NOTIFY LITERAL+
```

- **Present** (the extensions the design depends on): IDLE, CONDSTORE, QRESYNC,
  SORT, ESEARCH, UIDPLUS, MOVE, SPECIAL-USE, NAMESPACE, NOTIFY.
- **Absent: `QUOTA`.** The server does not offer quota. Ticket 36 must exercise
  the graceful-unavailable path, not a live quota.

### ManageSieve (unverified)

The reference server's ManageSieve listener (4190) is **unverified**: the probe
above does not test it, and no Pigeonhole/LMTP delivery is confirmed. The
filter-editor integration test (`tests/integration/managesieve_test.go`) reads
`WEBMAIL_MANAGESIEVE_HOST` / `WEBMAIL_MANAGESIEVE_PORT` (defaulting to
`localhost:4190`) and skips when the port does not answer, so its absence does
not fail the suite. Point those variables at a real ManageSieve endpoint to
exercise it.

Note that pre-login `CAPABILITY` advertises only a small subset
(`IMAP4rev1 LOGIN-REFERRALS ID ENABLE IDLE SASL-IR LITERAL+ AUTH=PLAIN
AUTH=LOGIN`); the full set appears only after authentication, so the probe logs
in first. Likewise, SMTP only advertises `AUTH PLAIN LOGIN` after STARTTLS.

## Postgres

A local cluster (no root) backs the webmail app DB. It is reversible: stop it
when not needed, start it when running integration tests.

| Setting | Value |
| --- | --- |
| Data directory | `/home/claude/webmail-pg/data` |
| Log file | `/home/claude/webmail-pg/postgres.log` |
| Listen | `127.0.0.1:55432` |
| Database | `webmail` |
| DSN | in `/home/claude/webmail-dev/dev.env` as `WEBMAIL_POSTGRES_DSN` |

Control the cluster with `pg_ctl` (the DSN already points at this port; the
socket directory is `/tmp`):

```sh
pg_ctl -D /home/claude/webmail-pg/data -l /home/claude/webmail-pg/postgres.log -o "-p 55432 -k /tmp" start
pg_ctl -D /home/claude/webmail-pg/data -o "-p 55432 -k /tmp" status
pg_ctl -D /home/claude/webmail-pg/data -o "-p 55432 -k /tmp" stop
```

## Running the capability probe

`tests/integration/dev_env_test.go` connects over IMAP 993 and SMTP 587,
authenticates **each of the three test accounts**, prints the IMAP `CAPABILITY`
set and the SMTP ESMTP features, and pings Postgres. It loads
`/home/claude/webmail-dev/dev.env` itself and skips when that file is absent,
so a plain `go test ./...` stays green on a machine without the dev services.

```sh
go test ./tests/integration/ -run TestDevEnvironment -v
```

Expected output includes `IMAP capabilities (post-login): ...`, the `SMTP EHLO
features ...` lines, `SMTP authenticated as test1@assilvestrar.club: 235 ...`,
and `Postgres reachable at 127.0.0.1:55432, database "webmail"`.

## Browser smoke testing (agent toolchain — NOT integrated)

The UI smoke checks live in the nested Go module [`tools/browser-smoke/`](../tools/browser-smoke/README.md)
(module `git.assilvestrar.club/lourenco/webmail/tools/browser-smoke`). A nested
module is excluded from the parent's build, so `chromedp` never enters the root
`go.mod` and the main module stays free of browser tooling. This is deliberately
**not** wired into `go test` or CI — the CI runners have no Chrome — so it
remains an agent-run, on-demand tool.

### Toolchain

- **Engine:** Chrome for Testing `chrome-headless-shell` (the real Blink engine
  without the UI/X11 layer), unpacked at
  `/home/claude/.cache/chrome-headless-shell/chrome-headless-shell-linux64/chrome-headless-shell`.
  Provision without npm: read the Chrome for Testing
  `last-known-good-versions-with-downloads.json`, take the `chrome-headless-shell`
  `linux64` zip, and unzip it.
- **Driver:** `chromedp` (Go, MIT) over CDP (`--remote-debugging-pipe`), so there
  is **no Node dependency**. Set `chromedp.ExecPath` to the binary and use
  `NoSandbox` + `DisableGPU`; `chromedp.Flag("headless", false)` avoids the
  shell rejecting the default `--headless`.
- **System libs (Arch):** `nss nspr at-spi2-core libxcomposite libxdamage`.
  Confirm with `ldd <binary> | grep 'not found'` (must be empty). A stale
  no-root workaround lives at `~/.cache/chrome-libs` — redundant once those
  packages are installed; safe to delete.
- **Module:** the probes live under `tools/browser-smoke/` and read dev
  credentials from `/home/claude/webmail-dev/dev.env` at runtime. All four
  commands are agent-run and on demand; none is in `go test` or CI.
  - `cmd/smoke` — the pass/fail gate: every check `PASS`/`SKIP`, non-zero exit on
    any `FAIL`.
  - `cmd/diag` — the diagnostic counterpart: reports findings instead of failing,
    and a non-zero exit means an unexpected CDP/browser/driver error.
  - `cmd/shots` — the screenshot harness: captures the surfaces at 1440×900,
    390×844, 3072×1728, 820×1180 and 2560×1440 in both schemes and reports
    `scrollWidth` against the viewport.
  - `cmd/geometry` — the geometry drift guard. It **requires an explicit `-base`**
    (else `WEBMAIL_SMOKE_BASE`); there is no default, because a guard that
    guesses a server can pass against another tree. It measures 304 metrics
    across 10 whole-page routes × 4 viewports × 2 colour schemes against the
    committed `tools/browser-smoke/geometry-baseline.json`, takes `-check` (fail
    on drift) or `-update` (regenerate the baseline, a deliberate reviewed act),
    and exits 0 green, 1 drift, 2 cannot measure.

### Run

```sh
# 1. Postgres
pg_ctl -D /home/claude/webmail-pg/data -l /home/claude/webmail-pg/postgres.log -o "-p 55432 -k /tmp" start

# 2. App (config outside the repo; secrets only via env from dev.env)
cp config.example.toml /tmp/webmail-smoke.toml
set -a; . /home/claude/webmail-dev/dev.env; set +a
export WEBMAIL_CONFIG=/tmp/webmail-smoke.toml
export WEBMAIL_SESSION_ENCRYPTION_KEY="$(openssl rand -base64 32)"
go run ./cmd/migrate          # apply migrations
go run ./cmd/webmail          # serves :8080

# 3. Seed a test account
scripts/seed-mail.sh test1

# 4. Run the probes (from the nested module)
cd tools/browser-smoke
go run ./cmd/smoke   # the pass/fail gate; the README says what to expect
go run ./cmd/diag    # all PASS
# the guard needs its target spelled out, and should be built once:
go build -o /tmp/geometry ./cmd/geometry && /tmp/geometry -base http://127.0.0.1:8081 -check
```

### What it checks

[`tools/browser-smoke/README.md`](../tools/browser-smoke/README.md#commands) is
the single source for what `cmd/smoke` and `cmd/diag` check and for the results
to expect; neither the list nor a total is mirrored here, because a copy of the
list rots the moment a check is added. How many rows `PASS` depends on the
environment — a `SKIP` is expected wherever a dependency is absent (the
gotchas below and in that README name them) — so treat the README's figure as
the reference run's count, not a constant to copy.
`cmd/smoke` is the gate: non-zero exit on any `FAIL`. `cmd/diag` reports
findings instead of failing the run; a non-zero exit from it means an
unexpected CDP/browser/driver error. `cmd/geometry` is the geometry guard: its
baseline and exit codes are in the README's
[geometry section](../tools/browser-smoke/README.md#the-geometry-baseline), and
like the others it stays outside CI.

(2026-11-19: this section used to mirror the check list and quote a fixed
`PASS`/`SKIP` total. Both rotted — the tool gained the calendar views and grid,
alarm, iMIP and compose-send checks while the note here kept the old list and
count — so the list and the count now live only in the tool's README.)

### Gotchas for the next agent

- **htmx 4 ignores synthetic `input` events** (`dispatchEvent` and
  `htmx.trigger` are no-ops); raise real input via CDP `SendKeys`.
- The message iframe has an **opaque origin** (no `allow-same-origin`), so no
  parent script can measure it. The stylesheet sizes it — `FRAME-REBIND` is
  expected to `SKIP`, and the `diag` `IFRAME-HEIGHT` check verifies the CSS
  height fallback (`.message-body.message-html`); a `FAIL` there means the frame
  fell back to the browser default ~150px. The old `static/message-frame.js`
  auto-fit and link-confirm helpers were deleted with ticket 23 (they could
  never run): message links now open the same-origin `/leave` warning, and
  `cmd/smoke`'s `LEAVE-LINK` drives that click path in a real browser.
- ManageSieve (4190) is unreachable on the reference server: the filter editor
  renders, its write path `SKIP`s with the observed reason.
- **Warm-cache gotcha:** the message-list checks read the app's envelope cache. A
  re-seed (`scripts/seed-mail.sh test1`) while the
  app holds a live watcher may not reach the cache before the probe reads it —
  restart the app so its first long poll reconciles (it does so in well under a
  second), then run the probes.
- **The capture fixture survives a full suite run; `/mail` still cannot tell you
  what is in INBOX.** Fixture isolation leads now: `go test ./...` runs
  `tests/integration`, and `TestFixtureCorpusSeedAndReset` seeds and resets a
  50-message corpus inside `test1`'s own `FixtureCorpus` folder, which the test
  creates and removes — **not** in INBOX. `fixtures_test.go` passes that folder
  to `scripts/seed-mail.sh` and `scripts/reset-mail.sh`; their optional second
  argument defaults to `INBOX`, so `scripts/seed-mail.sh test1` still loads the
  capture fixture. The isolation landed in `2c24e57`, and
  `TestFixtureCorpusResetLeavesInboxCorpus` plus
  `TestFixtureResetDefaultInboxKeepsNonCorpusMail` guard it, so a screenshot,
  smoke run or measurement taken after a full suite run sees the capture corpus
  the fixture left in INBOX. Seed once (`scripts/seed-mail.sh test1`) after a
  fresh checkout or an experiment that changed INBOX, and if you need the count
  verify it over IMAP — an implicit-TLS `SELECT INBOX` on
  `mail.assilvestrar.club:993` returns `MESSAGES = 50`.
  **`curl /mail` is not a valid check**: the row list is served from the envelope
  cache, which reconciles on a page's first `/mail/updates` long poll, so curl can
  report zero rows against a perfectly healthy mailbox (and, worse, against a
  populated one during a render you then trust). Check the mailbox over IMAP, the
  render through the app.
  **Corrected 2026-11-19.** Until this bullet was rewritten it recorded the
  opposite and prescribed a protocol — "the root suite empties `test1`'s INBOX,
  so re-seed `scripts/seed-mail.sh test1` after every full suite run". That was
  true while the fixture test reset INBOX, and it made the mandated gate one
  forgotten step away from a screenshot of an empty mailbox; folder isolation
  removed the trap, so the protocol is deleted rather than left to be obeyed.
  Background and the ranked options:
  [`../.scratch/webmail-v1.10/backlog.md`](../.scratch/webmail-v1.10/backlog.md),
  [`recon-fixture-isolation.md`](../.scratch/webmail-v1.10/recon-fixture-isolation.md).
- **Ad-hoc `chromedp` probes hang an agent's shell; use the harness.**
  `tools/browser-smoke/cmd/{smoke,shots,diag,geometry}` already own browser
  lifetime, timeouts and output. Two hand-written probes in v1.10 deadlocked an agent's
  shell for over four minutes: the probe printed an error and exited without
  closing stdout, so the reading side never saw EOF — and killing the wrapper
  with `timeout` does not kill the child, so the hang outlives the command that
  looked like it ended. If a probe is genuinely unavoidable: redirect its output
  to a file (never to the shell's stdout), close stdin, and kill anything
  running longer than about three minutes — including its
  `chrome-headless-shell` children, which are not reparented to the wrapper.
- Keep the browser tooling in the nested module: the **main module must not
  depend on browser tooling** — do not add `chromedp` or a browser test to the
  root `go.mod`.
