# Ticket 06 — follow-up worker pass (closing both reviews)

Both reviews failed the same check: the new global anchor hover
(`a:hover { text-decoration-thickness: 2px }`, `static/app.css`) is a no-op on
every anchor that sets `text-decoration: none`. Fixed on all four selector
families, pinned so it cannot silently die again, and the primary's hover token
re-measured against the accent fill.

## Findings, and where each landed

| # | Finding (source) | Landed |
| --- | --- | --- |
| 1 | **P1** `a.message-reply-all` / `a.message-forward` wear the shared box (`.message-reply, …, border: 1px solid var(--border-control)`, `text-decoration: none`) but carry no `btn-` class, so no hover reached them | `static/app.css`: both selectors **added to the boxed group itself** — `button:hover, .btn-secondary:hover, .btn-danger:hover, .message-reply-all:hover, .message-forward:hover { border-color: var(--accent) }`. Same declaration, one idiom, no per-surface rule |
| 2 | **P2** `.calendar-cell .cell-date` (month-grid "+" create link), `.hourgrid-day .cell-date` (hour-grid "+"), `.grid-event .title` (event-edit link) — all `text-decoration: none`, no hover | `static/app.css`: one rule, three selectors, `outline: 2px solid var(--accent); outline-offset: -2px` |
| 3 | **P2** primary hover step is faint (`--border-control` ≈1.40:1 / 1.49:1 against the accent fill) | `static/app.css`: `.btn-primary:hover { border-color: var(--bg) }` — **4.35:1 light, 6.70:1 dark**; comment rewritten with the measurements |
| 4 | **P2** `.grid-event` (div, `tabindex="0"`, `cursor: grab`) has no hover while `.calendar-event` does — pre-existing | **Not fixed.** Recorded in `## Comments` as a backlog line for a future calendar-interaction ticket |

Template markup needed no change: the classes were already on the right elements.

### The chosen calendar step: an outline

`outline: 2px solid var(--accent); outline-offset: -2px` — one declaration, one
property family, no `filter`, no `box-shadow`, no `transition`, no new token.

- **Ink to `var(--text)` refused:** `.grid-event .title` is `color: inherit` and
  already resolves to `--text`, so the step would be a no-op there; and
  `--accent` → `--text` measures only **1.12:1 light / 1.29:1 dark**.
- **A border refused:** it enters the box model of a table cell and of an
  absolutely positioned 0.75rem link — the cells would resize on hover.
- **Inset (`-2px`) rather than outset:** it matches the sheet's existing
  `.calendar-cell.today` ring, and `.grid-event` has `overflow: hidden`, which
  would clip an outset ring.
- The step is the ring's **presence**, so it does not rest on hue.

## Contrast ratios computed (token values, both palettes)

Every candidate against `.btn-primary`'s `--accent` fill. Formula: WCAG relative
luminance, `(Lhi + 0.05) / (Llo + 0.05)`.

| token | light value | vs `#1177a6` | dark value | vs `#7fbbb3` |
| --- | --- | --- | --- | --- |
| `--border-control` (previous choice) | `#7d8c7c` | **1.40:1** | `#859289` | **1.49:1** |
| `--text` | `#5c6a72` | **1.12:1** | `#d3c6aa` | **1.29:1** |
| `--bg` (**chosen**) | `#f4f0d9` | **4.35:1** | `#232a2e` | **6.70:1** |
| `--border` (refused — documented decorative) | `#e0dcc7` | 3.62:1 | `#475258` | 3.69:1 |
| `--surface` (refused — it is the panel the control sits on) | `#fdf6e3` | 4.62:1 | `#2d353b` | 5.74:1 |
| `--text-muted` (context) | `#5f6e5f` | 1.09:1 | `#9da9a0` | 1.12:1 |
| `--danger` (context) | `#d22e33` | 1.01:1 | `#f48a8c` | 1.09:1 |
| `--focus` (context) | `#c07800` | 1.41:1 | `#dbbc7f` | 1.19:1 |

