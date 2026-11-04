package server_test

import (
	"bytes"
	"fmt"
	"image/color"
	"image/png"
	"math"
	"strings"
	"testing"
)

// iconPixels fetches and decodes a served icon, returning its size and a count
// of the colours it actually paints.
func iconPixels(t *testing.T, path string) (w, h int, counts map[color.RGBA]int) {
	t.Helper()
	rec := get(t, path)
	if rec.Code != 200 {
		t.Fatalf("GET %s = %d, want 200", path, rec.Code)
	}
	img, err := png.Decode(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatalf("%s is not a decodable PNG: %v", path, err)
	}
	bounds := img.Bounds()
	counts = make(map[color.RGBA]int)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			r, g, b, a := img.At(x, y).RGBA()
			counts[color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), uint8(a >> 8)}]++
		}
	}
	return bounds.Dx(), bounds.Dy(), counts
}

// parseHexColour reads one of the stylesheet's #rrggbb token values.
func parseHexColour(t *testing.T, hex string) color.RGBA {
	t.Helper()
	var c color.RGBA
	if _, err := fmt.Sscanf(strings.TrimSpace(hex), "#%02x%02x%02x", &c.R, &c.G, &c.B); err != nil {
		t.Fatalf("token value %q is not a #rrggbb colour: %v", hex, err)
	}
	c.A = 0xff
	return c
}

// TestIconMarkCarriesThePalette proves the installed-app mark is painted from
// the same tokens as the app: the tile is the dark --surface and the envelope is
// the dark --text. The icons have no drawing source in the repo and were
// recoloured from the pre-everforest placeholder, so the test reads the pixels
// rather than trusting a script or the manifest's declaration. The expected
// colours are derived from app.css so a palette change cannot leave the home
// screen icon behind.
func TestIconMarkCarriesThePalette(t *testing.T) {
	_, _, darkSurface, darkText := chromeColours(t)
	surface, envelope := parseHexColour(t, darkSurface), parseHexColour(t, darkText)
	legacyTile, legacyEnvelope := color.RGBA{0x2b, 0x6c, 0xb0, 0xff}, color.RGBA{0xff, 0xff, 0xff, 0xff}

	for _, icon := range []struct {
		path string
		side int
	}{
		{"/static/icons/icon-192.png", 192},
		{"/static/icons/icon-512.png", 512},
		{"/static/icons/icon-maskable-512.png", 512},
	} {
		w, h, counts := iconPixels(t, icon.path)
		if w != icon.side || h != icon.side {
			t.Errorf("%s is %dx%d, want %dx%d", icon.path, w, h, icon.side, icon.side)
		}
		if len(counts) != 2 {
			t.Errorf("%s paints %d colours, want exactly the surface/text pair: %v", icon.path, len(counts), counts)
		}
		if _, ok := counts[legacyTile]; ok {
			t.Errorf("%s still paints the legacy tile colour #2b6cb0", icon.path)
		}
		if _, ok := counts[legacyEnvelope]; ok {
			t.Errorf("%s still paints the legacy envelope colour #ffffff", icon.path)
		}
		if got := counts[surface]; got == 0 {
			t.Errorf("%s has no %s tile, want the dark --surface", icon.path, darkSurface)
		}
		if got := counts[envelope]; got == 0 {
			t.Errorf("%s has no %s envelope, want the dark --text", icon.path, darkText)
		}
	}
}

// TestMaskableIconStaysInTheSafeZone proves the envelope sits inside the circle
// a launcher may crop the maskable icon to (a diameter of 80% of the side, i.e.
// a radius of 0.4 × side). The maskable variant is padded relative to the plain
// one; recolouring must not have moved or grown it.
func TestMaskableIconStaysInTheSafeZone(t *testing.T) {
	const path, side = "/static/icons/icon-maskable-512.png", 512
	_, _, darkSurface, _ := chromeColours(t)
	surface := parseHexColour(t, darkSurface)

	rec := get(t, path)
	if rec.Code != 200 {
		t.Fatalf("GET %s = %d, want 200", path, rec.Code)
	}
	img, err := png.Decode(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatalf("%s is not a decodable PNG: %v", path, err)
	}

	limit := 0.4 * side
	furthest := 0.0
	for y := range side {
		for x := range side {
			r, g, b, _ := img.At(x, y).RGBA()
			pixel := color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), 0xff}
			if pixel == surface {
				continue
			}
			d := math.Hypot(float64(x)+0.5-side/2, float64(y)+0.5-side/2)
			furthest = max(furthest, d)
			if d > limit {
				t.Fatalf("%s draws the mark at (%d,%d), %.1fpx from the centre, outside the %.1fpx safe radius", path, x, y, d, limit)
			}
		}
	}
	t.Logf("maskable mark reaches %.1fpx from the centre; safe radius is %.1fpx", furthest, limit)
}

// TestMaskableIconIsItsOwnDeclaration keeps the manifest's maskable entry
// pointing at the padded file rather than the plain one, which is a separate
// claim from the pixels above.
func TestMaskableIconIsItsOwnDeclaration(t *testing.T) {
	rec := get(t, "/manifest.webmanifest")
	if rec.Code != 200 {
		t.Fatalf("GET /manifest.webmanifest = %d, want 200", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, "icon-maskable-512.png") {
		t.Error("manifest declares no maskable icon")
	}
}
