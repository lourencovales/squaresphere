# Ticket 03 — rendered verification and resolution

Evidence collected on HEAD `f450e04` ("v1.10: pinned footer (ticket 03)"). No
source file was changed by this run.

## 0. Blocker audit — IMAP renewed, SMTP not

- IMAP 993, `openssl s_client -connect mail.assilvestrar.club:993 -servername
  mail.assilvestrar.club </dev/null | openssl x509 -noout -dates`:
  `notBefore=Nov 16 18:35:49 2026 GMT`, `notAfter=Feb 14 18:35:48 2027 GMT` —
  **renewed, in the future**. `GET http://127.0.0.1:8081/login` → 200; the app
  can log in, so every page behind login is capturable.
- SMTP 587, `openssl s_client -starttls smtp -connect
  mail.assilvestrar.club:587 -servername mail.assilvestrar.club </dev/null |
  openssl x509 -noout -dates -issuer`:
  `notBefore=Aug 21 09:10:44 2026 GMT`, `notAfter=Nov 19 09:10:43 2026 GMT`,
  `issuer=C=US, O=Let's Encrypt, CN=YE1` — **still the expired certificate**.
  The submission service has not reloaded the renewal.
- No TLS-verification workaround was added anywhere and no script was edited.

## 1. Fixture

`scripts/seed-mail.sh test1` → exit 0, "test1: appended 50 fixture messages".
Read-only IMAP `STATUS INBOX (MESSAGES UNSEEN)` →
`OK INBOX (MESSAGES 50 UNSEEN 50)`.

## 2. Geometry (PIL background-differenced scanlines)

Method: background = the top-left pixel's colour; a pixel is ink when its
largest per-channel delta from that background exceeds 8 (box borders, fills)
and 32 (glyph ink). For each image, the first row whose ink spans the full
image width is the footer's full-bleed top rule; rows above it are the shell.
On `mail` the shell edge is read directly (the panes fill it); on
`settings`/`contacts` the shell's own background equals the page background, so
the shell edge is not ink-detectable and the widest ink band (the `.page`
column) is reported instead.

Server: rebuilt from `f450e04` (`CGO_ENABLED=0 go build -o /tmp/webmail-8081
./cmd/webmail`), listening on `127.0.0.1:8081`. Tool: `/tmp/shots-bin` built
once from `tools/browser-smoke`; `mail,settings,contacts` in one run (24 images,
0 failed, exit 0), `login` in a second run (8 images, 0 failed, exit 0). No
`go run`, no `timeout`, stdin closed.

| image | shell ink edge | interior landmark |
|---|---|---|
| `/tmp/t03f/mail-1440x900-light.png` (1440×2477) | **x=60 … x=1379, width 1320**, left edge **x=60** (236 rows) | message-list pane left border **x=328** |
| `/tmp/t03f/mail-1440x900-dark.png` (1440×2477) | **x=60 … x=1379, width 1320** (240 rows) | pane left border **x=328** |
| `/tmp/t03f/settings-1440x900-light.png` (1440×1043) | shell not ink-detectable (see method); widest band is the page column **x=246 … 1193, 948px**, centred on 719.5 | `h1` glyph left **x=247** (rows 52–69); back link **x=247** (rows 17–27) |
| `/tmp/t03f/settings-1440x900-dark.png` | page column x=246 … 1193, 948px | `h1` glyph left **x=247** |
| `/tmp/t03f/contacts-1440x900-light.png` (1440×900) | page column **x=246 … 1193, 948px**, centred on 719.5 | `h1` glyph left **x=247** (rows 53–65); back link **x=247** |
| `/tmp/t03f/contacts-1440x900-dark.png` | page column x=246 … 1193, 948px | `h1` glyph left **x=247** |

**The shell numbers did not move.** 1320px wide with left edge x=60 at 1440×900
is exactly the grammar ticket 01 verified, and `.scratch/ui-audit/visual-desktop.md`
item 10 records (`mail` shell spans x 60–1379 at 1440, x 876–2196 at 3072). The
interior landmarks agree with the recorded baselines too: item 8 gives the page
content's left edge as 246–248px on `settings`/`contacts` (measured 246/247
here) and 60px on `mail`. So the `#main { width: 100% }` guard (P2-a) neither
widened the shell past its cap nor moved anything inside it.

### Login footer

`/tmp/t03f-login/login-1440x900-light.png` (1440×900): the footer's full-bleed
1px rule is row **867** = H−33, and the footer box runs to row 899, so the band's
bottom is **0px** above the image bottom (no page below the chrome). The last ink
row is 887 — the connectivity line's **ink stops 12px above the image bottom**,
which is the footer's own `0.4rem` bottom padding plus line-box slack, exactly as
previously recorded. Same 12px on `login-1440x900-dark.png`,
`login-390x844-light.png` (rule 811), `login-820x1180-light.png` (1147) and
`login-3072x1728-light.png` (1695) — the rule is H−33 at every viewport.

## 3. Gate exit codes

| command | exit | note |
|---|---|---|
| `go test -count=1 ./internal/server/` | **0** | `ok … 4.657s` |
| `gofmt -l .` | **0** | no files listed |
| `CGO_ENABLED=0 go build ./...` | **0** | |
| `go vet ./...` | **0** | |
| `go test -count=1 ./...` | **1** | only `tests/integration` (46.445s wall for the whole run, 48s total): `TestDevEnvironmentSMTP` (`dev_env_test.go:175`, STARTTLS verify: "certificate has expired or is not yet valid: current time 2026-11-19T11:23:23+01:00 is after 2026-11-19T09:10:43Z"), `TestSendRoundTrip` (`send_test.go:89`, "smtp: authentication failed: server advertises no supported mechanism"), `TestComposeSendCopiesToSentFolder` (`sent_copy_test.go:296`, compose error page). No other test and no other package failed; all 28 other packages printed `ok`. |

The three failures are **SMTP egress only**, against the submission service
still presenting the expired certificate. They are environmental and unrelated
to this ticket: nothing in ticket 03's diff (CSS layout of the footer) can cause
or fix a mail-transport TLS failure. **The phase needs the SMTP submission
service on `mail.assilvestrar.club:587` to reload its renewed certificate.**

Post-suite fixture restore: `scripts/seed-mail.sh test1` → exit 0, "appended 50
fixture messages"; IMAP `STATUS INBOX` → `MESSAGES 50 UNSEEN 50`.

## 4. Resolution

`**Status:** resolved`. The commit gate's rendered half is now measured (it was
the only thing outstanding); the residue is an unrelated service outage.
