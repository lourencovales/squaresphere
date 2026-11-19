All checks verified against the working-tree diff of `static/app.css` (confirmed via `watchdog_diff`, which matches the ticket-06 delta) plus templates and `assets_test.go` for cross-reference only.

## Review

**Artifact: `/home/claude/webmail/.scratch/ui-audit/review-ticket-06-css.md`**

# Ticket 06 review — Angle B: `static/app.css`

Diff basis: working tree vs `719c032` (ticket-06 delta to `static/app.css` only). Templates/tests read only to identify which element a rule serves.

## Verdict table

| # | Check | Result | Measured evidence |
|---|---|---|---|
| 1 | Token-role correctness (`:disabled` uses `--border`) | **PASS** (with note) | `app.css:2969-2976` — group uses `--text-muted`, `--border`, `cursor: not-allowed`; no `opacity`, no new token. `--border-control` exists: light `#7d8c7c`, dark `#859289` (`app.css:31,103`), measured at 3:1 vs `--surface` and `--bg` in `contrastPairs` (`assets_test.go:80-81`). Exemption is exactly one token: `decorativeTokens = {"--border": "decorative separator, never a control boundary"}` (`assets_test.go:47-49`). Using `--border` for a **disabled** edge is defensible: WCAG 1.4.11 exempts inactive components, the ink stays measured (`--text-muted` 4.5:1 on `--surface`), and the boundary is not an active one. No decorative token is used as an **active** control boundary anywhere in the diff. |
| 2 | `--border-control` vs `--accent` rest edge of `.btn-primary` | **PASS** (with caveat) | Light: `--accent #1177a6` vs `--border-control #7d8c7c` ≈ **1.40:1**. Dark: `--accent #7fbbb3` vs `--border-control #859289` ≈ **1.49:1**. Both below 3:1 against the fill, but the step is a strong hue shift (blue ↔ sage) at the button's perimeter, so the hover is *visible, not dead*, in both palettes. See Finding 3. |
| 3 | Anchors with no hover feedback | **FAIL** | Global `a:hover { text-decoration-thickness: 2px }` (`app.css:148-150`) is a no-op on every anchor with `text-decoration: none`. Covered by other rules: `.folder-link` (row group, `app.css:248`), `.message-link` (row hover), `a.btn-primary`/`a.btn-secondary`/`a.message-delete.btn-danger`/`a.message-reply.btn-primary` (class hover rules match anchors, `app.css:3210-3224`). **Not covered: `a.cell-date`** (partials/calendar.html:68, 124; `app.css:2384-2388`, `2591-2597`), **`a.message-reply-all`** and **`a.message-forward`** (partials/message.html:38-39; `app.css:1210-1223`) — 3 selectors / 4 template instances with no hover feedback. |
| 4 | `:disabled` grouping safe | **PASS** | Templates disable only `input[type=hidden]` (partials/calendar.html:101-106, invisible, no visual effect) and buttons (filters Activate/Delete, partials/filters.html:27,30). No disabled select/textarea exists. Cascade: `.btn-primary:disabled` etc. is (0,2,0) and beats `button:disabled` (0,1,1) and `.btn-primary` (0,1,0) — the class restatement (`app.css:3230-3236`) wins as claimed. `--text-muted` on disabled controls is explicitly acceptable: WCAG exempts disabled controls (1.4.3 inactive-component exception); stated here, not silently. |
| 5 | Indicator slot | **PASS** | `app.css:1394-1402`: `visibility: hidden` keeps the box laid out (no shift in either state); `min-height: var(--space-4)` (= 1rem, `app.css:77`) holds a text-less slot; `margin: 0` removes the paragraph's UA margins so the slot is one line. Selector matches htmx's actual behaviour: htmx adds `htmx-request` to the requesting element **and** to the element named by `hx-indicator`; both forms are present (`.htmx-request .htmx-indicator` for descendants, `.htmx-request.htmx-indicator` for the named element). Wiring confirmed: `hx-indicator="#message-list-loading"` (message-list.html:3) and the compose form's `#compose-uploading` (compose.html:68). Not a dead rule. |
| 6 | Row hover on `.message-row` | **PASS** | Hover fill `var(--surface-muted)` (`app.css:251-252`) does not remove the phone hairline: `.message-row + .message-row { border-top: 1px solid var(--border) }` (`app.css:2098-2100`) is a sibling border outside the hovered box. No zebra striping exists (no `nth-child` in the sheet). `.message-row.selected` (`app.css:827-829`, (0,2,0), declared later) paints over the hover as the comment claims. `.message-link` inherits the row's ink, so the fill does not fight it. |
| 7 | Invariants | **PASS** | `z-index` exactly four values: 2 (2595), 5 (2641), 10 (205), 100 (2773). `@media (max-width: 48rem)` — one family, 8 blocks, all at 48rem (1863, 1881, 2310, 2432, 2929, 3006, 3168, 3243); one separate `prefers-color-scheme` block (95). Zero occurrences of `box-shadow`, `transition`, `@keyframes`, `backdrop-filter`, `!important`; `filter:` gone from the sheet entirely (line 992 is prose in a comment about search filters). All changed declarations use tokens; `letter-spacing: 0.08em` exists only on pre-existing, untouched `.mode-badge` (2875). No new colour token, no new radius (`--radius: 6px`, 51). |
| 8 | Earlier tickets intact | **PASS** | `.panel` (222), `.field` (265), `--text-title` (92), `#main { flex: 1 0 auto; width: 100% }`, sticky `.app-footer` (2802-2812), ticket-04 disclosure rules (`.message-actions-more` 1263-1286, `::details-content` 2166-2173), ticket-05 row tracks/floors (687-702, 847-854) and `.message-row + .message-row` (2098), `display: contents` glyph wrapper (779). |
| 9 | Tidy-up | **PASS** | No orphaned selectors: removed classes (`.message-empty`, `.folder-empty`, `.search-empty`, `.contacts-empty`, `.calendar-empty`) have zero remaining CSS references; all empty-state markup now names `panel empty-state` (7 instances). No dead `filter:` remnant, no duplicate hover rule, one hover per selector. `.empty-state { padding: var(--space-3) }` mirrors `.panel` but is the intended inset for the bare-paragraph case — not drift. |

