# Ticket 11 — documentation, blueprint and CI bookkeeping

Pass run against the ticket-10 checkpoint (`8b1bea3` + the uncommitted audit artefacts
already in the tree). Tree left uncommitted, nothing staged, no commit, push, tag or
stash; `:8080` untouched. `**Status:**` left `open` for the reviewer.

Files changed by this pass: `DESIGN.md`, `docs/blueprint.json`, `docs/BLUEPRINT.md`
(regenerated), `.gitea/workflows/ci.yaml`, `docs/dev-environment.md`, `docs/frontend.md`,
`.pi/skills/design/baseline-ui/SKILL.md`, `.scratch/webmail-v1.10/issues/10-positive-structural-gate.md`
(one date, one line) and this ticket's `## Comments`.
`static/app.css`, templates, handlers, `scripts/**`, `go.mod`/`go.sum` and
`tools/browser-smoke/**` were not edited.

---

## A. DESIGN.md — the drift, verified against `static/app.css`, not against the list

Every row was checked by reading the rule in the sheet. One row (12) was **not** on the
task's list and was in scope; one item on the list (`minmax(0, 4.5rem)`) turned out to be
the search-results lane and the *v1.9* value, not the current phone lane — recorded
correctly instead.

| # | Claim before | Truth in the sheet | Fix |
| --- | --- | --- | --- |
| 1 | sender lane "shed to `minmax(5rem, 8rem)` below `48rem`" | `.message-row` → `minmax(0, 5.5rem)` (`app.css:2178`); `[data-bulk]` → `minmax(0, 5.5rem)` (`:2184`); `.search-results` → `minmax(0, 4.5rem)` (`:2192`) | Message-row tracks rewritten with the arithmetic and the reason |
| 2 | "two `1.25rem` glyph slots" at every width | one `auto` `.message-glyphs` cell below 48rem; `display: contents` above it so the desktop slots survive (`:801`, `:2177`, `:2200`) | Message row |
| 3 | "There are no row separators" | `.message-row + .message-row { border-top: 1px solid var(--border) }` inside the 48rem query (`:2212`) | Message row, qualified by width |
| 4 | snippet column undocumented | `.message-row .message-snippet` — `color: var(--text-muted)`, `margin-left: var(--space-3)` (`:823`) | Message row |
| 5 | mode bar undocumented | `.mode-bar`, `.mode-group`, `.mode-badge`, `.mode-hint`, `.mode-hint-key/label`, `.mode-commands` (`:3034`–`:3140`) | new Mode bar bullet |
| 6 | Focus ring: "No component overrides it" | `.grid-event:focus-visible` accent ring 1px (`:2817`); the calendar hover group `.calendar-cell .cell-date:hover`, `.hourgrid-day .cell-date:hover`, `.grid-event .title:hover`, `.grid-event:hover` (`:2833`); plus `#main:focus` (`:168`) and `.confirm-delete h2:focus` (`:1511`) suppressions | Focus ring bullet names all three kinds |
| 7 | "a single corner radius, the only radius in the system" | `var(--radius)` ×28, `999px` ×4, `50%` ×2, `0` ×3, and `kbd { border-radius: 4px }` (`:1482`) | Shapes rewritten |
| 8 | "spacing between letters is never adjusted by hand" | `.mode-badge { letter-spacing: 0.08em }` (`:3078`) | Typography |
| 9 | one body scale plus "one step larger" | nine steps declared: `0.7`, `0.75`, `0.8`, `0.85`, `0.9`, `1`, `1.1` (`--text-title`, `:92`), `1.15` rem, and `kbd`'s `0.85em` | Typography enumerates them with roles |
| 10 | "Every token is declared in both palettes" | colour tokens yes; `--glyph-slot`, `--radius`, `--text-title` and the whole layout grammar are declared once, in the light `:root` (`:26`–`:93`) | Themes: colour-token claim, geometry stated once |
| 11 | "compose uses a `7rem` label column" | `.compose { max-width: var(--measure-form) }`, `.compose-grid { display: grid }`, every row `.field`/`.field--wide` (`:3223`–`:3273`) | Layout → Measures |
| 12 | footer "the last in-flow element"; shell described as a growing `#main` | `body { display:flex; flex-direction:column; min-height:100vh/100dvh }` (`:125`), `#main { flex: 1 0 auto }` (`:183`), `.app-footer { position: sticky; bottom: 0 }` (`:3005`) | Layout → shell; Status footer |

