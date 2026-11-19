# 03: Pinned footer

**Status:** resolved
**Type:** task
**Blocked by:** 01

The footer — the mode-bar band plus the connectivity line — sits in normal flow
directly under the content, so a short page ends in a void: the mode band starts
at y 446 of a 900px viewport on contacts (388px of blank page below the footer),
y 567 on search (529px) and y 309 on login (552px, with login's card top-anchored
at y 31 rather than centred). Band height is 44px on every desktop page measured
([`../../ui-audit/visual-desktop.md`](../../ui-audit/visual-desktop.md) item 8 and
"Not in the list" item 3). Login is the one page with no band, only the 1px rule
and the "Online" strip.

The maintainer has accepted pinning the footer to the viewport bottom as a
design decision, recorded in [`../spec.md`](../spec.md) "Scope decisions" and not
re-opened here. This ticket implements that decision and nothing else: the
footer's contents, tone and composition stay as v1.9 left them (ADR-0018
decision 5, `TestLayoutRendersTheModeBarInTheFooter`).

## Design

- `.app-footer` takes `position: sticky; bottom: 0`, keeping the declaration
  block test `TestAppCSSKeepsTheFooterInFlow`
  (`internal/server/assets_test.go:924`) pins (`border-top`, `background:
  var(--bg)`, `color: var(--text-muted)`, `font-size: 0.8rem`,
  `env(safe-area-inset-bottom)`). That test bans `position:` outright, so it is
  co-edited in the same change and renamed
  (`TestAppCSSPinsTheFooterToTheViewportBottom`): it keeps the five token
  assertions and every other ban (`z-index`, `box-shadow`, `inset:`, `top:`),
  and adds `position: sticky` + `bottom: 0`.
- Sticky needs a taller-than-viewport body to stick inside: `body` becomes
  `display: flex; flex-direction: column; min-height: 100vh`, and `#main` takes
  `flex: 1 0 auto` so a short page's content box fills the viewport and the
  footer comes to rest at its bottom. No `position` on `#main`, no `z-index`
  anywhere: `TestAppCSSDocumentsStackingOrder`
  (`internal/server/login_css_test.go:85`) asserts the sheet holds *exactly* four
  `z-index` values, so a fifth fails the gate — this ticket must add none, and if
  one ever proves necessary the same commit updates that test's documented stack.
- The footer stays full-bleed and uncapped: `TestAppCSSShellIsCappedAndCentred`
  fails if `.app-footer` grows a `max-width`, and the shell cap must stay on
  `#main` alone.
- The phone bulk-action bar remains the only *fixed* bottom layer. The existing
  `body:has(.bulk-actions:not([hidden])) .app-footer` clearance rule
  (`static/app.css`, pinned by `bulk_css_test.go:141`) is kept as-is, so the
  docked bar and the footer never occupy the same band.
- **Assumption to state, not to assume away:** the baseline captures are
  full-page, so sticky behaviour, paint order against the fixed phone bar, and
  `env(safe-area-inset-bottom)` handling are unobservable in this phase's
  evidence ([`../../ui-audit/phase0-shots/MANIFEST.md`](../../ui-audit/phase0-shots/MANIFEST.md)
  "Fixed viewports only"; [`../spec.md`](../spec.md) "Open questions" 4). The
  implementer records the resolved behaviour in `## Comments` and 04 re-measures
  the 390px fold after this lands. If the sticky footer paints over the docked
  bulk bar, that is a defect this ticket owns, not a follow-up.

## Acceptance

- `internal/server` footer test (co-edited, assets_test.go):
  `cssRule(t, css, ".app-footer")` contains `position: sticky` and `bottom: 0`,
  and still contains the five declarations it pins today; the ban list keeps
  `z-index`, `box-shadow` and `inset:`.
- New assertion in the same file: `cssRule(t, css, "body")` contains
  `display: flex`, `flex-direction: column` and `min-height: 100vh`; and
  `cssRule(t, css, "#main")` contains `flex: 1 0 auto` (the two declarations that
  make the footer reach the viewport bottom).
- `TestAppCSSDocumentsStackingOrder` passes unchanged — still exactly four
  `z-index` values, unmatched in the header's `Stacking:` note.
