# 04: Phone density

**Status:** resolved
**Type:** task
**Blocked by:** 01, 02

At 390px the mailbox spends 345px — 41% of the 844px viewport — on chrome above
the first row: a 58px title card, a 68px folder card, a ~110px filter card (whose
44px input duplicates the search surface) and the "50 messages" line
([`../../ui-audit/visual-phone.md`](../../ui-audit/visual-phone.md) item 7 and
"Not in the list" item 2). Only ~11 of 50 rows are reachable in the fold. The
rows themselves are not the problem here — their pitch and tracks are pinned and
belong to 05; this ticket reclaims the space above them.

Two facts bound the work. No capture shows the fold as it scrolls: the phone
images are full-page, so the 844px arithmetic is extrapolated from the measured
44px row pitch ([`../../ui-audit/phase0-shots/MANIFEST.md`](../../ui-audit/phase0-shots/MANIFEST.md)
"Full-page, not above-the-fold"). And the bulk-action bar is not baselined — no
capture has a selection made — so nothing here may claim a rendered check of it
([`../../ui-audit/visual-phone.md`](../../ui-audit/visual-phone.md) item 4).

## Design

- The filter card stops duplicating the search surface at phone width:
  `.quick-filter-label` (the "Filter" caption and its 44px `type="search"`
  input) is `display: none` inside the 48rem query, with a source comment
  naming search as the text-search surface on a phone. `.quick-filter-chips`
  keeps its pinned one-row scrolling treatment
  (`TestAppCSSQuickFilterChipsScrollAtPhoneWidth` must pass unchanged), so the
  filter block becomes one chip row instead of a caption + input + chip row.
- The title card compresses to a control-height row: `.mail-toolbar`'s phone
  declaration block trades its literal `gap: 0.4rem 0.5rem` and
  `padding: 0.4rem 0.5rem` for ladder rungs (`var(--space-1)`,
  `var(--space-2)`) and takes `min-height: var(--control-height-touch)`, so the
  58px card is a 44px one with Compose and Menu on it.
- The folder card's strip and its quota become one row: `.folder-pane` gets
  `display: flex; align-items: center; gap: var(--space-2)` at phone width,
  `.folder-list` takes `flex: 1 1 auto; min-width: 0` (it already scrolls
  horizontally) and `.folder-quota` takes `flex: 0 0 auto; margin-top: 0;
  flex-direction: row` so "Quota unavailable" is a trailing muted segment of the
  strip instead of a third line under it. `.folder-pane`'s phone padding
  `0.25rem 0.4rem` and `.folder-list`'s phone `gap: 0.35rem` become ladder rungs
  in the same edit, so no new raw rem enters the phone query.
- The count line and the list header keep their place and their spacing
  (`.list-header` is pinned by `TestAppCSSMailSurfacesSpaceOnTheLadder`); the
  row pitch (`2.75rem`), the density blocks and every row track are untouched —
  `TestAppCSSAutoDensityDeclaresNothing` and `TestAppCSSDensityAdjustsOnlyThePitch`
  must pass unchanged.
- The search page's phone block gets the same treatment where it costs a text
  row (its `.search-form` fields collapse to `.field` in 02); no new
  breakpoint and no second width query — everything lands inside the existing
  `@media (max-width: 48rem)` block, which `phoneRule` reads.

## Acceptance

- New tests in `internal/server/mail_density_css_test.go`, using `phoneRule`:
  `TestAppCSSPhoneHidesTheDuplicateFilterField` asserts
  `phoneRule(t, css, ".quick-filter-label")` contains `display: none`;
  `TestAppCSSPhoneCompressesTheChrome` asserts `phoneRule(t, css,
  ".mail-toolbar")` states `min-height: var(--control-height-touch)` and no
  `0.4rem`; `TestAppCSSPhoneFoldsTheQuotaIntoTheStrip` asserts
  `phoneRule(t, css, ".folder-pane")` contains `display: flex` and
  `phoneRule(t, css, ".folder-quota")` contains `margin-top: 0` and
  `flex-direction: row`.
- `TestAppCSSQuickFilterChipsScrollAtPhoneWidth`, `TestAppCSSAutoDensityDeclaresNothing`
  and `TestAppCSSDensityAdjustsOnlyThePitch` pass unchanged.
