# 07: Responsive pane degradation (research → likely task)

**Status:** open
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