- `TestAppCSSActionBarIsFixedAboveTheSafeAreaOnMobile`
  (`bulk_css_test.go:101`) and the `body:has(.bulk-actions:not([hidden]))
  .app-footer` clearance rule pass unchanged.
- Rendered: re-capture at 1440×900 light and read the footer's top ink edge off
  `contacts-1440x900-light.png`, `search-1440x900-light.png` and
  `login-1440x900-light.png`; on each, the connectivity line's bottom must sit
  within 1px of y = 900 (today the band starts at y 446 / 567 / 309, leaving
  388 / 529 / 552px of blank page —
  [`../../ui-audit/visual-desktop.md`](../../ui-audit/visual-desktop.md)
  "Not in the list" item 3). The capture is a viewport shot, not full-page, or
  the measurement cannot be made — say which and attach it. **The tool today
  cannot make one:** `cmd/shots` captures with `chromedp.FullScreenshot`
  (`tools/browser-smoke/cmd/shots/main.go:373`) and has no viewport mode, so if
  that mode has to be added, the tooling edit lands through ticket 12's lane
  (the nested `tools/browser-smoke/` module is 12's file target, not this
  ticket's) and the change is recorded in this ticket's `## Comments` —
  named there with the flag it adds. Until it exists, the criterion is met by
  the full-page capture plus the structural footer assertions above, and the
  substituted evidence is stated, not papered over.
- Rendered: on `mail-1440x900-light.png` (a page taller than the viewport) the
  footer is *not* painted over the first 900px of content: the mode band's ink
  stays below the last row's ink.
- `go build ./...`, `go vet ./...`, `go test ./...` green.

## Files likely touched

`templates/base.html`, `static/app.css`, `templates/partials/mode-bar.html`,
`internal/server/assets_test.go` (co-edit), `DESIGN.md` (not here — 11).

## Comments

- **Pass 1 (implementation).** Red first, in `internal/server/assets_test.go`:
  `TestAppCSSKeepsTheFooterInFlow` renamed to
  `TestAppCSSPinsTheFooterToTheViewportBottom` (it banned `position:` outright,
  which this ticket supersedes; the five token assertions and the `z-index`,
  `box-shadow`, `inset:` and `top:` bans are kept, and `position: sticky` +
  `bottom: 0` are now required), plus new
  `TestAppCSSShellFillsTheViewportAboveTheFooter` (`body` declares
  `display: flex`, `flex-direction: column`, `min-height: 100vh`; `#main`
  declares `flex: 1 0 auto` while keeping `max-width: var(--shell-measure)` and
  `margin-inline: auto`; neither declares a `z-index`). Both failed on the
  unedited sheet, then passed.
- **Approach: layout first, and no new layer.** `body` is a viewport-height
  column and `#main` is its stretching row, so the footer's own row lands on the
  viewport bottom on a short page with no positioning at all; `.app-footer` adds
  `position: sticky; bottom: 0` so the band stays on the bottom edge while a tall
  page scrolls. **No `z-index` was added:** the sheet still declares exactly the
  four values `TestAppCSSDocumentsStackingOrder` documents (10 / 2 / 5 / 100 —
  `grep -c 'z-index:' static/app.css` → 4), because sticky keeps the footer in
  flow and in paint order and needs no stacking context.
- **Phone width (390): the pin applies there too**, deliberately. One rule, no
  media query: at 48rem the mode bar is already hidden, so the sticky band is
  only the 1px rule plus the "Online" strip, and the existing
  `body:has(.bulk-actions:not([hidden])) .app-footer` clearance rule (untouched,
  `bulk_css_test.go:141`) reserves the docked bar's height **inside** the footer's
  padding — so with a selection on screen the sticky footer's text sits above the
  fixed bar and the two never share a band. That is the composed behaviour; the
  paint order itself stays unobservable in a full-page capture.
- **Measured** (`tools/browser-smoke` at `-base http://127.0.0.1:8081`, images in
  `/tmp/t03-final/`; the server there was rebuilt from this tree). Footer band
  rows, light, 1440x900 (`login-1440x900-light.png`,
  `contacts-1440x900-light.png`, `search-1440x900-light.png`): login band
  867–899, contacts and search 823–899 (44px mode bar + rule + 32px line) — the
  band's bottom edge **is** the image's last row in all three, i.e. **0px** of
  blank page below the chrome. The connectivity line's ink bottom is y 887 in
  every 1440x900 and 390x844 capture, **12px** above the image bottom: 6.4px of
  that is the footer's own `0.4rem` bottom padding (kept, and pinned by the
  token assertions) and the rest is line-box slack under a 12.8px glyph — so the
  *band* sits on the viewport bottom (within 0px) while its *ink* stops 12px
  short. Measured ink-bottom→image-bottom distance, all 12px except
  `contacts-390x844-light.png`, which is 0px because there the scan's dominant
  colour is the `--surface` panel filling the page, so the footer's `--bg` band
  is itself detected as ink down to the last row (the footer's own rule is at
  y 811; the 774–810 rows above it are the bottom of the stretched content
  column, not the chrome). Before-values for the same pages: contacts 388px,
  search 529px, login 552px of blank page below the footer.
