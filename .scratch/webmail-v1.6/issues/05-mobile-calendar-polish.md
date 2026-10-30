# 05: Mobile action and calendar polish

**Type:** task
**Status:** pending
**Blocked by:** 01, 04

## Work

At narrow widths keep Reply prominent and group lower-frequency message actions behind a native disclosure without changing keyboard shortcut behavior. Establish comfortable touch targets within the existing visual language. Remove the duplicate visible calendar period label while retaining an accessible caption. Replace raw calendar colours with semantic tokens declared in both palettes; update DESIGN.md and contrast/design drift tests as required.

## Acceptance

- 390px message actions are compact, keyboard accessible, and expose every existing action.
- Desktop action layout is unchanged; no-JS disclosure works.
- Touch targets are comfortable and no page horizontal overflow is introduced.
- Calendar period appears once visually and raw component colours are gone.
- Both themes pass contrast/design tests; full Go gate passes.
