package server_test

import (
	"fmt"
	"maps"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
)

// get fetches a path from the real handler and returns the recorder.
func get(t *testing.T, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	newHandler(t).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

// assetRef is the markup the layout emits for one static asset, whatever content
// hash versions its URL: templates/base.html writes the URL through the assetURL
// function (/static/<hash>/<name>), so a literal path assertion would pin a hash
// that changes with every edit to the file it names.
func assetRef(attr, name string) *regexp.Regexp {
	return regexp.MustCompile(regexp.QuoteMeta(attr) + `="/static/[0-9a-f]{32}/` + regexp.QuoteMeta(name) + `"`)
}

// TestBaseIncludesThemeAndKeyboardAssets proves the layout loads the CSS theme
// and the keyboard script, and marks up the skip link and main landmark.
func TestBaseIncludesThemeAndKeyboardAssets(t *testing.T) {
	rec := get(t, "/login")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`name="color-scheme"`,
		`class="skip-link"`,
		`id="main"`,
		`tabindex="-1"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("layout missing %q:\n%s", want, body)
		}
	}
	for _, ref := range []*regexp.Regexp{assetRef("href", "app.css"), assetRef("src", "keyboard.js")} {
		if !ref.MatchString(body) {
			t.Errorf("layout missing %v:\n%s", ref, body)
		}
	}
}

// decorativeTokens are the colour tokens the contrast gate leaves unmeasured,
// each with the reason it is exempt. ADR-0016 and DESIGN.md make --border the
// decorative separator: it draws panel edges and dividers and is never the
// boundary of a control, so it is not held to 3:1. A control boundary is
// --border-control, which is measured. Any further exemption must be added to
// this list so it shows up in review instead of turning into an omission.
var decorativeTokens = map[string]string{
	"--border": "decorative separator, never a control boundary",
}

// colourPair is one contrast requirement: the foreground token drawn on the
// background token, at or above minRatio.
type colourPair struct {
	foreground string
	background string
	minRatio   float64
}

// tokens returns the tokens the pair names, both sides, so the spelling guard
// can walk them without caring which one is the foreground.
func (p colourPair) tokens() []string {
	return []string{p.foreground, p.background}
}

// contrastPairs is the role table from ADR-0016: text roles need WCAG AA 4.5:1
// for normal text, boundary roles 3:1 for non-text contrast.
var contrastPairs = []colourPair{
	{"--text", "--surface", 4.5},
	{"--text", "--bg", 4.5},
	{"--text-muted", "--surface", 4.5},
	{"--accent", "--surface", 4.5},
	{"--accent-contrast", "--accent", 4.5},
	{"--text", "--selected", 4.5},
	{"--danger", "--surface", 4.5},
	// The advisory severity ink: a `warning` line is normal-size body text on a
	// panel, so it carries text contrast like the other severity roles.
	{"--warning", "--surface", 4.5},
	{"--border-control", "--surface", 3.0},
	{"--border-control", "--bg", 3.0},
	// ADR-0018: the attention role is glyph ink (non-text, paired with an
	// accessible name), and a quote-depth bar is a meaningful graphic — both
	// held to 1.4.11's 3:1 on the surface they sit on.
	{"--attention", "--surface", 3.0},
	{"--quote-1-bar", "--surface", 3.0},
	{"--quote-2-bar", "--surface", 3.0},
	{"--quote-3-bar", "--surface", 3.0},
}

// TestAppCSSTokenContrast measures the pairs in the served stylesheet instead
// of trusting the ratios written down in prose. A palette that has no dark-only
// token simply skips the pairs that name it, so the light legacy theme stays
// green without gaining tokens it never had.
func TestAppCSSTokenContrast(t *testing.T) {
	rec := get(t, "/static/app.css")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	palettes := colourPalettes(t, rec.Body.String())

	for _, token := range slices.Sorted(maps.Keys(decorativeTokens)) {
		if !paletteDefines(palettes, token) {
			t.Errorf("%s is exempted but defined in no palette; drop the stale exemption", token)
		}
	}

	// The per-palette skip below is right for a token a palette never had, but
	// the same branch would swallow a misspelt token name forever: every token
	// the role table names must exist in at least one palette.
	for _, pair := range contrastPairs {
		for _, token := range pair.tokens() {
			if !paletteDefines(palettes, token) {
				t.Errorf("contrastPairs names %s, which no palette defines; check the spelling", token)
			}
		}
	}

	for _, palette := range palettes {
		t.Run(palette.name, func(t *testing.T) {
			for _, pair := range contrastPairs {
				fg, hasFG := palette.props[pair.foreground]
				bg, hasBG := palette.props[pair.background]
				if !hasFG || !hasBG {
					t.Logf("skip %s on %s: absent from the %s palette", pair.foreground, pair.background, palette.name)
					continue
				}
				ratio := contrastRatio(t, fg, bg)
				t.Logf("%s on %s = %.2f:1 (need %.1f), %s on %s",
					pair.foreground, pair.background, ratio, pair.minRatio, fg, bg)
				if ratio < pair.minRatio {
					t.Errorf("%s on %s = %.2f:1, want at least %.1f (%s on %s, %s palette)",
						pair.foreground, pair.background, ratio, pair.minRatio, fg, bg, palette.name)
				}
			}
		})
	}
}

// TestDesignMDMatchesAppCSS keeps DESIGN.md's frontmatter from drifting away
// from the stylesheet it documents. The document describes the dark palette, so
// every colour there must equal the dark :root block and a token the stylesheet
// grows must be documented there too; the spacing ladder, the base radius and
// the two font stacks are described from the light :root block, which is where
// the grammar declares them.
func TestDesignMDMatchesAppCSS(t *testing.T) {
	rec := get(t, "/static/app.css")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	css := rec.Body.String()
	palettes := colourPalettes(t, css)
	dark := palettes[1]
	if dark.name != "dark" {
		t.Fatalf("palette = %q, want dark", dark.name)
	}
	design := designFrontmatter(t)

	t.Run("colors", func(t *testing.T) { designColorsMatchAppCSS(t, design, dark) })
	t.Run("spacing", func(t *testing.T) { designSpacingMatchesAppCSS(t, design, rootTokens(t, css)) })
	t.Run("rounded", func(t *testing.T) { designRoundedMatchesAppCSS(t, design, rootTokens(t, css)) })
	t.Run("typography", func(t *testing.T) { designTypographyMatchesAppCSS(t, design, css) })
}

// designColorsMatchAppCSS holds the colors mapping to the dark :root block in
// both directions, so a token the sheet grows has to be documented and a
// documented colour has to exist.
func designColorsMatchAppCSS(t *testing.T, design map[string]string, dark colourPalette) {
	t.Helper()
	colours := designColours(t)
	for _, name := range slices.Sorted(maps.Keys(colours)) {
		want := colours[name]
		token := "--" + name
		got, ok := dark.props[token]
		if !ok {
			t.Errorf("DESIGN.md colours.%s = %s, but the dark :root block defines no %s", name, want, token)
			continue
		}
		if !strings.EqualFold(got, want) {
			t.Errorf("colours.%s = %s in DESIGN.md, %s = %s in app.css", name, want, token, got)
		}
	}

	for _, token := range slices.Sorted(maps.Keys(dark.props)) {
		name := strings.TrimPrefix(token, "--")
		if _, ok := colours[name]; !ok {
			t.Errorf("app.css dark %s = %s is missing from DESIGN.md colours", token, dark.props[token])
		}
	}
}

// designSpacingMatchesAppCSS holds the ladder to the document's steps in both
// directions: a rung added to either side fails, because the ladder is one
// decision and a step nobody wrote down is how a made-up number gets a token.
func designSpacingMatchesAppCSS(t *testing.T, design, root map[string]string) {
	t.Helper()
	for _, step := range []string{"1", "2", "3", "4"} {
		key := "spacing." + step
		want, ok := design[key]
		if !ok {
			t.Errorf("DESIGN.md frontmatter has no %s", key)
			continue
		}
		token := "--space-" + step
		if got := root[token]; !strings.EqualFold(got, want) {
			t.Errorf("%s = %s in DESIGN.md, %s = %s in app.css", key, want, token, got)
		}
	}
	for token := range root {
		step, ok := strings.CutPrefix(token, "--space-")
		if !ok {
			continue
		}
		if _, documented := design["spacing."+step]; !documented {
			t.Errorf("app.css declares %s = %s, which DESIGN.md spacing does not document", token, root[token])
		}
	}
}

// designRoundedMatchesAppCSS holds the documented base corner to --radius: one
// radius is the system's, so the document and the token cannot disagree.
func designRoundedMatchesAppCSS(t *testing.T, design, root map[string]string) {
	t.Helper()
	want, ok := design["rounded.base"]
	if !ok {
		t.Fatal("DESIGN.md frontmatter has no rounded.base")
	}
	if got := root["--radius"]; !strings.EqualFold(got, want) {
		t.Errorf("rounded.base = %s in DESIGN.md, --radius = %s in app.css", want, got)
	}
}

// designTypographyMatchesAppCSS holds the documented type to the sheet. Body
// text is one declaration — the `font` shorthand on body — so the family, size
// and line height are checked as that one string; the mono stack is a
// font-family declaration the sheet states wherever it needs mono.
func designTypographyMatchesAppCSS(t *testing.T, design map[string]string, css string) {
	t.Helper()
	family, size := design["typography.body.fontfamily"], design["typography.body.fontsize"]
	if family == "" || size == "" {
		t.Fatal("DESIGN.md frontmatter has no typography.body font family and size")
	}
	lineHeight, ok := design["typography.body.lineheight"]
	if !ok {
		t.Fatal("DESIGN.md frontmatter has no typography.body.lineHeight")
	}
	want := fmt.Sprintf("font: %s/%s %s", size, lineHeight, family)
	if rule := cssRule(t, css, "body"); !strings.Contains(rule, want) {
		t.Errorf("body does not state DESIGN.md's typography.body (%q):\n%s", want, rule)
	}

	mono, ok := design["typography.mono.fontfamily"]
	if !ok {
		t.Fatal("DESIGN.md frontmatter has no typography.mono.fontFamily")
	}
	if !strings.Contains(css, "font-family: "+mono) {
		t.Errorf("app.css states no \"font-family: %s\" for DESIGN.md's mono stack", mono)
	}
}

// TestAppCSSFontSizesUseTheDocumentedScale proves the sheet's type scale is the
// one DESIGN.md lists: every font-size declaration is one of the sizes that
// section names, so a surface cannot invent a step between them. `inherit`
// passes because it states no size of its own.
func TestAppCSSFontSizesUseTheDocumentedScale(t *testing.T) {
	// The steps DESIGN.md's Typography section lists, plus the title token that
	// replaced the surface headings' literal 1.1rem.
	governed := map[string]bool{
		"0.7rem":            true,
		"0.75rem":           true,
		"0.8rem":            true,
		"0.85rem":           true,
		"0.875rem":          true,
		"0.9rem":            true,
		"1rem":              true,
		"var(--text-title)": true,
		"1.1rem":            true,
		"1.15rem":           true,
		"0.85em":            true,
		"inherit":           true,
	}

	declarations := cssDeclarations(servedStylesheet(t))
	if len(declarations) == 0 {
		t.Fatal("the declaration scan read nothing from the served sheet; the scale check would pass vacuously")
	}
	for _, decl := range declarations {
		if decl.property != "font-size" {
			continue
		}
		if !governed[decl.value] {
			t.Errorf("%s states font-size: %s, a step DESIGN.md's Typography section does not list", decl.selector, decl.value)
		}
	}
}

// paletteDefines reports whether any palette declares token.
func paletteDefines(palettes []colourPalette, token string) bool {
	return slices.ContainsFunc(palettes, func(p colourPalette) bool {
		_, ok := p.props[token]
		return ok
	})
}

// colourPalette is one custom-property block of the stylesheet.
type colourPalette struct {
	name  string
	props map[string]string
}

// colourPalettes returns the light :root block and the one inside
// @media (prefers-color-scheme: dark).
func colourPalettes(t *testing.T, css string) []colourPalette {
	t.Helper()
	lightCSS, darkCSS, ok := strings.Cut(css, "@media (prefers-color-scheme: dark)")
	if !ok {
		t.Fatal("app.css has no @media (prefers-color-scheme: dark) block")
	}
	return []colourPalette{
		{name: "light", props: customProperties(t, lightCSS, "light")},
		{name: "dark", props: customProperties(t, darkCSS, "dark")},
	}
}

// rootTokens returns the first :root block's custom properties with the sheet's
// comments stripped first. customProperties splits the block on ";" and cuts each
// segment at its first ":", so a comment between two declarations is read as part
// of the next token's name and hides it — --radius and --glyph-slot sit behind
// such a comment, and a gate that could not see them would pass by default.
func rootTokens(t *testing.T, css string) map[string]string {
	t.Helper()
	return customProperties(t, stripCSSComments(css), "light")
}

// customProperties returns the --name: value declarations of the first :root
// block in css, named palette in failure messages.
func customProperties(t *testing.T, css, palette string) map[string]string {
	t.Helper()
	i := strings.Index(css, ":root")
	if i < 0 {
		t.Fatalf("the %s palette has no :root block", palette)
	}
	block := css[i:]
	open, closing := strings.Index(block, "{"), strings.Index(block, "}")
	if open < 0 || closing < open {
		t.Fatalf("the %s :root block is not brace-delimited", palette)
	}
	props := make(map[string]string)
	for decl := range strings.SplitSeq(block[open+1:closing], ";") {
		name, value, ok := strings.Cut(decl, ":")
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		if !ok || !strings.HasPrefix(name, "--") {
			continue
		}
		props[name] = value
	}
	if len(props) == 0 {
		t.Fatalf("the %s :root block declares no custom properties", palette)
	}
	return props
}

// designFrontmatter parses DESIGN.md's YAML frontmatter into flat dotted keys —
// colors.bg, spacing.1, typography.body.fontsize — so one reader serves the four
// gates that hold the document to the sheet. The frontmatter is a page of
// scalars nested one or two levels deep, so a YAML dependency would be more
// machinery than the drift checks need. Keys come back lower cased and values
// unquoted but otherwise verbatim: a font stack's case is part of it, while the
// field names differ only in their camelCase spelling.
func designFrontmatter(t *testing.T) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "DESIGN.md"))
	if err != nil {
		t.Fatalf("read DESIGN.md: %v", err)
	}
	lines := strings.Split(string(raw), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		t.Fatal("DESIGN.md has no YAML frontmatter")
	}
	values := make(map[string]string)
	var path []string
	for _, line := range lines[1:] {
		trimmed := strings.TrimSpace(line)
		if trimmed == "---" {
			break
		}
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		key, value, ok := strings.Cut(trimmed, ":")
		if !ok {
			t.Fatalf("DESIGN.md frontmatter line %q is not a key: value pair", line)
		}
		depth := (len(line) - len(strings.TrimLeft(line, " "))) / 2
		if depth > len(path) {
			t.Fatalf("DESIGN.md frontmatter line %q is indented past its parent key", line)
		}
		path = append(path[:depth], strings.Trim(strings.TrimSpace(key), `"'`))
		value = strings.TrimSpace(value)
		if value == "" {
			// A mapping's own header line: it names a path, not a value.
			continue
		}
		values[strings.ToLower(strings.Join(path, "."))] = strings.Trim(value, `"'`)
	}
	if len(values) == 0 {
		t.Fatal("DESIGN.md frontmatter has no key: value pairs")
	}
	return values
}