- **NOT MEASURABLE with the current tool:** `mail` — `cmd/shots` captures with
  `chromedp.FullScreenshot`, so `mail-1440x900-*.png` is 1440×2477 and
  `mail-390x844-*.png` 390×2546; the capture resizes the viewport to the page, so
  where the band sits in a *900px* viewport cannot be read off it. What the
  image does show is that the band is not painted over content: its 1px top rule
  is at y 2387 and the band runs 2387–2476 to the image bottom, entirely below
  the first 900px. The genuine tall-page behaviour (band pinned over content while
  scrolling, and paint order against the docked bulk bar) is therefore unproven
  here and is 04's re-measure. `tools/browser-smoke/` was not touched — no
  viewport mode was added, that is ticket 12's closed lane.
- Relative units only in the new declarations (`100vh`, `flex`, `sticky`); no
  raw rem/px, no `box-shadow`/`transition`/`@keyframes`/`backdrop-filter`, no
  `!important`, no hand-set `letter-spacing`. `TestAppCSSShellIsCappedAndCentred`
  and `TestAppCSSActionBarIsFixedAboveTheSafeAreaOnMobile` pass unchanged.
- **Gate**, in order, on the final tree: `go test -count=1 ./internal/server/`
  → 0; `gofmt -l .` → 0 (no output); `CGO_ENABLED=0 go build ./...` → 0;
  `go vet ./...` → 0; `go test -count=1 ./...` → 0. Then
  `scripts/seed-mail.sh test1` → 0 ("appended 50 fixture messages") and IMAP
  `STATUS INBOX` → `OK INBOX (MESSAGES 50 UNSEEN 50)`.
- Uncommitted, as asked. Files: `static/app.css`, `internal/server/assets_test.go`.
- **Pass 2 — the two review P2s, and a blocked re-verification.** Review
  verdict: APPROVED ([`../../ui-audit/review-ticket-03.md`](../../ui-audit/review-ticket-03.md)),
  with two P2s to land and a third recorded as deferred. Both P2s are in the
  sheet and pinned by a test:
  - P2-a, `#main` stops being fill-capped once `body` is a flex column (auto
    inline margins beat cross-axis stretch, so the shell would resolve to
    fit-content): `#main` now carries `width: 100%` alongside the unchanged
    `max-width: var(--shell-measure)` and `margin-inline: auto`
    (`static/app.css:159-164`). Asserted in
    `TestAppCSSShellFillsTheViewportAboveTheFooter` — the `cssRule(t, css,
    "#main")` loop requires `"width: 100%"`, and the same test fails if `#main`
    or `body` grows a `z-index`.
  - P2-b, `100vh` under a collapsing-chrome phone: `body` declares
    `min-height: 100vh` then `min-height: 100dvh` on the next line
    (`static/app.css:131-132`), vh first so a browser without dvh keeps the
    fallback. Asserted in the same test, which requires both declarations and
    errors if the `100dvh` index precedes the `100vh` one.
