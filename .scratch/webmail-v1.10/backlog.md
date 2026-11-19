# v1.10 backlog — recorded, not solved

Phase `webmail-v1.10` (UI composition), commit range `50f6856..1e5ca91`, thirteen commits,
twelve tickets resolved. Every item below is a debt the phase found and deliberately did
**not** pay; none of these was fixed in the phase, except item 2, resolved by a pass after
it. Levers are named, decisions are not taken. The lessons behind them are in
[`docs/agents/engineering-lessons.md`](../../docs/agents/engineering-lessons.md).

## 1. The capture fixture dies to the repo's own test suite

**What.** `go test ./...` runs `tests/integration`, which expunges `test1`'s INBOX from an
in-body reset (`runFixtureScript(t, root, "reset-mail.sh", account)` at
`tests/integration/fixtures_test.go:83,118`, inside `TestFixtureCorpusSeedAndReset`), so any
capture taken after a full run sees an empty mailbox and reports a fake defect.

**Evidence.** Three fixture restorations this phase, each after a full suite run. Documented
in [`docs/dev-environment.md`](../../docs/dev-environment.md) ("The root suite empties
`test1`'s INBOX…") and cross-linked from `docs/frontend.md`. The standing protocol there:
`internal/server` first, then the full suite, then immediately `scripts/seed-mail.sh test1`,
then verify over IMAP that `MESSAGES` is non-zero. `curl /mail` is **not** valid — the row
list is served from the envelope cache, which reconciles on the page's first
`/mail/updates` long poll, so it can report zero rows against a healthy mailbox.

**Why it matters.** `AGENTS.md` mandates the full suite before a ticket is done. A protocol
that requires re-seeding *after* the mandated gate is one forgotten step away from a
screenshot of an empty mailbox presented as a UI defect.

**Lever.** Isolate the integration suite's mailbox — a separate test user — so the capture
fixture cannot be destroyed by running the gate `AGENTS.md` mandates. The protocol stays as
the interim workaround.

**Done looks like.** `scripts/seed-mail.sh test1` remains valid after `go test -count=1 ./...`
(the fixture messages are still in `test1`'s INBOX, verified over IMAP), and the doc's
re-seed protocol can be deleted rather than obeyed.

## 2. The design rules live in a gitignored directory — **resolved**

**What.** `.gitignore:30` ignores `.pi/`, so `.pi/skills/design/baseline-ui/SKILL.md` — which
prescribes the empty-state classes, the type scale, and the hover and disabled rules — is not
version-controlled. Ticket 11 corrected it **on this machine only**.

**Evidence.** The skill still is (in any other checkout) a copy that names `.message-empty`,
`.search-empty` and `.folder-empty`, all deleted by ticket 06 in favour of one `.empty-state`
(`.scratch/webmail-v1.10/issues/06-state-primitive.md`, `static/app.css`), and whose type list
— duplicated from `DESIGN.md` — omitted `0.9rem`, then `0.875rem`
(`.scratch/webmail-v1.10/issues/11-docs-blueprint-ci.md`).

**Why it matters.** Two copies of one fact, and the copy nobody tests rots
(lesson 10). Every other agent on another machine reads the stale one.

**Options.** (a) Move the prescriptive content into `DESIGN.md` — versioned, and its
`colors:` block is already machine-checked by `TestDesignMDMatchesAppCSS`
(`internal/server/assets_test.go:144`) — and reduce the skill to a pointer. (b) Track the
skills directory so the rules are reviewable in a diff. (c) Leave it local and accept
per-machine drift.

**Done looks like.** (a): one source per rule in `DESIGN.md`, a test that keeps it honest, and
a skill that says where the rules live instead of restating them.

**Resolved by option (a).** The prescriptive content moved into
[`DESIGN.md`](../../DESIGN.md), which is versioned: the token-only ratchet under `## Layout`
("Rhythm"), motion as its own `## Motion`, the letter-spacing ban under `## Typography`, the
four `z-index` values under `## Layout` ("Layering"), the per-rule ban on `box-shadow`,
`blur()`, gradients and `backdrop-filter` under `## Elevation & Depth`, and the empty-state
and unavailable-state slots under `## Components` ("Empty state", "Unavailable state").
Each rule names the test that enforces it where one exists, so a gate reads differently from
a wish. `.pi/skills/design/baseline-ui/SKILL.md` is now a pointer: it names those sections and
those tests and holds no enumeration of classes, sizes or layers. Two facts no longer have
two homes — `TestDesignMDMatchesAppCSS` already keeps the colour block honest, and
`TestAppCSSRootDeclarationsAreInventoried` keeps the grammar's block honest.

## 3. Three versions are untagged and the changelog is stale

**What.** `CHANGELOG.md` tops out at `[v1.7.1] - 2026-11-04`. v1.8, v1.9 and v1.10 all exist
on disk and are pushed (v1.10: `50f6856..1e5ca91`), untagged.

**Evidence.** `head -12 CHANGELOG.md`; `git tag` lists no `v1.8*`, `v1.9*` or `v1.10*`.

**Why it matters.** The release workflow extracts the `## [vX.Y.Z]` section as the release
body (`.gitea/workflows/release.yaml`), so a tag pushed without a section publishes an empty
release — and three shipped phases are invisible to anyone reading the changelog.

**Options.** Write the three missing sections from the committed history, then tag; or skip
tagging deliberately and record why. Phase close is not a release, so this is a maintainer
decision either way.

**Decision (maintainer): tagging is declined for now.** A phase close is not a release: no
release is being cut, nothing is being published, and a version tag would promise a
compatibility guarantee this project has made nowhere. v1.8, v1.9 and v1.10 stay untagged and
`CHANGELOG.md` keeps topping out at `[v1.7.1] - 2026-11-04`.

**The operational warning stands, and gets worse with age.** `.gitea/workflows/release.yaml`
extracts the `## [vX.Y.Z]` section as the release body, so whoever tags these later must write
the three changelog sections **first**, from the committed history, and only then push the
tags. A tag pushed ahead of its section publishes an empty release, and the phase's record
would be a blank page with a version number on it.

**Done looks like.** Either `CHANGELOG.md` carries `[v1.8.0]`, `[v1.9.0]`, `[v1.10.0]` and the
tags exist, or a line in this file says tagging was declined and on what grounds.

## 4. Nothing guards `docs/blueprint.json` → `docs/BLUEPRINT.md`

**What.** `docs/blueprint.json` is the plan of record and `docs/BLUEPRINT.md` is generated
from it by `scripts/render-blueprint.py`, but no test or CI step checks the render.

**Evidence.** The render is byte-stable today: two consecutive runs produce identical output
and `git diff` is empty after regeneration (ticket 11,
`.scratch/webmail-v1.10/issues/11-docs-blueprint-ci.md`). Nothing enforces it.

**Why it matters.** This is the same defect class as the `DESIGN.md` colours drift that *is*
guarded by `TestDesignMDMatchesAppCSS`; the canonical file and its rendered copy can drift
silently, and readers of the markdown have no way to tell.

**Lever.** A test or CI step that runs `scripts/render-blueprint.py` and fails on a diff.
`paths-ignore` in `.gitea/workflows/ci.yaml:42` covers `.scratch/**` and `docs/**`, so a
`DESIGN.md`-only commit runs CI; a blueprint-only commit would not — the check has to live
somewhere it runs.

**Done looks like.** Editing `docs/blueprint.json` without re-rendering fails a command in CI
(and locally in `go test ./...`), with the fix being to run the renderer.

## 5. Two phone row geometry debts — the selection column resolved, the drift open

**What.** At 390px every rendered row pays for a selection column the phone cannot
use: `Bulk: s.bulk != nil` (`internal/server/messages.go:498`) is always true, so the
`[data-bulk]` grid applied — its leading `1.75rem` track plus the `4px` gap beside it
spent **32px of the 348px content box** on an action most sessions never use. The
second debt stands: because the glyph cell is content-sized, a phone row's subject
origin drifts **0 / 16 / 36px** (`2.25rem` worst case) depending on whether the row
carries a flag, an attachment, or both.

**Evidence.** Measured on the phone row before the change (chromedp at 390×844,
`getBoundingClientRect` on `.message-subject` / `.message-date`, this tree's own
binary): subject lane **124px** with no glyph, **108px** with a flag, **88px** with
both; subject origin **x169 / x185 / x205**. After: **156 / 140 / 120px**, origin
**x137 / x153 / x173** — the lane gained 32px, the drift is unchanged at 0/16/36px.
Full record: [`row-geometry-phone.md`](row-geometry-phone.md).

**Why it matters.** The column was 9% of the row spent on an unused control, and the
subject is the one line a phone reads the list by. The drift is the remaining
half: a subject that starts at a different x on every row.

**Lever (a), selection column: RESOLVED** below 48rem — the `[data-bulk]` phone row
lost the `1.75rem` track and with it one gap, the checkbox is `display: none` (so it
leaves the tab order and the accessibility tree rather than becoming a
focusable-invisible trap), and bulk selection is deliberately unavailable at phone
width, recorded in `DESIGN.md`'s message-row grammar. Desktop is untouched: 0
differing pixels in the row region at 1440×900 in both themes.

**Lever (b) named in ticket 05, neither taken at the time.** Move the glyphs trailing
so they stop affecting the subject origin. **Still open**, 0/16/36px, and not fixed by
(a): the subject lane is now 156px, not a fixed origin.

**Done looks like.** For the drift: the subject origin identical across the
flag/attachment combinations at phone width, with its own ticket and measurement.

## 6. Rendered pixels have no automated guard

**What.** `tools/browser-smoke` is deliberately outside CI (the runners have no Chrome), so
every rendered number in this phase was verified by an agent with PIL, by hand.

**Evidence.** Chrome above the first phone row 345 → 295 → 200px
(`.scratch/ui-audit/phase0-shots/`, `.scratch/webmail-v1.10/issues/04-phone-density.md`),
compose field pitch 82 → 74px at 1440 (`.scratch/ui-audit/ticket-02-followup.md`), the
calendar week row 3850 → 80px (`.scratch/webmail-v1.10/issues/09-calendar-desktop-cells.md`).
Ticket 11 narrowed `paths-ignore` so a `DESIGN.md`-only commit runs `go test`; nothing runs
the shot harness.

**Why it matters.** Rhythm, alignment and overflow regress silently: the CSS tests assert the
declarations, not the geometry they produce (lessons 3 and 5).

**Lever.** An opt-in lane that captures the three viewports in both themes and fails on a
geometry delta beyond a threshold. It must not add `chromedp` to the root `go.mod` — the
harness stays in the nested module.

**Done looks like.** A command that re-measures the recorded figures and fails when a page's
chrome, row pitch or panel alignment moves past its threshold, with the baseline captured as
data, not prose.

## Context, not work

Fifty PNGs sit untracked under `.scratch/ui-audit/phase0-shots/` as this phase's before/after
evidence — deliberately not committed and deliberately not gitignored, so they stay visible
in `git status`. `tools/browser-smoke/shots` and root `/shots/` were gitignored in `1e5ca91`
after a 5.9 MB ELF and a duplicate PNG dump were found unignored (`.gitignore`, last section).
