# 02: Mail surfaces

**Type:** task
**Status:** claimed

## Work

Apply the grammar to the mail surfaces: folder sidebar, message list (header, quick filter, rows, pager), message view, and the search page/results. Fix uncapped widths and stacked-block placements so the desktop layout reads as composed panes with the sidebar/list/message proportions from ticket 01; keep the v1.6 focus, history, and search-return behavior byte-for-byte.

## Acceptance

- Desktop renders composed panes per the grammar; no oversized or uncapped boxes remain on these surfaces.
- Message open/Back/search-return behavior and all v1.6 focus tests are unchanged and green.
- Phone layout keeps its v1.6 shape; only shared tokens flow through.
- Both themes, no horizontal overflow at 1440×900 and 390×844.
- Reviewer pass with screenshots passes; maintainer eyeball accepts.

## Blocked by

01
