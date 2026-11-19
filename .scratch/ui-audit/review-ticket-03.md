## Review artifact — `review-ticket-03.md`

```markdown
# Review: ticket 03 (pinned footer) — v1.10

Scope honoured: `static/app.css` (body / #main / .app-footer and their interactions),
`templates/base.html`, `internal/server/assets_test.go`; targeted reference reads of
`bulk_css_test.go:141`, `login_css_test.go:85-108`, `layout_grammar_css_test.go:51-63`,
`.scratch/webmail-v1.10/issues/03-pinned-footer.md`, `.scratch/ui-audit/ticket-03-pass.md`.
Diff verified as the uncommitted working-tree delta vs `34547e8` (base.html: no change;
only `static/app.css` +17/−3 and `internal/server/assets_test.go` +41/−7 — matches the
ticket's own file list).

## Verdict table

| Check | Result | One line |
|---|---|---|
| 1. Sticky clearance (suspected P1) | PASS — risk NOT real | No clearance rule exists and none is needed: sticky `bottom: 0` on the last in-flow element rests at its natural position at full scroll, so the final ~77px of content is reachable at scroll end; the overlap is transient mid-scroll only (app.css:2660-2663; no `overflow` scroll container exists on any page — verified by grep). |
| 2. `min-height: 100vh` on mobile (suspected P1) | PASS — fine as shipped, P2 follow-up | Sticky keeps the band on the visible bottom regardless of body height, so the large-viewport mismatch cannot strand the footer; acceptance names `100vh`; `100dvh` is a one-line follow-up gated on 04 (app.css:131; ticket `## Residual risks`). |
| 3. Test rename | PASS | Dropped bans are exactly `position:` and `\n  bottom:` — both superseded by the required `position: sticky` + `bottom: 0`; kept: `z-index`, `box-shadow`, `inset:`, `\n  top:` bans, the five token assertions (`border-top`, `background: var(--bg)`, `color: var(--text-muted)`, `font-size: 0.8rem`, `env(safe-area-inset-bottom)`), and the `.connectivity` `margin: 0` check (assets_test.go:929-957). No assertion disappeared; the new name describes what it now checks. |
| 4. z-index stayed 4 | PASS | Exactly four: `.skip-link:focus` 10, `.hourgrid-day .cell-date` 2, `.grid-event.dragging` 5, `.offline-banner` 100 (app.css:185, 2448, 2494, 2631); `body` and `#main` declare none; `TestAppCSSDocumentsStackingOrder` (login_css_test.go:85-108) enforces exactly 4 and is untouched. |
| 5. Pinned shell grammar survived | PASS | `#main` keeps `max-width: var(--shell-measure)` + `margin-inline: auto` (app.css:158-162); `.app-footer` and `.offline-banner` carry no `max-width`; `TestAppCSSShellIsCappedAndCentred` (layout_grammar_css_test.go:51-63) remains satisfiable — but see Finding 1 on cross-size semantics. |
| 6. No new banned property | PASS | Diff adds only `display`, `flex-direction`, `min-height: 100vh`, `flex: 1 0 auto`, `position: sticky`, `bottom: 0` — no `box-shadow`/`transition`/`@keyframes`/`backdrop-filter`/`!important`/hand-set `letter-spacing`; no raw rem/px where a token exists (100vh is a viewport unit; 0 is a zero). |
| 7. Interactions with existing rules | PASS | `.mail-body` grid is #main's child, not affected by #main becoming a flex item (only the body↔#main edge changed); calendar hourgrid rules untouched; `.mode-bar`'s negative margins (`margin: -0.4rem -1rem 0.4rem`, app.css:2698) are against `.app-footer`'s own padding, which the diff does not touch. |
| 8. Phone behaviour | PASS | Mode bar hidden below 48rem (app.css:2791-2794); footer on phone is the 1px rule + "Online" strip only; the pin-applies-at-390 decision is stated explicitly in the ticket (`## Comments`), and the existing `body:has(.bulk-actions:not([hidden])) .app-footer` reserve (app.css:1970-1972, pinned by bulk_css_test.go:141) keeps the footer clear of the fixed bulk bar. Ticket 04 owns the 390 fold re-measure. |
| 9. Rendered tall-page sticky behaviour | NOT VERIFIED | No shell in this VM; the ticket itself records it as unobservable in full-page captures and defers it to 04's re-measure. Nothing in the CSS contradicts the claim (opaque `background: var(--bg)` band, in-flow sticky). |

## Findings

P1s: **none.** Both suspected P1s were investigated and are not real (verdict table rows 1–2).

