# Ticket 03 — close-out report (pass 2)

Blocked commit gate; code committed, ticket left `open` on the supervisor's call.

## Already on disk vs. what was added

Already on disk from the stopped run — nothing redone:

- `static/app.css`: `body` flex column with `min-height: 100vh` immediately
  followed by `min-height: 100dvh` (lines 131–132); `#main` `flex: 1 0 auto` +
  `width: 100%` (line 161); `.app-footer` `position: sticky; bottom: 0`
  (lines 2663–2664). `grep -c 'z-index' static/app.css` → 4 (10 / 2 / 5 / 100).
- `internal/server/assets_test.go`: `TestAppCSSKeepsTheFooterInFlow` renamed to
  `TestAppCSSPinsTheFooterToTheViewportBottom`; `TestAppCSSShellFillsTheViewportAboveTheFooter`
  added (asserts `width: 100%` on `#main`, the vh→dvh order, and no `z-index`).
- `templates/base.html` unchanged (`git diff 34547e8 -- templates/base.html` empty).

Added by this run: the ticket `## Comments` pass-2 block and this file. No source
edit was needed — both P2s were already present and correct.

## Orphans killed

One: pid 233576 `/tmp/webmail-shots-t03c`, started 10:23 by the stopped capture
run, PPID 1, 11 threads, no surviving `chrome-headless-shell` child. Sent
SIGTERM, gone. `ps -eo pid,args | grep -E 'shots|chrome-headless'` → none.
`:8080` / pid 127071 (`v19d`) untouched throughout.

`:8081` was **down** when this run reached the capture step (it had answered 200
earlier). Rebuilt from this tree (`go build -o /tmp/webmail-8081 ./cmd/webmail`)
and restarted with `/tmp/t03c.env`; `GET /login` → 200.

## Measurements

**Login (anonymous) — captured** in `/tmp/t03c-login/` (8 images, 0 failed):

| image | footer rule row | viewport | ink bottom | ink→bottom |
|---|---|---|---|---|
| `login-1440x900-light.png` | 867 | 900 | 887 | 12px |
| `login-1440x900-dark.png` | 867 | 900 | 887 | 12px |
| `login-390x844-light.png` | 811 | 844 | 831 | 12px |
| `login-820x1180-light.png` | 1147 | 1180 | 1167 | 12px |
| `login-3072x1728-light.png` | 1695 | 1728 | 1715 | 12px |

The rule row is exactly `H − 33` at every viewport, so the footer box is flush
with the viewport bottom: **0px of page below the chrome**, the 552px login void
is closed. The 12px is the footer's own `0.4rem` bottom padding plus line-box
slack, not blank page. Login's card sits at x 512–927 (416px, centred) at 1440.

**Mail / settings / contacts — NOT MEASURED.** Shell width 1320px and left ink
edge x=60 at 1440×900 could not be read: those pages need an authenticated
session and login now returns 502. So the "no movement" proof the commit gate
asks for does not exist, and this is reported as a gap, not as a pass.

## Blocker

`mail.assilvestrar.club` TLS certificate expired:
`notAfter=Nov 19 09:10:43 2026 GMT` (`openssl s_client -connect …:993 | openssl
x509 -noout -dates`); current time 09:31Z. Consequences, each verified:

- `POST /login` → 502 `x509: certificate has expired or is not yet valid`.
- `scripts/seed-mail.sh` → `imaplib.IMAP4_SSL` verifies by default → fails at
  handshake, so the fixture cannot be restored.
- `go test -count=1 ./...` → 1; all 30 failures are in `tests/integration` and all
  cite the expiry (`dev_env_test.go:128,175`, `imap_wrapper_test.go:52`,
  `pool_test.go:102`, `TestSendRoundTrip`, …). No other package failed.
- No skip-verify option exists in the app
  (`grep -rn 'InsecureSkipVerify\|insecure' internal/ cmd/` → no non-test hit),
  and no insecure workaround was added.

Fixture state, read-only `STATUS` (TLS verification bypassed for that evidence
read only; no repo or script change): **test1 INBOX 0**, test2 50, test3 0. The
earlier stopped run had already expunged test1.

## Gate exit codes

| command | exit |
|---|---|
| `go test -count=1 ./internal/server/` | 0 (`ok … 4.666s`, uncached) |
| `gofmt -l .` | 0 (no output) |
| `CGO_ENABLED=0 go build ./...` | 0 |
| `go vet ./...` | 0 |
| `go test -count=1 ./...` | 1 — only `tests/integration`, cert expiry |

## Still open

Tall-page sticky behaviour (band pinned while scrolling; paint order against the
fixed phone bulk bar) stays unobservable in `chromedp.FullScreenshot` captures and
is deferred to ticket 04's 390px re-measure, as the ticket's Design section says.

Ticket 03 is **committed but not resolved**: `**Status:** open` stands until the
rendered geometry can be measured.