The Colours block is untouched: `git diff DESIGN.md` hunks begin at line 109, and
`## Colors` is line 48 while `## Themes` is line 82. `TestDesignMDMatchesAppCSS` passes.

### What the phase added, now documented

`--text-title` and the title step (Toolbar bullet; the account-page column bullet);
`.panel` (one rule, middle-rung padding, no layer, login the recorded exception);
`.field` and `.field--wide` (label above control, `--space-1`/`--space-3`, `--measure-form`);
`.empty-state` (panel box plus inset, `margin: 0`); the `.page` column
(`calc(var(--measure-form) * 2 + var(--pane-gap))`, centred); the pinned footer; the two
pointer idioms plus the calendar's inset ring and the single `:disabled` rule; the global
`a[aria-current="page"]` rule; the month-cell cap with `.cell-more`'s `+N more` anchor; and
the filters state machine (one branch keyed on `Loaded`, retry as a real anchor, a write
re-rendering through the same view).

### Grep evidence — every class/value DESIGN.md names exists in the served sheet

| Selector | Occurrences in `static/app.css` |
| --- | --- |
| `.panel` | 1 |
| `.field--wide` | 1 |
| `.field label` | 1 |
| `.empty-state` | 1 |
| `.page {` | 6 |
| `.app-footer` | 2 |
| `a[aria-current="page"]` | 1 |
| `a:hover` | 2 |
| `.mode-bar` | 4 |
| `.mode-badge` | 1 |
| `.message-snippet` | 1 |
| `.message-row + .message-row` | 1 |
| `button:disabled` | 1 |
| `.cell-more` | 3 |
| `kbd {` | 1 |
| `var(--text-title)` | 8 |

---

## B. Blueprint: backfill `v1.9-1`, add `v1.10-1`, regenerate

`docs/blueprint.json` 35 → 37 phases.

- `v1.9-1` "Port parcel's UI lessons to webmail", `status: shipped`, seven tasks
  `v1.9-1.1`…`.7` whose ids, titles, `dependencies` and `file_targets` come from
  `.scratch/webmail-v1.9/issues/01`–`07`. `.1`/`04`/`05` depend on nothing but `.1`;
  `.2`→`.1`, `.3`→`.2`, `.4`→`.1`, `.5`→`.1`, `.6`→`.2, .3`, `.7`→`.5`, mirroring the
  issues' `**Blocked by:**` lines.
- `v1.10-1` "Page-shell grammar and the field primitive", `status: in-progress`, twelve
  tasks `v1.10-1.1`…`.12`; ids `v1.10-1.N` (not zero-padded, matching `v1.7-1.2`),
  `dependencies` mirroring each issue's `**Blocked by:**` (checked mechanically against
  all twelve issue files), `file_targets` mirroring `## Files likely touched`.
- Task keys `id`, `title`, `status`, `description`, `acceptance_criteria`, `file_targets`,
  `dependencies`; phase keys `id`, `title`, `status`, `description`, `tasks`,
  `verification_gates` — the same shape and key order as `v1.8-1`. No key outside that
  set was added.
- The append preserved the file's own (mixed) indentation instead of re-serialising it:
  `git diff` is **+478 lines, 0 rewrites**. A JSON round-trip would have rewritten 1,722
  lines and buried the change.
- **Status vocabulary.** The file has no `open`; the phase and task `.11` are marked
  `in-progress` because this ticket is the one still open, and should flip to `shipped`
  when the reviewer resolves it. Everything else in `v1.10-1` is `shipped`.
