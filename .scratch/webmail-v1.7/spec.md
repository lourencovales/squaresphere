# webmail v1.7 — Visual density and layout

**Status:** open
**Source:** post-v1.6 rendered review: the interface is functional but visually raw — oversized boxes, uncapped widths, and stacked-block placements
**Test seams:** template-rendered markup and static CSS; acceptance is the maintainer's final visual review of rendered screenshots, with per-ticket independent `reviewer` passes that include screenshots (image-capable model)
**Direction:** layout-only. No protocol, storage, routing, or interaction-model change; everforest palette, ADR-0016/0017, server-rendered htmx, no-JS behavior, and both themes are preserved

## Scope

1. Define and codify a layout grammar: content measures and max widths, control sizing scale, spacing rhythm, and desktop pane proportions; enforce it in `DESIGN.md` and the `baseline-ui` skill.
2. Apply the grammar to the mail surfaces (folder list, message list, message view, search).
3. Apply the grammar to compose (including the sent completion) and the login panel.
4. Apply the grammar to the calendar surfaces.
5. Apply the grammar to settings, contacts, and filters.
6. Integrate reviewed lanes, update documentation, and close the version.

## Constraints

- **Comfortable density, capped**: current spacing generosity stays; what changes is content measure, max widths, and placement. No compact restyle; phone 44px touch targets are unaffected.
- **Geometry-only panes**: desktop gains real pane proportions (sidebar / list / message), but opening a message still swaps the list pane exactly as today — no preview pane, no focus-model or history change beyond what v1.6 shipped.
- CSS and template structure only; every route, handler, and script behavior is unchanged and its existing tests must stay green unmodified.
- Each ticket receives a bounded independent `reviewer` pass whose prompt includes rendered screenshots; the maintainer's final eyeball is the ultimate visual verdict.
- Desktop-led: phone layouts keep their v1.6 shape and only inherit shared tokens; no phone-specific redesign.
- Go 1.27 style; `gofmt`, `CGO_ENABLED=0 go build ./...`, `go vet ./...`, and `go test ./...` pass; browser smoke stays in `tools/browser-smoke/` outside the root module.

## Acceptance

The six issue files define ticket-level acceptance. Integrated acceptance: every surface renders within the documented grammar in light and dark themes at 1440×900, 390×844, and 4K with 1.25 scaling (3072×1728 CSS viewport) with no horizontal overflow, no oversized or uncapped boxes remain, and the maintainer accepts the rendered result.
