# Ticket 01 close-out — gate evidence (independent verification)

Run: 2026-11-19 08:47–08:57 +01, HEAD `50f6856`, working tree already dirty at
baseline (21 pre-existing modified paths from ticket 01/12 work; see
"Attribution" below). All commands below are reproduced verbatim with their
real exit codes.

## 1. Fixture state before any gate run

```
$ python3 (imaplib, test1 creds from /home/claude/webmail-dev/dev.env)
status: ('OK', [b'INBOX (MESSAGES 50 UIDNEXT 34518)'])
select: OK
EXIT=0
```

INBOX healthy at 50 messages before the run. Verified over IMAP, not `curl
/mail` — the envelope cache reconciles only on a page's first long-poll, so
`curl` reports 0 rows against a healthy mailbox.

## 2. Targeted suite

```
$ go test ./internal/server/
ok  	git.assilvestrar.club/lourenco/webmail/internal/server	(cached)
EXIT=0
```

Cached — not genuine evidence, so re-run uncached:

```
$ go test -count=1 ./internal/server/
ok  	git.assilvestrar.club/lourenco/webmail/internal/server	4.636s
EXIT=0
```

## 3. Full gate (each command's own exit code)

```
$ gofmt -l .
(no output)
GOFMT_EXIT=0

$ CGO_ENABLED=0 go build ./...
(no output)
BUILD_EXIT=0

$ go vet ./...
(no output)
VET_EXIT=0

$ go test ./...            # every package reported (cached)
TEST_EXIT=0

$ go test -count=1 ./...   # same gate, uncached, real execution
ok  	git.assilvestrar.club/lourenco/webmail	0.006s
ok  	git.assilvestrar.club/lourenco/webmail/cmd/migrate	0.006s
ok  	git.assilvestrar.club/lourenco/webmail/cmd/webmail	0.007s
ok  	git.assilvestrar.club/lourenco/webmail/cmd/webmail-migrate-store	0.006s
ok  	git.assilvestrar.club/lourenco/webmail/cmd/webmail-rotate-key	0.009s
ok  	git.assilvestrar.club/lourenco/webmail/internal/addressbook	0.022s
ok  	git.assilvestrar.club/lourenco/webmail/internal/auth	0.007s
ok  	git.assilvestrar.club/lourenco/webmail/internal/cache	0.005s
ok  	git.assilvestrar.club/lourenco/webmail/internal/calendar	0.054s
ok  	git.assilvestrar.club/lourenco/webmail/internal/compose	0.016s
ok  	git.assilvestrar.club/lourenco/webmail/internal/config	0.009s
ok  	git.assilvestrar.club/lourenco/webmail/internal/dav	0.018s
?   	git.assilvestrar.club/lourenco/webmail/internal/deps	[no test files]
ok  	git.assilvestrar.club/lourenco/webmail/internal/imap	3.468s
ok  	git.assilvestrar.club/lourenco/webmail/internal/mailparse	0.013s
ok  	git.assilvestrar.club/lourenco/webmail/internal/managesieve	0.030s
ok  	git.assilvestrar.club/lourenco/webmail/internal/plugins	0.008s
ok  	git.assilvestrar.club/lourenco/webmail/internal/sanitize	0.014s
ok  	git.assilvestrar.club/lourenco/webmail/internal/server	4.663s
ok  	git.assilvestrar.club/lourenco/webmail/internal/session	0.006s
ok  	git.assilvestrar.club/lourenco/webmail/internal/smtp	0.219s
ok  	git.assilvestrar.club/lourenco/webmail/internal/storage	0.026s
ok  	git.assilvestrar.club/lourenco/webmail/internal/storage/conformance	2.327s
ok  	git.assilvestrar.club/lourenco/webmail/internal/storage/migratestore	0.006s
ok  	git.assilvestrar.club/lourenco/webmail/internal/storage/sqlite	0.239s
ok  	git.assilvestrar.club/lourenco/webmail/internal/store	0.042s
ok  	git.assilvestrar.club/lourenco/webmail/internal/updates	0.003s
ok  	git.assilvestrar.club/lourenco/webmail/internal/web	0.006s
ok  	git.assilvestrar.club/lourenco/webmail/migrations	0.008s
ok  	git.assilvestrar.club/lourenco/webmail/tests/faketier	0.672s
ok  	git.assilvestrar.club/lourenco/webmail/tests/integration	48.062s
TEST_UNCACHED_EXIT=0
```

