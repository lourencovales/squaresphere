package server_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// controlScaleRule returns the selector group of the shared control scale: the
// rule that gives `button` its height, which is the rule an anchor-button has to
// share for the two to resolve to one box.
func controlScaleRule(t *testing.T, css string) (selector string, body []cssDeclaration) {
	t.Helper()
	for _, decl := range cssDeclarations(css) {
		if decl.property != "min-height" || decl.value != "var(--control-height)" {
			continue
		}
		if !slices.Contains(selectorBranches(decl.selector), "button") {
			continue
		}
		if !strings.Contains(decl.selector, "a:where(") {
			continue
		}
		return decl.selector, declarationsOf(css, decl.selector)
	}
	t.Fatalf("app.css has no shared control scale that states one min-height for `button` and for anchor-buttons")
	return "", nil
}

// controlScaleSelector returns just the selector group of the shared control
// scale, for the surfaces that assert they are covered by it.
func controlScaleSelector(t *testing.T, css string) string {
	t.Helper()
	selector, _ := controlScaleRule(t, css)
	return selector
}

// selectorBranches splits a selector group into its trimmed members, ignoring the
// commas inside a `:where()` argument.
func selectorBranches(selector string) []string {
	var (
		branches []string
		depth    int
		start    int
	)
	for i, r := range selector {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				branches = append(branches, strings.TrimSpace(selector[start:i]))
				start = i + 1
			}
		}
	}
	return append(branches, strings.TrimSpace(selector[start:]))
}

// ruleBody returns the declarations of the rule whose selector normalises to
// selector, so a selector group wrapped across lines is still one rule to read.
func ruleBody(t *testing.T, css, selector string) string {
	t.Helper()
	body, ok := ruleBodyIn(css, selector)
	if !ok {
		t.Fatalf("app.css has no %q rule", selector)
	}
	return body
}

