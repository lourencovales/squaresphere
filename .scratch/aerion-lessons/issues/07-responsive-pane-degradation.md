# 07: Responsive pane degradation (research → likely task)

**Status:** resolved
**Type:** research
**Blocked by:** (none)

Aerion's three panes degrade into one pane with **overlays, a click-scrim and a back
affordance**: `getLayoutMode()` (`narrow ≤767` / `medium ≤1024` / `wide`) and
`getResponsiveView()` (`sidebar` / `viewer`) in `lib/stores/layout.svelte.ts`, with the
sidebar and detail pane sliding as `translateX` overlays
(`kit/PaneLayout.svelte:1-45`, `kit/DetailPane.svelte:13,51,58-61`). The verification
pass called this the biggest transferable idea in the repository, precisely because it is
CSS-only and survives htmx (`../../aerion-ui-verification.md`, "Missed UI/UX findings"
1; `../../aerion-ui-verification.md` §E1–E5 context).

Ours appears to do something different and simpler: below `48rem` the panes **stack**.
`static/app.css:637-645` declares the two-column mail grid
(`minmax(var(--pane-sidebar-min), …) minmax(var(--pane-list-min), 1fr)`) and the comment
at `:633-634` says "Narrow screens stack the panes (see the 48rem query)"; the query at
`:1998-2012` sets `grid-template-columns: minmax(0, 1fr)`. There are nine
`@media (max-width: 48rem)` blocks and exactly one `position: fixed` in the sheet
(`:2313`), and the sheet's only scrim discussion (`:1450`) belongs to a dialog.

Stacking is not necessarily wrong — for a web client with a full-page navigation per
message it may be the honest answer — but nobody has stated which it is, and there is no
back affordance question answered: with the panes stacked, does opening a message push
the list below the fold, and how does the user get back without browser Back?

**This ticket is investigation first.** It produces a written finding and, only if the
finding says so, a spec for the CSS-only degradation as a follow-up task.

## Acceptance

- A written finding in this ticket's `## Comments` (or a linked
  `.scratch/aerion-lessons/responsive-panes-finding.md`) covering, at 1280 / 1024 / 820 /
  390 px and at 200 % zoom:
  1. what actually happens today when a message is opened from the list on a narrow
     viewport — measured from rendered pages (`tools/browser-smoke`, `cmd/shots`), not
     from reading CSS;
  2. whether the list, the message and the sidebar are simultaneously reachable and how
     far the user must scroll;
  3. whether browser Back is a working "return to the list" affordance today (our URL
     history is per-message — `internal/server/history_urls_internal_test.go` — so this
     may already be answered);
  4. whether any surface already uses an overlay + scrim + back pattern to copy from
     (`app.css:1450` and `:2313` are the two candidates).
- A verdict: **either** "stacking is correct for this app; no change" with the reasoning
  recorded, **or** a spec — CSS-only, no JS routing — for narrow-viewport degradation:
  which pane becomes the overlay, the scrim token, the back affordance and its focus
  behaviour, and which existing tests pin the current stacked behaviour and must be
  co-edited. If it is a spec, it names the follow-up task ticket.
- Any motion the spec proposes is checked against `DESIGN.md:315-318` (no `transition`,
  no `@keyframes`): a slide-in overlay needs an ADR, a show/hide overlay does not. Say
  which one the spec requires.
- No production file changes are required by this ticket beyond the finding document; if
  a one-line CSS fix is obvious it may land, with a test.
- `go build ./... && go vet ./... && go test ./...` pass (they must, even for a
  documentation-only change — this is the gate that proves nothing else moved).

## Files likely touched

`static/app.css` (read; edited only if the finding lands a fix),
`templates/partials/mail.html`, `internal/server/*_css_test.go` (read), `tools/browser-smoke`
(run), plus this ticket's `## Comments` or a linked finding file.

## Answer