- **The rendered re-verification this ticket's commit gate asks for did NOT
  run, and the failure is environmental.** The maintainer's mail server
  certificate expired: `openssl s_client -connect mail.assilvestrar.club:993`
  reports `notBefore=Aug 21 09:10:44 2026 GMT`, `notAfter=Nov 19 09:10:43 2026
  GMT`; the same expiry appears as a Go error (`x509: certificate has expired or
  is not yet valid: current time 2026-11-19T10:27:16+01:00 is after
  2026-11-19T09:10:43Z`) in the app log on `POST /login` → **502**. Every page
  behind login is therefore unreachable, and the app has no skip-verify option
  (`grep -rn 'InsecureSkipVerify\|insecure' internal/ cmd/` → no non-test hit),
  so no workaround here would be legitimate.
- **NOT MEASURED — STEP 1 geometry.** Shell width 1320px and left ink edge x=60
  at 1440×900 could not be read on `mail`, `settings` or `contacts`: all three
  need an authenticated session, which the expired certificate denies. No
  capture on disk post-dates the `width: 100%` guard either — `/tmp/t03c` is
  empty, and `/tmp/t03` (10:00) and `/tmp/t03-final` (10:06) both predate the
  `static/app.css` edit at 10:22:33, so neither can stand in for the reading.
  The measurement is still owed; it is not a pass.
- **What was captured: `login`, anonymously** (`/tmp/t03c-login/`, 8 images,
  0 failed, `-base http://127.0.0.1:8081`). Footer rule row 867 of 900 at
  1440×900, and 811 of 844, 1147 of 1180, 1695 of 1728 — i.e. exactly `H−33` at
  all four viewports, so the footer's box bottom is flush with the viewport
  bottom (0px of page below the chrome) and the login void is closed. The
  connectivity line's ink ends 12px above the image bottom at every viewport:
  6.4px of the footer's own `0.4rem` bottom padding plus line-box slack, not
  blank page. Caveat stated plainly: earlier captures of the same page
  (`/tmp/t03`, `/tmp/t03-final`) show the identical row-for-row structure
  (content 32–291, rule 867, ink 879–887) while differing in PNG bytes
  (`5e70d410…` vs `f12ba542…`), so all three sets were taken with the flex-column
  sheet already in place — none of them is a "before" for login. The 552px
  before-value stands on this ticket's pass 1 and
  `../../ui-audit/visual-desktop.md` item 3.
- **Why the `width: 100%` guard can be trusted as far as it can be — reasoning,
  not measurement.** The guard can only widen `#main` toward a cap that has not
  moved: `max-width: var(--shell-measure)` is untouched by this change and is
  pinned by `TestAppCSSShellIsCappedAndCentred`
  (`internal/server/layout_grammar_css_test.go:51`), which also fails if
  `.app-footer` grows a `max-width`. In a column flex container `width: 100%`
  resolves to the container's content-box width and `max-width` then clamps it,
  so the shell fills to `--shell-measure` and centres on the unchanged
  `margin-inline: auto`; it cannot narrow the shell or move the cap. That is an
  argument from unchanged declarations and a passing test, not a pixel reading.
  **The pixel reading is still owed.**
- **Gate, in order, on the final tree.** `go test -count=1 ./internal/server/` →
  **0**. `gofmt -l .` → **0** (no output). `CGO_ENABLED=0 go build ./...` → **0**.
  `go vet ./...` → **0**. `go test -count=1 ./...` → **1**, failing *only*
  `tests/integration`, all 30 failures traced to the expired certificate:
  `TestDevEnvironmentIMAP`, `TestDevEnvironmentSMTP`,
  `TestIMAPWrapperLogsInAllTestAccounts` (`imap_wrapper_test.go:52`),
  `TestSendRoundTrip`, `TestPoolConcurrencyStaysWithinCap` (`pool_test.go:102`),
  `TestFixtureCorpusSeedAndReset`, `TestLoginLogoutFlow` (`POST /login status =
  502, want 303`) and the rest of that package. No failure is attributable to
  this ticket; every other package printed `ok`.
- **`scripts/seed-mail.sh test1` could not run**, so the post-suite fixture
  restore did not happen: the script connects with `imaplib.IMAP4_SSL(host,
  port)` (`scripts/seed-mail.sh:57`), which verifies by default, and the same
  expired certificate makes it fail at handshake. Read-only `STATUS` over IMAP
  (verification bypassed *for that evidence read only*, no repository or script
  change) shows **test1 INBOX 0 messages**, test2 50, test3 0: the earlier
  stopped run's `go test ./...` had already expunged test1's INBOX and nothing in
  this environment can re-seed it. The fixture is to be restored by re-running
  `scripts/seed-mail.sh test1` once the certificate is renewed.