- **P2 — #main stops being fill-capped: `body { display: flex }` changes #main's cross-size resolution.**
  Location: `static/app.css:158-162` (`flex: 1 0 auto` added; `margin-inline: auto` retained).
  Evidence: in a column flex container the cross axis is horizontal; a flex item whose two
  cross-axis margins are `auto` absorbs the free space into those margins, and per CSS Flexbox
  (§9.2 step 4 / §8.3) `align-items: stretch` then does **not** apply. #main's width therefore
  changes from the block behaviour (fill available, clamped by `max-width: 84rem`) to
  fit-content (clamped by `max-width: 84rem`). The centring is preserved (auto margins still
  centre), and no currently traced page visibly changes — every narrow-content page is
  self-centring (`.login` 26rem card, `.page`/`.search-page`/`#main > .calendar` capped columns
  with `margin-inline: auto`; `.mail-body`/`.search-page`'s `1fr` track is intrinsically wide) —
  but the shell-measure contract ("content grows to --shell-measure") is no longer guaranteed,
  and any future direct, non-self-centring child of #main that is narrower than 84rem
  (e.g. a swapped-in fragment) would narrow the shell silently. Smallest fix: add
  `width: 100%` to `#main` (definite cross size, capped by max-width, centred by the auto
  margins — restores block-equivalent geometry) and one token assertion to
  `TestAppCSSShellFillsTheViewportAboveTheFooter`. Can land in 04's lane with its browser
  measure; does not block 03.
- **P2 — `100vh` vs `100dvh` follow-up (suspected P1 #2, judged acceptable).** Location:
  `static/app.css:131`. Not a defect as shipped: the acceptance names `100vh`, the implementer
  recorded it as a residual risk, and `position: sticky; bottom: 0` pins the band to the
  visible bottom regardless of the body's height, so nothing is stranded; the residual effect
  on a collapsing-chrome phone is a small scrollable slack on short pages. Fix when 04
  measures a real device: add `min-height: 100dvh` after the `100vh` declaration (same rule,
  fallback intact).
- **Note (accepted, no action) — mid-scroll overlap.** The sticky band overlaps the last
  ~77px of content only while scrolling; at scroll end the footer sits at its natural flow
  position and the content above it is fully visible, so no clearance reserve is required.
  This is the correct contrast with `bulk_css_test.go:141`: that precedent reserves height
  because the phone bulk bar is `fixed` and *permanently* occludes; sticky does not.

## Verdict

**APPROVED.** Both suspected P1s are disproven with mechanism-level evidence; the rename
supersedes only the bans the ticket itself supersedes; the stacking count (4), the shell
grammar, the token discipline and the phone composition all hold. Ticket 03 **may be set
to `resolved`**, with the two P2s above recorded for 04's lane (the `width: 100%` guard is
best landed alongside 04's real-browser re-measure, which can confirm the traced pages).
```

---

Verdict: APPROVED — ticket 03 may be set to `resolved`.
Suspected P1 #1 (sticky clearance): NOT real — no clearance rule exists, and none is needed: `position: sticky; bottom: 0` on the last in-flow element rests at its natural position at full scroll, so the final ~77px of content is reachable at scroll end; the overlap is transient mid-scroll only (the accepted decision's "scrolling normally beneath it"). The `bulk_css_test.go:141` precedent covers a *fixed* bar that permanently occludes; sticky does not.
100vh: fine as shipped (acceptance names 100vh; sticky keeps the band at the visible bottom regardless of body height) — P2 follow-up: add `min-height: 100dvh` after the `100vh` declaration when ticket 04 measures a real device.
Rename: no unrelated ban dropped — only `position:` and `\n  bottom:` were removed, both superseded by the required sticky+bottom:0; the `z-index`/`box-shadow`/`inset:`/`top:` bans, the five token assertions and `.connectivity` `margin: 0` all survive.
z-index: exactly 4 (10 / 100 / 2 / 5); `body` and `#main` declare none.
Three most serious findings: (1) P2 — body:flex disables cross-axis stretch for #main (auto `margin-inline` beats stretch), so #main's width becomes fit-content instead of fill-capped; one-line guard `width: 100%` on #main + a test token; no visible change traced on current pages (all narrow content is self-centring). (2) P2 — the 100dvh follow-up above. (3) P2 — tall-page pinned behaviour remains unobservable in the current captures and is deferred to 04's re-measure, exactly as the ticket records.
Artifact: `/home/claude/webmail/.scratch/ui-audit/review-ticket-03.md`.