- `python3 scripts/render-blueprint.py` → exit 0, `wrote docs/BLUEPRINT.md`;
  md5 `0300bf3e8002f928b4e2a2d050391073` on both of two consecutive runs (byte-identical).
  `## Phase v1.9-1` renders at line 2664, `## Phase v1.10-1` at 2784. `BLUEPRINT.md` was
  not edited by hand.

---

## C. CI: a `DESIGN.md`-only commit now runs the job

Exactly one line changed in `.gitea/workflows/ci.yaml`:

```diff
     paths-ignore: &noncode
-      - '**.md'
       - '.scratch/**'
       - 'docs/**'
```

plus the header comment, which now states the reason.

**Why the new set is safe.** `.scratch/**` and `docs/**` stay ignored because no Go test
reads either directory — `grep -rn '"docs"\|BLUEPRINT' --include=*.go .` (excluding the
nested module) returns nothing, and `internal/server/assets_test.go` reads `DESIGN.md`
only, from the repository root. Root-level markdown is now a CI trigger: `README.md`,
`GLOSSARY.md`, `CHANGELOG.md` and `DESIGN.md`. That is the cost the ticket budgets (a
cache-warm test run) and the point of the change — before it, editing `DESIGN.md` alone
skipped `TestDesignMDMatchesAppCSS`, the only test that would catch the file drifting from
the dark `:root` block. Nothing else was narrowed: no job, step, `branches` filter,
`needs`/`if` expression, permission or `release.yaml` (which deliberately has no path
filter) was touched, and both the `push` and the `pull_request` trigger still share the
same `&noncode`/`*noncode` anchor.

**Not satisfied here:** the acceptance asks for the run link pasted in `## Comments`. This
VM has no Gitea runner and the boundary forbids a commit or push, so the change is verified
by the filter semantics and the grep above, not by an observed run. That is flagged in the
ticket rather than claimed.

---

## D. The two operational traps, recorded where an agent looks

`docs/dev-environment.md` → `### Gotchas for the next agent` (the section that already held
the warm-cache gotcha), two new entries:

1. **The root suite expunges `test1`'s INBOX.** `go test ./...` runs `tests/integration`,
   whose fixture teardown deletes every message in `test1`'s INBOX. Any capture, probe or
   measurement taken after a full run sees an empty mailbox and reports a fake defect.
   Re-seed (`scripts/seed-mail.sh test1`) and verify over IMAP (implicit-TLS `SELECT INBOX`
   → `MESSAGES = 50`). `curl /mail` is **not** a valid check: the row list is served from
   the envelope cache, which reconciles on the page's first `/mail/updates` long poll, so
   curl reports zero rows against a healthy mailbox.
2. **Ad-hoc `chromedp` probes hang the launching shell.** Two v1.10 runs deadlocked for
   over four minutes because the probe printed an error and left stdout open, and `timeout`
   kills the wrapper, not the child (nor its `chrome-headless-shell` children). Use
   `tools/browser-smoke/cmd/{smoke,shots,diag}`; if a probe is unavoidable, redirect output
   to a file, close stdin, and kill anything past ~3 minutes.

`docs/frontend.md` → `### How the rendered result is checked` gained a two-rule paragraph
("use the harness, not a hand-written probe"; "re-seed before you capture") linking to that
section, so a frontend reader meets the same traps instead of only a dev-env reader.

---

## E. Small corrections

- `.scratch/webmail-v1.10/issues/10-positive-structural-gate.md`: the close-out comment read
  `(2026-10-06)`; corrected to `(2026-11-19)` (host clock `Thu Nov 19 18:09 CET 2026`). One
  line; the rest of ticket 10's record is untouched.
- `.pi/skills/design/baseline-ui/SKILL.md` (~line 110): the type-size list read
  `0.75rem / 0.8rem / 0.85rem / 1rem / 1.1rem` and omitted `0.9rem`, the field-label step
  (`app.css:276`, `:1690`, `:1732`, `:1804`, `:1898` — five rules now, four before this
  phase). The list now reads `0.7 / 0.75 / 0.8 / 0.85 / 0.9 / 1 / 1.1`, with `kbd`'s
  relative `0.85em` and the message subject's `1.15rem` named separately. **Caveat for the
  reviewer:** `.pi/` is in `.gitignore:30`, so this correction lives in the working tree only
  — `git status` and `git diff` cannot show it, and a commit of this ticket will not carry it.

