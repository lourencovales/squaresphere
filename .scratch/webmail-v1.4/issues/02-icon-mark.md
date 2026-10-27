# 02: icon mark — recolour the three PNGs, keep the geometry

**Type:** task
**Status:** resolved
**Blocked by:** —
**Read first:** [`../spec.md`](../spec.md#decisions) (decisions 3, 4) and
[`../brief.md`](../brief.md#file-ownership)

## Context

`static/icons/icon-192.png`, `icon-512.png` and `icon-maskable-512.png` are a flat `#2b6cb0`
square with a white envelope. They are exactly two colours, hard-edged, no anti-aliasing:
`(43,108,176)` and `(255,255,255)`. There is no SVG or drawing source in the repo, and the dev
environment has no ImageMagick, no `rsvg-convert` and no Inkscape — only Python with Pillow.

The decision is to keep the shipped geometry and change the palette only: surface `#2d353b`
and envelope `#d3c6aa`. Redrawing the mark would be a design decision with no design review
behind it, and it would silently change the maskable safe zone.

## Work

**`scripts/recolour-icons.py` (new)** — a one-shot, documented script that:

- opens each of the three PNGs from `static/icons/`;
- maps `(43, 108, 176) → (45, 53, 59)` and `(255, 255, 255) → (211, 198, 170)`;
- refuses any image that contains a colour outside those two, so a future re-run cannot
  silently quantise a different mark;
- writes the images back at the same size and `RGB` mode, and prints what it changed.

Keep it dependency-light (`PIL` only), keep it out of the build and the test path, and say in
its docstring that it records how the shipped binaries were produced. Nothing in CI or `go
test` may run it.

**`static/icons/*.png`** — run the script and commit the three regenerated files. Do not
resize, re-crop or change the maskable padding.

**`internal/server/icons_test.go` (new, package `server_test`)** — decode the pixels with
`image/png` (the same way `pwa_test.go` already reads dimensions) and assert:

1. each icon contains exactly two distinct colours — the dark `--surface` token and the dark
   `--text` token, derived from the served `static/app.css` rather than typed in twice;
2. no icon contains the legacy blue or white;
3. dimensions are unchanged (192×192, 512×512, 512×512);
4. in the maskable variant, no envelope pixel lies outside the central safe zone — every
   point at least `0.4 × side` from the centre horizontally **or** vertically, i.e. the
   envelope is inside the maskable safe circle/rect that a launcher may crop to.

Fetch the icons over the served HTTP route with `get()` so the test also proves they are
servable, as `pwa_test.go` does.

## Acceptance criteria

1. All three PNGs carry exactly the surface/text pair, at their original dimensions and mode.
2. The maskable variant's envelope stays inside the safe zone; the test proves it from the
   pixels, not from the manifest declaration.
3. `scripts/recolour-icons.py` reproduces the committed bytes from the pre-change images and
   fails loudly on an unexpected colour.
4. The manifest's icon declarations, `TestManifestServedAndValid` and the image content type
   are unchanged.
5. `gofmt -l .`, `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `go test ./...` pass; the
   contrast gate and `TestDesignMDMatchesAppCSS` stay green.

## Tests (drive with `tdd`)

Seam: `internal/server/icons_test.go`. Write the pixel assertions first; they must fail against
the blue placeholder before the script runs.

## Evidence

The review (bounded to `0cbd518`) returned PASS with findings: pixels, safe circle, script refusal path and the untouched manifest declarations all verified by inspection. Its P3 — byte-for-byte reproduction depends on the Pillow version — is fixed in `f05de98`, which prints the version the committed bytes were produced with. Reproducibility was verified directly: the pre-change icons from `0cbd518^` were restored, the script re-run, and the result matched the committed bytes exactly (`git status` clean for `static/icons/`).