// designColours returns the colors mapping of the frontmatter, keys without the
// leading --, so the palette gate can compare it with the dark :root block.
func designColours(t *testing.T) map[string]string {
	t.Helper()
	colours := make(map[string]string)
	for key, value := range designFrontmatter(t) {
		if name, ok := strings.CutPrefix(key, "colors."); ok {
			colours[name] = strings.ToLower(value)
		}
	}
	if len(colours) == 0 {
		t.Fatal("DESIGN.md frontmatter has no colors mapping")
	}
	return colours
}

// contrastRatio is the WCAG 2.1 contrast ratio between two opaque hex colours.
func contrastRatio(t *testing.T, a, b string) float64 {
	t.Helper()
	la, lb := relativeLuminance(t, a), relativeLuminance(t, b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// relativeLuminance is the WCAG 2.1 relative luminance of a #rgb or #rrggbb
// colour: linearised sRGB channels weighted for human sensitivity.
func relativeLuminance(t *testing.T, hex string) float64 {
	t.Helper()
	digits := strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(digits) == 3 {
		r, g, b := digits[0:1], digits[1:2], digits[2:3]
		digits = r + r + g + g + b + b
	}
	if len(digits) != 6 {
		t.Fatalf("colour %q is not #rgb or #rrggbb", hex)
	}
	var channels [3]uint8
	for i := range channels {
		v, err := strconv.ParseUint(digits[i*2:i*2+2], 16, 8)
		if err != nil {
			t.Fatalf("colour %q is not valid hex: %v", hex, err)
		}
		channels[i] = uint8(v)
	}
	return 0.2126*luminanceChannel(channels[0]) + 0.7152*luminanceChannel(channels[1]) + 0.0722*luminanceChannel(channels[2])
}

// luminanceChannel linearises one sRGB channel, WCAG 2.1's c/12.92 below
// 0.04045 and ((c+0.055)/1.055)^2.4 above it.
func luminanceChannel(v uint8) float64 {
	c := float64(v) / 255
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

// TestAppCSSDefinesLightDarkThemes proves the stylesheet is variable-driven and
// switches on prefers-color-scheme, with a responsive three-pane grid.
func TestAppCSSDefinesLightDarkThemes(t *testing.T) {
	rec := get(t, "/static/app.css")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "css") {
		t.Errorf("Content-Type = %q, want a css type", ct)
	}
	body := rec.Body.String()
	for _, want := range []string{
		":root",
		"@media (prefers-color-scheme: dark)",
		"--bg:",
		":focus-visible",
		"grid-template-columns",
		"@media (max-width: 48rem)",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("app.css missing %q", want)
		}
	}
}

// TestAppCSSSizesMessageHTMLFrame proves the stylesheet gives the sandboxed
// message iframe a usable height. Its opaque origin means no parent script can
// measure the frame, so a CSS height is the only thing keeping a long HTML
// message from clipping to the browser's default ~150px box.
func TestAppCSSSizesMessageHTMLFrame(t *testing.T) {
	rec := get(t, "/static/app.css")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	css := rec.Body.String()
	i := strings.Index(css, ".message-html")
	if i < 0 {
		t.Fatal("app.css has no .message-html rule to size the sandboxed message iframe")
	}
	rule := css[i:]
	if end := strings.Index(rule, "}"); end >= 0 {
		rule = rule[:end]
	}
	if !strings.Contains(rule, "height") {
		t.Errorf(".message-html rule sets no height; the sandboxed iframe would clip to the default box:\n%s", rule)
	}
}

// TestComposeScriptGuardsAgainstDoubleSubmit proves the compose script carries
// the in-flight guards: a successful send marks the form so a queued draft
// autosave cannot fire afterwards and re-save the sent message, and a draft
// request from an already-sent form is prevented.
func TestComposeScriptGuardsAgainstDoubleSubmit(t *testing.T) {
	rec := get(t, "/static/compose.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`"htmx:before:request"`,
		`"/compose/draft"`,
		`"/compose/send"`,
		`form.dataset.sent`,
		`event.preventDefault()`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("compose.js missing %q", want)
		}
	}
}