- **Still open, deferred to 04:** tall-page sticky behaviour — whether the band
  is pinned to the visible bottom while a long page scrolls, and its paint order
  against the fixed phone bulk bar — stays unobservable in full-page captures
  (`cmd/shots` uses `chromedp.FullScreenshot`); 04's re-measure at the 390px fold
  settles it, as this ticket's Design section already says.
- **Status left `open` deliberately.** The structural acceptance is satisfied and
  the change is committed, but the ticket's rendered criterion is a commit gate
  and it could not run. A ticket whose verification is blocked is not done.
- **Pass 3 — the owed measurement, and resolution.** Re-ran on the committed tree
  (`f450e04`); no source file changed. Full evidence:
  [`../../ui-audit/ticket-03-resolve.md`](../../ui-audit/ticket-03-resolve.md).
- **Certificate: IMAP renewed, SMTP not.** `openssl s_client -connect
  mail.assilvestrar.club:993 -servername mail.assilvestrar.club </dev/null |
  openssl x509 -noout -dates` → `notBefore=Nov 16 18:35:49 2026 GMT`,
  `notAfter=Feb 14 18:35:48 2027 GMT`: **in the future, so the pass-2 blocker is
  gone** — the app logs in (`GET :8081/login` → 200) and every page behind login
  is capturable. SMTP is a different story: `openssl s_client -starttls smtp
  -connect mail.assilvestrar.club:587 -servername mail.assilvestrar.club
  </dev/null | openssl x509 -noout -dates -issuer` → `notBefore=Aug 21 09:10:44
  2026 GMT`, `notAfter=Nov 19 09:10:43 2026 GMT`, `issuer=C=US, O=Let's
  Encrypt, CN=YE1` — the **expired** certificate; the submission service has not
  reloaded the renewal. No TLS workaround was added anywhere.
- **Fixture restored first.** `scripts/seed-mail.sh test1` → exit 0, "appended 50
  fixture messages"; read-only IMAP `STATUS INBOX` →
  `OK INBOX (MESSAGES 50 UNSEEN 50)` (non-zero, so the fixture is real — not read
  via `curl /mail`, whose envelope cache reconciles only on a page's first
  long-poll).
- **Measured — the geometry this ticket was blocked on.** Method: PIL
  background-differenced scanlines, background = top-left pixel, ink = largest
  per-channel delta > 8 (borders/fills) and > 32 (glyphs); the first full-width
  ink row is the footer's full-bleed rule, rows above it are the shell. Server
  rebuilt from `f450e04` on `127.0.0.1:8081`; `/tmp/shots-bin` built once and run
  directly (no `go run`, no `timeout`, stdin closed); `mail,settings,contacts` in
  one run (24 images, 0 failed) and `login` in a second (8 images, 0 failed).
  - `mail-1440x900-light.png` (1440×2477, `/tmp/t03f/`): shell ink **x=60 …
    x=1379, width 1320, left edge x=60** (236 rows); same 1320 in
    `mail-1440x900-dark.png`. Interior landmark: message-list pane left border
    **x=328**, identical in both themes.
  - `settings-1440x900-light.png` (1440×1043): the shell's own background equals
    the page background, so the shell edge is not ink-detectable here; the widest
    band is the page column **x=246 … 1193 (948px)**, centred on 719.5. Landmark:
    `h1` glyph left **x=247** (rows 52–69), back link **x=247**.
  - `contacts-1440x900-light.png` (1440×900): page column **x=246 … 1193
    (948px)**, centred on 719.5; `h1` glyph left **x=247** (rows 53–65), back link
    **x=247**. Same in `contacts-1440x900-dark.png`.
  - **The shell is unchanged at 1320px wide with left edge x=60 at 1440×900, and
    no interior landmark moved.** The numbers match ticket 01's verified grammar
    and `../../ui-audit/visual-desktop.md` item 10 (shell x 60–1379 at 1440) and
    item 8 (page content left edge 246–248px on `settings`/`contacts`, 60px on
    `mail`). The `width: 100%` guard therefore neither widened the shell past its
    cap nor moved anything inside it — the pass-2 argument is now a measurement.
