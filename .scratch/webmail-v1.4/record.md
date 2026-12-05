# webmail-v1.4

Closed 2026-10-27: phase D brought the browser-facing chrome into the everforest palette — `theme-color`, the
manifest and the icon mark — closing ADR-0016's last recorded follow-up.
Full ticket bodies are in git history under `.scratch/webmail-v1.4/`.

## Decisions

Dates are the phase's recorded dates; where a decision carries none of its own, the date is
the phase close recorded in `CHANGELOG.md`.

- 2026-10-27 — `theme-color` is two metas: an un-scoped dark `--bg` first and a
  `media="(prefers-color-scheme: light)"` override second, so a browser that ignores `media` falls back to the
  dark-normative value.
- 2026-10-27 — The manifest takes one colour pair and it is the dark workspace; a manifest cannot follow
  `prefers-color-scheme`, and the one-tone-off splash in light is recorded rather than hidden.
- 2026-10-27 — The icon mark keeps its shipped geometry and changes only its palette; there is no SVG source in
  the repo and no rasteriser in the dev environment.
- 2026-10-27 — The recolour is a recorded one-shot script, not a build step; nothing in the build or test path
  runs it.
- 2026-10-27 — Chrome colours are tested against `static/app.css` rather than a second table, extending the
  v1.2 drift-check principle to the head and the manifest.
- 2026-10-27 — The sticky preferences Save keeps its edge and gains `scroll-margin-bottom` clearance instead.
- 2026-10-27 — `v1.0-1.3` keeps its unset blueprint status: its external human review was never claimable by an
  agent, and only `v1.0-2.1` moves to `shipped`.

## Superseded

The `#2b6cb0` placeholder in `base.html`, `offline.html`, the manifest and three PNGs; ADR-0016 decision 8 is
annotated resolved in place.

## Tickets

One line per ticket, taken from its own title, `Status:` and `Type:`. Full ticket bodies, the phase's spec/map/plan and its review notes are in git history under `.scratch/webmail-v1.4/`.

### 01-chrome-colours

**Status:** resolved · **Type:** task — Shipped: chrome colours — `theme-color` in both documents, manifest to everforest.

### 02-icon-mark

**Status:** resolved · **Type:** task — Shipped: icon mark — recolour the three PNGs, keep the geometry.

### 03-queued-cleanups

**Status:** resolved · **Type:** task — Shipped: queued cleanups — sticky Save scroll clearance, duplicate doc comment.

### 04-version-close

**Status:** resolved · **Type:** task — Shipped: close v1.4 — blueprint, ADR correction, changelog, release notes, DESIGN.
