# 02: Mail surfaces

**Type:** task
**Status:** resolved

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

## Answer

Landed as commits 71577fa + 5c6f835 (branch `v1.7-ticket-02`, merged to `v1.7`): the search page composes as a shrinkable form column (`minmax(0, var(--measure-form))`) beside the results pane (floored `minmax(var(--pane-list-min), 1fr)`), one column below 48rem; the search form's retired `42rem` literal collapsed onto `--measure-form`; message view is chrome plus one prose-measure content column (`var(--measure-prose)`); pagers are ladder-spaced rows; app bar and sidebar tokenised. CSS-only, no template/handler/script changes; 9+ seam tests in `internal/server/mail_layout_css_test.go`; existing v1.6 focus/history/search-return tests green unmodified.

Independent reviewer pass (deepseek-v4.1-flash, image-capable): first pass **FAIL** — P1: the original fixed form track overflowed the page in 769–899px viewports (between the 48rem query and a ~900px grid floor), P2: DESIGN.md still described the retired 42rem search form, two P3s (half-tokenised prose literals, a vacuous test assertion). All fixed in 5c6f835; re-verification pass **PASS** with all four findings confirmed resolved. The previously-overflowing 820×1180 band was captured and measured after the fix (shots tool now reports document scrollWidth vs viewport): no horizontal overflow on any capture, both schemes. Phone 390×844 keeps its v1.6 shape (P3 phone folder chips below 44px is pre-existing v1.6, unchanged). DESIGN.md was refreshed by the fix commit itself rather than deferred to ticket 06.