---

## Drift recorded, not fixed

- `CHANGELOG.md` tops out at `## [v1.7.1] - 2026-11-04`. No `v1.8`, `v1.9` or `v1.10`
  section exists, though all three are implemented. Tags stop at `v1.7` — `v1.8`, `v1.9`
  and even `v1.7.1` are untagged (`git tag --sort=v:refname | tail`).
- **No CHANGELOG entry was added**, deliberately. A `## [vX.Y.Z]` heading is a release
  claim: the tag-only workflow extracts it as the release body. This phase is untagged and
  its last two tickets are open, and an entry written now would have to precede any `v1.8`
  or `v1.9` entry — that records the release sequence wrongly, which is worse than
  recording it late. The phase's content lives in `docs/blueprint.json` in the meantime.
- `.scratch/webmail-v1.9/issues/07-smoke-fixes.md` still says `**Status:** open` while its
  own `## Resolution` block says "Ticket resolved" and the v1.9 spec's phase outcome counts
  all seven resolved — hence `v1.9-1.7` is `shipped` in the blueprint. Not edited: another
  version's issue file is outside this ticket's boundary.

## Backlog this phase deliberately leaves open

- **The always-present selection column.** `ViewList.Bulk` is always true, so every rendered
  phone row is the `[data-bulk]` row and pays 28px + a 4px gap for a checkbox most sessions
  never use (ticket 05's threshold re-derivation). Hiding it at phone width is a product
  decision, not a fix.
- **The subject-origin drift that follows.** With the glyph cell `auto`, a list mixing bare,
  flag-only and both-glyph rows starts its subject at **0 / 16 / 36px**. Pinned
  (`TestAppCSSPhoneRowGivesTheSubjectTheWidestLane`, both-glyph floor 88px), not fixed: a
  `min-width` cap would re-spend the width ticket 05 won.
- **The ticket-10 gate's limits.** It reads structure, not pixels or computed styles: no
  rendered assertion, no hover/focus state (the v1.10 baseline contained none), and its
  route table plus both allowlists are hand-maintained — a new route or literal is a test
  edit caught by review, not by the compiler.
- **`.grid-event`'s hover was closed in ticket 09**, not re-opened here: `.grid-event`,
  `.grid-event .title`, the per-day create links and the hour grid's event block answer the
  pointer with the inset accent ring (`TestAppCSSCalendarGridEventAnswersThePointer`).

---

## Gate (run after every edit above, in this order)

| Command | Result |
| --- | --- |
| `gofmt -l .` | no output, exit 0 |
| `CGO_ENABLED=0 go build ./...` | exit 0 |
| `go vet ./...` | exit 0 |
| `go test -count=1 ./internal/server/` | `ok … 4.763s`, exit 0 |
| `go test ./internal/server -run TestDesignMDMatchesAppCSS` | `ok … 0.010s` |
| `go test -count=1 ./...` | exit 0; 30 `ok` lines, `tests/integration ok 48.138s` |
| `python3 scripts/render-blueprint.py` ×2 | exit 0 both; `BLUEPRINT.md` md5 unchanged |
| `scripts/seed-mail.sh test1` | "test1: appended 50 fixture messages" |
| IMAP `SELECT INBOX` on `mail.assilvestrar.club:993` | `OK MESSAGES = 50` |
| Colours section (DESIGN.md lines 48–82) | md5 `acd58b66e15d760e0d149f66fc707a7f`, identical to `HEAD` |

`/mail` was not curled (see D.1: it is not a valid check). No source file outside the
ticket's boundary was edited; `git status` shows the intended files plus the pre-existing
untracked audit artefacts (`phase0-shots/`, `ticket-0*-shots/`, `shots/`,
`tools/browser-smoke/shots`); nothing is staged.
