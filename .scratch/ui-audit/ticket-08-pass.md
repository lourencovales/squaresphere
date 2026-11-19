# Ticket 08 — filters coherence: what was actually wrong

Pass run against the ticket-07 checkpoint (tree left uncommitted; nothing staged,
no commit). Evidence images in `ticket-08-shots/`.

## 1. The state policy chosen, and the condition it keys on

The page renders **one** of three states, keyed on a new `filtersPage.Loaded`
field — *did the store return this page's script list, extensions and selected
script?* (`internal/server/filters.go`, set only by `reloadFilters`).

| Branch | Renders | Condition |
| --- | --- | --- |
| `filters-unavailable` | one quiet notice | `!Available` — no `FilterStore` wired |
| `filters-error` + **Retry** | one error paragraph (`role="alert"`) and one boxed Retry link | store wired, `!Loaded` — `Load` failed |
| editor | picker, `Script name`, textarea, `Server SIEVE:`, builder, actions | `Loaded` |

Why `Loaded` and not `Error`: a failed **save** (Sieve compile failure) also sets
`Error`, but the store answered — the list is known and the submitted text is
still fixable. Keying on `Error` would throw the user's script away. So the
branch is "is there a list to show", and the error notice still renders inside
the editor for a write failure. The picker's `(no scripts yet)` option, the
`placeholder="vacation"` name field and the `Server SIEVE:` cap therefore cannot
appear beside a load failure: with no list there is no editor at all.

Second, smaller policy: **a write's re-render carries the list too.**
`beginFilterWrite` now builds its page through `filtersView`, so a rejected
save/check/activate/delete lands in an editor whose picker shows the real
scripts instead of an empty `(no scripts yet)` — and if that reload also fails,
the page collapses to the error state rather than showing half a page. Cost: one
extra `Load` per write (the production `PoolFilterStore` reuses the cached
ManageSieve connection, so it is two round trips, not a dial).

## 2. Each defect, where it landed

| # | Defect | Where it landed |
| --- | --- | --- |
| 1 | Four contradictory states at once | `templates/partials/filters.html` `{{if not .Available}} … {{else if not .Loaded}} … {{else}}`; `filters.go` `Loaded` + `reloadFilters` + `beginFilterWrite`; pinned by `TestFiltersRendersOneState` (three subtests). |
| 2 | 475px name input over a 1152px textarea | `static/app.css` `.filters-editor .field { max-width: none }` — the 02 primitive's `--measure-form` cap is released inside the editor, so the name row and the textarea below it share both ink edges. Pinned by `TestAppCSSFiltersFieldsFillTheirPanels`. |
| 3 | ~200px of content in a ~950px-empty Scripts panel | `app.css` `.filters-scripts-row { display: flex; gap: var(--space-2) }`, `.filters-picker { flex: 1 1 auto; min-width: 0 }`, `.filters-picker select { flex: 1; min-width: 0 }`; the picker, Activate and Delete are one row in the partial. |
| 4 | `Revert` a bare link among boxed controls | partial: `class="btn-secondary"` on the anchor; `app.css` `.filters a.btn-secondary` gives the anchor the button's box from the same tokens (the shared control rule matches elements, not classes), plus the phone step in the 48rem query. Same rule boxes the new **Retry**. |
| 5 | 47px `Then`-select offset at 390px (ticket 02's hand-off) | `app.css`: `.filters-row { display: grid; grid-template-columns: auto minmax(0, 1fr) }`, controls wrapped in `.filters-row-controls` (flex, wraps, `min-width: 0`), and `.filters-when/.filters-then` given **one stated width** (`var(--control-height)`) — see the note below. Pinned by `TestAppCSSFiltersRowsShareOneControlColumn` + the template count test. |
| 6 | Placeholder clipped mid-phrase at 390px | partial: `placeholder="folder or address"`; `app.css` `.filters-row-controls > input { flex: 1 1 8rem; min-width: 0 }` and, at 48rem, `flex: 1 1 100%` so each text control takes its own line on a phone. |

**The one deviation, and why.** The ticket prescribes
`grid-template-columns: auto minmax(0, 1fr)` per row *and* "every control on
every row starts at the same x". Those two contradict each other: each row is its
own grid, so `auto` measures `If` and `Then` separately and puts the two rows'
control columns **25.5px apart** — measured in the fixture (If row 55.2, Then row
80.7) before I added the width. Rather than drop the prescribed grid, the caption
takes one control's width (`width: var(--control-height)`), which both rows share,
so the `auto` track resolves to the same 36px in both. Measured after: both rows'
control columns at the same x (see §3). No new token, no literal.

## 3. Measured numbers

Instruments: (a) `/tmp/shots-bin` for the served pages on **:8082** built from
this tree; (b) PIL border-colour scans (`--border-control` `#7d8c7c`) on those
PNGs; (c) for the **usable branch**, which this host cannot serve (ManageSieve
`:4190` is closed), a static fixture — the handler's usable-branch render (real
markup, real `app.css`, app scripts stripped) served from a local static server
and captured with `chrome-headless-shell`, measuring both by an injected
`getBoundingClientRect` dump and by the same PIL scan. Images:
`filters-usable-fixture-*.png`. This is a fixture of the real render, **not** a
served page — stated as such.

