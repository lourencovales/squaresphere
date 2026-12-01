package server_test

import (
	"strings"
	"testing"
)

// TestLayoutRendersTheModeBarInTheFooter proves the bar is part of the footer
// chrome a page with a mailbox carries (templates/base.html), composed with the
// connectivity line rather than replacing it: the badge and hint groups are
// server-rendered for every mode, and static/keyboard.js reveals the one the
// page asks for. `hidden` in the markup is the no-JS answer — the buttons do
// nothing without script, so the bar is not shown.
func TestLayoutRendersTheModeBarInTheFooter(t *testing.T) {
	body := layoutPage(t, "help")

	if !strings.Contains(body, `<nav class="mode-bar" aria-label="Keyboard shortcuts" hidden>`) {
		t.Fatalf("the layout has no hidden, labelled mode bar:\n%s", body)
	}

	for _, mode := range []string{"mail", "read", "search", "compose", "calendar", "contacts", "settings", "filters", "help"} {
		for _, want := range []string{
			`data-mode-group="` + mode + `"`,
			`<span class="mode-badge">` + strings.ToUpper(mode) + `</span>`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("the mode bar has no %s", want)
			}
		}
	}

	// The middle pairs: a monospace glyph, then a muted label, in a button.
	for _, want := range []string{
		`<button type="button" class="mode-hint" data-mode-key="j" aria-label="Press j: next message">`,
		`<span class="mode-hint-key">j</span> <span class="mode-hint-label">next message</span>`,
		`data-mode-key=";"`,
		`data-mode-key="/"`,
		`data-mode-key="Enter"`,
		`data-mode-key="x"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the mail keymap is missing %q", want)
		}
	}

	// The right-hand hint opens the shortcut help: `?` is the key the help
	// dialog is bound to (Ctrl+K is the search page, so it cannot be it).
	if !strings.Contains(body, `class="mode-hint mode-commands" data-mode-key="?" aria-label="Press ?: keyboard shortcuts"`) {
		t.Errorf("the bar has no right-hand shortcut hint:\n%s", body)
	}

	// The connectivity line keeps its place, after the bar, inside the one
	// footer: the bar is composed with it, never instead of it.
	bar, line := strings.Index(body, `class="mode-bar"`), strings.Index(body, `id="connectivity"`)
	footer := strings.Index(body, `<footer class="app-footer">`)
	if footer < 0 || bar < footer || line < 0 || bar > line {
		t.Errorf("the bar and the connectivity line are not composed in the footer (footer %d, bar %d, line %d)",
			footer, bar, line)
	}

	// No htmx attribute: the footer is not a target and makes no request.
	if node := body[footer:]; strings.Contains(node[:strings.Index(node, "</footer>")], "hx-") {
		t.Errorf("the footer carries an htmx attribute, which would make it a target:\n%s", node)
	}
}

// TestAppCSSDrawsTheModeBarAsAPlainBand proves the bar is parcel's prompt bar
// (analysis §0, §7.7): bar tone, 44px, no top border and no layer; the badge is
// a solid accent tile with square outer corners; a hint is coloured monospace
// text and muted prose with no keycap box, border or fill.
func TestAppCSSDrawsTheModeBarAsAPlainBand(t *testing.T) {
	css := servedStylesheet(t)

	bar := cssRule(t, css, ".mode-bar")
	for _, want := range []string{
		"display: flex",
		"align-items: center",
		// 44px: the bar's height, declared once.
		"min-height: 2.75rem",
		// The footer's own tone block, painted from the token the contrast
		// gate measures the glyph and label against (see the test below).
		"background: var(--surface)",
	} {
		if !strings.Contains(bar, want) {
			t.Errorf(".mode-bar rule missing %q:\n%s", want, bar)
		}
	}
	for _, banned := range []string{"border-top", "box-shadow", "z-index", "position:", "border:"} {
		if strings.Contains(bar, banned) {
			t.Errorf(".mode-bar declares %q; the band is defined by tone alone:\n%s", banned, bar)
		}
	}

	badge := cssRule(t, css, ".mode-badge")
	for _, want := range []string{
		"background: var(--accent)",
		"color: var(--accent-contrast)",
		"font-weight: 700",
		"letter-spacing: 0.08em",
		// Square outer corners: the tile is an edge, not a button.
		"border-radius: 0",
	} {
		if !strings.Contains(badge, want) {
			t.Errorf(".mode-badge rule missing %q:\n%s", want, badge)
		}
	}

	hint := cssRule(t, css, ".mode-hint")
	for _, want := range []string{
		// No keycap: the pair is text on the bar's own tone.
		"background: none",
		"border: 0",
		"border-radius: 0",
		"color: var(--text-muted)",
	} {
		if !strings.Contains(hint, want) {
			t.Errorf(".mode-hint rule missing %q:\n%s", want, hint)
		}
	}
	// The button hover paints no fill at all now (it steps the edge), so a hint
	// cannot inherit a keycap: the pair declares no hover of its own, and the ink
	// step lives on the label.
	if strings.Contains(css, "\n.mode-hint:hover {") {
		t.Error("a hint declares a hover rule; the button hover paints no fill for it to cancel")
	}
	if !strings.Contains(cssRule(t, css, ".mode-hint:hover .mode-hint-label"), "color: var(--text)") {
		t.Error("the hint pair's label is the only thing that answers the pointer, and it does not")
	}

	key := cssRule(t, css, ".mode-hint-key")
	for _, want := range []string{"ui-monospace", "color: var(--accent)", "font-weight: 700"} {
		if !strings.Contains(key, want) {
			t.Errorf(".mode-hint-key rule missing %q:\n%s", want, key)
		}
	}
	label := cssRule(t, css, ".mode-hint-label")
	if !strings.Contains(label, "color: var(--text-muted)") {
		t.Errorf(".mode-hint-label is not the muted prose tone:\n%s", label)
	}
}

// TestAppCSSCostsNoSpaceForTheModeBarOnAPhone proves the bar is not spent where
// there is no keyboard to describe, and that `hidden` still hides it: the
// groups are laid out with flex, which would otherwise override the attribute.
func TestAppCSSCostsNoSpaceForTheModeBarOnAPhone(t *testing.T) {
	css := servedStylesheet(t)
	if !strings.Contains(css, "@media (max-width: 48rem) {\n  .mode-bar {\n    display: none;\n  }\n}") {
		t.Error("the mode bar is not hidden at phone widths")
	}
	for _, rule := range []string{".mode-bar[hidden]", ".mode-bar [hidden]"} {
		if got := cssRule(t, css, rule); !strings.Contains(got, "display: none") {
			t.Errorf("%s does not hide (flex would otherwise win over the attribute):\n%s", rule, got)
		}
	}
}

// TestAppCSSHoldsModeBarInkToTheGate proves the bar's inks are the tokens the
// contrast gate already measures on the tone it paints: the accent glyph and the
// muted label on --surface (4.62:1 light, 5.74:1 dark for the glyph), and the
// badge's contrast ink on the accent fill. Painting the bar on the footer's own
// --bg tone would put the accent glyph at 4.35:1 in the light palette — below AA
// for the 12.8px it is drawn at — which is why the bar takes --surface.
func TestAppCSSHoldsModeBarInkToTheGate(t *testing.T) {
	pairs := make(map[string]float64, len(contrastPairs))
	for _, pair := range contrastPairs {
		pairs[pair.foreground+" on "+pair.background] = pair.minRatio
	}
	for _, want := range []string{
		"--accent on --surface",
		"--text-muted on --surface",
		"--accent-contrast on --accent",
	} {
		if ratio, ok := pairs[want]; !ok || ratio < 4.5 {
			t.Errorf("the contrast gate does not hold %s to AA (got %v), so the bar's ink is unmeasured", want, ratio)
		}
	}
}
