# 01: Layout grammar

**Type:** task
**Status:** resolved

## Work

Define the foundational layout grammar and land it as shared CSS plus documentation: content measures (max widths for reading surfaces and forms), a control sizing scale, spacing rhythm rules, and desktop pane proportions (folder sidebar / list / message). The grammar must also define wide-screen balance: once the viewport exceeds the app shell's measure, the shell centers with balanced gutters instead of clipping to the left edge. Codify the grammar in `DESIGN.md` and extend the `baseline-ui` skill to check it, so later tickets and future contributors cannot drift back to default full-width stacking. Comfortable density is preserved — this ticket adds caps and composition, not compactness.

## Acceptance

- `static/app.css` carries the grammar as custom properties/rules (measure, control scale, pane grid) consumed by later tickets.
- `DESIGN.md` documents the grammar alongside the existing token palette.
- The `baseline-ui` skill checks the grammar (measure caps, pane proportions, control scale) on templates.
- Wide screens balance: the app shell centers with balanced gutters beyond its measure; content no longer clips to the left edge at 1440×900 or 4K widths.
- Both themes render existing pages without horizontal overflow at 1440×900, 390×844, and 4K with 1.25 scaling (3072×1728 CSS viewport); no behavior or route changes.
- Focused tests (template/CSS seams) and the full Go gate pass.

## Constraints

- No interaction-model change: pane grid is geometry only.
- Phone 44px touch targets are preserved.

## Answer

Landed as commit 568097f (branch `v1.7-ticket-01`, merged to `v1.7`): the grammar is a `:root` custom-property block in `static/app.css` (shell measure 84rem capped and centred, pane grid `minmax` tokens, control scale with the 44px phone step, prose/form/dialog measures, quarter-rem spacing ladder), documented in `DESIGN.md` "## Layout", and enforced by the `baseline-ui` skill plus focused tests (`internal/server/layout_grammar_css_test.go`, 5 tests). Wide-screen balance verified on rendered screenshots: shell centres with ~even gutters at 1440×900 and 3072×1728, both themes, no horizontal overflow; phone 390×844 keeps its v1.6 shape and 44px targets. No route or behavior changes; full Go gate (gofmt, CGO_ENABLED=0 build, vet, `go test ./...`) green in the worktree.

Independent reviewer pass: **PASS** (glm-5.3-flash, image-capable; reviewed the app.css/DESIGN/skill/test seams plus 10 of 42 screenshots in /home/claude/webmail-shots/webmail-shots-ticket01). No P1/P2. Two P3 notes, both deliberate debt for tickets 02–05:

1. Some surfaces still state measure literals (`.help` 72ch, `.search-form` 42rem) instead of `var()` — tickets 02–05 must collapse these onto the tokens.
2. Grammar tokens are intentionally not restated in the dark-scheme `:root` block (geometry is theme-independent) — do not "fix" this by duplicating them.