- Rendered: re-capture `mail-390x844-light.png` (light and dark, 390×844,
  `tools/browser-smoke`) and measure the ink of the first message row;
  its top edge must be at y ≤ 220 (today 345). Rows fully inside the 844px fold
  must be ≥ 14 by the 44px pitch (today ~11).
- Rendered: on the same capture, `.folder-quota`'s ink sits on the same line as
  the folder chips (one row, not two), and the filter block's height is at most
  one 44px chip row.
- No horizontal overflow at 390px: the capture tool's `scrollWidth` report stays
  clean, as it does today.
- `go build ./...`, `go vet ./...`, `go test ./...` green.

## Files likely touched

`static/app.css`, `templates/partials/mail.html`,
`templates/partials/message-list.html`, `templates/partials/search-page.html`,
`internal/server/mail_density_css_test.go`.

## Comments

- **Pass (worker, ticket 04).** Implemented the maintainer's four points, not the
  Design section above where the two diverge (the divergences are listed below).
- **Mechanism and its trade-off.** The criteria are now one native
  `<details class="list-filters" open>` in `.list-header`, so a `<summary>`
  carries the disclosure: keyboard-operable and announced by the platform, no
  ARIA to keep in sync, and nothing focusable is left inside a collapsed region
  (a closed `details` is out of the tab order and out of the accessibility tree
  by itself). **The markup renders `open`**, which is what keeps the desktop
  exactly as it was — no summary (`.list-filters > summary { display: none }`
  above the breakpoint), no disclosure chrome, no extra click — and keeps the
  criteria on a phone whose script never runs. The phone collapse is one more
  call in the sheet's existing progressive-enhancement file, `static/nav.js`,
  keyed to the same `(max-width: 48rem)` query the phone rules use:
  `collapse()` closes `.list-filters`, and the shape re-runs on
  `htmx:after:settle` because a folder switch replaces `#main` and would
  otherwise bring the block back open. (This paragraph first cited
  `.search-filters` as the precedent; no template renders that class, so the
  follow-up pass removed it from `nav.js` — see the last comment.) **Trade-off:** with JavaScript off, the
  phone shows the criteria open — today's density, the harmless direction — so
  the desktop never depends on script. A `toggle` listener remembers the user's
  own opening as `data-open-by-user` on the element, because a chip click
  settles the list *under* the disclosure and closing the chips the user just
  ticked under them would take their own control away; `data-filter-active`
  (rendered by the server while any quick filter is set) counts as the same
  intent, so a filtered phone page opens with the chips visible.
- **Divergences, and why they were chosen.** (1) The Design above hides
  `.quick-filter-label` (caption plus the 44px `type="search"` field) at phone
  width; the four-point mechanism keeps the criteria intact behind the
  disclosure instead, so the caption, the field, the three chips and the
  `noscript` button all still work when it is open, and the closed state
  reclaims the whole block. (2) Point 2's count half is **not** shipped: the
  quota now folds into the folder strip, but `.mail-count-row` still occupies
  its own band. It is rendered *inside* the htmx-swapped `#message-list`, so
  folding it into `.mail-toolbar` means either moving it out of the swap (it
  would go stale on every refinement unless an `hx-swap-oob` count update is
  added — a mechanism the repo does not have, and it would also move the count
  on the desktop, which must stay as it is) or hiding it on the phone
  (information loss). Neither was invented; the fold target was met without it:
  **200px**, and the count line keeps its place. (3) The rest of the Design was
  kept: the toolbar compresses to a control-height row on ladder rungs, the
  quota joins the strip, the count line and `.list-header` keep their spacing,
  and every row track, the pitch and the density blocks are untouched.