| Measure | Before | After | Image |
| --- | --- | --- | --- |
| 1440, panel controls: Script name input / textarea ink width | 467px / 909px on the phase-0 capture (the audit recorded **475 / 1152**) | **921 / 921**, both x 259→1180 | `filters-usable-fixture-1440x2200.png` |
| 390, same pair | 163 / 335 on the phase-0 capture | **347 / 347**, both x 21→368 | `filters-usable-fixture-390x3400.png` |
| 1440, Scripts row span inside a 948px panel | picker+buttons ≈200px, isolated at the left | picker 259→1029, Activate 1037→1127, Delete 1135→1181 = **922 of 948** | same |
| 390, `Then` select x vs the target input it pairs with | 81 vs 34 = **47px** (ticket-02 pass; same defect class on the phase-0 scan: 61/87 vs 40) | **82 vs 82 = 0px** | `filters-usable-fixture-390x3400.png` |
| 390, If-row control column x vs Then-row control column x | — | **82 vs 82 = 0px** | same |
| 390, placeholders drawn | `folder / address /` clipped mid-phrase | `folder or address`, `vacation message` both whole (each input on its own line) | same |
| 1440, action row heights | `Revert` a bare 22.5px text link | Check & save / Check / Revert all **36px**, x 246/376/450 | same |
| 1440 / 390, Retry control | did not exist | **62×36** at x 246→308 / **62×44** at x 8→70 — the same box as the buttons beside it | `filters-1440x900-light.png`, `filters-390x844-light.png` |
| 390, Scripts row on a phone | — | picker+Activate on line 1, Delete wraps to line 2 (left edge); nothing clipped | `filters-usable-fixture-390x3400.png` |

**What the page shows now**, served from this tree on :8082 (ManageSieve
`:4190` closed, so `Load` fails): `filters-1440x900-light.png` /
`-dark.png` and `filters-390x844-light.png` / `-dark.png` show the back link,
the `Filters` title, the hint, the red *"The filter server could not be reached.
Please try again."* and one boxed **Retry** — and nothing else. A PIL ink-band
scan finds exactly those bands (1440: y 17–29 back link, 52–65 title, 90–125
hint, 146–160 error, 176–211 Retry, 823–887 mode bar/footer): no picker, no
`Script name` field, no `Server SIEVE:` line, no builder. The served page is the
**error** branch; `filters-unavailable` (no store wired) is only reachable in
tests. `filters-820x1180-*` and `filters-3072x1728-*` were captured too and show
the same single state with no horizontal overflow.

## 4. Red probes (what was red before the change)

1. `TestFiltersRendersOneState` — green-then-red evidence: before the handler
   change the `unreachable` subtest reported all six contradictions at once
   (`filters-picker`, `filters-editor`, `filters-builder`, `(no scripts yet)`,
   `placeholder="vacation"`, `Server SIEVE:`) plus a missing `Retry` — i.e. the
   audit's defect 1 reproduced exactly.
2. `TestFiltersActionsAndRowsShareOneControlColumn` — failed on the missing
   `btn-secondary` class, on `rows=2 columns=0`, and on
   `placeholder="folder or address"`.
3. `TestAppCSSFiltersFieldsFillTheirPanels` — `app.css has no ".filters-editor
   .field" rule`, no `.filters-scripts-row`, no `.filters-picker select`.
4. `TestAppCSSFiltersRowsShareOneControlColumn` — `.filters-row` missing
   `display: grid` and `grid-template-columns: auto minmax(0, 1fr)`, no
   `.filters-row-controls`.
5. The 390 offset: pinned as a rule assertion (one shared control column) plus
   the fixture measurement above, which reads 0px.

## NOT MEASURED

- **The usable branch on a real server.** ManageSieve `:4190` is closed on this
  host, so no served capture can show the editor; §3's usable-branch numbers come
  from the static fixture of the handler's render.
- **The `filters-unavailable` branch in a browser.** It needs a build with no
  filter store; only the render test covers it.
- **A forced save/compile error, and hover/focus.** The fixture has no server and
  no synthetic input.
- **The dark usable branch.** The fixture was captured in the light scheme only;
  the served dark captures are the error branch.
- **The `/filters/script` htmx swaps** (Retry, picker, Revert) — structural only;
  the fixture has no htmx.

## Gate (in the required order)

| Step | Exit |
| --- | --- |
| `go test -count=1 ./internal/server/` | **0** |
| `gofmt -l .` (no output) | **0** |
| `CGO_ENABLED=0 go build ./...` | **0** |
| `go vet ./...` | **0** |
| `go test -count=1 ./...` (30 packages, incl. `tests/integration`) | **0** |

First run of the full suite exited **1** on
`tests/integration/TestFixtureCorpusSeedAndReset` (`INBOX has 1 messages after
reset, want 0`). Cause was not this change: `test1`'s INBOX held a stray
`Subject: shots sent-view probe 144516` left behind at 14:45 by another lane's
`shots` run (that tool appends a probe message; this one was not expunged). UID
36569 `\Deleted` + `EXPUNGE` removed that probe message; the suite then exited 0
and every step above is from the clean run.

Immediately after: `scripts/seed-mail.sh test1` → "appended 50 fixture messages";
IMAP `SELECT INBOX` → **50 EXISTS (MESSAGES 50)**.

## Residual notes for the reviewer

- `.filters-scripts-row`'s phone layout puts `Delete` on a second line at 390
  (picker select keeps its content width). Not clipped, not overlapping; the
  Activate/Delete pair itself is untouched as the ticket requires.
- `Delete` is still a bare anchor (`class="filters-delete"` has no rule) — out of
  scope here; the ticket says the pair is not changed.
- The builder's `Add rule`/`Generate Sieve` clicks now perform one `Load`; on an
  unreachable store they render the error state instead of echoing the form,
  because there is no editor to echo into.