PASS 8 · FAIL 1

## Findings

1. **P1 — Two boxed reader-action anchors answer nothing on hover.** `a.message-reply-all` and `a.message-forward` (partials/message.html:38-39) wear the shared box (`app.css:1210-1223`, incl. `text-decoration: none` at 1222) but carry no `btn-` class, so neither `button:hover` (`3210`) nor `a:hover` (148, no-op under `text-decoration: none`) reaches them. They look like buttons and give no pointer response. Smallest fix: add `.message-reply-all:hover, .message-forward:hover { border-color: var(--accent) }` beside the shared hover group (their rest edge is `--border-control`, so an accent edge is a real step).
2. **P2 — `a.cell-date` has no hover feedback.** `app.css:2384-2388` and `2591-2597` set `text-decoration: none` on the "+" new-event link on every calendar cell (partials/calendar.html:68, 124); no `:hover` rule matches it and no parent cell has one. The pointer cursor is the only affordance. Smallest fix: a one-line hover (e.g. ink to `var(--text)` or an outline) on `.calendar-cell .cell-date:hover, .hourgrid-day .cell-date:hover`.
3. **P2 — Primary hover step is faint.** `--border-control` vs the accent fill is ≈1.40:1 light / 1.49:1 dark. The hue shift makes it perceptible (not the dead hover the exception replaces), but it is below the 3:1 that token's role demands for boundaries (that 3:1 is measured against `--surface`/`--bg`, not against the fill). Confirm in a browser-smoke pass; no CSS change required now.
4. **P2 (report-only, pre-existing)** — `.grid-event` (div, `tabindex="0"`, `cursor: grab`; `app.css:2610-2632`) has no hover rule while its list sibling `.calendar-event` does; the shared hover group names `.calendar-event`, not `.grid-event`. Not an anchor and untouched by this diff, so not caused by it.

## Verdict

**CHANGES REQUESTED** — the P1 hover gap on the Reply-all/Forward anchors must be closed (a two-selector rule); everything else is approved as implemented.

---

**Summary (for the parent):**

- **Verdict: CHANGES REQUESTED** — 8 PASS / 1 FAIL / 0 NOT VERIFIED.
- `--border-control` exists and is measured (3:1 vs `--surface`/`--bg`, both palettes): light `#7d8c7c`, dark `#859289`. vs `.btn-primary`'s `--accent` fill: light `#1177a6` ≈ **1.40:1**, dark `#7fbbb3` ≈ **1.49:1** — a faint but hue-distinct, visible step in both palettes.
- **3 anchor selectors / 4 instances still have no hover feedback:** `a.cell-date` (×2), `a.message-reply-all`, `a.message-forward` — `text-decoration: none` makes the global `a:hover` a no-op and no other rule reaches them. Reply (`.btn-primary`) and Delete (`.btn-danger`) anchors do get class hover.
- Indicator selector **does match htmx's class placement**: both `.htmx-request .htmx-indicator` and `.htmx-request.htmx-indicator` are present, and htmx puts `htmx-request` on the `hx-indicator`-named element (`#message-list-loading`) as well as the requester.
- Top three findings: (P1) Reply-all/Forward boxed anchors give no pointer response; (P2) `.cell-date` "+" links give no response; (P2) primary hover edge is a ~1.4–1.5:1 step, verify visually.
- Disabled `--border` edge judged defensible (WCAG exempts inactive controls; ink stays measured); class-level `:disabled` restatement beats the element group as claimed ((0,2,0) > (0,1,1)).
- Artifact: `/home/claude/webmail/.scratch/ui-audit/review-ticket-06-css.md`