// ruleBodyIn is ruleBody without the failure, for a search that walks several
// blocks before it knows which one holds the rule.
func ruleBodyIn(css, selector string) (string, bool) {
	quoted := strings.ReplaceAll(regexp.QuoteMeta(strings.Join(strings.Fields(selector), " ")), " ", `\s+`)
	loc := regexp.MustCompile(quoted).FindStringIndex(css)
	if loc == nil {
		return "", false
	}
	var lines []string
	for _, line := range strings.Split(css[loc[1]:], "\n") {
		if strings.TrimSpace(line) == "}" {
			break
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n"), true
}

// phoneRuleBody returns the declarations of selector's rule inside the one width
// query, wherever the query states it.
func phoneRuleBody(t *testing.T, css, selector string) string {
	t.Helper()
	const media = "@media (max-width: 48rem) {"
	for rest := css; ; {
		i := strings.Index(rest, media)
		if i < 0 {
			t.Fatalf("app.css has no 48rem query declaring %q", selector)
		}
		block, tail, ok := bracedBlock(rest[i+len(media):])
		if !ok {
			t.Fatal("the 48rem query is not terminated")
		}
		if body, found := ruleBodyIn(block, selector); found {
			return body
		}
		rest = tail
	}
}

// declarationsOf returns every declaration stated under one selector group.
func declarationsOf(css, selector string) []cssDeclaration {
	var out []cssDeclaration
	for _, decl := range cssDeclarations(css) {
		if decl.selector == selector {
			out = append(out, decl)
		}
	}
	return out
}

// anchorButtonClasses returns the button classes the templates put on anchors —
// the DOM half of the relationship the control scale has to answer.
func anchorButtonClasses(t *testing.T) []string {
	t.Helper()
	anchor := regexp.MustCompile(`<a\b[^>]*\bclass="([^"]*)"`)
	matches := regexp.MustCompile(`^btn-(primary|secondary|danger)$|^mail-search-link$`)
	var classes []string
	err := filepath.Walk("../../templates", func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".html") {
			return err
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range anchor.FindAllStringSubmatch(string(body), -1) {
			for _, class := range strings.Fields(m[1]) {
				if matches.MatchString(class) && !slices.Contains(classes, class) {
					classes = append(classes, class)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("reading templates: %v", err)
	}
	if len(classes) == 0 {
		t.Fatal("no anchor carries a button class in the templates; the scan read nothing")
	}
	return classes
}

// TestAppCSSControlScaleIsOneBoxForButtonsAndAnchors proves the one primitive:
// the rule that sizes a native button sizes an anchor-button too, so a variant's
// box cannot be the property of the element that happens to carry it. The
// classes are read from the templates, so a new anchor-button is covered without
// anyone remembering to repair it on its surface, and the touch step is proved
// on the same group so a phone target is a property of the scale as well.
func TestAppCSSControlScaleIsOneBoxForButtonsAndAnchors(t *testing.T) {
	css := servedStylesheet(t)
	scale, body := controlScaleRule(t, css)

	want := map[string]string{
		"padding": "var(--control-pad-block) var(--control-pad-inline)",
		"font":    "inherit",
	}
	stated := make(map[string]string, len(body))
	for _, decl := range body {
		stated[decl.property] = decl.value
	}
	for property, value := range want {
		if stated[property] != value {
			t.Errorf("the control scale states %s: %q, want %q:\n%s", property, stated[property], value, scale)
		}
	}

	anchorBranch := ""
	for _, branch := range selectorBranches(scale) {
		if strings.HasPrefix(branch, "a:") {
			anchorBranch = branch
		}
	}
	for _, class := range anchorButtonClasses(t) {
		if !strings.Contains(anchorBranch, "."+class) {
			t.Errorf("an anchor carries %q but the control scale's anchor branch does not match it, so that link resolves to its text height instead of the button's box:\n%s", class, anchorBranch)
		}
	}

	// The scale's second step is stated on the same group, so an anchor-button is
	// a thumb target on a phone for the same reason a button is.
	touch := phoneRuleBody(t, css, scale)
	if !strings.Contains(touch, "min-height: var(--control-height-touch)") {
		t.Errorf("the phone's touch step does not reach the anchor-buttons the compact step covers:\n%s", touch)
	}
}

// TestAppCSSNoSurfaceRepairsAnAnchorButtonBox is the other half of the same
// invariant: no rule of the form `a.btn-x`, which is how a surface used to patch
// one anchor at a time, states a box. If this fails, a variant is incomplete.
func TestAppCSSNoSurfaceRepairsAnAnchorButtonBox(t *testing.T) {
	css := servedStylesheet(t)
	repair := regexp.MustCompile(`(^|[\s,>+~])a\.(btn-|mail-search-link)`)
	for _, decl := range cssDeclarations(css) {
		if !repair.MatchString(decl.selector) {
			continue
		}
		if decl.property == "min-height" || strings.HasPrefix(decl.property, "padding") {
			t.Errorf("%q states its own %s; the shared control scale owns an anchor-button's box, and a surface that restates it is the repair this primitive replaced", decl.selector, decl.property)
		}
	}
}

// TestAppCSSButtonVariantsAreComplete proves each variant is standalone: an
// anchor wearing one gets fill, edge, ink and radius from the variant alone, so
// no surface has to remember that an anchor needs painting as well as sizing.
func TestAppCSSButtonVariantsAreComplete(t *testing.T) {
	css := servedStylesheet(t)
	for _, variant := range []string{".btn-primary", ".btn-secondary", ".btn-danger"} {
		stated := make(map[string]string)
		for _, decl := range cssDeclarations(css) {
			if decl.selector == variant {
				stated[decl.property] = decl.value
			}
		}
		for _, property := range []string{"background", "border", "color", "border-radius"} {
			value, ok := stated[property]
			if !ok || (value != "transparent" && !strings.Contains(value, "var(--")) {
				t.Errorf("%s does not state a %s from a token on its own; an anchor carrying it would paint half a control: %q", variant, property, value)
			}
		}
	}
}

// TestAppCSSFocusIsOnlyTheRing keeps the ring's yellow doing one job: `focus` is
// the focus ring's ink and nothing else, so an advisory can never borrow it.
func TestAppCSSFocusIsOnlyTheRing(t *testing.T) {
	css := servedStylesheet(t)
	for _, decl := range cssDeclarations(css) {
		if !strings.Contains(decl.value, "var(--focus)") {
			continue
		}
		if !strings.Contains(decl.selector, ":focus") {
			t.Errorf("%q consumes var(--focus) as %s; the token belongs to the focus ring alone:\n%s: %s", decl.selector, decl.property, decl.selector, decl.value)
		}
	}
}

// TestAppCSSWarningsAreAdvisories checks the calendar's warning message the way
// a reader meets it: not the ring's ink, and legible against the surface it is
// drawn on. The palette has no warning token, so the advisory takes the metadata
// tone the sheet's other advisories use, and the measurement is asserted rather
// than trusted.
func TestAppCSSWarningsAreAdvisories(t *testing.T) {
	css := servedStylesheet(t)
	warning := cssRule(t, css, ".calendar-warning")
	if strings.Contains(warning, "--focus") {
		t.Errorf(".calendar-warning paints itself with the focus ring's yellow:\n%s", warning)
	}
	ink := tokenIn(t, warning, "color")
	assertContrast(t, css, ink, "--surface", 4.5)

	// The two advisories the sheet already had use the same tone, so the warning
	// is not a second language for the same kind of message.
	for _, advisory := range []string{".filters-warning", ".calendar-unavailable"} {
		inked := slices.ContainsFunc(cssDeclarations(css), func(decl cssDeclaration) bool {
			return strings.Contains(decl.selector, advisory) && decl.property == "color" && decl.value == "var("+ink+")"
		})
		if !inked {
			t.Errorf("%s and .calendar-warning do not share one advisory ink", advisory)
		}
	}
}

// TestAppCSSOutsideMonthCellsAreNotDimmed proves an outside-month cell is told by
// its ink and its surface rather than by a container fade: an `opacity` on the
// cell dims the date, the titles, the links and the edges by the same factor,
// which is a contrast defect rather than a state.
func TestAppCSSOutsideMonthCellsAreNotDimmed(t *testing.T) {
	css := servedStylesheet(t)
	for _, decl := range cssDeclarations(css) {
		if strings.Contains(decl.selector, ".calendar-cell.outside") && decl.property == "opacity" {
			t.Errorf("%q fades the whole cell with opacity: %s; state the ink and the surface instead", decl.selector, decl.value)
		}
	}

	outside := cssRuleBody(t, css, ".calendar-cell.outside")
	ink := tokenIn(t, outside, "color")
	background := "--surface"
	if strings.Contains(outside, "background:") {
		background = tokenIn(t, outside, "background")
	}
	assertContrast(t, css, ink, background, 4.5)
}

// tokenIn returns the token a declaration of property names, e.g. `color:
// var(--text-muted)` yields "--text-muted".
func tokenIn(t *testing.T, rule, property string) string {
	t.Helper()
	for _, line := range strings.Split(rule, "\n") {
		name, value, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(name) != property {
			continue
		}
		value = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(value), ";"))
		start := strings.Index(value, "var(")
		if start < 0 {
			t.Fatalf("%s is %q, not a token", property, value)
		}
		end := strings.Index(value[start:], ")")
		if end < 0 {
			t.Fatalf("%s is %q, an unterminated var()", property, value)
		}
		return value[start+len("var(") : start+end]
	}
	t.Fatalf("the rule states no %s:\n%s", property, rule)
	return ""
}

// assertContrast proves a token pair clears ratio in both palettes, read from the
// sheet's own declarations rather than from copied hex values.
func assertContrast(t *testing.T, css, ink, background string, want float64) {
	t.Helper()
	for _, palette := range []struct {
		name       string
		ink, bg    string
		inkIsFirst bool
	}{
		{name: "light"},
		{name: "dark", inkIsFirst: true},
	} {
		palette.ink = tokenValue(t, css, ink, palette.inkIsFirst)
		palette.bg = tokenValue(t, css, background, palette.inkIsFirst)
		got := contrastRatio(t, palette.ink, palette.bg)
		if got < want {
			t.Errorf("%s: %s (%s) on %s (%s) measures %.2f:1, under %.1f:1", palette.name, ink, palette.ink, background, palette.bg, got, want)
		}
	}
}

// tokenValue returns the first (light) or second (dark) declaration of a colour
// token, which is the order the two palettes are declared in.
func tokenValue(t *testing.T, css, token string, dark bool) string {
	t.Helper()
	values := regexp.MustCompile(regexp.QuoteMeta(token)+`:\s*(#[0-9a-fA-F]{6})`).FindAllStringSubmatch(stripCSSComments(css), -1)
	want := 0
	if dark {
		want = 1
	}
	if len(values) <= want {
		t.Fatalf("app.css declares %s %d times, so the %s palette has no value for it", token, len(values), map[bool]string{false: "light", true: "dark"}[dark])
	}
	return values[want][1]
}