// TestKeyboardScriptBindsShortcuts proves the script targets the server-rendered
// markers and dispatches the events the rest of the page listens for. The
// behaviour itself needs a live browser; this pins the wiring that a browser
// relies on.
//
// It no longer names individual keys: which keys are dispatched and whether the
// help documents them are one question, and TestShortcutTableCoversTheDispatcher
// answers it from both sources. A hand-kept list beside that one would be the
// same drift in a new place. What stays here is what the coverage test does not
// look at — the DOM markers the script reads and the events it raises.
func TestKeyboardScriptBindsShortcuts(t *testing.T) {
	rec := get(t, "/static/keyboard.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`[data-message-row]`,
		`data-shortcut-action`,
		`"webmail:shortcut"`,
		`data-attention-submit`,
		`moveToAttention("reply-later")`,
		`moveToAttention("set-aside")`,
		`"webmail:selection-toggle"`,
		`"webmail:selection-clear"`,
		`[data-bulk-actions]`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("keyboard.js missing %q", want)
		}
	}
}

// TestKeyboardScriptMovesFocusToTheRowLink proves j/k carries DOM focus to the
// current row's message link, so a screen reader follows the cursor the way it
// follows any focused control and Enter activates a real target. The current row
// is marked with the .selected class alone: aria-selected is not supported on an
// ordinary table row, so the script must not write it.
func TestKeyboardScriptMovesFocusToTheRowLink(t *testing.T) {
	rec := get(t, "/static/keyboard.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()

	// select() is the only place the cursor moves, and it is what the j and k
	// cases call, so the link focus has to live there.
	selectAt := strings.Index(body, "function select(")
	drainAt := strings.Index(body, "function openSelected(")
	if selectAt < 0 || drainAt < selectAt {
		t.Fatalf("keyboard.js has no select() body to read")
	}
	selectBody := body[selectAt:drainAt]
	for _, want := range []string{
		`.message-link`,
		`.focus(`,
		`classList.toggle("selected"`,
		`scrollIntoView({ block: "nearest" })`,
	} {
		if !strings.Contains(selectBody, want) {
			t.Errorf("select() missing %q:\n%s", want, selectBody)
		}
	}
	if strings.Contains(body, `setAttribute("aria-selected"`) {
		t.Error("keyboard.js still sets aria-selected, which an ordinary table row does not support")
	}
}

// TestKeyboardScriptDrivesHelpDialogAndQuickFilter proves `?` drives the native
// <dialog id="keyboard-help"> rather than the <details> block v1.2 removed, that
// `/` reaches the quick filter ticket 01 added, and that the dialog is closed
// from its own close button, the backdrop and Esc without a hand-rolled trap.
func TestKeyboardScriptDrivesHelpDialogAndQuickFilter(t *testing.T) {
	rec := get(t, "/static/keyboard.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`getElementById("quick-filter-q")`,
		`getElementById("keyboard-help")`,
		`dialog.showModal()`,
		`dialog.close()`,
		`if (!focusQuickFilter()) return;`,
		`if (dialog && dialog.open) {`,
		`if (!clearSelection()) return;`,
		`if (!toggleHelp()) return;`,
		`event.target !== dialog`,
		`document.contains(target)`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("keyboard.js missing %q", want)
		}
	}
	// The native element owns the trap: no hand-rolled focus containment.
	if strings.Contains(body, ".keyboard-help") {
		t.Errorf("keyboard.js still targets the removed .keyboard-help details block")
	}
}

