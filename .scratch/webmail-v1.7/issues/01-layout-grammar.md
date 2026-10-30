# 01: Layout grammar

**Type:** task
**Status:** claimed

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