- **Red tests first** (all failed against the unedited sheet):
  `TestAppCSSPhoneCollapsesTheFilterCriteria`,
  `TestAppCSSPhoneFoldsTheQuotaIntoTheFolderStrip`,
  `TestAppCSSPhoneCompressesTheChrome`,
  `TestNavScriptClosesTheFilterDisclosureOnAPhone` (CSS/JS, in
  `mail_density_css_test.go`), and `TestMailHeaderFoldsTheQuickFilterBehindADisclosure`,
  `TestMailHeaderMarksTheFilterDisclosureWhileFiltering` (markup, in the new
  `mail_density_internal_test.go`, using `messageTestServer`/`handleMail` the way
  `messages_filter_internal_test.go` does).
  `TestAppCSSQuickFilterChipsScrollAtPhoneWidth`,
  `TestAppCSSAutoDensityDeclaresNothing` and
  `TestAppCSSDensityAdjustsOnlyThePitch` pass unchanged.
- **One pinned test co-edited:** `layout_grammar_css_test.go`'s `phoneControlRule`
  helper located the phone control-scale block by the first
  `min-height: var(--control-height-touch)` in the sheet. The title card and the
  disclosure summary now state that step too and come earlier, so the helper
  found the mail block and failed. It now finds the block by its own
  `.bulk-actions button` child, which only the scale query has; every assertion
  in `TestAppCSSControlsComeFromTheScale` is unchanged.
- **Measured (PIL background-differenced scanlines; 44px row pitch; full-page
  captures at 390 wide, so the 844 fold is arithmetic off the measured chrome):**

  | image | chrome above row 1 | rows fully inside 811px (844 − the pinned footer band) |
  | --- | --- | --- |
  | `/tmp/t04-before/mail-390x844-light.png` | **295px** (row-1 box top y295; sender ink 312–322) | 11 |
  | `/tmp/t04-after/mail-390x844-light.png` | **200px** (ink 217–227) | 13 (the 14th is clipped by the footer band; 14 fit the raw 844px fold) |
  | `/tmp/t04-before/mail-390x844-dark.png` | 295px | 11 |
  | `/tmp/t04-after/mail-390x844-dark.png` | 200px | 13 |

  Component bands on `mail-390x844-light.png`: title card 59→46, folder card
  69→42, mail-pane top 152→112. The v1.9 audit's 345px is not reproducible on
  this HEAD (tickets 01–03 already took 50px out); the 11 rows are, so the
  295 → 200 comparison is the honest one.
  **Desktop did not regress:** at 1440×900 the filter caption, field and three
  chips are on screen with no summary, and the ink profile above row 1 is
  byte-identical before and after — 178px in
  `/tmp/t04-before/mail-1440x900-light.png` and
  `/tmp/t04-after/mail-1440x900-light.png` (identical run lists in `-dark` too).
  **Open state** (no click harness exists in `tools/browser-smoke`, so it was
  not clicked): captured through a local passthrough proxy that rewrites `GET
  /mail` to `/mail?folder=INBOX&unread=1`, i.e. the server's `data-filter-active`
  path, in `/tmp/t04-open/mail-390x844-{light,dark}.png` — chrome 307px, the
  Unread chip checked, the field and Attachments chip reachable, and
  "50 messages · 50 matches" plus "Clear filter" shown. Opening the disclosure
  therefore costs the phone today's density, which is exactly the intended
  trade.
- **Gate (this order):** `go test -count=1 ./internal/server/` **exit 0**;
  `gofmt -l .` **exit 0** (no output), `CGO_ENABLED=0 go build ./...` **exit 0**,
  `go vet ./...` **exit 0**, `go test -count=1 ./...` **exit 0** — 30 packages ok,
  `tests/integration` included: the SMTP certificate is renewed, so
  `TestDevEnvironmentSMTP`, `TestSendRoundTrip` and
  `TestComposeSendCopiesToSentFolder` all pass and are no longer environmental.
  Corroboration: `sha256 Fingerprint=76:CC:45:C0:41:F8:0B:C1:DF:99:79:B4:A3:EB:4C:A2:F2:16:E2:FF:D1:3E:C1:BC:CE:CE:2A:0E:10:57:66:F9`,
  `notBefore=Nov 16 18:35:49 2026 GMT`, `notAfter=Feb 14 18:35:48 2027 GMT`.
  Immediately after the root suite: `scripts/seed-mail.sh test1` appended 50,
  and IMAP reports `MESSAGES 50`.