**Chosen: `--bg`, and why.** It is the only token among the three the brief named
that clears the 3:1 a boundary step needs, in **both** palettes (4.35 / 6.70).
`--text` is *fainter* than what it replaces. `--border` and `--surface` were
refused on role, not on ratio: `--border` is the documented decorative separator
(the one contrast-table exemption), and `--surface` is the panel the control sits
on, which makes the rim vanish against the page it lives on.

### The colour-blind limitation: closed, with one honest caveat

≥3:1 **was** reachable from the existing palette, so the hover no longer depends
on hue discrimination — it is a luminance step of 4.35:1 light / 6.70:1 dark.
Caveat recorded rather than hidden: `--bg` against the surface behind the control
is **1.06:1 light / 1.17:1 dark**, so the rim reads against the **fill** (a pale
ring on the accent block), not against the container; the control's boundary
against the container is still carried by the accent fill itself
(`--accent` on `--surface` = 4.62:1 light, 5.74:1 dark). No token was invented —
a new one would need a pair in `TestAppCSSTokenContrast`, which is out of scope.

## Red probes

Tests were written first and run against the unmodified sheet — both failed:

```
--- FAIL: TestAppCSSHoverIsTwoIdioms
    app.css has no "button:hover,\n.btn-secondary:hover,\n.btn-danger:hover,\n.message-reply-all:hover,\n.message-forward:hover" rule
--- FAIL: TestAppCSSHoverReachesTheUnderlineLessAnchors
    app.css has no ".calendar-cell .cell-date:hover,\n.hourgrid-day .cell-date:hover,\n.grid-event .title:hover" rule
```

Then each pin was re-probed individually on the green sheet by reverting only its
own change, one at a time, restoring between runs:

1. drop the two reader actions from the boxed group → `TestAppCSSHoverIsTwoIdioms`
   fails on the group lookup.
2. delete the calendar hover rule → `TestAppCSSHoverReachesTheUnderlineLessAnchors`
   fails on its lookup.
3. put `.btn-primary:hover` back to `--border-control` → `the primary's hover is a
   no-op against its own accent edge`.

`TestAppCSSHoverReachesTheUnderlineLessAnchors` additionally asserts that all three
calendar rest rules still say `text-decoration: none`, so it cannot go stale in the
other direction.

## Co-edit sites and retired class strings

- Five class-string assertions still name `class="panel empty-state"`
  (`search_internal_test.go` ×3, `messages_internal_test.go` ×2); the sixth site is
  the prose one, `messages_filter_internal_test.go:165` ("the empty-folder notice").
- Eight templates render `class="panel empty-state"`.
- Grep over `static/app.css`, `templates/` and `internal/server/`: the retired names
  (`search-empty`, `message-empty`, `folder-empty`, `contacts-empty`,
  `calendar-empty`) appear in exactly one place — the deliberate absence list at
  `state_css_test.go:30`. No rule, template or test still uses them.

## Gate (order as instructed)

| # | command | exit |
| --- | --- | --- |
| 1 | `go test -count=1 ./internal/server/` | **0** |
| 2 | `gofmt -l .` | **0** (no files) |
| 3 | `CGO_ENABLED=0 go build ./...` | **0** |
| 4 | `go vet ./...` | **0** |
| 5 | `go test -count=1 ./...` (incl. `tests/integration`) | **0** — 30 packages ok, 0 FAIL |

Immediately after: `scripts/seed-mail.sh test1` → "appended 50 fixture messages";
IMAP `SELECT INBOX` (readonly, implicit TLS 993) → **MESSAGES 50**.

## NOT MEASURED

Hover is **structural only**. The capture harness sends no pointer events, so not
one of these rules was seen painted: not the Reply all / Forward edge step, not the
calendar ring, not the primary's `--bg` rim. Each hover claim is a rule-presence
assertion plus a computed contrast ratio. No hovered-state screenshot exists and
none was produced.