- **Login footer, measured** (`/tmp/t03f-login/login-1440x900-light.png`,
  1440×900): the footer's 1px full-bleed rule is row **867** = `H−33`, and the
  band runs to row 899, so the **footer box bottom sits 0px above the image
  bottom** — no page below the chrome, the 552px login void stays closed. The
  connectivity line's ink ends at row 887, i.e. **12px above the image bottom**
  (the footer's `0.4rem` bottom padding plus line-box slack), the same value as
  pass 2. Rule at `H−33` at every viewport (811 / 1147 / 1695 at 390 / 820 /
  3072).
- **Gate, in order, on the committed tree.** `go test -count=1 ./internal/server/`
  → **0** (`ok … 4.657s`). `gofmt -l .` → **0** (no files listed).
  `CGO_ENABLED=0 go build ./...` → **0**. `go vet ./...` → **0**.
  `go test -count=1 ./...` → **1**, and the failure set is now exactly three
  SMTP-egress tests in `tests/integration` (46.445s for that package; 48s wall
  for the run): `TestDevEnvironmentSMTP` (`dev_env_test.go:175`, STARTTLS verify
  "certificate has expired or is not yet valid: current time
  2026-11-19T11:23:23+01:00 is after 2026-11-19T09:10:43Z"), `TestSendRoundTrip`
  (`send_test.go:89`, "smtp: authentication failed: server advertises no
  supported mechanism") and `TestComposeSendCopiesToSentFolder`
  (`sent_copy_test.go:296`, compose error page). **No other test and no other
  package failed** — all 28 other packages printed `ok`, including every
  IMAP-side test that failed in pass 2 on the IMAP certificate.
- **The remaining failure is environmental and unrelated to this ticket.** It is
  the SMTP submission service on `mail.assilvestrar.club:587` still presenting
  the certificate that expired at 2026-11-19T09:10:43Z, while IMAP on 993 presents
  the renewed one valid to Feb 14 2027 — a service that has not reloaded its
  renewal. Nothing in this ticket's diff (footer layout CSS) can cause or fix a
  mail-transport TLS failure. **The phase needs that submission service to reload
  its renewed certificate**; the suite was not retried and no verification was
  bypassed.
- **Post-suite fixture restore:** `scripts/seed-mail.sh test1` → exit 0
  ("appended 50 fixture messages"); IMAP `STATUS INBOX` →
  `OK INBOX (MESSAGES 50 UNSEEN 50)`.
- **Status → `resolved`.** The rendered criterion that blocked pass 2 is now
  measured and the shell is unchanged; the sole red in the suite is an unrelated
  transport outage, recorded here rather than papered over. Tall-page sticky
  behaviour at the 390px fold remains ticket 04's re-measure, as designed.

### 2026-11-19 — SMTP certificate exception LIFTED

The submission service on `mail.assilvestrar.club:587` has now reloaded the
renewed certificate — `sha256 Fingerprint=76:CC:45:C0:41:F8:0B:C1:DF:99:79:B4:A3:EB:4C:A2:F2:16:E2:FF:D1:3E:C1:BC:CE:CE:2A:0E:10:57:66:F9`,
`notBefore=Nov 16 18:35:49 2026 GMT`, `notAfter=Feb 14 18:35:48 2027 GMT`,
issuer Let's Encrypt YE1 — so the pass-3 note above ("SMTP … the **expired**
certificate", "environmental and unrelated to this ticket") is superseded and
stands only as what was true at 11:23 that day.
The gate now runs green with the three SMTP-egress tests included: ticket 04's
pass recorded `go test -count=1 ./...` **exit 0**, 30 packages `ok`,
`tests/integration` 47.99s, with `TestDevEnvironmentSMTP`, `TestSendRoundTrip` and
`TestComposeSendCopiesToSentFolder` passing
([`../../ui-audit/ticket-04-pass.md`](../../ui-audit/ticket-04-pass.md)).
The environmental exemption no longer applies to any subsequent ticket: a red in
those three tests is a real failure, not an outage to record and move past.