- **Still 4 `z-index` values**; no new token, no shadow, no transition; the
  capture log reports no horizontal overflow on any of the 8 images at 390, 820,
  1440 and 3072.
- **Not measured / not claimed:** the settle path (`htmx:after:settle`
  re-collapsing after a folder switch) and the user-open persistence are
  asserted only in `TestNavScriptClosesTheFilterDisclosureOnAPhone` (source
  shape) — no capture exercises a click, a folder switch or a refinement. The
  quota-*available* layout is unexercised because the reference server advertises
  no `QUOTA` ("Quota unavailable" is the only rendered path). The bulk-action
  bar is untouched and still not baselined.
- **Follow-up pass: the six review findings.** Two independent reviews requested
  changes (`.scratch/ui-audit/review-ticket-04-templates.md` — 1 P1 + 3 P2;
  `.scratch/ui-audit/review-ticket-04-css.md` — 1 P1 + a wording P2). Where each
  landed:
  1. **Rotation trap (P1, navigation).** `static/nav.js` had no `matchMedia`
     change listener, so a phone loaded in portrait had the disclosure
     script-closed and, rotated to landscape (past 768px), the summary is
     `display: none` — the whole quick-filter surface unreachable until a
     header-replacing swap or a reload. `adjust()` is now `shape()` and answers
     for both directions: below the breakpoint it collapses (unless
     `data-filter-active` or the user's own opening), above it it simply opens
     the block and drops `data-open-by-user` — above the breakpoint there is no
     summary to click, so opening cannot fight a user. Registered as
     `narrow.addEventListener("change", shape)` on the same
     `(max-width: 48rem)` query. Pinned by
     `TestNavScriptFollowsTheBreakpointWhenTheWindowChanges`, red first
     (`missing "addEventListener(\"change\""`, `missing "details.open = true"`).
  2. **`.quota-bar { width: 100% }` against the row layout (P1, CSS).** Ticket 04
     made `.folder-quota` a `flex: 0 0 auto` row segment, so the stack's
     percentage resolved against the very box the meter's width decides — a
     cyclic constraint. The stack keeps `width: 100%`; the phone query now
     states the row geometry instead: `.folder-quota .quota-bar { flex: 0 1
     auto; width: auto; min-width: 0 }` and `.folder-quota { max-width: 100% }`
     so the segment cannot outgrow the pane and the meter shrinks rather than
     pushing the strip. Pinned by `TestAppCSSPhoneSizesTheQuotaBarFromTheRow`,
     red first (`the 48rem query has no ".folder-quota .quota-bar" rule`). The
     reviewer's suggested `flex: 0 1 8rem` basis was not used: the phone query
     takes no new raw rem, and `width: auto` removes the cycle without one.
     **A quota-present render is NOT MEASURABLE here** — the reference server
     advertises no `QUOTA`, so the pane renders "Quota unavailable" and no
     `<progress>` element exists on any capture. No such screenshot is claimed;
     the geometry is pinned structurally instead.
  3. **`.search-filters` was dead code and a false precedent (P2).** Repo-wide,
     no template renders that class (a test bans it); it lived only in `nav.js`
     and in `TestMailHeaderDropsTheRetiredSearchForm`. Removed from the
     `querySelector` and from the `toggle` listener's `matches` list, and the
     file's header comment now names the quick filter alone. The search page's
     own disclosure is `.search-more` and `nav.js` does not manage it. Pinned by
     `TestNavScriptManagesOnlyTheQuickFilter`, red first. The precedent sentence
     in the Pass comment above (and this file's earlier claim) is corrected.
     `ticket-04-pass.md`, the previous pass's artifact, sits outside this pass's
     edit boundary and still cites the retired class.
  4. **Phone load shift recorded, not mitigated (P2).** `nav.js` is `<head>` +
     `defer`, so first paint shows the criteria open (307px chrome by the earlier
     pass's measurement) and the script then collapses it to 200px: **~107px of
     layout shift on every phone load**. The mechanism is the sheet's
     pre-existing load-time collapse, and the no-JS direction ("today's
     density, the harmless direction") is left as it is — inverting it would
     trade an honest shift for a phone that never gets the reclaimed fold.
  5. **Settle-hook strip re-centring (P2).** `scrollIntoView` no longer rides on
     every settle: the shape and the centring are separate, and the strip is
     re-centred only when `event.detail.newContent` actually contains
     `.folder-list` (the `ui.js:151` pattern) — i.e. on the folder switch that
     replaced it, not on a quick-filter refinement, which settles
     `#message-list` alone and must not snap a strip the user scrolled.
  6. **Comment/geometry wording (P2, CSS + template + test doc).** The `~105px`
     claim was stated as what the summary reclaims; nothing in the rules is
     105px. All three sites now state the measured delta instead: opening the
     disclosure costs ~107px (200px closed against 307px open at 390×844).
- **Rotation caveat.** The transition itself was **not exercised in a browser**:
  `tools/browser-smoke`'s shots sets the viewport per pass and cannot resize a
  live page, so no capture shows a rotate. It is verified structurally by the
  served-JS assertion above and by the rule that makes it necessary
  (`.list-filters > summary { display: none }` above the breakpoint). No
  browser rotation test is claimed.
- **Re-measured (PIL background-differenced scanlines, x 24–366, full-page
  captures, 44px pitch):**

  | image | measured |
  | --- | --- |
  | `/tmp/t04-fix3/mail-390x844-light.png` | chrome above row 1 **200px** (sender ink 216–229; bands: title card 9–52, folder strip 67–95, summary label 136–146, count line 177–190); **13 rows fully inside the 811px footer-bounded fold** (row 14 box top 772, bottom 816, clipped 5px); 14 fit the raw 844 fold |
  | `/tmp/t04-fix3/mail-390x844-dark.png` | identical bands, identical 200px and 13 rows |
  | `/tmp/t04-fix3/mail-820x1180-light.png` | above the 768px breakpoint: **summary hidden, caption + field + three chips visible with no click** |
  | `/tmp/t04-fix3/mail-1440x900-light.png` | caption, field and three chips visible, **no summary row, no click**; desktop unchanged |

  The 390 figures are unchanged from the pre-review pass (295 → 200 from the
  ticket, 200 after the review fixes), so the follow-up moved no density. The
  captures were made with `/tmp/shots-bin -base http://127.0.0.1:8082 -pages
  mail` against a binary built from the final tree (after the last `nav.js`
  edit) and served on **port 8082**: the
  process listening on :8080 embeds a stale asset set (its own 390 render still
  shows the pre-ticket 295px chrome), and :8080 was not touched. Capture log:
  `captured 8 images, 0 failed`, `no horizontal overflow` on all eight (390, 820,
  1440, 3072).
- **Gate (this order, after the fixes):** `go test -count=1 ./internal/server/`
  **exit 0**; `gofmt -l .` **exit 0** (no output), `CGO_ENABLED=0 go build ./...`
  **exit 0**, `go vet ./...` **exit 0**, `go test -count=1 ./...` **exit 0** — 30
  packages ok, `tests/integration` included, so `TestDevEnvironmentSMTP`,
  `TestSendRoundTrip` and `TestComposeSendCopiesToSentFolder` pass. Immediately
  after: `scripts/seed-mail.sh test1` appended 50, and IMAP reports
  `MESSAGES 50`.
- **One earlier red gate, honestly recorded:** the first `go test ./...` of this
  pass failed `TestFixtureCorpusSeedAndReset` ("INBOX has 1 messages after
  reset, want 0") because a stray `shots sent-view probe` copy — left in
  `test1`'s INBOX by an accidental full `shots` run against :8080 — survived the
  reset. That message was expunged and the whole gate re-run green in the order
  above.

### 2026-11-19 — close-out

- **Four artifacts, four verdicts.**
  [`../../ui-audit/review-ticket-04-templates.md`](../../ui-audit/review-ticket-04-templates.md)
  (Angle A — templates, `nav.js`, Go tests, accessibility): **CHANGES
  REQUESTED**, 1 P1 + 3 P2.
  [`../../ui-audit/review-ticket-04-css.md`](../../ui-audit/review-ticket-04-css.md)
  (Angle B — `static/app.css`): **CHANGES REQUESTED**, 1 P1 (plus a wording P2).
  [`../../ui-audit/ticket-04-followup.md`](../../ui-audit/ticket-04-followup.md)
  (the fix pass).
  [`../../ui-audit/review-ticket-04-followup.md`](../../ui-audit/review-ticket-04-followup.md)
  (closure check): **APPROVE** — all six findings CLOSED, no regressions, both
  honesty items recorded in the ticket itself.
- **The six fixes, and where each landed.**
  1. *Rotation trap (P1, Angle A)* — `static/nav.js`: `adjust()` became
     `shape()` and answers both directions, with
     `narrow.addEventListener("change", shape)` restoring the wide shape, so a
     portrait load rotated past the breakpoint no longer leaves the criteria
     script-closed with the summary `display: none`.
  2. *.quota-bar geometry (P1, Angle B)* — `static/app.css`: the phone query
     states `.folder-quota .quota-bar { flex: 0 1 auto; width: auto;
     min-width: 0 }` and `.folder-quota { max-width: 100% }`, removing the
     cyclic percentage instead of moving it.
  3. *Dead `.search-filters` (P2, Angle A)* — removed from `static/nav.js`'s
     query and its `toggle` listener's `matches` list, header comment narrowed
     to the quick filter alone, and the above Pass comment's precedent sentence
     corrected in place.
  4. *~107px phone load shift (P2, Angle A)* — recorded (307px open → 200px
     closed), not mitigated; the no-JS direction is left as the harmless one.
  5. *Settle-hook re-centring (P2, Angle A)* — `scrollIntoView` no longer rides
     on every settle: `centerSelectedFolder()` runs in `nav.js` only when
     `event.detail.newContent` actually replaced `#folder-list`.
  6. *`~105px` wording (P2)* — corrected to `~107px` at all three sites
     (`static/app.css`, `templates/partials/mail.html`, the
     `TestAppCSSPhoneCollapsesTheFilterCriteria` doc comment).
- **Measured outcome.** Chrome above row 1 **295px → 200px**; rows in the fold
  **~11 → 13 fully visible (the 14th clipped 5px by the pinned footer band from
  ticket 03)**, raw fold 14. Desktop at 1440×900 is unchanged (178px above row
  1 before and after, caption + field + three chips, no summary row).
  Re-measured after the fixes in `/tmp/t04-fix3/`, light and dark identical.
- **The parent's ruling on the row count**, recorded verbatim: "The acceptance
  asked for materially more than ~11 rows. 13 fully-visible rows (14th clipped
  by the sticky footer band from ticket 03) is accepted. The 5px clip is the
  pinned footer behaving as decided — tall content scrolls beneath it, and the
  full row is reachable at scroll end. Not a defect; not to be 'fixed' by
  shrinking chrome further." The acceptance text's "≥ 14 by the 44px pitch" is
  therefore read on the raw fold (14), with 13 reported as what the footer band
  leaves fully visible.
- **Two honesty items, carried here rather than only into an artifact.**
  1. *Browser rotation NOT exercised* — `tools/browser-smoke` sets the viewport
     per pass and cannot resize a live page, so the `change`-listener path is
     verified structurally (served-JS assertion plus the rule that makes it
     necessary). No browser rotation test is claimed.
  2. *Quota-present geometry NOT MEASURABLE* — the reference server advertises
     no `QUOTA`, so every capture renders "Quota unavailable" and no
     `<progress>` element exists on any image. The row geometry is pinned
     structurally by `TestAppCSSPhoneSizesTheQuotaBarFromTheRow`; no screenshot
     of a rendered quota is claimed.
- **Gate, and the fixture after it.** `go test -count=1 ./internal/server/`,
  `gofmt -l .` (no output), `CGO_ENABLED=0 go build ./...`, `go vet ./...` and
  `go test -count=1 ./...` all **exit 0** — 30 packages ok, `tests/integration`
  included, with the three SMTP-egress tests passing. Immediately after:
  `scripts/seed-mail.sh test1` appended 50, IMAP `STATUS INBOX` →
  `MESSAGES 50`.
- **Status → `resolved`.** Angles A and B both requested changes; the fix pass
  addressed every finding and the closure check approved. Checkpoint commit
  follows so ticket 05 starts from a clean diff boundary.
