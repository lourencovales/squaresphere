# webmail v1.4 — phase D: branding chrome

**Status:** resolved — all three lanes merged and reviewed; the version is closed
(tagging is the maintainer's call)
**Plan of record:** `docs/blueprint.json` phase `v1.4-1`
**Predecessor:** v1.3 is closed (six tickets shipped; not tagged — tagging is the
maintainer's call)
**Tickets:** [`issues/01-chrome-colours.md`](issues/01-chrome-colours.md),
[`02-icon-mark.md`](issues/02-icon-mark.md),
[`03-queued-cleanups.md`](issues/03-queued-cleanups.md),
[`04-version-close.md`](issues/04-version-close.md)

## Why

v1.2 changed the palette; v1.3 changed the surfaces. Both left the browser-facing chrome on
the pre-everforest placeholder: `templates/base.html` and `static/offline.html` carry a single
`<meta name="theme-color" content="#2b6cb0">`, `static/manifest.webmanifest` sets
`background_color` and `theme_color` to the same blue, and the three PNG icons are a flat
`#2b6cb0` square with a white envelope. ADR-0016 decision 8 deferred this deliberately
("PWA chrome will visibly mismatch dark until a branding ticket"), so this is the last
recorded follow-up from that direction, not a new idea.

There is no SVG source in the repo and no SVG rasteriser in the dev environment, so the mark
is recoloured rather than redesigned: the geometry is what shipped, and re-drawing it without
a design review would trade one placeholder for another.

This version also carries the two v1.3 report-only findings that were left as accepted
limitations, and it corrects the one stale blueprint status left from v1.0.

## What v1.4 does

| Ticket | Content |
| --- | --- |
| `01` | Chrome colours: media-scoped `theme-color` in both documents, manifest colours to the everforest workspace, tests deriving both from `static/app.css` |
| `02` | Icon mark: the three PNGs recoloured to everforest surface/text, a recorded one-shot script, pixel tests that pin the palette and the maskable safe zone |
| `03` | Queued cleanups: the sticky preferences Save no longer catches a field that comes to rest under it; the duplicated `fakeIdentityStore` doc comment is gone |
| `04` | Close: blueprint phase and statuses, `CHANGELOG`, release notes, `DESIGN.md`, the ADR-0016 correction, plan status |

## Decisions

1. **Two `theme-color` metas, dark default plus a light override.** `base.html` and
   `offline.html` carry an un-scoped `#232a2e` first and a
   `media="(prefers-color-scheme: light)"` `#f4f0d9` second. Browsers that understand the
   `media` attribute take the later matching value; those that do not fall back to the
   un-scoped dark value, which is ADR-0016's dark-normative stance. The values are the
   `--bg` tokens, not new literals.
2. **The manifest takes one colour pair, and it is the dark workspace.** `background_color`
   and `theme_color` both become `#232a2e`. A manifest cannot follow `prefers-color-scheme`;
   the installed-app splash and the PWA title bar therefore match dark and are one tone off in
   light. Recorded, not hidden.
3. **The icon mark keeps its geometry and changes its palette only.** Square `#2d353b`
   (`--surface` dark) with the envelope in `#d3c6aa` (`--text` dark). No new artwork, no SVG
   source, no change to the maskable safe zone or to the manifest's icon declarations.
4. **The recolour is a recorded one-shot, not a build step.** `scripts/recolour-icons.py`
   maps the two literal colours in the shipped PNGs. It is kept because it is the only
   evidence of how the binaries were produced; nothing in the build or test path runs it.
5. **Chrome colours are checked against `static/app.css`, not against a second table.** The
   new test parses `--bg` out of the styled sheet's light root and dark block, so a palette
   change that forgets the chrome fails a test instead of drifting. This extends the v1.2
   drift-check principle to the head and the manifest.
6. **The sticky Save keeps its position and gains scroll clearance.** The v1.3 finding was
   that a field coming to rest at the viewport edge can sit under the docked button; the fix
   is `scroll-margin-bottom` on the section's fields, not a change of docking edge. The
   button stays the section's single primary.
7. **`v1.0-1.3` keeps its unset status.** Its part 3 — the external human review — is still
   outstanding and was never claimable by an agent. Only `v1.0-2.1`, whose issue file is
   `resolved` with every finding fixed or accepted, moves to `shipped`; the reason the other
   stays unset is recorded in the blueprint description rather than papered over.

## Not in v1.4

| Item | Position |
| --- | --- |
| A designed icon mark or an SVG source | Not asked for; the shipped geometry is recoloured and an SVG would need a design review of its own |
| Per-theme manifest colours | Impossible in one manifest; `theme-color` covers the tab, `background_color` covers the splash |
| An in-app theme switcher | ADR-0016 rejected it; `prefers-color-scheme` stays the single source of theme truth |
| Palette, control-token or surface changes | v1.2 owns the palette, v1.3 the surfaces; the contrast gate and the `DESIGN.md` drift check must stay green untouched |
| The external human security review (`v1.0-1.3`) | Stays open; an agent VM cannot perform it and must not claim it |
| Tagging the release | The maintainer's call; pushing a `v*` tag fires the release workflow |

## Constraints

- No new dependency, no build step, no script outside `static/` that the app loads at runtime.
- `gofmt -l .`, `CGO_ENABLED=0 go build ./...`, `go vet ./...` and `go test ./...` must pass
  before a ticket is called done; the contrast gate, `TestDesignMDMatchesAppCSS` and the
  accessibility tests stay green.
- Independent review per ticket by the `reviewer` subagent (a different model), bounded to the
  commit, the acceptance criteria and a named file list, with a stop instruction.