// TestKeyboardScriptOpensTheSearchPage proves Ctrl+K (and Meta+K on macOS)
// opens the dedicated search page. The binding has to be handled before the
// handler's modifier guard, which drops every other modified key, must not fire
// while the user is typing, and must leave the unmodified keys alone.
func TestKeyboardScriptOpensTheSearchPage(t *testing.T) {
	rec := get(t, "/static/keyboard.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()

	open := `window.location.assign("/mail/search");`
	openAt := strings.Index(body, open)
	if openAt < 0 {
		t.Fatalf("keyboard.js does not open /mail/search")
	}
	bindingAt := strings.Index(body, `(event.key === "k" || event.key === "K")`)
	if bindingAt < 0 || bindingAt > openAt {
		t.Fatalf("the Ctrl+K condition does not precede the navigation")
	}
	for _, want := range []string{
		`event.ctrlKey || event.metaKey`,
		`!event.shiftKey`,
		`event.key === "k"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("keyboard.js Ctrl+K binding missing %q", want)
		}
	}
	guard := `if (event.ctrlKey || event.metaKey || event.altKey) return;`
	guardAt := strings.Index(body, guard)
	if guardAt < 0 {
		t.Fatalf("keyboard.js lost the modifier guard %q", guard)
	}
	if openAt > guardAt {
		t.Error("Ctrl+K must be handled before the modifier guard, or it never fires")
	}
	// The search binding must not hijack the key while a field has focus; the
	// typing guard inside it is the same helper the rest of the handler uses.
	binding := body[bindingAt : openAt+len(open)]
	if !strings.Contains(binding, "isTyping(event.target)") {
		t.Error("Ctrl+K does not yield to a focused text field")
	}
}

// TestKeyboardScriptYieldsToOpenDialog proves the keydown handler stops before
// it dispatches any page shortcut while a modal is open — focus then sits on the
// dialog's Close button, which isTyping does not recognise — and that Esc
// dismisses the help dialog without first clearing the selection underneath it.
// The gate it pins is the page's shared dialog counter (static/dialog-guard.js),
// asked once per event rather than per branch, so a second modal needs no gate of
// its own. Both are pinned as source order, not just presence: the gate must
// precede the switch, and in the Escape branch the dialog close must precede the
// selection clear.
func TestKeyboardScriptYieldsToOpenDialog(t *testing.T) {
	rec := get(t, "/static/keyboard.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()

	gate := `if (dialogsActive() && key !== "Escape" && key !== "?") return;`
	gateAt := strings.Index(body, gate)
	if gateAt < 0 {
		t.Fatalf("keyboard.js missing the open-dialog gate %q", gate)
	}
	switchAt := strings.Index(body, `switch (key) {`)
	if switchAt < 0 {
		t.Fatal("keyboard.js has no key switch")
	}
	if gateAt > switchAt {
		t.Error("the open-dialog gate must run before the key switch, not inside it")
	}

	escAt := strings.Index(body, `case "Escape":`)
	if escAt < 0 {
		t.Fatal(`keyboard.js has no "Escape" case`)
	}
	escEnd := strings.Index(body[escAt:], `case "?":`)
	if escEnd < 0 {
		t.Fatal(`keyboard.js has no "?" case after "Escape"`)
	}
	esc := body[escAt : escAt+escEnd]
	closeAt := strings.Index(esc, `closeHelp();`)
	clearAt := strings.Index(esc, `clearSelection()`)
	if closeAt < 0 || clearAt < 0 {
		t.Fatalf("Escape branch must both close the help and clear the selection, got %q", esc)
	}
	if !strings.Contains(esc, `if (dialog && dialog.open) {`) {
		t.Error("Escape must branch on the dialog being open before it touches the selection")
	}
	if closeAt > clearAt {
		t.Error("Escape must close an open help dialog before it clears the selection")
	}
}

// keyboardCaseBlock returns the source of one `case "key":` block inside the
// keydown switch, from its label up to the next case label, so a test can assert
// the order of the calls inside it instead of merely that a name appears
// somewhere in the file.
func keyboardCaseBlock(t *testing.T, body, key string) string {
	t.Helper()
	label := "\n      case \"" + key + "\":"
	start := strings.Index(body, label)
	if start < 0 {
		t.Fatalf("keyboard.js has no %q case in the keydown switch", key)
	}
	rest := body[start+len(label):]
	end := strings.Index(rest, "\n      case ")
	if def := strings.Index(rest, "\n      default:"); def >= 0 && (end < 0 || def < end) {
		end = def
	}
	if end < 0 {
		t.Fatalf("the %q case runs past the end of the switch with no following case", key)
	}
	return rest[:end]
}

// TestKeyboardScriptEscapeLadderClosesTheOpenMessage proves the Escape case is a
// ladder whose rungs run in order: the help dialog, then the open message, then
// the selection. Closing the message must not clear the selection under it, and
// the rung must activate the message view's own server-rendered Back control
// rather than issuing a request of its own.
func TestKeyboardScriptEscapeLadderClosesTheOpenMessage(t *testing.T) {
	rec := get(t, "/static/keyboard.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	esc := keyboardCaseBlock(t, body, "Escape")

	helpAt := strings.Index(esc, `closeHelp();`)
	messageAt := strings.Index(esc, `closeMessage()`)
	clearAt := strings.Index(esc, `clearSelection()`)
	if helpAt < 0 || messageAt < 0 || clearAt < 0 {
		t.Fatalf("the Escape ladder must have all three rungs (help, message, selection), got %q", esc)
	}
	if messageAt > clearAt {
		t.Error("Escape must close the open message before it clears the selection")
	}
	if helpAt > messageAt {
		t.Error("Escape must close the help dialog before it closes the message")
	}

	// The rung activates the message view's own control; the file issues no
	// request of its own, so closing has one implementation.
	start := strings.Index(body, `function closeMessage()`)
	if start < 0 {
		t.Fatal("keyboard.js has no closeMessage() for the Escape ladder to reach")
	}
	send := strings.Index(body[start:], `function focusQuickFilter()`)
	if end := strings.Index(body[start:], `function activate(`); end >= 0 && (send < 0 || end < send) {
		send = end
	}
	if send < 0 {
		t.Fatal("no function follows closeMessage(), so its body cannot be delimited")
	}
	fn := body[start : start+send]
	for _, want := range []string{`#message-view .message-back`, `.click()`, `return true`} {
		if !strings.Contains(fn, want) {
			t.Errorf("closeMessage() missing %q:\n%s", want, fn)
		}
	}
	for _, banned := range []string{"fetch(", "XMLHttpRequest", "htmx.ajax"} {
		if strings.Contains(fn, banned) {
			t.Errorf("closeMessage() issues its own request (%q); it must activate the rendered control:\n%s", banned, fn)
		}
	}
}

// TestKeyboardScriptRefusesDestructiveKeysWhileOwned proves d, r and f all share
// one guard and consult it before they act, so a destructive key cannot fire at
// the page behind a dialog or at a half-written message; and that the guard
// leaves the key unprevented (it returns rather than breaking) and does not
// narrow the ordinary keys.
func TestKeyboardScriptRefusesDestructiveKeysWhileOwned(t *testing.T) {
	rec := get(t, "/static/keyboard.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()

	start := strings.Index(body, `function destructiveRefused()`)
	if start < 0 {
		t.Fatal("keyboard.js has no destructiveRefused() guard")
	}
	end := strings.Index(body[start:], `function helpDialog()`)
	if end < 0 {
		t.Fatal("no function follows destructiveRefused(), so its body cannot be delimited")
	}
	guard := body[start : start+end]
	for _, want := range []string{`if (dialogsActive()) return true;`, `getElementById("compose")`} {
		if !strings.Contains(guard, want) {
			t.Errorf("the destructive-key guard does not check %q:\n%s", want, guard)
		}
	}

	const refusal = `if (destructiveRefused()) return;`
	for _, tc := range []struct{ key, action string }{
		{"d", `activate("delete")`},
		{"r", `activate("reply")`},
		{"f", `activate("forward")`},
	} {
		block := keyboardCaseBlock(t, body, tc.key)
		guardAt := strings.Index(block, refusal)
		if guardAt < 0 {
			t.Errorf("case %q does not consult the shared guard (%q) before acting:\n%s", tc.key, refusal, block)
			continue
		}
		actAt := strings.Index(block, tc.action)
		if actAt < 0 {
			t.Errorf("case %q no longer calls %s:\n%s", tc.key, tc.action, block)
			continue
		}
		if guardAt > actAt {
			t.Errorf("case %q acts before it consults the guard:\n%s", tc.key, block)
		}
	}

	// Ordinary keys keep working on the same surfaces.
	for _, key := range []string{"j", "k", "o", "s", "x", ";", "/"} {
		if block := keyboardCaseBlock(t, body, key); strings.Contains(block, "destructiveRefused") {
			t.Errorf("case %q is guarded although it is not destructive:\n%s", key, block)
		}
	}
}

// TestKeyboardScriptSuppressesWhileTyping proves the keydown handler bails out
// while a text field is focused, so d/s cannot fire during composition.
func TestKeyboardScriptSuppressesWhileTyping(t *testing.T) {
	rec := get(t, "/static/keyboard.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`isTyping(event.target)`,
		`el.tagName === "INPUT"`,
		`el.tagName === "TEXTAREA"`,
		`el.isContentEditable`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("keyboard.js missing typing-suppression marker %q", want)
		}
	}
}

// TestAppCSSCalendarToolbarIsOneRow proves the toolbar is a three-column grid
// rather than a space-between flex row whose children drifted onto separate
// visual rows: the period nav, the view switcher and New event each own a
// column, and the phone-width override is two deliberate rows.
func TestAppCSSCalendarToolbarIsOneRow(t *testing.T) {
	css := servedStylesheet(t)
	banner := strings.Index(css, "/* == surface: calendar == */")
	if banner < 0 {
		t.Fatal("app.css has no /* == surface: calendar == */ banner")
	}
	if mobile := strings.Index(css, "/* == mobile shell == */"); mobile >= 0 && banner > mobile {
		t.Errorf("the calendar banner sits at offset %d, after the mobile shell section at %d; insert it beside the calendar rules", banner, mobile)
	}

	toolbar := cssRule(t, css, ".calendar-toolbar")
	for _, want := range []string{"display: grid", "grid-template-columns: auto auto 1fr", "align-items: center"} {
		if !strings.Contains(toolbar, want) {
			t.Errorf(".calendar-toolbar is missing %q:\n%s", want, toolbar)
		}
	}
	for _, unwanted := range []string{"space-between", "flex-wrap"} {
		if strings.Contains(toolbar, unwanted) {
			t.Errorf(".calendar-toolbar still spreads its parts with %q, which is what let them drift apart:\n%s", unwanted, toolbar)
		}
	}

	// Below 48rem the same grid keeps its two rows and only the legend, while it
	// is still rendered on this page, takes one of its own.
	const phoneHead = "\n  .calendar-toolbar {\n"
	_, rest, found := strings.Cut(css, phoneHead)
	if !found {
		t.Error("app.css has no phone-width .calendar-toolbar rule")
	} else if block, _, closed := strings.Cut(rest, "\n  }"); !closed {
		t.Errorf("the phone-width .calendar-toolbar rule is not terminated:\n%s", rest)
	} else if !strings.Contains(block, "grid-template-columns") {
		t.Errorf("the phone-width .calendar-toolbar rule does not lay out its own rows:\n%s", block)
	}
}

// TestAppCSSCalendarMicroLabelsDropLetterSpacing pins that the calendar's
// uppercase micro-labels no longer track their type out: the four overrides
// v1.1's review flagged are gone and no replacement tracking was added.
func TestAppCSSCalendarMicroLabelsDropLetterSpacing(t *testing.T) {
	css := servedStylesheet(t)
	for _, sel := range []string{
		".calendar-grid th",
		".calendar-hourgrid th",
		".calendar-day",
		".calendar-hourgrid .hourgrid-allday-label",
	} {
		if rule := cssRule(t, css, sel); strings.Contains(rule, "letter-spacing") {
			t.Errorf("%s still sets letter-spacing:\n%s", sel, rule)
		}
	}
}

// TestAppCSSCalendarEventColoursStayThirdParty proves the calendar keeps
// painting the colour CalDAV gives an event rather than remapping it onto the
// palette: both event-colour rules take the inline --dot property.
func TestAppCSSCalendarEventColoursStayThirdParty(t *testing.T) {
	css := servedStylesheet(t)
	if dot := cssRule(t, css, ".calendar .dot,\n.settings-calendars .dot"); !strings.Contains(dot, "background: var(--dot") {
		t.Errorf(".calendar .dot no longer paints the colour it is given:\n%s", dot)
	}
	if event := cssRule(t, css, ".grid-event"); !strings.Contains(event, "var(--dot") {
		t.Errorf(".grid-event no longer paints its event colour:\n%s", event)
	}
}

// TestAppCSSCalendarScopeUsesPaletteTokens proves the recurring-event scope
// strip paints from the shared palette instead of the raw amber it once
// hard-coded: it is a panel like the retry strip, not a new colour.
func TestAppCSSCalendarScopeUsesPaletteTokens(t *testing.T) {
	css := servedStylesheet(t)
	rule := cssRule(t, css, ".calendar-scope")
	for _, want := range []string{
		"background: var(--surface-muted)",
		"border: 1px solid var(--border)",
	} {
		if !strings.Contains(rule, want) {
			t.Errorf(".calendar-scope missing %q:\n%s", want, rule)
		}
	}
	for _, banned := range []string{"#f59e0b", "#"} {
		if strings.Contains(rule, banned) {
			t.Errorf(".calendar-scope still carries a raw colour (%q):\n%s", banned, rule)
		}
	}
}

// TestBaseIncludesCalendarAlarmsAsset proves the layout loads the open-tab
// calendar reminders script, which the calendar page's hidden reminder list
// depends on.
func TestBaseIncludesCalendarAlarmsAsset(t *testing.T) {
	rec := get(t, "/login")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if body := rec.Body.String(); !assetRef("src", "calendar-alarms.js").MatchString(body) {
		t.Errorf("layout missing the calendar-alarms.js script:\n%s", body)
	}
}

// TestCalendarAlarmsScriptWiresReminders proves the script targets the
// server-rendered markers and asks for permission through a real control. The
// consent control and the scheduling container are found independently, so the
// settings page can hold the first and the calendar only the second. The
// behaviour itself needs a live browser; this pins the wiring that browser
// depends on.
func TestCalendarAlarmsScriptWiresReminders(t *testing.T) {
	rec := get(t, "/static/calendar-alarms.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`[data-reminders]`,
		`[data-reminders-enable]`,
		`[data-reminders-state]`,
		`[data-reminders-list]`,
		`data-at`,
		`Notification.requestPermission()`,
		`new Notification(`,
		`htmx:after:swap`,
		`clearTimers()`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("calendar-alarms.js missing %q", want)
		}
	}
}

// TestCalendarAlarmsScriptNeverPostsAnEmptySchedule proves the scheduler reads
// the pending list before it posts: the settings page has the consent control
// but no alarms, and an empty schedule-alarms message would cancel the
// calendar's real one.
func TestCalendarAlarmsScriptNeverPostsAnEmptySchedule(t *testing.T) {
	body := get(t, "/static/calendar-alarms.js").Body.String()
	for _, want := range []string{
		"var alarms = currentAlarms(box);",
		"if (!alarms.length) return;",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("calendar-alarms.js does not guard the schedule post with %q", want)
		}
	}
	// Every message that posts a schedule is preceded by the guard in the same
	// function body, so the count has to stay one guard per post.
	if posted, guarded := strings.Count(body, `type: "schedule-alarms"`), strings.Count(body, "if (!alarms.length) return;"); posted != guarded {
		t.Errorf("schedule-alarms posts = %d, empty-list guards = %d; each post needs its own guard", posted, guarded)
	}
}

// TestBaseIncludesLiveRegions proves the shell carries the two live regions
// before any content changes, empty and outside #main, and loads ui.js: a
// screen reader only announces text inserted into a region that was already
// present, so where the regions sit in the document is the mechanism.
func TestBaseIncludesLiveRegions(t *testing.T) {
	body := get(t, "/login").Body.String()
	for _, want := range []string{
		`<div id="announce-polite" class="visually-hidden" role="status" aria-atomic="true"></div>`,
		`<div id="announce-assertive" class="visually-hidden" role="alert" aria-atomic="true"></div>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("layout missing %q:\n%s", want, body)
		}
	}
	for _, ref := range []*regexp.Regexp{assetRef("src", "ui.js"), assetRef("src", "selection.js")} {
		if !ref.MatchString(body) {
			t.Errorf("layout missing %v:\n%s", ref, body)
		}
	}
	polite := strings.Index(body, `id="announce-polite"`)
	main := strings.Index(body, `<main id="main"`)
	if polite < 0 || main < 0 || polite > main {
		t.Errorf("live regions are not before #main, so a swap of it could remove them:\n%s", body)
	}
}

// TestSelectionScriptCarriesTheSelectionState proves the script is wired to the
// server-rendered markers the list renders: the checked uid boxes, the bulk bar
// and its count, the polite live region, the two keyboard events, and the htmx
// settlement that re-checks the boxes a swap kept.
func TestSelectionScriptCarriesTheSelectionState(t *testing.T) {
	rec := get(t, "/static/selection.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`#bulk-form input[name='uid']`,
		`[data-bulk-actions]`,
		`[data-bulk-count]`,
		`[data-bulk-clear]`,
		`"announce-polite"`,
		`"webmail:selection-toggle"`,
		`"webmail:selection-clear"`,
		`"htmx:after:settle"`,
		`new Set()`,
		`getAttribute("data-folder")`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("selection.js missing %q", want)
		}
	}
	// The script updates the DOM and announces; it never posts.
	for _, banned := range []string{"fetch(", "XMLHttpRequest", "htmx.ajax"} {
		if strings.Contains(body, banned) {
			t.Errorf("selection.js issues its own request (%q); the form does that", banned)
		}
	}
}

// TestSelectionScriptKeysTheSetToTheFolder proves the script binds the selection
// to the folder it was made in (D14): a UID is only unique inside its mailbox, so
// the folder is recorded when the set becomes non-empty and a swap into a list
// for another folder clears the set before the count, the bar or a Flag can carry
// it over. Both halves are asserted by text, because dropping either turns the
// guard into a no-op.
func TestSelectionScriptKeysTheSetToTheFolder(t *testing.T) {
	body := get(t, "/static/selection.js").Body.String()

	for _, want := range []string{
		`getAttribute("data-folder")`,
		`if (selected.size === 0) folder = listFolder();`,
		`if (folder !== null && folder !== listFolder()) {`,
		`selected.clear();`,
		`folder = null;`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("selection.js does not bind the set to the folder (%q missing)", want)
		}
	}
	// The guard runs on both entry points: a checkbox change and an htmx settle.
	if got := strings.Count(body, "guard();"); got != 2 {
		t.Errorf("guard() called %d times, want 2 (on change and on htmx:after:settle)", got)
	}
}