**Line-number caveat:** every number below is as of commit `5618480`. A concurrent lane is
editing `static/keyboard.js` and `internal/server`, and `static/app.css` (118 416 B) grew 42
lines between two reads inside this pass, so it is a moving target. Selectors, test names and
code excerpts are the stable handle; read the numbers as approximate. Two figures in this
ticket's own body are stale and are corrected here: the sheet has **eight** `@media (max-width:
48rem)` blocks (plus one `prefers-color-scheme: dark`), not nine, and the sheet's only scrim
comment is now `app.css:1460` (`dialog.keyboard-help-dialog::backdrop`), not `:1450`.

**Verdict: stacking is correct for this app, and the aerion overlay + scrim degradation is not
applicable.** We never have three panes to collapse: `.mail-body` holds **two** regions —
`aside.folder-pane` and `section.mail-pane#mail-pane` — and the list and the opened message are
two states of the *same* pane, never simultaneous (`templates/partials/mail.html:42-63`; the
comment at `static/app.css:629-634`: "An opened message takes that column in place of the list
rather than claiming a track of its own"). Below the one breakpoint the sidebar is already
degraded to a one-row chip strip, so it costs ~44px of height instead of a whole column — an
overlay would *hide* navigation that is currently cheaper than hidden, and would need a fifth
layering level that a test forbids. One real gap does survive the verdict: the return
affordance (`Back to list`) sits at the **foot** of the message. That is a markup question, not
an overlay one, and it is the follow-up ticket at the end of this file.

### 1. What the shell actually does at each width

| viewport | layout | evidence |
| --- | --- | --- |
| 1280 | two tracks: sidebar `minmax(12rem, 16rem)`, list column `minmax(24rem, 1fr)`, `--pane-gap` = `--space-3` (12px), `.mail` inset `--space-3` | `app.css:82-85` (tokens), `:383-385`, `:635-642` |
| 1024 | identical two-track layout — **no medium tier exists**, this is the same code path as 1280 | same rules; one width query only |
| 820 | identical; the flexible column measures ≈ 820 − 24 (inset) − 192 (sidebar min) − 12 (gap) = **592px**, still above the 384px floor | arithmetic over the same rules |
| 769 | identical — the two-column grid only ever runs above 768px, so the mode change happens where the column has slack, not in a squeeze band | `max-width: 48rem` is inclusive |
| 768 | one column: `.mail-body { grid-template-columns: 1fr }`; folder pane becomes a horizontally scrolling chip strip with the quota folded in as a trailing segment | `app.css:2124-2127` (grid), `:2136-2200` (strip) |
| 390 | same one column + strip. **Measured** (committed baseline): 223.6px of chrome above the first row, row pitch 44px, subject lane 156px, `overflow.horizontal = 0` | `tools/browser-smoke/geometry-baseline.json`, viewport `390x844`, page `/mail` |
| 200 % zoom on 1440 | same as 390 — 1440 CSS px becomes 720 CSS px, below the 768px boundary | the same rule |

The two-column mode's width floor is 24 + 192 + 12 + 384 = 612px, so above 768px it always runs
with ≥156px of slack: there is no intermediate width where the grid overflows or the list clips.
The committed `overflow.horizontal` metric is 0 at every measured viewport (1440×900, 768×900,
390×844) for `/mail`, `/calendar`, `/compose`, `/contacts` and `/settings`.

**What opening a message does at a narrow width.** The row link swaps `#mail-pane`'s innerHTML
with the message fragment and asks htmx to bring the swap target to the top of the viewport:
`hx-target="#mail-pane" hx-swap="innerHTML show:top"` (`templates/partials/message-list.html:44`).
So the toolbar and chip strip scroll away and the message takes the viewport — the same
"one pane" outcome aerion's responsive mode produces, reached by a server swap instead of a
`translateX`. Nothing is *pushed* below the fold: the list is replaced, not displaced. The
scroll length is the message's own, because an HTML body renders in a sandboxed `<iframe>`
auto-fitted to its content (`templates/partials/message-body.html`, `static/message-frame.js`).

### 2. Why the aerion mechanism does not transfer

Six independent reasons, five of them test-guarded:

1. **Nothing to overlay.** Inserting a scrimmed overlay would have to invent a third state the
   server already renders as a swap; there is no list visible behind the message to scrim.
2. **The sidebar is degraded more cheaply already.** A `position: fixed` overlay replaces a
   one-row chip strip (`app.css:2136-2200`) that keeps every folder reachable in 44px of height
   and is pinned by `TestAppCSSPhoneFoldsTheQuotaIntoTheFolderStrip`
   (`internal/server/mail_density_css_test.go:93-125`).
3. **A layer would fail a guard.** `DESIGN.md:278-283` — "Layering is a short, closed stack of
   exactly four `z-index` values … Nothing else takes a layer, and
   `TestAppCSSDocumentsStackingOrder` fails on a fifth"; the test counts `z-index:` occurrences
   against its map (`internal/server/login_css_test.go:85-107`). The sheet's one
   `position: fixed` is the bulk action bar (`app.css:2313`), and it deliberately declares no
   layer — the existing precedent is "fixed here does not join the stack".
4. **The only scrim is the browser's.** `dialog.keyboard-help-dialog::backdrop`
   (`app.css:1460`, mixed from `--text` at 45%) is free because the browser paints it and owns
   the focus trap, `Esc` and focus return. A hand-rolled scrim would have to re-earn all four,
   and the app already has a dialog-primitive ticket (06) arguing the same point.
5. **Breakpoint doctrine.** `DESIGN.md:266-271`: "The one width query is `max-width: 48rem`; no
   other breakpoint exists. Below it the shell **narrows rather than restacking**". An aerion
   medium tier (≤1024) is a second query *and* a restack — a DESIGN.md + ADR decision, not a
   stylesheet patch.
6. **Motion.** `grep -n "transition:\|@keyframes" static/app.css` returns nothing, and
   `DESIGN.md:315-321` bans both. A slide-in needs an ADR; a show/hide overlay would not — but
   1-3 disqualify the overlay regardless, so the ADR question never arises.

### 3. The half of the question that is real: the return affordance

- **It exists and it is well built.** `templates/partials/message.html:80` —
  `<a class="message-back" href="{{.BackURL}}" hx-get="{{.BackGetURL}}" hx-target="#mail-pane"
  hx-swap="innerHTML" hx-push-url="{{.BackURL}}">{{.BackLabel}}</a>`. The origin travels in the
  URL (`back=…`, `internal/server/message.go:193-205`), is validated same-origin before render
  (`:236-258`), and returns the filtered list or the search results with every criterion intact;
  the pushed history entry is the mail page, not the fragment route.
- **But it is at the foot of the message.** It is the last child of `.message-nav`
  (`message.html:78-81`, `app.css:1362-1379`, pinned by
  `TestAppCSSMessageContentHoldsTheProseMeasure`, `internal/server/mail_layout_css_test.go:225-263`).
  On a phone the distance to it *is* the message length, and the body is an auto-height iframe:
  for a newsletter that is many screens.
- **Browser Back is a working return path**, so nobody is stranded: the row link pushes
  `/mail/message?…` as a real history entry, traversal restores it through an htmx history fetch,
  and the message route renders the **full shell** for a non-htmx request precisely so a restore
  lands on a page rather than a bare article (`mail.html:45-48`;
  `TestMessageViewCarriesTheShellOnHistoryRestore` vs its fragment counterpart in
  `internal/server/message_internal_test.go:870-918`). That contract is the subject of
  `internal/server/history_urls_internal_test.go`.
- **Two unverified suspicions** about the return trip (see §5): the Back link's swap states no
  `show:` while the open link states `show:top`, so the window keeps its offset and the document
  then shrinks under it — the reader plausibly lands at the foot of the returned list instead of
  at the row they opened; and `static/ui.js`'s `focusMarked` calls `target.focus()` with no
  `preventScroll`, which may partially mask exactly that.

### 4. What a follow-up would touch, if one is pursued

- `templates/partials/message.html` — the only way to put a return affordance at the top:
  `.message-header`/`.message-actions` are siblings of the body and nav, so no CSS order change
  can move the existing link (the article is not a flex or grid container).
- `static/app.css` — one rule under the existing 48rem query (`:2035-2391` is the mail block):
  hide the extra link above the breakpoint, show it below. No new breakpoint, no new token, no
  `z-index`, no `position: fixed`. A plain in-flow row, so `position: fixed` count stays 1 and
  `z-index` stays 4.
- htmx: nothing new. The extra link reuses `BackURL`/`BackGetURL` verbatim — same fragment
  target, same `focus=list` marker, same push-url. If the scroll suspicion is confirmed, the fix
  is one attribute (`show:top` on the back swap, or `data-focus-target` on the opened row), not
  script.
- `DESIGN.md:266-273` — the sentence enumerating what happens below 48rem already lists the
  message view's folded actions; this adds one clause.
- Tests that pin the current shape and must be co-edited or kept green:
  `internal/server/message_internal_test.go:697-716` (`TestMessageViewBackReturnsToTheOriginatingList`),
  `internal/server/mail_layout_css_test.go:225-263` (`.message-nav`, `.message-back`),
  `internal/server/page_shell_css_test.go:126` (the mail partial's class inventory),
  `internal/server/layout_grammar_css_test.go:67-92` (pane grid + phone one column),
  `internal/server/mail_density_css_test.go:93-125` (phone strip).

### 5. What I did not measure (explicit unknowns)

- **No live render in this pass.** Nothing was listening on `:8080` (`ss -ltn`), and this is a
  read-only lane, so writing the one instrument that could answer "how far is the Back link on a
  real message at 390px" (a probe under `tools/browser-smoke/`) was out of scope. §1 is CSS +
  the committed geometry baseline + pinned tests, not a fresh render.
- **1024, 820 and 200 % zoom have no measurement anywhere in the repo.** `cmd/shots` captures
  390×844 only; `cmd/geometry`'s viewports are 1440×900, 768×900 and 390×844. The claim that 1024
  and 820 are the pristine two-column path is arithmetic over the rules, i.e. inference.
- Whether the back swap lands the reader at the foot of the returned list (item in §3).
- **The gate was not run.** The tree is dirty from a concurrent lane (`static/keyboard.js`,
  `internal/server`, `templates/base.html`, two untracked `.js` files), so `go build/vet/test`
  would report their work-in-progress rather than this document. No tracked file was changed by
  this ticket except this one.

### 6. Verdict against this ticket's acceptance list

| acceptance bullet | answer |
| --- | --- |
| 1. what happens when a message is opened at narrow width | the fragment replaces `#mail-pane` and is scrolled to the viewport top (`show:top`); measured only at 390/768 via the committed baseline — 1024/820/200 % are inference (§5) |
| 2. are list, message and sidebar simultaneously reachable, and how far to scroll | list and message are **alternates**, never both; the folder strip stays one row above the pane and is always reachable; the return link is at the foot of the message, i.e. the scroll distance is the message length |
| 3. is browser Back a working return affordance | **yes** — per-message history entries plus a full-shell history-restore render (`message_internal_test.go:870-918`, `history_urls_internal_test.go`); a second in-page affordance exists at the foot of the message |
| 4. is there an overlay + scrim pattern to copy | no, and none is wanted: the single scrim is a native `dialog::backdrop` (`app.css:1460`); the single `position: fixed` is the layer-less bulk bar (`app.css:2313`) |
| verdict | **stacking is correct; no overlay degradation.** One narrow follow-up is proposed for the *position* of the return affordance |
| motion check | no motion is proposed, so `DESIGN.md:315-321` is not engaged and no ADR is required |
| production changes | none; documentation only |

## Proposed follow-up ticket

Number it in sequence when it is created (the next free number in this directory); the parent
decides whether it is worth opening at all.

```markdown
# NN: A return affordance at the top of a message on a narrow viewport

**Status:** open
**Type:** task
**Blocked by:** 07 (finding above)

Below `48rem` the message view's only way back is the last row of the page. `.message-back`
is the final child of `.message-nav` (`templates/partials/message.html:78-81`,
`static/app.css:1362-1379`), and an HTML body renders in an auto-height `<iframe>`
(`static/message-body.html`), so the link sits at the end of however long the message is.
07 established that the layout is right — list and message are one pane's two states, so no
overlay or scrim is warranted — and that browser Back works. What is missing is a return the
reader can see without scrolling; on a phone that is a real cost, and it is the one piece of
aerion's "back affordance" that does transfer.

**Measure before building.** Run the browser-smoke harness against a seeded `test1`
(`docs/dev-environment.md` "Run") and record, at 390×844, 768×900, 820 and 1024: the document
offset of `.message-back` for a long fixture message, whether `Add to contacts`/the action row
is reachable without scrolling, and where the viewport sits after the Back swap (the swap states
no `show:` while the row link states `show:top`, and `static/ui.js`'s `focusMarked` calls
`focus()` with no `preventScroll`, so the returned list may land the reader at its foot). If the
offsets show the link is already within one thumb-reach, close this ticket as not worth the
markup.

## Acceptance

- A second return affordance renders as the first control of the message view, before the
  headers, on the same `BackURL`/`BackGetURL` pair and the same label as the existing link — no
  new URL, no new handler, no new field on `MessageView`.
- It is visible only below `48rem`: above the breakpoint it is `display: none`, so exactly one
  "Back to list"/"Back to results" link is exposed at any width and the desktop DOM keeps its
  current order. CSS only — no new breakpoint, no token, no `z-index`, no `position: fixed`, no
  `transition`/`@keyframes` (`DESIGN.md:266-271`, `:278-283`, `:315-321`).
- Above `48rem` nothing changes: `TestAppCSSMessageContentHoldsTheProseMeasure` still passes and
  the message view's action row is byte-identical for a wide render.
- The link is a real link first: with JavaScript off it navigates to the mail page; with htmx it
  swaps the list fragment into `#mail-pane` and pushes the page entry, exactly as the foot link
  does today.
- Focus after the swap lands in the list once, not twice (the `focus=list` marker is already
  honoured; verify the second link does not shift the browser's scroll on activation).
- If the measurement shows the post-swap viewport at the foot of the list, the same ticket fixes
  it with one attribute on the back swap — not with script — and pins the behaviour in
  `history_urls_internal_test.go`.
- New/updated tests: a render test in `internal/server/message_internal_test.go` beside
  `TestMessageViewBackReturnsToTheOriginatingList` (`:697-716`) proving both links exist with the
  same href/hx-get and that the top one precedes the headers; a CSS test beside
  `TestAppCSSMessageContentHoldsTheProseMeasure` (`internal/server/mail_layout_css_test.go:225-263`)
  proving the top link is hidden outside the 48rem query and shown inside it.
- `DESIGN.md`'s below-48rem sentence (`:266-273`) gains the clause for it, and
  `docs/agents/` needs nothing.
- `go build ./... && go vet ./... && go test ./...` pass.

## Files likely touched

`templates/partials/message.html`, `static/app.css` (the existing 48rem mail block,
`:2035-2391`), `internal/server/message_internal_test.go`, `internal/server/mail_layout_css_test.go`,
`DESIGN.md`, plus a `tools/browser-smoke/cmd/shots` or `smoke` pass for the measurement.
```