Summary: `gofmt/build/vet/test = 0/0/0/0`.

## 4. Damage confirmed, then restored

The gate did expunge test1's INBOX. Measured immediately after step 3, before
any seed:

```
POST-GATE status: ('OK', [b'INBOX (MESSAGES 0 UIDNEXT 34568)'])
```

50 → 0, exactly the documented failure mode.

```
$ scripts/seed-mail.sh test1
test1: appended 50 fixture messages
SEED_EXIT=0
```

Re-verified over IMAP, not `curl`:

```
POST-SEED status: ('OK', [b'INBOX (MESSAGES 50 UIDNEXT 34618)'])
EXIT=0
```

**Post-reseed MESSAGES = 50 — non-zero.** Only `test1` was seeded; test2/test3
untouched.

## 5. Rendered confirmation the mailbox is usable again

```
$ cd tools/browser-smoke && go run ./cmd/shots -base http://127.0.0.1:8081 \
    -out /tmp/gatecheck -pages mail
shot mail-1440x900-light.png
     no horizontal overflow
... (8 images, all "no horizontal overflow")
captured 8 images, 0 failed
SHOTS_EXIT=0
```

`:8081` was already up and answering 200, so no rebuild/restart was needed and
`:8080` was never touched.

The capture itself (`/tmp/gatecheck/mail-1440x900-light.png`) shows the page
signed in as `test@assilvestrar.club`, the list header reading **"50 messages"**,
and all 50 fixture rows rendered (Fixture message 000 … 049, including the
attachment, missing-charset and malformed-base64 variants) — the rendered
message count is **non-zero** (50), matching IMAP.

## 6. The ticket's true state

`.scratch/webmail-v1.10/issues/01-page-shell-grammar.md` line 3:

```
**Status:** resolved
```

Status **is** `resolved`, and the ticket is **not** overstated — my independent
run reproduces every claim in `## Comments`:

- **Four P2 fixes are recorded**, each with its pinning test, and all three
  named tests exist at the recorded paths:
  - `TestPageShellTemplatesNameThePanel` — `internal/server/page_shell_css_test.go:102`
    (fix 1: search header must carry no `mail-toolbar`; confirmed
    `templates/partials/search-page.html` has none).
  - `TestAppCSSSearchPageComposesFormBesideResults` — `internal/server/mail_layout_css_test.go:96`
    (fix 2: the two page-column declarations).
  - `TestAppCSSCalendarIsInsetWithoutDoublePadding` — `internal/server/calendar_grammar_css_test.go:70`
    (fix 3: page column + `padding: var(--space-2)` phone inset).
  - Fix 4, the stale comment at `templates/partials/search-page.html:3-4`, is
    corrected in the file: it now says the way back is "the page's first row".
- **The gate IS recorded with exit codes** (final bullet): server `exit 0 (4.6s)`,
  `gofmt -l .` `exit 0`, build `exit 0`, vet `exit 0`, root `exit 0`
  (`tests/integration` 48.7s). My numbers: 4.636s and 48.062s — consistent.
- **The post-test fixture state IS recorded**: seed `exit 0`
  ("appended 50 fixture messages") plus IMAP `MESSAGES 50`, explicitly noting
  `curl /mail` is not a valid check. Reproduced here exactly.
- Spot-checks of other claims hold: `grep -c z-index static/app.css` = 4.

Conclusion: the concern that the prior worker *logged no exit codes and no
post-test fixture state* does not hold for the ticket file as it stands — those
are present in `## Comments` and are accurate against my run. Status `resolved`
is supported; **no status revert is warranted**.

## Attribution / integrity

- `git status --porcelain` diffed before vs after this run: **identical** (21
  pre-existing modified paths, same untracked entries). Nothing is attributable
  to this verification run; the only file written is this artifact.
- Staged files: `git diff --cached --name-only` → 0.
- `:8080` and `:8081` both answer **200** at `/login` at the end of the run.
- Nothing installed. `compose-sent` and `filters-confirm` were not run.

## Residual

- Root `go test ./...` returns cached results on a repeat run and would *look*
  green without executing; the uncached `-count=1` run is the only real gate
  evidence, and it is what is recorded above.
- Any future root-gate run re-empties test1's INBOX; re-seed immediately.