// layoutPage renders the base layout around one surface fragment the way a plain
// page load does, so a test can read the chrome the layout owns. Which chrome a
// page gets is the layout's decision (internal/web/render.go), and "settings" is
// a bare surface that takes both bars. The sign-in page, the leave warning and an
// error page render through the same layout with neither, and are asserted where
// they are served.
func layoutPage(t *testing.T, surface string) string {
	t.Helper()
	ren, err := web.New(webmail.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	rec := httptest.NewRecorder()
	data := map[string]any{"Shortcuts": web.KeyboardShortcuts}
	if err := ren.RenderStatus(rec, httptest.NewRequest(http.MethodGet, "/"+surface, nil), http.StatusOK, surface, data); err != nil {
		t.Fatalf("render %q through the layout: %v", surface, err)
	}
	return rec.Body.String()
}

// TestBaseRendersOneConnectivityFooter proves every page with a mailbox behind it
// carries exactly one status footer, after </main> and outside every htmx target:
// the line reports on the swaps, so a swap of #main must not be able to remove
// it. The mode bar lives in that same footer (v1.9 ticket 05) and changes nothing
// about the invariant.
func TestBaseRendersOneConnectivityFooter(t *testing.T) {
	body := layoutPage(t, "settings")
	const open = `<footer class="app-footer">`
	const line = `<p id="connectivity" class="connectivity" role="status" aria-live="polite">Online</p>`
	if got := strings.Count(body, open); got != 1 {
		t.Fatalf("the status footer appears %d times, want exactly 1:\n%s", got, body)
	}
	if got := strings.Count(body, line); got != 1 {
		t.Fatalf("the connectivity line appears %d times, want exactly 1:\n%s", got, body)
	}
	mainEnd := strings.Index(body, "</main>")
	at := strings.Index(body, open)
	bodyEnd := strings.Index(body, "</body>")
	if mainEnd < 0 || at < mainEnd {
		t.Errorf("the footer is not after </main>, so a swap of #main could replace it:\n%s", body)
	}
	if bodyEnd >= 0 && at > bodyEnd {
		t.Errorf("the footer is outside <body>:\n%s", body)
	}
	closeAt := strings.Index(body[at:], "</footer>")
	if closeAt < 0 {
		t.Fatalf("the footer is not closed:\n%s", body)
	}
	node := body[at : at+closeAt]
	if !strings.Contains(node, line) {
		t.Errorf("the status footer lost its connectivity line:\n%s", node)
	}
	// No htmx attribute on the footer: it is not a target, and it makes no
	// request of its own.
	if strings.Contains(node, "hx-") {
		t.Errorf("the footer carries an htmx attribute, which would make it a target:\n%s", node)
	}
}

// TestUIScriptMirrorsConnectivity proves static/ui.js reads the browser's own
// connectivity and follows the two events it fires: the footer must not poll,
// fetch or reach an endpoint, since navigator.onLine already carries the state.
func TestUIScriptMirrorsConnectivity(t *testing.T) {
	rec := get(t, "/static/ui.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`region("connectivity")`,
		`navigator.onLine`,
		`addEventListener("online", showConnectivity)`,
		`addEventListener("offline", showConnectivity)`,
		`showConnectivity();`,
		`var ONLINE = "Online"`,
		`var OFFLINE = "Offline"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("ui.js missing %q", want)
		}
	}
	for _, banned := range []string{"setInterval", "setTimeout", "fetch(", "XMLHttpRequest", "htmx.ajax"} {
		if strings.Contains(body, banned) {
			t.Errorf("ui.js polls or requests (%q); the footer must not make network traffic", banned)
		}
	}
	// Writing only on a changed text is what keeps a page load silent: the
	// server already rendered "Online", so an unchanged write would re-announce
	// it through role="status" on every navigation.
	if !strings.Contains(body, `if ((status.textContent || "").trim() === text) return;`) {
		t.Error("ui.js rewrites the status text unconditionally; each page load would announce it again")
	}
}

// TestAppCSSPinsTheFooterToTheViewportBottom proves the footer is sticky to the
// viewport bottom (v1.10 ticket 03, the spec's recorded decision) and still
// painted from tokens: no layer, no shadow, so the mobile action bar stays the
// only *fixed* bottom layer. Sticky keeps the footer in flow and in paint order
// without a stacking context, which is why no z-index is added here. The words
// carry the state, so no colour of its own is needed.
func TestAppCSSPinsTheFooterToTheViewportBottom(t *testing.T) {
	css := servedStylesheet(t)
	footer := cssRule(t, css, ".app-footer")
	for _, want := range []string{
		"position: sticky",
		"bottom: 0",
		"border-top: 1px solid var(--border)",
		"background: var(--bg)",
		"color: var(--text-muted)",
		"font-size: 0.8rem",
		"env(safe-area-inset-bottom)",
	} {
		if !strings.Contains(footer, want) {
			t.Errorf(".app-footer rule missing %q:\n%s", want, footer)
		}
	}
	for _, banned := range []string{"z-index", "box-shadow", "inset:", "\n  top:"} {
		if strings.Contains(footer, banned) {
			t.Errorf(".app-footer declares %q; it takes no layer:\n%s", banned, footer)
		}
	}
	if line := cssRule(t, css, ".connectivity"); !strings.Contains(line, "margin: 0") {
		t.Errorf(".connectivity rule does not drop the paragraph margin:\n%s", line)
	}
}

// TestAppCSSShellFillsTheViewportAboveTheFooter proves the page shell is a
// viewport-height column whose content row stretches and whose last row is the
// footer, so a short page's footer comes to rest on the viewport bottom instead
// of under a 388-552px void, while a tall page scrolls normally past it. The
// layout is the whole answer: sticky alone would need a taller body to stick
// inside, and neither declaration adds a z-index (the sheet keeps exactly the
// three TestAppCSSDocumentsStackingOrder documents).
//
// Two declarations here are guards, not preferences. `min-height: 100dvh` must
// follow `min-height: 100vh` at the same weight: the vh value is the fallback for
// a browser without dvh, but a collapsing-chrome phone measures vh against the
// large viewport and leaves the page scrolled short. And `width: 100%` on #main
// is not redundant with `max-width`: in a column flex container the cross axis is
// horizontal, so #main's auto inline margins absorb the free space and
// align-items: stretch no longer applies — without the definite width the shell
// would collapse to fit-content instead of filling to --shell-measure.
func TestAppCSSShellFillsTheViewportAboveTheFooter(t *testing.T) {
	css := servedStylesheet(t)
	shell := cssRule(t, css, "body")
	for _, want := range []string{
		"display: flex",
		"flex-direction: column",
		"min-height: 100vh",
	} {
		if !strings.Contains(shell, want) {
			t.Errorf("body rule missing %q; the footer cannot reach the viewport bottom without it:\n%s", want, shell)
		}
	}
	fallback, dynamic := strings.Index(shell, "min-height: 100vh"), strings.Index(shell, "min-height: 100dvh")
	switch {
	case fallback < 0 || dynamic < 0:
		t.Errorf("body rule does not declare both min-height: 100vh and min-height: 100dvh:\n%s", shell)
	case dynamic < fallback:
		t.Errorf("body rule declares min-height: 100dvh before the 100vh fallback; a browser without dvh would win nothing:\n%s", shell)
	}
	main := cssRule(t, css, "#main")
	for _, want := range []string{"flex: 1 0 auto", "width: 100%", "max-width: var(--shell-measure)", "margin-inline: auto"} {
		if !strings.Contains(main, want) {
			t.Errorf("#main rule missing %q:\n%s", want, main)
		}
	}
	if strings.Contains(shell, "z-index") || strings.Contains(main, "z-index") {
		t.Error("the shell or the content row declares a z-index; the pin needs no layer")
	}
}

// TestUIScriptMarksTheSwapTargetBusy proves static/ui.js announces a swap in
// progress: the element htmx is about to replace is the request's target, so it
// carries aria-busy="true" from before:request and loses it on every way the
// request can end. Without the release on a failed request the region would stay
// busy — and a busy live region defers its announcements — so an error would go
// unannounced.
func TestUIScriptMarksTheSwapTargetBusy(t *testing.T) {
	rec := get(t, "/static/ui.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`addEventListener("htmx:before:request"`,
		`addEventListener("htmx:after:settle"`,
		`addEventListener("htmx:responseError"`,
		`addEventListener("htmx:sendError"`,
		`event.detail && event.detail.target`,
		`setAttribute("aria-busy", "true")`,
		`removeAttribute("aria-busy")`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("ui.js missing %q", want)
		}
	}
	// One marker per event: the request that starts it, the settle that ends it,
	// and the two failures that end it without a settle.
	if got := strings.Count(body, "markBusy(event.detail"); got != 1 {
		t.Errorf("ui.js marks the swap target busy on %d events, want 1 (htmx:before:request)", got)
	}
	if got := strings.Count(body, "clearBusy(event.detail"); got != 3 {
		t.Errorf("ui.js releases the busy marker on %d events, want 3 (settle, responseError, sendError)", got)
	}
}

// TestUIScriptFocusesTheMarkedTarget proves the post-swap focus helper honours
// an explicit data-focus-target before falling back to the first heading: the
// message list and search results have no heading of their own, and focusing
// #main from them would send the reader back to the top of the page.
func TestUIScriptFocusesTheMarkedTarget(t *testing.T) {
	rec := get(t, "/static/ui.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`marker.querySelector("[data-focus-target]")`,
		`marker.matches("[data-focus-target]")`,
		`marker.querySelector("h1, h2, h3")`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("ui.js focus target resolution missing %q", want)
		}
	}
}

// TestGlyphIconsAreServed proves the two message-list glyphs (v1.9 ticket 02) are
// in the embedded static tree at the paths the sheet masks in. An SVG the
// stylesheet references but the server does not serve would leave every flagged
// and attached row blank, and the stylesheet would be the only hint.
func TestGlyphIconsAreServed(t *testing.T) {
	css := servedStylesheet(t)
	for _, name := range []string{"icon-flag", "icon-attachment"} {
		target := "/static/icons/" + name + ".svg"
		if !strings.Contains(css, `url("`+target+`")`) {
			t.Errorf("app.css does not mask in %s", target)
		}
		rec := get(t, target)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", target, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "image/svg+xml") {
			t.Errorf("%s served as %q, want image/svg+xml", target, ct)
		}
		if !strings.Contains(rec.Body.String(), "<svg") {
			t.Errorf("%s is not an SVG document", target)
		}
	}
}

// TestSessionMenuScriptClosesTheMenuOnEscape proves the app bar's session menu
// (v2.0 ticket 08b) ships the two things a native <details> does not do itself:
// an Escape that closes it and returns focus to the control that opened it, and an
// aria-expanded that follows the disclosure's own `open`. The script is loaded by
// the layout, served, and claims the key before the mailbox's ladder sees it — an
// open menu is the topmost thing on screen, so the page under it must not also act
// on that Escape.
func TestSessionMenuScriptClosesTheMenuOnEscape(t *testing.T) {
	if body := get(t, "/login").Body.String(); !assetRef("src", "session-menu.js").MatchString(body) {
		t.Errorf("the layout does not load the session menu's script:\n%s", body)
	}
	rec := get(t, "/static/session-menu.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /static/session-menu.js status = %d, want 200", rec.Code)
	}
	script := rec.Body.String()
	for _, want := range []string{
		`".app-bar-menu"`,
		`event.key !== "Escape"`,
		`event.stopPropagation()`,
		`details.open = false`,
		`summary.focus()`,
		`setAttribute("aria-expanded", "true")`,
		`setAttribute("aria-expanded", "false")`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("session-menu.js missing %q", want)
		}
	}
	if strings.Contains(script, "setTimeout") || strings.Contains(script, "fetch(") {
		t.Error("session-menu.js starts a timer or a request; the menu is a disclosure, not a network path")
	}
}

// TestSessionMenuGlyphIsServed proves the menu's session control draws a glyph
// the embedded tree actually serves: the summary paints an icon only through the
// sheet's mask, so an SVG the server does not have would leave the control an
// empty box on every phone.
func TestSessionMenuGlyphIsServed(t *testing.T) {
	const target = "/static/icons/icon-account.svg"
	css := servedStylesheet(t)
	phone := cssRuleInMedia(t, css, "(max-width: 44rem)", ".app-bar-menu-glyph")
	if !strings.Contains(phone, `url("`+target+`")`) {
		t.Errorf("the phone's session control does not mask in %s:\n%s", target, phone)
	}
	rec := get(t, target)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s status = %d, want 200", target, rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "image/svg+xml") {
		t.Errorf("%s served as %q, want image/svg+xml", target, ct)
	}
	svg := rec.Body.String()
	if !strings.Contains(svg, "<svg") || !strings.Contains(svg, `stroke="#000"`) || strings.Contains(svg, `fill="#000"`) {
		t.Errorf("%s is not a stroke icon from the same family as the list's glyphs:\n%s", target, svg)
	}
}

// TestActionGlyphIconsAreServed proves the reader's action glyphs (v1.9 ticket
// 04) are in the embedded static tree at the paths the sheet masks in. The three
// are stroke icons from the same family as the list's state glyphs: a filled
// glyph would read as a state mark, so each must paint with a stroke and no fill.
func TestActionGlyphIconsAreServed(t *testing.T) {
	css := servedStylesheet(t)
	for _, name := range []string{"icon-reply", "icon-reply-all", "icon-forward"} {
		target := "/static/icons/" + name + ".svg"
		if !strings.Contains(css, `url("`+target+`")`) {
			t.Errorf("app.css does not mask in %s", target)
		}
		rec := get(t, target)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", target, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "image/svg+xml") {
			t.Errorf("%s served as %q, want image/svg+xml", target, ct)
		}
		svg := rec.Body.String()
		if !strings.Contains(svg, "<svg") {
			t.Errorf("%s is not an SVG document", target)
		}
		if !strings.Contains(svg, `stroke="#000"`) || strings.Contains(svg, `fill="#000"`) {
			t.Errorf("%s is not a stroke glyph:\n%s", target, svg)
		}
	}
}
