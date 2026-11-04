#!/usr/bin/env python3
"""Recolour the shipped webmail icons from the legacy placeholder to everforest.

This is a one-shot record, not a build step: nothing in `go build`, `go test` or
CI runs it. It exists because the three PNGs in `static/icons/` were produced by
mapping two literal colours, and without the mapping the binaries are
unreproducible.

The mark itself was NOT redesigned. The pre-everforest icons were a flat
`#2b6cb0` tile with a white envelope, exactly two hard-edged colours and no
anti-aliasing; v1.4 keeps that geometry and changes only the palette
(ADR-0016 decision 8 resolution):

    tile      (43, 108, 176)  ->  (45, 53, 59)     #2d353b  --surface (dark)
    envelope  (255, 255, 255) ->  (211, 198, 170)  #d3c6aa  --text    (dark)

Every other colour aborts the run: a future re-run over a different mark must
not silently quantise it.

Run from anywhere:  python3 scripts/recolour-icons.py
Requires Pillow (the dev VM has it; the app does not depend on it).
"""

from __future__ import annotations

import sys
from pathlib import Path

import PIL
from PIL import Image

ICONS = Path(__file__).resolve().parent.parent / "static" / "icons"
FILES = ("icon-192.png", "icon-512.png", "icon-maskable-512.png")

LEGACY_TILE = (43, 108, 176)      # #2b6cb0
LEGACY_ENVELOPE = (255, 255, 255)  # #ffffff
SURFACE_DARK = (45, 53, 59)       # #2d353b  --surface
TEXT_DARK = (211, 198, 170)       # #d3c6aa  --text

PALETTE = {LEGACY_TILE: SURFACE_DARK, LEGACY_ENVELOPE: TEXT_DARK}


def recolour(path: Path) -> str:
    image = Image.open(path)
    mode, size = image.mode, image.size
    if mode != "RGB":
        raise SystemExit(f"{path.name}: expected an RGB image, got {mode}")

    pixels = image.load()
    if pixels is None:  # Pillow's type stub marks load() optional
        raise SystemExit(f"{path.name}: cannot read pixels")
    width, height = size
    changed = 0
    for y in range(height):
        for x in range(width):
            pixel = pixels[x, y]
            replacement = PALETTE.get(pixel)
            if replacement is None:
                raise SystemExit(
                    f"{path.name}: unexpected colour {pixel} at ({x}, {y}); "
                    "refusing to recolour a mark this script did not produce"
                )
            pixels[x, y] = replacement
            changed += 1

    image.save(path, format="PNG")
    return f"{path.name}: {size[0]}x{size[1]}, {changed} pixels remapped"


def main() -> int:
    # The committed bytes were produced with Pillow 13.0.0; a different version
    # may encode the same pixels with different compression. That is acceptable
    # for a one-shot record, so the version is printed rather than pinned.
    print(f"Pillow {PIL.__version__}")
    for name in FILES:
        print(recolour(ICONS / name))
    return 0


if __name__ == "__main__":
    sys.exit(main())
