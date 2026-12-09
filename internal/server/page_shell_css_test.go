package server_test

import (
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere"
)

// TestAppCSSTitlesShareOneStep proves every surface title is the same size step:
// one token on :root, consumed by each title rule, so no page falls back to the
// browser's default h1 and reads two-thirds the size of the page beside it.
func TestAppCSSTitlesShareOneStep(t *testing.T) {
	css := servedStylesheet(t)

	root := cssRule(t, css, ":root")
	if got := strings.Count(root, "--text-title:"); got != 1 {
		t.Fatalf(":root declares --text-title %d times, want exactly one:\n%s", got, root)
	}

	// The search page's heading is a row of the page column, not a child of a
	// toolbar panel, so it carries its own rule; the surface names the same step.
	// .error is a bare section rather than a page column, so it names the step
	// directly too: there is no .page wrapper for it to inherit from.
	// The settings page's two heading-groups are section titles inside one page,
	// so they consume the same step as the page title above them: left to the
	// browser's h2 they read two-thirds larger than it.
	for _, sel := range []string{".page h1", ".folder-pane h1", ".search-toolbar h1", ".calendar h1", ".login h1", ".error h1", "#compose-title", ".settings-identities h2,\n.settings-reminders h2"} {
		rule := cssRule(t, css, sel)
		if !strings.Contains(rule, "font-size: var(--text-title)") {
			t.Errorf("%s does not consume the shared title step:\n%s", sel, rule)
		}
	}
}

// TestAppCSSPhoneKeepsTheTitleStep proves neither title rule restates the step
// at the breakpoint: the mailbox band's heading takes --text-title once, in the
// desktop sheet, and the phone query only narrows the row it sits on. A title
// TestAppCSSPhoneKeepsTheTitleStep proves neither title rule restates the step
// at the breakpoint: the sidebar's folder heading takes --text-title once, in the
// desktop sheet, and the phone query only puts it on the chip strip's row. A
// title that changes size at the breakpoint is a second step the grammar does not
// have.
func TestAppCSSPhoneKeepsTheTitleStep(t *testing.T) {
	css := servedStylesheet(t)
	phone := phoneRule(t, css, ".folder-pane")
	if strings.Contains(phone, "font-size:") {
		t.Errorf("the phone folder rule states a font size, so the shared title step is restated at the breakpoint:\n%s", phone)
	}
	strip := phoneRule(t, css, ".folder-pane h1")
	if strings.Contains(strip, "font-size:") {
		t.Errorf("the phone heading rule states a font size, so the shared title step is restated at the breakpoint:\n%s", strip)
	}
	if strings.Count(css, "\n.folder-pane h1 {\n") != 1 {
		t.Error("the mailbox heading is declared more than once, so the title step has two homes")
	}
}

// TestAppCSSPanelIsOneRule proves the panel chrome is decided once: the four
// token-based declarations live on .panel, and the form surfaces that used to
// restate them name the class instead, so the paint cannot drift surface by
// surface. The panel opens no stacking level and no positioning context.
func TestAppCSSPanelIsOneRule(t *testing.T) {
	css := servedStylesheet(t)

	panel := cssRule(t, css, ".panel")
	for _, want := range []string{
		"background: var(--surface)",
		"border: 1px solid var(--border)",
		"border-radius: var(--radius)",
		"padding: var(--space-3)",
	} {
		if !strings.Contains(panel, want) {
			t.Errorf(".panel is missing %q:\n%s", want, panel)
		}
	}
	for _, banned := range []string{"z-index:", "position:"} {
		if strings.Contains(panel, banned) {
			t.Errorf(".panel opens a %q the grammar does not have:\n%s", banned, panel)
		}
	}

	// The surfaces keep their own layout declarations; only paint and inner
	// padding moved to .panel, so each of these rules states none of them. The
	// three surfaces that keep an inset of their own say why: a settings section
	// needs room for its legend, and the mailbox's toolbar and panes take the
	// compact --space-2 step so mailbox density survives the panel's paint.
	for _, surface := range []struct {
		selector string
		// inset is the argument for the padding override this rule states; empty
		// when the rule must state none.
		inset string
	}{
		{selector: ".search-form"},
		{selector: ".contact-form,\n.contacts-list"},
		{
			selector: ".settings fieldset",
			inset:    "a settings section is a fieldset whose legend sits on the panel's edge, so it keeps the inset the legend needs",
		},
		{
			selector: ".folder-pane,\n.mail-pane",
			inset:    "the two panes keep the compact --space-2 inset so the subject lane keeps its measure inside the flexible column",
		},
	} {
		rule := cssRule(t, css, surface.selector)
		for _, banned := range []string{"background:", "border:", "border-radius:"} {
			if strings.Contains(rule, banned) {
				t.Errorf("%s restates %q the shared .panel rule owns:\n%s", surface.selector, banned, rule)
			}
		}
		switch {
		case surface.inset == "" && strings.Contains(rule, "padding:"):
			t.Errorf("%s restates \"padding:\" the shared .panel rule owns:\n%s", surface.selector, rule)
		case surface.inset != "":
			if !strings.Contains(rule, "padding:") {
				t.Errorf("%s claims a padding override (%s) but states none", surface.selector, surface.inset)
			}
		}
	}
}

// pageShellPartials maps each surface that paints a panel to the class attribute
// its template must carry. The mailbox's page wrapper is the shell itself, so it
// takes no panel — but the app bar and the two panes inside it do, each naming
// the shared class instead of restating the paint. The calendar page has no form
// surface of its own — its event form is a sub-view of the grid — so it takes no
// panel class; login is painted by .login and is the one route the shared rule
// must not double-paint.
func pageShellPartials() map[string][]string {
	return map[string][]string{
		"partials/mail.html":     {`class="folder-pane panel"`, `class="mail-pane panel"`},
		"partials/search.html":   {`class="search-form panel"`},
		"partials/settings.html": {`<fieldset class="panel">`, `class="settings-identity panel"`, `class="settings-reminders panel"`},
		"partials/contacts.html": {`class="contact-form panel"`, `class="contacts-list panel"`},
		"partials/compose.html":  {`class="compose panel"`, `class="compose compose-sent panel"`},
	}
}

// TestPageShellTemplatesNameThePanel proves each form surface's template names
// the shared class rather than relying on a per-surface paint rule, so the rule
// the stylesheet declares is the rule the page actually uses. The search page's
// heading stays out of a toolbar panel for the same reason.
func TestPageShellTemplatesNameThePanel(t *testing.T) {
	for name, wants := range pageShellPartials() {
		partial, err := fs.ReadFile(squaresphere.Templates(), name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		for _, want := range wants {
			if !strings.Contains(string(partial), want) {
				t.Errorf("%s does not carry %s", name, want)
			}
		}
	}

	// The search page's heading is a row of the page column, not a child of a
	// panel: the bar carries .search-toolbar alone. The list column's control row
	// there would put the mailbox's own controls on a surface that is not the
	// mailbox, and its panel would inset the heading twice.
	search, err := fs.ReadFile(squaresphere.Templates(), "partials/search.html")
	if err != nil {
		t.Fatalf("read partials/search.html: %v", err)
	}
	if strings.Contains(string(search), "list-controls") {
		t.Errorf("the search page's bar carries the mailbox's control row:\n%s", search)
	}

	login, err := fs.ReadFile(squaresphere.Templates(), "partials/login.html")
	if err != nil {
		t.Fatalf("read partials/login.html: %v", err)
	}
	if !strings.Contains(string(login), `class="login"`) {
		t.Error("the login page no longer renders its own panel class")
	}
	if strings.Contains(string(login), "panel") {
		t.Errorf("the login page carries the shared panel class as well as .login, so the card is painted twice:\n%s", login)
	}
}

// TestPageShellPutsTheBackLinkAboveTheHeading proves the one way back to the
// mailbox is the first row of every page it appears on, above that surface's
// heading, so it is the first stop in the tab order rather than a link the
// heading pushes aside. Compose's own exit link is ticket 07's criterion.
func TestNoSurfaceCarriesASectionBackLink(t *testing.T) {
	for _, name := range []string{
		"partials/search.html",
		"partials/calendar.html",
		"partials/settings.html",
		"partials/contacts.html",
		"partials/compose.html",
	} {
		partial, err := fs.ReadFile(squaresphere.Templates(), name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		body := string(partial)
		if strings.Contains(body, "section-back") {
			t.Errorf("%s still carries a .section-back link, so the surface offers a second way to /mail beside the app bar's own Mail link", name)
		}
		if strings.Contains(body, "search-back") {
			t.Errorf("%s still uses the retired .search-back class", name)
		}
	}
}

// retiredFieldClasses are the seven per-surface field-layout classes the shared
// .field row replaced. They are gone from the sheet rather than aliased: an
// alias leaves two spellings of one concept for the template scan to special-case.
var retiredFieldClasses = []string{
	"login-field",
	"settings-field",
	"contact-field",
	"filters-field",
	"compose-field",
	"calendar-field",
	"search-field",
}

// fieldClassSelector reports whether the sheet styles class as a selector, and
// returns the selector text it matched. The match is selector-boundary aware —
// a class token followed by a delimiter from the CSS grammar or a rule's own
// opening — so `.settings-field-error`, a distinct error-message node that is
// kept, does not read as a `.settings-field` hit.
func fieldClassSelector(css, class string) (string, bool) {
	needle := "." + class
	for i := 0; ; {
		at := strings.Index(css[i:], needle)
		if at < 0 {
			return "", false
		}
		end := i + at + len(needle)
		if end < len(css) && strings.ContainsRune(" \t\n,{:.(>+~*[", rune(css[end])) {
			return classSelectorAt(css, i+at), true
		}
		i = end
	}
}

// classSelectorAt returns the whole selector a class match at offset sits in:
// the text from the previous rule boundary to the rule's opening brace, so a
// failure names a selector the reader can find in the sheet.
func classSelectorAt(css string, at int) string {
	start := strings.LastIndexAny(css[:at], "}\n") + 1
	if open := strings.Index(css[at:], " {"); open >= 0 {
		return strings.TrimSpace(css[start : at+open])
	}
	return strings.TrimSpace(css[start:min(at+40, len(css))])
}

// sectionStatesLength reports whether a section declares length as a whole
// token, so a glyph's `0.7rem` is never read as a `7rem` label column — the
// substring trap the field work exists to remove.
func sectionStatesLength(section, length string) bool {
	for _, token := range strings.FieldsFunc(section, func(r rune) bool {
		return !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '.' || r == '-' || r == '%')
	}) {
		if token == length {
			return true
		}
	}
	return false
}

// TestAppCSSFieldIsOnePrimitive proves the field row is decided once: a label
// above its control, the ladder's smallest rung between them, a ladder rung
// below the row and the form measure as its width, with the one variant dropping
// that width so a message body takes the panel. The seven
// per-surface field classes each restated this row with its own margin, gap,
// label size and width rule; none of them survives as a selector.
func TestAppCSSFieldIsOnePrimitive(t *testing.T) {
	css := servedStylesheet(t)

	// cssRule answers with the first matching rule, so a second `.field` selector
	// later in the sheet would win the cascade and no assertion here would read
	// it: a label column dropped into that duplicate would render undetected.
	if got := strings.Count(css, "\n.field {\n"); got != 1 {
		t.Errorf("app.css declares the .field row %d times, want exactly 1:"+
			" a second .field rule overrides the primitive and is read by nothing", got)
	}

	field := cssRule(t, css, ".field")
	for _, want := range []string{
		"display: flex",
		"flex-direction: column",
		"gap: var(--space-1)",
		"margin: 0 0 var(--space-3)",
		"max-width: var(--measure-form)",
	} {
		if !strings.Contains(field, want) {
			t.Errorf(".field is not the one field row; missing %q:\n%s", want, field)
		}
	}

	label := cssRule(t, css, ".field label")
	for _, want := range []string{"color: var(--text-muted)", "font-size: 0.9rem"} {
		if !strings.Contains(label, want) {
			t.Errorf(".field label is not the shared label style; missing %q:\n%s", want, label)
		}
	}

	wide := cssRule(t, css, ".field--wide")
	if !strings.Contains(wide, "max-width: none") {
		t.Errorf(".field--wide does not release the measure for a full-width control:\n%s", wide)
	}

	for _, retired := range retiredFieldClasses {
		if sel, ok := fieldClassSelector(css, retired); ok {
			t.Errorf("app.css still styles .%s (%s); the field row is .field", retired, sel)
		}
	}
}

// TestAppCSSFieldAlignsItsCheckboxToTheLeadingEdge proves a bare checkbox in a
// field row starts under its label instead of floating across the row. .field is
// a column flex container and states no align-items, so its cross axis defaults
// to stretch: every other control in a field is a text input or a select, which
// fills the measure anyway, so the stretch is invisible there — but a checkbox is
// a replaced element with an intrinsic size, so nothing stretched it and it
// centred between the row's two edges. The calendar event form's "All day" is the
// only field holding a bare box, which is where it surfaced.
//
// The declaration belongs on the control, not as align-items on .field: stretch
// is what makes a text input and a select fill the measure, so starting the
// primitive's items would shrink every control in the application to its content
// width. The guard states that half too, since it is the wrong fix.
func TestAppCSSFieldAlignsItsCheckboxToTheLeadingEdge(t *testing.T) {
	css := servedStylesheet(t)

	// The rule is one selector group of the two replaced controls, so the whole
	// selector plus the brace is what bounds its declarations.
	selector := ".field > input[type=\"checkbox\"],\n.field > input[type=\"radio\"] {"
	at := strings.Index(css, selector)
	if at < 0 {
		t.Fatalf("app.css states no rule placing a field row's checkbox and radio at the leading edge")
	}
	body := css[at+len(selector):]
	if end := strings.Index(body, "}"); end >= 0 {
		body = body[:end]
	}
	if !strings.Contains(body, "align-self: start") {
		t.Errorf("a checkbox in a field row is not placed at the row's leading edge:\n%s", body)
	}

	if field := cssRule(t, css, ".field"); strings.Contains(field, "align-items") {
		t.Errorf(".field states an align-items, which shrinks every text field and select to its content width; the leading edge belongs to the replaced control:\n%s", field)
	}
}

// TestAppCSSComposeHasNoLabelColumn proves compose's two label placements are
// gone: no 7rem label column, no per-surface field row, and the primitive the
// rows now use is stated on the form's column axis at every width, so the phone
// query cannot reintroduce a column at the breakpoint.
func TestAppCSSComposeHasNoLabelColumn(t *testing.T) {
	css := servedStylesheet(t)
	section := composeCSSSection(t, css)

	if sectionStatesLength(section, "7rem") {
		t.Errorf("the compose section still states a label column width:\n%s", section)
	}
	for _, sel := range []string{"compose-field", "compose-field-wide"} {
		if found, ok := fieldClassSelector(section, sel); ok {
			t.Errorf("the compose section still carries .%s (%s); its rows are .field rows", sel, found)
		}
	}
	if phone := phoneRule(t, css, ".field"); !strings.Contains(phone, "flex-direction: column") {
		t.Errorf("the one width query does not state the stacked field row:\n%s", phone)
	}
}

// cssDeclaration is one declaration the served sheet states, read with the
// selector it sits under. A rule inside a width query is read under its own
// selector: the query's condition is not a declaration and is never read as a
// value, so `48rem` in `@media (max-width: 48rem)` cannot be mistaken for a
// length a surface chose.
type cssDeclaration struct {
	selector string
	property string
	value    string
}

// cssDeclarations parses a stylesheet into its declarations, dropping comments
// and reads no at-rule prelude. The `:root` blocks are filtered out: the grammar
// declares its literals there on purpose, and inventing them is that block's job.
// They are not unread, though — rootDeclarations returns them for their own
// inventory, so `--anything: 3rem` on :root is not a way past this scan.
func cssDeclarations(css string) []cssDeclaration {
	return slices.DeleteFunc(parseDeclarations(css), func(decl cssDeclaration) bool {
		return decl.selector == ":root"
	})
}

// rootDeclarations returns the declarations on :root, in both palettes and inside
// the at-rules that redeclare one token, so the grammar's own block has a frozen
// inventory too. Without it the ratchet's skip is a total bypass: a new token
// declared on :root and consumed with var() would read as a token the grammar
// already has.
func rootDeclarations(css string) []cssDeclaration {
	return slices.DeleteFunc(parseDeclarations(css), func(decl cssDeclaration) bool {
		return decl.selector != ":root"
	})
}

// parseDeclarations walks a stylesheet once and returns every declaration it
// states, on :root or not. A rule inside a width query is read under its own
// selector: the query's condition is not a declaration and is never read as a
// value, so `48rem` in `@media (max-width: 48rem)` cannot be mistaken for a
// length a surface chose.
func parseDeclarations(css string) []cssDeclaration {
	css = stripCSSComments(css)
	var (
		declarations []cssDeclaration
		stack        []string
		start        int
	)
	for i := range len(css) {
		switch css[i] {
		case '{':
			stack = append(stack, normaliseCSSSpace(css[start:i]))
			start = i + 1
		case '}':
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			start = i + 1
		case ';':
			if len(stack) > 0 && !strings.HasPrefix(stack[len(stack)-1], "@") {
				if property, value, ok := strings.Cut(css[start:i], ":"); ok {
					declarations = append(declarations, cssDeclaration{
						selector: stack[len(stack)-1],
						property: strings.TrimSpace(property),
						value:    normaliseCSSSpace(value),
					})
				}
			}
			start = i + 1
		}
	}
	return declarations
}

// stripCSSComments removes the sheet's comments, whose prose carries braces and
// colons that are not CSS.
func stripCSSComments(css string) string {
	var b strings.Builder
	for {
		open := strings.Index(css, "/*")
		if open < 0 {
			b.WriteString(css)
			return b.String()
		}
		b.WriteString(css[:open])
		end := strings.Index(css[open:], "*/")
		if end < 0 {
			return b.String()
		}
		css = css[open+end+2:]
	}
}

// normaliseCSSSpace collapses a selector's or a value's whitespace, so a
// multi-line selector group and a wrapped value have one spelling.
func normaliseCSSSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// rawLengthViolations returns the declarations that state a px or rem literal the
// inventory does not explain.
func rawLengthViolations(declarations []cssDeclaration) []cssDeclaration {
	var violations []cssDeclaration
	for _, decl := range declarations {
		if !statesRawLength(decl.value) {
			continue
		}
		if _, excused := rawLengthAllowlist[rawLengthKey{decl.selector, decl.property, decl.value}]; excused {
			continue
		}
		violations = append(violations, decl)
	}
	return violations
}

// statesRawLength reports whether a value states a px or rem length that is not
// one of the structural lengths.
func statesRawLength(value string) bool {
	for _, match := range rawLengthPattern.FindAllStringIndex(value, -1) {
		// A digit or a point before the match means it is the tail of a longer
		// number — `2.5px` reads as `5px` — not a length of its own.
		if match[0] > 0 && strings.ContainsRune(".,0123456789", rune(value[match[0]-1])) {
			continue
		}
		literal := value[match[0]:match[1]]
		if match[0] > 0 && value[match[0]-1] == '-' {
			literal = "-" + literal
		}
		if slices.Contains(structuralLengths, literal) {
			continue
		}
		return true
	}
	return false
}

var rawLengthPattern = regexp.MustCompile(`\d+(?:\.\d+)?(?:px|rem)\b`)

// structuralLengths are the raw lengths the scan does not inventory, because they
// are structural rather than chosen: `1px` is the hairline every edge and focus
// ring is drawn at, the one boundary that has to be a device pixel in both
// palettes. `0` needs no entry at all — a zero length is written without a unit,
// so it never matches the pattern. Percentages, viewport units and `ch` are not
// read either: they resolve against the box, the window or the font, so they
// cannot hard-code a size that drifts from the grammar; `72ch` in particular is
// pinned by TestAppCSSLimitsProseMeasure. What is left — every other px and rem
// literal — is a number somebody picked, and the inventory is where it has to be
// argued for.
var structuralLengths = []string{"1px"}

// rawLengthKey identifies one declaration in the sheet by what it says, so the
// inventory below can excuse a literal without excusing a different one in a
// different rule.
type rawLengthKey struct {
	selector string
	property string
	value    string
}

// The reasons the inventory's literals carry. They are arguments, not labels: a
// reason that only restates the value is not a reason and does not belong here.
const (
	// reasonTypeStep: the small-text scale the sheet states as literals.
	reasonTypeStep = "a step of the small-text scale (0.7-1.15rem), one of the sizes below the title step ticket 01 tokenised; folding the small-text scale into :root is a typography pass, not this ratchet's job"
	// reasonRung: the insets that sit below the spacing ladder's first rung.
	reasonRung = "an inset or a small cap that does not land on the ladder's first rung (0.25rem); a declaration that already carries a rung token for part of its value keeps the entry for the literal beside it. The ladder is the gap scale, and these numbers are not rungs of it"
	// reasonPill: the fully rounded shape.
	reasonPill = "the pill radius: larger than any panel's corner, so a chip or badge can never round into a card"
	// reasonTruncate: a flexible label gives its space back with an ellipsis,
	// so a long value degrades the label instead of the row it lives in.
	reasonTruncate = "a flexible label truncates with an ellipsis: the row's other children keep their size and the label degrades instead"
	// reasonRowTrack: the fixed tracks a list row grids its cells into.
	reasonRowTrack = "a list row's track list: the columns the row's cells grid into, which the pane tokens do not describe"
	// reasonGlyphSquare: the drawn size of one state glyph.
	reasonGlyphSquare = "the drawn square of one state glyph: --glyph-slot reserves 1.25rem and the icon is drawn at or below it, centred in its slot"
	// reasonRing: the focus and current-cell ring.
	reasonRing = "a ring stroke and its inward offset: the design states a 2px ring, and the offset keeps it off the cell's own edge"
	// reasonTouch: the 44px phone target.
	reasonTouch = "the 44px phone target --control-height-touch's literal, restated on the phone rule that sizes a control the shared element group cannot reach"
	// reasonMeasureLiteral: the field measure, pinned as a literal.
	reasonMeasureLiteral = "the literal equal to --measure-form, which TestAppCSSMeasureLiteralsMatchTheirTokens pins as a literal on purpose"
	// reasonCalendarGeometry: the calendar's own drawn geometry.
	reasonCalendarGeometry = "the calendar's drawn geometry: a month cell's height, the hourgrid's axis and the time column and the event's depth bar are how many days and hours the grid draws, not rhythm; the hour column's height is no longer a literal here, because the pitch it is built from is --hour-row-min"
	// reasonBodyFloor: the floor a message body scrolls inside.
	reasonBodyFloor = "the floor a framed message body gets before it scrolls, so a one-line message does not open as a strip"
	// reasonFlexFloor: the basis a control takes before it wraps.
	reasonFlexFloor = "the flex basis a control or field takes before it wraps: the inline floor of a row of controls, which no measure token describes"
	// reasonBodySize: the body's one size.
	reasonBodySize = "the 15px body size DESIGN.md records, stated once on body and consumed by every unset surface"
	// reasonUnderline: the anchor's hover stroke.
	reasonUnderline = "the stroke the anchor underline thickens to on hover: a stroke width, not a size"
	// reasonOffscreen: the skip link's parking position.
	reasonOffscreen = "parks the skip link off-screen; it is a position past the viewport, not a size any surface reads"
	// reasonClipTrick: the visually-hidden clip offset.
	reasonClipTrick = "the negative offset of the 1px visually-hidden box, so the box does not paint a stray pixel"
	// reasonOuterMargin: a page's margin off the viewport.
	reasonOuterMargin = "a page's outer margin, which sets the block off the viewport at every width rather than insetting its content"
	// reasonKeycap: the keycap's radius.
	reasonKeycap = "the keycap's own small radius: 999px would round a `<kbd>` into a pill"
	// reasonDialogInset: the dialog's phone inset.
	reasonDialogInset = "the dialog's cap composes --measure-dialog with the phone inset, so the panel cannot touch the window edge"
	// reasonClearance: the sticky save bar's offsets.
	reasonClearance = "the sticky save bar's clearance: how far a field scrolls clear of it and how far the bar sits off the viewport edge"
	// reasonCardWidth: the login card's own width.
	reasonCardWidth = "the anonymous login card's width: a 26rem cap composed with a phone inset, which no page-column measure describes"
	// reasonDensity: the list's density steps.
	reasonDensity = "a density step of the message list: the row height the density attribute selects, which no rung describes"
	// reasonPaneScrollOffset: how far short of the viewport's top the pane's own
	// swap scrolls it.
	reasonPaneScrollOffset = "the pane's scroll offset when a message opens: it is the pane's measured offsetTop in the stacked layout (bar 61px + 8px padding + the folder chip strip 41.67px + 8px), not a rung of the spacing ladder, because it states where the pane sits rather than an inset the pane applies. A token would hide that it is coupled to the chrome above the pane"
)

// rawLengthAllowlist is the frozen inventory of the raw px and rem lengths the
// served sheet states today. It is a ratchet, not a cleanup: it makes a NEW
// literal fail, and it does not demand that the literals listed here be
// converted — that is a larger pass, owned by nobody yet, and pretending the gate
// had done it would be the drift this phase exists to stop. So the count can only
// stay the same or fall; when it falls, delete the entry in the same change.
//
// Its limits, stated rather than assumed: it reads declarations only, so a length
// nested inside a `calc()` in a token on :root is not seen; it does not read
// percentages, viewport units or `ch` (see structuralLengths); and it says
// nothing about what the numbers look like when rendered — rhythm, alignment and
// overflow are the shots harness's job, and hover and focus states are covered
// here only structurally.
//
// Its honest strength, because the ticket's motivation implies more: this is a
// tripwire against a careless literal, not a defence against a determined author.
// It catches the surface that states a number because the sheet's vocabulary had
// no word for what it wanted, which is the drift v1.10 spent eight tickets undoing.
// It does not catch an author willing to write an entry: every triple here carries
// a reason, but the test's only machine check on that reason is that it is not
// empty, and two of them (reasonTypeStep, reasonRung) are general enough to excuse
// a new literal with a copy. Nor does it catch a chosen size in a unit it does not
// read — the phase's own defects included a 70vh frame, a 40vh floor and a 5rem
// cell, all of which pass or were inventoried — and it never says one of the
// frozen literals is a good number. The :root inventory closes the one laundering
// route that made the scan pointless (declare the token on :root, consume it with
// var()); everything else above is a limit to read, not a property to assume.
var rawLengthAllowlist = map[rawLengthKey]string{
	// reasonTypeStep: the small-text scale, below the title step.
	{".app-footer", "font-size", "0.8rem"}:                                                                  reasonTypeStep,
	{".bulk-actions", "font-size", "0.85rem"}:                                                               reasonTypeStep,
	{".bulk-actions button", "font-size", "0.85rem"}:                                                        reasonTypeStep,
	{".bulk-count", "font-size", "0.85rem"}:                                                                 reasonTypeStep,
	{".bulk-move-dest", "font-size", "0.85rem"}:                                                             reasonTypeStep,
	{".bulk-move-label", "font-size", "0.85rem"}:                                                            reasonTypeStep,
	{".calendar-cell .calendar-events", "font-size", "0.85rem"}:                                             reasonTypeStep,
	{".calendar-cell .calendar-events", "font-size", "0.8rem"}:                                              reasonTypeStep,
	{".calendar-cell .cell-label", "font-size", "0.85rem"}:                                                  reasonTypeStep,
	{".calendar-cell .cell-more", "font-size", "0.8rem"}:                                                    reasonTypeStep,
	{".calendar-day", "font-size", "0.8rem"}:                                                                reasonTypeStep,
	{".calendar-event .where, .recur-marker", "font-size", "0.85rem"}:                                       reasonTypeStep,
	{".calendar-grid th", "font-size", "0.75rem"}:                                                           reasonTypeStep,
	{".calendar-hourgrid .hourgrid-allday-cell", "font-size", "0.8rem"}:                                     reasonTypeStep,
	{".calendar-hourgrid th", "font-size", "0.75rem"}:                                                       reasonTypeStep,
	{".calendar-retry h2", "font-size", "1rem"}:                                                             reasonTypeStep,
	{".compose-file-list", "font-size", "0.85rem"}:                                                          reasonTypeStep,
	{".compose-hint", "font-size", "0.85rem"}:                                                               reasonTypeStep,
	{".contact-emails, .contact-org", "font-size", "0.9rem"}:                                                reasonTypeStep,
	{".field label", "font-size", "0.9rem"}:                                                                 reasonTypeStep,
	{".grid-event", "font-size", "0.75rem"}:                                                                 reasonTypeStep,
	{".hourgrid-day .cell-date", "font-size", "0.75rem"}:                                                    reasonTypeStep,
	{".hourgrid-mark", "font-size", "0.7rem"}:                                                               reasonTypeStep,
	{".mail-count", "font-size", "0.85rem"}:                                                                 reasonTypeStep,
	{".message-divider", "font-size", "0.8rem"}:                                                             reasonTypeStep,
	{".message-meta-label", "font-size", "0.85rem"}:                                                         reasonTypeStep,
	{".message-row .message-date", "font-size", "0.8rem"}:                                                   reasonTypeStep,
	{".message-sender-actions", "font-size", "0.85rem"}:                                                     reasonTypeStep,
	{".message-status", "font-size", "0.85rem"}:                                                             reasonTypeStep,
	{".message-subject", "font-size", "1.15rem"}:                                                            reasonTypeStep,
	{".message-warning", "font-size", "0.85rem"}:                                                            reasonTypeStep,
	{".offline-banner", "font-size", "0.875rem"}:                                                            reasonTypeStep,
	{".pager-page", "font-size", "0.85rem"}:                                                                 reasonTypeStep,
	{".quick-filter-chip", "font-size", "0.85rem"}:                                                          reasonTypeStep,
	{".quick-filter-clear", "font-size", "0.8rem"}:                                                          reasonTypeStep,
	{".search-chip", "font-size", "0.85rem"}:                                                                reasonTypeStep,
	{".search-form legend, .search-checks label, .search-scope label, .search-hint", "font-size", "0.8rem"}: reasonTypeStep,
	{".search-more > summary", "font-size", "0.8rem"}:                                                       reasonTypeStep,
	{".unread-badge", "font-size", "0.75rem"}:                                                               reasonTypeStep,

	// reasonRung: insets and small caps below the ladder's first rung.
	{".app-footer", "padding", "0.4rem var(--space-4) calc(0.4rem + env(safe-area-inset-bottom))"}: reasonRung,
	{".bulk-actions", "gap", "0.4rem var(--space-2)"}:                                              reasonRung,
	{".bulk-actions", "margin", "0 0 0.4rem"}:                                                      reasonRung,
	{".bulk-actions", "padding", "0.4rem var(--space-2)"}:                                          reasonRung,
	{".bulk-actions", "padding", "0.4rem 0.6rem calc(0.4rem + env(safe-area-inset-bottom))"}:       reasonRung,
	{".bulk-actions button", "padding", "0.2rem 0.65rem"}:                                          reasonRung,
	{".bulk-move", "gap", "0.3rem 0.4rem"}:                                                         reasonRung,
	{".bulk-move-dest", "max-width", "12rem"}:                                                      reasonRung,
	{".bulk-move-dest", "padding", "0.15rem 0.3rem"}:                                               reasonRung,
	{".calendar-cell .calendar-event", "padding", "0.1rem 0"}:                                      reasonRung,
	{".calendar-grid caption", "padding-bottom", "0.4rem"}:                                         reasonRung,
	{".calendar-grid th", "padding", "0.2rem 0.3rem"}:                                              reasonRung,
	{".calendar-hourgrid .hourgrid-allday-cell", "padding", "0.15rem var(--space-1)"}:              reasonRung,
	{".calendar-hourgrid caption", "padding-bottom", "0.4rem"}:                                     reasonRung,
	{".calendar-hourgrid th", "padding", "0.2rem 0.3rem"}:                                          reasonRung,
	{".folder-link", "padding", "0.15rem 0.6rem"}:                                                  reasonRung,
	{".folder-list", "padding-bottom", "0.15rem"}:                                                  reasonRung,
	{".grid-event", "padding", "0.1rem var(--space-1)"}:                                            reasonRung,
	{".keyboard-help-panel", "padding", "var(--space-4) 1.25rem"}:                                  reasonRung,
	{".mail-count-matches::before", "margin-right", "0.4rem"}:                                      reasonRung,
	{".message-actions-more > summary", "padding", "0.35rem var(--space-3)"}:                       reasonRung,
	{".message-actions-more > summary", "padding", "0.2rem 0.65rem"}:                               reasonRung,
	{".message-divider", "padding", "0.6rem var(--space-1) var(--space-1)"}:                        reasonRung,
	{".message-invite-title", "margin", "0 0 var(--space-1)"}:                                      reasonRung,
	{".message-reply, .message-reply-all, .message-forward, .message-flag, .message-attention, .message-dark-toggle, .message-delete", "padding", "0.2rem 0.65rem"}:        reasonRung,
	{".message-reply, .message-reply-all, .message-forward, .message-flag, .message-attention, .message-dark-toggle, .message-delete", "padding", "0.4rem var(--space-3)"}: reasonRung,
	{".message-select", "width", "1.75rem"}:                                                                 reasonRung,
	{".message-status", "margin", "0 0 var(--space-2)"}:                                                     reasonRung,
	{".message-warning", "margin", "0 0 var(--space-2)"}:                                                    reasonRung,
	{".mode-bar", "margin", "-0.4rem calc(-1 * var(--space-4)) 0.4rem"}:                                     reasonRung,
	{".offline-banner", "padding", "var(--space-2) var(--space-4)"}:                                         reasonRung,
	{".offline-fallback", "max-width", "32rem"}:                                                             reasonRung,
	{".offline-fallback", "padding", "0 var(--space-4)"}:                                                    reasonRung,
	{".quick-filter-chip", "padding", "0.1rem 0.6rem"}:                                                      reasonRung,
	{".quick-filter-chips", "padding-bottom", "0.15rem"}:                                                    reasonRung,
	{".quick-filter-text", "min-width", "10rem"}:                                                            reasonRung,
	{".search-chip", "padding", "0.1rem 0.6rem"}:                                                            reasonRung,
	{".settings fieldset", "padding", "var(--space-3) var(--space-4) var(--space-4)"}:                       reasonRung,
	{".settings legend", "padding", "0 0.35rem"}:                                                            reasonRung,
	{".shortcut-table th, .shortcut-table td", "padding", "var(--space-1) var(--space-3) var(--space-1) 0"}: reasonRung,
	{"kbd", "padding", "0.05rem 0.35rem"}:                                                                   reasonRung,

	// reasonPill: the pill radius.
	{".folder-link", "border-radius", "999px"}:       reasonPill,
	{".quick-filter-chip", "border-radius", "999px"}: reasonPill,
	{".search-chip", "border-radius", "999px"}:       reasonPill,
	{".unread-badge", "border-radius", "999px"}:      reasonPill,

	// reasonTruncate: the folder row degrades its name, never its badge.
	{".folder-name", "min-width", "0"}:            reasonTruncate,
	{".folder-name", "text-overflow", "ellipsis"}: reasonTruncate,
	{".folder-name", "white-space", "nowrap"}:     reasonTruncate,
	{".unread-badge", "flex-shrink", "0"}:         reasonTruncate,

	// reasonRowTrack: the fixed tracks a list row grids into.
	{".message-row", "grid-template-columns", "1rem minmax(0, 5.5rem) var(--glyph-cell) minmax(0, 1fr) 4.5rem"}:                                                              reasonRowTrack,
	{".message-row", "grid-template-columns", "1rem minmax(8rem, min(14rem, 25%)) var(--glyph-slot) var(--glyph-slot) minmax(0, 1fr) 5rem"}:                                  reasonRowTrack,
	{".message-rows[data-bulk] .message-row", "grid-template-columns", "1rem minmax(0, 5.5rem) var(--glyph-cell) minmax(0, 1fr) 4.5rem"}:                                     reasonRowTrack,
	{".message-rows[data-bulk] .message-row", "grid-template-columns", "1.75rem 1rem minmax(8rem, min(14rem, 25%)) var(--glyph-slot) var(--glyph-slot) minmax(0, 1fr) 5rem"}: reasonRowTrack,
	{".search-results .message-row", "grid-template-columns", "1rem minmax(0, 4.5rem) var(--glyph-cell) minmax(0, 1fr) 6rem"}:                                                reasonRowTrack,
	{".search-results .message-row", "grid-template-columns", "1rem minmax(8rem, min(14rem, 25%)) var(--glyph-slot) var(--glyph-slot) minmax(0, 1fr) 8rem"}:                  reasonRowTrack,

	// reasonGlyphSquare: the drawn square of one state glyph.
	{".app-bar-menu-glyph", "-webkit-mask", "var(--glyph) center / 1rem 1rem no-repeat"}:                    reasonGlyphSquare,
	{".app-bar-menu-glyph", "height", "1rem"}:                                                               reasonGlyphSquare,
	{".app-bar-menu-glyph", "mask", "var(--glyph) center / 1rem 1rem no-repeat"}:                            reasonGlyphSquare,
	{".app-bar-menu-glyph", "width", "1rem"}:                                                                reasonGlyphSquare,
	{".calendar .dot, .settings-calendars .dot", "height", "0.7rem"}:                                        reasonGlyphSquare,
	{".calendar .dot, .settings-calendars .dot", "width", "0.7rem"}:                                         reasonGlyphSquare,
	{".message-actions .message-action-glyph", "-webkit-mask", "var(--glyph) center / 1rem 1rem no-repeat"}: reasonGlyphSquare,
	{".message-actions .message-action-glyph", "height", "1rem"}:                                            reasonGlyphSquare,
	{".message-actions .message-action-glyph", "mask", "var(--glyph) center / 1rem 1rem no-repeat"}:         reasonGlyphSquare,
	{".message-actions .message-action-glyph", "width", "1rem"}:                                             reasonGlyphSquare,
	{".message-row .message-glyph", "-webkit-mask", "var(--glyph) center / 1rem 1rem no-repeat"}:            reasonGlyphSquare,
	{".message-row .message-glyph", "height", "1rem"}:                                                       reasonGlyphSquare,
	{".message-row .message-glyph", "mask", "var(--glyph) center / 1rem 1rem no-repeat"}:                    reasonGlyphSquare,
	{".message-row .message-glyph", "width", "1rem"}:                                                        reasonGlyphSquare,
	{".message-row .message-unread-dot", "height", "0.5rem"}:                                                reasonGlyphSquare,
	{".message-row .message-unread-dot", "width", "0.5rem"}:                                                 reasonGlyphSquare,
	{".mail-action-glyph", "-webkit-mask", "var(--glyph) center / 1rem 1rem no-repeat"}:                     reasonGlyphSquare,
	{".mail-action-glyph", "height", "1rem"}:                                                                reasonGlyphSquare,
	{".mail-action-glyph", "mask", "var(--glyph) center / 1rem 1rem no-repeat"}:                             reasonGlyphSquare,
	{".mail-action-glyph", "width", "1rem"}:                                                                 reasonGlyphSquare,

	// reasonRing: the focus and current-cell ring.
	{".calendar-cell .cell-date:hover, .hourgrid-day .cell-date:hover, .grid-event:hover", "outline", "2px solid var(--accent)"}: reasonRing,
	{".calendar-cell .cell-date:hover, .hourgrid-day .cell-date:hover, .grid-event:hover", "outline-offset", "-2px"}:             reasonRing,
	{".calendar-cell.today", "outline", "2px solid var(--accent)"}:                                                               reasonRing,
	{".calendar-cell.today", "outline-offset", "-2px"}:                                                                           reasonRing,
	{".calendar-hourgrid .hourgrid-day.today", "outline", "2px solid var(--accent)"}:                                             reasonRing,
	{".calendar-hourgrid .hourgrid-day.today", "outline-offset", "-2px"}:                                                         reasonRing,
	{".grid-event:focus-visible", "outline", "2px solid var(--accent)"}:                                                          reasonRing,
	{":focus-visible", "outline", "2px solid var(--focus)"}:                                                                      reasonRing,
	{":focus-visible", "outline-offset", "2px"}:                                                                                  reasonRing,
	{".quick-filter-chip:focus-within", "outline", "2px solid var(--focus)"}:                                                     reasonRing,
	{".quick-filter-chip:focus-within", "outline-offset", "2px"}:                                                                 reasonRing,

	// reasonTouch: the 44px phone target.
	{".message-row", "min-height", "2.75rem"}: reasonTouch,
	{".mode-bar", "min-height", "2.75rem"}:    reasonTouch,

	// reasonCalendarGeometry: the calendar's drawn geometry.
	{".calendar-cell", "height", "5rem"}: reasonCalendarGeometry,
	// A month week row's own pitch: the window-relative middle term and the 10rem
	// cap are what stop the row following a tall window to 225px, so the row's
	// height is drawn geometry on the same terms as the cell's 5rem floor.
	{".calendar-grid tbody tr", "height", "clamp(5rem, 9vh, 10rem)"}:      reasonCalendarGeometry,
	{".calendar-event .time", "flex", "0 0 7.5rem"}:                       reasonCalendarGeometry,
	{".calendar-hourgrid .hourgrid-axis-head", "width", "3.5rem"}:         reasonCalendarGeometry,
	{".grid-event", "border-left", "3px solid var(--dot, var(--accent))"}: reasonCalendarGeometry,
	{".hourgrid-day .cell-date", "right", "0.2rem"}:                       reasonCalendarGeometry,
	{".hourgrid-day .cell-date", "top", "0.1rem"}:                         reasonCalendarGeometry,

	// reasonBodyFloor: the floor a framed body scrolls inside.
	{".message-body.message-html", "min-height", "24rem"}: reasonBodyFloor,

	// reasonDensity: the message list's density steps.
	{".message-list[data-density=\"comfortable\"] .message-row", "min-height", "3.25rem"}: reasonDensity,
	{".message-list[data-density=\"compact\"] .message-row", "min-height", "2rem"}:        reasonDensity,

	// reasonFlexFloor: the basis a control takes before it wraps.
	{".contacts-search input", "flex", "1 1 10rem"}:   reasonFlexFloor,
	{".search-more-body .field", "flex", "1 1 10rem"}: reasonFlexFloor,

	// reasonBodySize: the body size.
	{"body", "font", "15px/1.5 system-ui, -apple-system, \"Segoe UI\", Roboto, sans-serif"}: reasonBodySize,

	// reasonUnderline: the anchor's hover stroke.
	{"a:hover", "text-decoration-thickness", "2px"}: reasonUnderline,

	// reasonOffscreen: the skip link's parking position.
	{".skip-link", "left", "-9999px"}: reasonOffscreen,

	// reasonClipTrick: the visually-hidden clip offset.
	{".visually-hidden", "margin", "-1px"}: reasonClipTrick,

	// reasonOuterMargin: the page's outer margin.
	{".login", "margin", "2rem auto"}:            reasonOuterMargin,
	{".offline-fallback", "margin", "4rem auto"}: reasonOuterMargin,

	// reasonClearance: the sticky save bar's clearance.
	{".settings .field", "scroll-margin-bottom", "4rem"}: reasonClearance,

	// reasonPaneScrollOffset: the pane's own offset when a message opens.
	{"#mail-pane", "scroll-margin-block-start", "119px"}: reasonPaneScrollOffset,

	// reasonKeycap: the keycap's radius.
	{"kbd", "border-radius", "4px"}: reasonKeycap,

	// reasonDialogInset: the dialog's phone inset.
	{"dialog.keyboard-help-dialog", "max-width", "min(var(--measure-dialog), calc(100vw - 2rem))"}: reasonDialogInset,

	// reasonCardWidth: the login card's width.
	{".login", "max-width", "min(26rem, 100% - 2rem)"}: reasonCardWidth,
}

// shellSectionBack is the back link every surface outside the mailbox renders:
// the same anchor section_back_nav_internal_test.go pins exactly. It is repeated
// here because the pinned copy lives in package server, where this rendered-markup
// scan cannot reach it; if the shape ever moves, both move together. It is a plain
// page load: navigation is the layout's app bar, drawn above #main, and a swap of
// #main would leave the bar describing the surface the user had left.
// shellRoute is one page of the shell, named with the markers the grammar depends
// on: the class its form surface wears, the rows its form is built from, the
// heading it renders and the rule that sizes it, and its way back to the mailbox.
// The exemptions carry a reason, and the test fails on an empty one, so a route
// cannot leave the grammar silently.
type shellRoute struct {
	// name is the route, as the handler tree names it.
	name string
	// template is the embedded template the route renders.
	template string
	// panel is the class attribute the route's form surface must carry.
	panel string
	// exempt is why the route carries no panel: set exactly when panel is empty.
	exempt string
	// fields says whether the route renders field rows of its own.
	fields bool
	// noFields is why it renders none: set exactly when fields is false.
	noFields string
	// heading is the heading element the route renders, id and all.
	heading string
	// titleRule is the sheet selector whose rule must consume the title step.
	titleRule string
}

// shellRoutes is the nine pages of the shell: the eight navigable surfaces plus
// the error page (rendered into #main by renderError and Recover, or into a pane
// for an htmx request). Three of the nine take no panel, and each says why: the
// mailbox is the shell itself, the calendar's event form is a sub-view of the
// grid rather than a page column, and login is the anonymous centred card that
// `.login` already paints — a second class there would double-paint the same
// box. The error page takes no panel for the same reason: it has no form
// surface to paint.
func shellRoutes() []shellRoute {
	return []shellRoute{
		{
			name:      "login",
			template:  "partials/login.html",
			exempt:    "login is the anonymous centred card: .login paints it, and adding .panel as well would double-paint the same box",
			fields:    true,
			heading:   `<h1 id="login-title">`,
			titleRule: ".login h1",
		},
		{
			name:      "mail",
			template:  "partials/mail.html",
			exempt:    "the mailbox's wrapper is the shell itself, not a box: its app bar and its two panes compose .panel, and it has no form surface of its own to paint",
			noFields:  "the mailbox's only forms are the sign-out and compose buttons, and its rows are message rows, not field rows",
			heading:   `<h1 id="mail-title" class="visually-hidden">`,
			titleRule: ".folder-pane h1",
		},
		{
			name:      "search",
			template:  "partials/search.html",
			panel:     `class="search-form panel"`,
			fields:    true,
			heading:   `<h1 id="search-title">`,
			titleRule: ".search-toolbar h1",
		},
		{
			name:      "compose",
			template:  "partials/compose.html",
			panel:     `class="compose panel"`,
			fields:    true,
			heading:   `<h2 id="compose-title">`,
			titleRule: "#compose-title",
		},
		{
			name:      "calendar",
			template:  "partials/calendar.html",
			exempt:    "the calendar's event form is a sub-view of the grid, not a page column: its fieldset paints nothing, so the grid is the surface",
			fields:    true,
			heading:   `<h1 id="calendar-title">`,
			titleRule: ".calendar h1",
		},
		{
			name:      "settings",
			template:  "partials/settings.html",
			panel:     `<fieldset class="panel">`,
			fields:    true,
			heading:   `<h1 id="settings-title">`,
			titleRule: ".page h1",
		},
		{
			name:      "contacts",
			template:  "partials/contacts.html",
			panel:     `class="contact-form panel"`,
			fields:    true,
			heading:   `<h1 id="contacts-title">`,
			titleRule: ".page h1",
		},
		{
			name:     "error",
			template: "partials/error.html",
			exempt:   "the error page is one alert section with no form; it is rendered into #main as a page and into a pane as an htmx fragment, so a panel class would paint a box inside a box",
			noFields: "the error page states a message and one paragraph; it holds no form and so no field row",
			heading:  `<h1>Something went wrong</h1>`,
			// The error section is a bare section in #main, so it names the
			// shared title step rather than inheriting it from .page.
			titleRule: ".error h1",
			// A failure has nowhere to go back to: the page is the response to a
			// request that did not complete, not a surface in the mailbox's flow.
		},
	}
}

// TestEveryRouteRendersTheShellPrimitives is the positive half of the gate. Every
// other stylesheet test proves a rule does *not* cast a shadow or restate a
// literal; this one proves each of the eight pages actually *uses* the primitives
// the sheet declares — the panel, the field row, the title step and the declared
// way back — so a surface that forgets one fails here instead of shipping. It
// reads the template rather than a render because the field rows on five of these
// routes sit behind data the handlers must supply, and a zero-data render would
// assert on markup the conditionals skip.
func TestEveryRouteRendersTheShellPrimitives(t *testing.T) {
	// The table is the gate's whole input, so its own shape is asserted: an
	// emptied table (a botched merge, a deleted block) would otherwise run zero
	// subtests and pass, and a silently dropped row would remove its page from
	// every assertion below.
	const wantRoutes = 8
	routes := shellRoutes()
	if len(routes) == 0 {
		t.Fatal("the shell route table is empty; the positive gate would pass without asserting a single page")
	}
	if len(routes) != wantRoutes {
		t.Errorf("the shell route table lists %d routes, want %d: a route that leaves the table leaves the gate, so adding a page means adding its row", len(routes), wantRoutes)
	}

	css := servedStylesheet(t)

	for _, route := range routes {
		t.Run(route.name, func(t *testing.T) {
			body := string(readTemplate(t, route.template))
			route.checkPanel(t, body)
			route.checkFieldRows(t, body)
			route.checkHeading(t, body, css)
		})
	}
}

// checkPanel proves the route paints its form surface with the shared class, or
// that it is one of the named exemptions and says why. The exemption is asserted,
// not assumed: the wrapper is the element a second paint would land on, so it must
// wear no panel token even though the page's empty states do.
//
// Known limit: the exemption side reads the wrapper through templateWrapper, i.e.
// the template's first element line and its first class attribute. A wrapper tag
// split across two lines, or one carrying a second class attribute, would put a
// panel token past this check. Every wrapper in the tree states its class on one
// line today, so the check is live rather than vacuous; making it nesting-aware is
// a parser, and the rendered-markup half of the shell gate is the test that would
// have to carry it.
func (r shellRoute) checkPanel(t *testing.T, body string) {
	t.Helper()
	wrapper := templateWrapper(body)

	switch {
	case r.panel != "" && r.exempt != "":
		t.Fatalf("%s both carries %s and claims an exemption; one of the two is stale", r.name, r.panel)
	case r.panel != "":
		if !strings.Contains(body, r.panel) {
			t.Errorf("%s does not render %s, so its form surface paints itself with rules of its own and drifts from the other pages:\n%s", r.name, r.panel, wrapper)
		}
	case r.exempt == "":
		t.Errorf("%s carries no .panel and no reason; an exemption with no argument is the drift the panel exists to stop", r.name)
	default:
		if classes := classAttributes(wrapper); len(classes) > 0 && slices.Contains(classes[0], "panel") {
			t.Errorf("%s's wrapper carries .panel as well as its exemption (%s), so the box is painted twice:\n%s", r.name, r.exempt, wrapper)
		}
	}
}

// checkFieldRows proves the route builds its form from the shared row, or that it
// has no form of its own and says why. A route that claims rows is scanned through
// the templates it is actually built from, not through the concatenated corpus, so
// a per-surface row class is reported against the page that renders it instead of
// against a file list no page owns.
func (r shellRoute) checkFieldRows(t *testing.T, body string) {
	t.Helper()
	rows := strings.Contains(body, `class="field"`) || strings.Contains(body, `class="field field--wide"`)

	switch {
	case r.fields && r.noFields != "":
		t.Fatalf("%s both claims field rows and explains why it has none; one of the two is stale", r.name)
	case r.fields:
		if !rows {
			t.Errorf("%s renders no .field row, so its labels and controls are placed by markup the grammar cannot see:\n%s", r.name, body)
		}
		if violations := fieldClassViolations(templateClassTokensIn(t, routeTemplates(t, r.template)...)); len(violations) > 0 {
			t.Errorf("%s builds its form from the class token(s) %v; a field row is .field, and a per-surface row class is how the seven label placements this phase removed came back", r.name, violations)
		}
		return
	}
	switch {
	case r.noFields == "":
		t.Errorf("%s renders no field row and gives no reason, so a form-free page needs no argument", r.name)
	case rows:
		t.Errorf("%s renders a .field row although its row claims no form of its own (%s)", r.name, r.noFields)
	}
}

// routeTemplates returns the template a route renders and every template it
// includes, transitively, so a per-route scan reads the markup the page is built
// from. An include that names a template defined in the file already read (compose
// defines its own draft templates) has no file of its own and is skipped.
func routeTemplates(t *testing.T, name string) []string {
	t.Helper()

	names := []string{name}
	seen := map[string]bool{name: true}
	for i := 0; i < len(names); i++ {
		body := string(readTemplate(t, names[i]))
		for segment := range strings.SplitSeq(body, `{{template "`) {
			include, _, ok := strings.Cut(segment, `"`)
			if !ok {
				continue
			}
			path := "partials/" + include + ".html"
			if seen[path] {
				continue
			}
			if _, err := fs.Stat(squaresphere.Templates(), path); err != nil {
				continue
			}
			seen[path] = true
			names = append(names, path)
		}
	}
	return names
}

// checkHeading proves the route renders the heading its page is titled by, that it
// renders it once, and that the sheet sizes that heading with the shared step
// rather than one of its own: a heading that misses the token reads two-thirds the
// size of the page beside it. The heading is counted because every marker in this
// table is a template-source match: a second, different title beside the declared
// one is invisible to the substring form.
func (r shellRoute) checkHeading(t *testing.T, body, css string) {
	t.Helper()

	if got := strings.Count(body, r.heading); got != 1 {
		t.Errorf("%s renders its heading %s %d times, want exactly one: a second copy titles the page twice and a missing one leaves it untitled", r.name, r.heading, got)
	}
	// The page's own level is counted too: a template can add an <h1> that is not
	// the declared string at all. Compose's title is an <h2> sub-view of the
	// mailbox, so it is held only to the count above. The level is read from the
	// heading's prefix rather than by cutting at its first space: the error page's
	// heading carries no attribute, so a cut would yield `<h1>Something` and skip
	// the count for that route alone.
	if tag := headingTag(r.heading); tag != "" {
		if got := strings.Count(body, tag); got != 1 {
			t.Errorf("%s renders %d <h1> elements, want exactly one: a page has one top-level heading, and a second one titles the page twice without appearing in the table", r.name, got)
		}
	}
	if rule := cssRule(t, css, r.titleRule); !strings.Contains(rule, "font-size: var(--text-title)") {
		t.Errorf("%s's heading is not sized by the shared title step: %s does not consume --text-title, so the page reads at a size of its own:\n%s", r.name, r.titleRule, rule)
	}
}

// headingTag returns the element a declared heading opens ("<h1"), or "" when
// the heading is a sub-view of another level and its page's own heading lives
// elsewhere. It reads the prefix rather than cutting at the first space: the
// error page's heading carries no attribute, so a cut yields `<h1>Something`,
// which names no element and skips the count for that route alone.
func headingTag(heading string) string {
	if strings.HasPrefix(heading, "<h1 ") || strings.HasPrefix(heading, "<h1>") {
		return "<h1"
	}
	return ""
}

// TestHeadingTagReadsEveryDeclaredHeading proves the element count runs for every
// row of the route table. Compose is the one exception and it is the documented
// one: its title is an <h2> sub-view of the mailbox, so the level it declares is
// not the page's. Every other row, including the error page's attributeless
// heading, is held to a single <h1>.
func TestHeadingTagReadsEveryDeclaredHeading(t *testing.T) {
	for _, route := range shellRoutes() {
		want := "<h1"
		if route.name == "compose" {
			want = ""
		}
		if got := headingTag(route.heading); got != want {
			t.Errorf("headingTag(%q) = %q, want %q: the <h1> count does not run for %s, so a second top-level heading on that page passes the gate", route.heading, got, want, route.name)
		}
	}
}

// readTemplate returns one embedded template, so a scan names the file it read.
func readTemplate(t *testing.T, name string) []byte {
	t.Helper()
	markup, err := fs.ReadFile(squaresphere.Templates(), name)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return markup
}

// templateWrapper returns the opening tag of a template's outermost element: the
// element a second paint class would land on.
func templateWrapper(body string) string {
	for _, line := range strings.Split(body, "\n") {
		switch {
		case strings.HasPrefix(line, "{{define"), strings.HasPrefix(line, "{{/*"), strings.HasPrefix(line, "<!--"), line == "":
			continue
		case strings.HasPrefix(line, "<"):
			return line
		}
	}
	return body
}

// fieldPrimitiveClasses are the class tokens a field row may wear: the primitive
// and its one variant.
var fieldPrimitiveClasses = []string{"field", "field--wide"}

// fieldClassAllowlist is every other class token containing "field", with the
// reason it is not a field row. The test fails on an entry with an empty reason,
// so the list cannot rot into a list of names.
var fieldClassAllowlist = map[string]string{
	"settings-field-error": "an error message node beside an identity fieldset (role=\"alert\", no label and no control), not a field row",
}

// templateClassTokens returns every class token every embedded template states,
// keyed by the template, so a per-surface field class cannot come back in markup
// the stylesheet scan never reads.
func templateClassTokens(t *testing.T) map[string][]string {
	t.Helper()

	var names []string
	for _, pattern := range []string{"*.html", "partials/*.html"} {
		matches, err := fs.Glob(squaresphere.Templates(), pattern)
		if err != nil {
			t.Fatalf("glob %s: %v", pattern, err)
		}
		names = append(names, matches...)
	}
	if len(names) == 0 {
		t.Fatal("the template scan matched no files; an empty walk would pass every field-class assertion without reading a template")
	}

	tokens := make(map[string][]string, len(names))
	for _, name := range names {
		tokens[name] = templateClassTokensIn(t, name)
	}
	return tokens
}

// templateClassTokensIn returns every class token the named templates state, so a
// per-route scan can read exactly the markup one page is built from.
func templateClassTokensIn(t *testing.T, names ...string) []string {
	t.Helper()

	var tokens []string
	for _, name := range names {
		for _, class := range classAttributes(string(readTemplate(t, name))) {
			tokens = append(tokens, class...)
		}
	}
	return tokens
}

// classAttributes returns the class tokens of every class attribute in a piece of
// markup. Only the attribute's own value is read, so a `<fieldset>` element and
// the words "hidden fields" in a comment are never mistaken for a class.
func classAttributes(markup string) [][]string {
	var attributes [][]string
	for {
		at := strings.Index(markup, `class="`)
		if at < 0 {
			return attributes
		}
		markup = markup[at+len(`class="`):]
		end := strings.IndexByte(markup, '"')
		if end < 0 {
			return attributes
		}
		attributes = append(attributes, strings.Fields(markup[:end]))
		markup = markup[end:]
	}
}

// fieldClassViolations returns the class tokens containing "field" that are
// neither the primitive nor an allowlisted node.
func fieldClassViolations(tokens []string) []string {
	var violations []string
	for _, token := range tokens {
		if !strings.Contains(token, "field") || slices.Contains(fieldPrimitiveClasses, token) {
			continue
		}
		if _, ok := fieldClassAllowlist[token]; ok {
			continue
		}
		violations = append(violations, token)
	}
	return violations
}

// TestTemplateFieldClassesAreThePrimitive is the template half of the field gate.
// TestAppCSSFieldIsOnePrimitive proves the sheet styles no per-surface field row;
// this proves no template wears one either, so a new surface cannot reintroduce
// the per-surface class the primitive replaced and pass because nobody styles it
// yet. The retired seven names are all rejected, and so is a name nobody has
// chosen yet: any class token containing "field" has to argue its way into the
// allowlist.
func TestTemplateFieldClassesAreThePrimitive(t *testing.T) {
	for class, reason := range fieldClassAllowlist {
		if strings.TrimSpace(reason) == "" {
			t.Errorf("the field allowlist lets %q through with no reason; an entry with no argument is a name, not a decision", class)
		}
	}

	for name, tokens := range templateClassTokens(t) {
		if got := fieldClassViolations(tokens); len(got) > 0 {
			t.Errorf("%s states the class token(s) %v; a field row is .field, and a per-surface row class is how the seven label placements this phase removed came back:\n%s", name, got, tokens)
		}
	}

	// The scan is only worth its assertions if it reports what it claims to, so
	// the fail path is proved here rather than assumed.
	for _, tc := range []struct {
		name   string
		markup string
		want   []string
	}{
		{"the primitive", `<p class="field">`, nil},
		{"the wide variant", `<div class="field field--wide">`, nil},
		{"the documented error node", `<p class="settings-field-error" role="alert">`, nil},
		{"an injected per-surface row", `<p class="compose-field">`, []string{"compose-field"}},
		{"a retired row beside the primitive", `<div class="field search-field">`, []string{"search-field"}},
		{"a wide dependant", `<p class="contact-field-wide">`, []string{"contact-field-wide"}},
		{"a tag name is not a class", `<fieldset class="filters-scripts">`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := fieldClassViolations(classAttributes(tc.markup)[0]); !slices.Equal(got, tc.want) {
				t.Errorf("scan of %s reported %v, want %v", tc.markup, got, tc.want)
			}
		})
	}
}

// TestAppCSSRawLengthsAreAllowlisted is the ratchet. Every surface that invented
// a number instead of taking a token is what v1.10 spent eight tickets undoing,
// and nothing stopped a ninth: a new literal is invisible to a suite that only
// asks whether a *particular* rule restates one. The inventory above freezes the
// literals the sheet owns today; this test fails on anything else, so drift cannot
// grow even while the existing count stands.
func TestAppCSSRawLengthsAreAllowlisted(t *testing.T) {
	for key, reason := range rawLengthAllowlist {
		if strings.TrimSpace(reason) == "" {
			t.Errorf("%s { %s: %s } is excused with no reason; a literal without an argument is the drift the ratchet stops", key.selector, key.property, key.value)
		}
	}

	served := cssDeclarations(servedStylesheet(t))
	if len(served) == 0 {
		t.Fatal("the declaration scan read nothing from the served sheet; the ratchet would pass without reading a rule")
	}
	violations := rawLengthViolations(served)
	for _, decl := range violations {
		t.Errorf("%s { %s: %s } states a raw length no grammar token provides and the inventory does not excuse: take a token, or add %v with the argument for it",
			decl.selector, decl.property, decl.value, rawLengthKey{decl.selector, decl.property, decl.value})
	}

	// The inventory is proved to describe the sheet it freezes, not a sheet that
	// existed once: a stale entry rots silently otherwise (its key excuses
	// nothing), and a parse that stopped matching values would leave the loop
	// above passing vacuously.
	stated := make(map[rawLengthKey]bool, len(served))
	for _, decl := range served {
		stated[rawLengthKey{decl.selector, decl.property, decl.value}] = true
	}
	for key := range rawLengthAllowlist {
		if !stated[key] {
			t.Errorf("%s { %s: %s } is inventoried but the served sheet states no such declaration; a stale entry is an argument for a literal nobody chose", key.selector, key.property, key.value)
		}
	}
}

// The reasons the :root inventory's declarations carry. `:root` is where the
// grammar decides, so its entries argue for a decision rather than a value: a
// palette role is a contrast measurement, a rung is the ladder's step, a measure
// is a reading decision.
const (
	// reasonRootColorScheme: the theme switch.
	reasonRootColorScheme = "the palette switch itself: color-scheme is what makes the browser paint the palette the sheet declares, and it is stated once so no surface can pick a theme"
	// reasonRootPalette: a palette role, in both palettes.
	reasonRootPalette = "a palette role: one colour every surface reads, redeclared under prefers-color-scheme for the dark theme; the pairs are measured (ADR-0002 for contrast, ADR-0018 for attention and the quote ramp), so the value is a measurement and not a preference"
	// reasonRootGlyphCell: the phone row's one state-glyph cell.
	reasonRootGlyphCell = "the phone row's glyph cell: two 1rem glyphs and the var(--space-1) gap between them, fixed so the subject's origin cannot follow the fixture (v2.0 ticket 03)"
	// reasonRootGlyphSlot: the state glyph's reserved slot.
	reasonRootGlyphSlot = "the reserved width of a state glyph's slot (ADR-0018): one fixed track, so text never shifts when a glyph appears or disappears"
	// reasonRootRadius: the panel corner.
	reasonRootRadius = "the one panel corner: every panel and card takes it, so a surface cannot round differently from the panel beside it"
	// reasonRootPageMeasure: the composition of two measures, stated once.
	reasonRootPageMeasure = "the account page's column: two form measures plus the pane gap between them, composed on :root so the three surfaces that take it — the page column, the search results and the compose surface — cannot state three widths that drift apart"
	// reasonRootMeasure: a reading measure.
	reasonRootMeasure = "a reading measure — the shell's cap, the line prose reads at, the width a form's fields run to, the cap on a panel that opens over the page, and the account page whose second column is a list — each a decision about how wide a thing may read, which surfaces compose instead of restating"
	// reasonRootHourRow: the least an hour may be worth in the hour grid.
	// reasonRootContactListMin: the contacts list's floor.
	reasonRootContactListMin = "the floor of a contact row's column: the name and its Edit control on one line, which the contacts page's derived breakpoint is summed from, so the floor and the query cannot state two numbers"
	// reasonRootHourRow: the hour grid's pitch floor.
	reasonRootHourRow = "the hour grid's floor per hour: a timed event's block is drawn as a share of the day column, so an hour below this pitch fails to carry its title and time; twenty-four of them are what a day or week column may not compress under, and the grid therefore scrolls the page on a short window instead of shrinking into it"
	// reasonRootSpaceRung: a rung of the spacing ladder.
	reasonRootSpaceRung = "a rung of the one spacing ladder: every gap, inset and margin in the sheet is a rung, so the ladder is where a step is decided and a surface takes one instead of a number"
	// reasonRootControl: the control scale.
	reasonRootControl = "the control scale: one height and one padding for every text field, select, button and textarea, with the phone's 44px target as the second step, so a control is the same size whatever surface it sits on"
	// reasonRootPane: a pane track.
	reasonRootPane = "a pane track: the sidebar's floor and width, the list's floor and the gap between the columns are the shell's proportions, which no single surface can see"
	// reasonRootTitleStep: the title step.
	reasonRootTitleStep = "the title step (ticket 01): the one size a heading may take, so every title rule consumes it instead of inheriting the browser's h1"
	// reasonRootBulkBar: the bulk bar's declared height.
	reasonRootBulkBar = "the bulk bar's height, declared on :root because two rules in one query consume it — the list's reserve under its last row and the footer's clearance — and both need the same number"
	// reasonRootThemeSwitch: the manual theme's color-scheme pins (ADR-0032).
	reasonRootThemeSwitch = "the manual theme's color-scheme pin: form controls and scrollbars must paint the palette the user chose, whatever the OS reports, so each override block states the scheme its palette is drawn for"
)

// rootDeclarationAllowlist is the frozen inventory of the declarations on :root,
// in both palettes and in the at-rules that redeclare one token. It exists
// because cssDeclarations skips :root by design, which made the ratchet a total
// bypass: `--anything: 3rem` on :root, consumed with var(), was a "token" no test
// had ever argued for. Same discipline as the raw-length inventory — one entry
// per declaration, each with an argument, and a stale entry fails.
//
// What it is: a tripwire at the one block where a new number can be laundered
// into the grammar. What it is not: an audit of the tokens below. Every entry here
// was read off the sheet as it stands, and none of them is thereby the right
// value; the list only means a *new* one has to be argued for.
var rootDeclarationAllowlist = map[rawLengthKey]string{
	{":root", "color-scheme", "light dark"}: reasonRootColorScheme,
	// reasonRootPalette: the light palette.
	{":root", "--bg", "#f4f0d9"}:              reasonRootPalette,
	{":root", "--surface", "#fdf6e3"}:         reasonRootPalette,
	{":root", "--surface-muted", "#efebd4"}:   reasonRootPalette,
	{":root", "--text", "#5c6a72"}:            reasonRootPalette,
	{":root", "--text-muted", "#5f6e5f"}:      reasonRootPalette,
	{":root", "--border", "#e0dcc7"}:          reasonRootPalette,
	{":root", "--border-control", "#7d8c7c"}:  reasonRootPalette,
	{":root", "--control-bg", "#efebd4"}:      reasonRootPalette,
	{":root", "--accent", "#1177a6"}:          reasonRootPalette,
	{":root", "--accent-contrast", "#fdf6e3"}: reasonRootPalette,
	{":root", "--selected", "#e9f0e9"}:        reasonRootPalette,
	{":root", "--danger", "#d22e33"}:          reasonRootPalette,
	{":root", "--warning", "#a35b00"}:         reasonRootPalette,
	{":root", "--focus", "#c07800"}:           reasonRootPalette,
	{":root", "--attention", "#a35b00"}:       reasonRootPalette,
	{":root", "--quote-1-bar", "#1177a6"}:     reasonRootPalette,
	{":root", "--quote-2-bar", "#668c3a"}:     reasonRootPalette,
	{":root", "--quote-3-bar", "#d22e33"}:     reasonRootPalette,

	// reasonRootGlyphSlot, reasonRootRadius: the two single-value decisions.
	{":root", "--glyph-slot", "1.25rem"}: reasonRootGlyphSlot,
	{":root", "--glyph-cell", "2.25rem"}: reasonRootGlyphCell,
	{":root", "--radius", "6px"}:         reasonRootRadius,

	// reasonRootPageMeasure: the account page's column.
	{":root", "--measure-page", "calc(var(--measure-form) * 2 + var(--pane-gap))"}: reasonRootPageMeasure,
	{":root", "--measure-contact-list-min", "18rem"}:                               reasonRootContactListMin,

	// reasonRootMeasure: the measures.
	{":root", "--shell-measure", "84rem"}:  reasonRootMeasure,
	{":root", "--measure-prose", "72ch"}:   reasonRootMeasure,
	{":root", "--measure-form", "30rem"}:   reasonRootMeasure,
	{":root", "--measure-dialog", "34rem"}: reasonRootMeasure,

	// reasonRootHourRow: the hour grid's pitch floor.
	{":root", "--hour-row-min", "2.5rem"}: reasonRootHourRow,

	// reasonRootSpaceRung: the ladder.
	{":root", "--space-1", "0.25rem"}: reasonRootSpaceRung,
	{":root", "--space-2", "0.5rem"}:  reasonRootSpaceRung,
	{":root", "--space-3", "0.75rem"}: reasonRootSpaceRung,
	{":root", "--space-4", "1rem"}:    reasonRootSpaceRung,

	// reasonRootControl: the control scale.
	{":root", "--control-height", "2.25rem"}:            reasonRootControl,
	{":root", "--control-height-touch", "2.75rem"}:      reasonRootControl,
	{":root", "--control-pad-block", "var(--space-1)"}:  reasonRootControl,
	{":root", "--control-pad-inline", "var(--space-3)"}: reasonRootControl,

	// reasonRootPane: the pane tracks and their gap.
	{":root", "--pane-sidebar-min", "12rem"}:   reasonRootPane,
	{":root", "--pane-sidebar-width", "16rem"}: reasonRootPane,
	{":root", "--pane-list-min", "24rem"}:      reasonRootPane,
	{":root", "--pane-gap", "var(--space-3)"}:  reasonRootPane,

	// reasonRootTitleStep: the title step.
	{":root", "--text-title", "1.1rem"}: reasonRootTitleStep,

	// reasonRootThemeSwitch: the manual theme's override blocks (ADR-0032). Each
	// copies one palette verbatim — the measured pairs reasonRootPalette argues
	// for, restated under :root[data-theme=…] so an explicit choice outranks the
	// OS's — plus the color-scheme that makes form controls follow it. The sync
	// test proves the copies never drift from the blocks they restate.
	{":root[data-theme=\"dark\"]", "color-scheme", "dark"}:   reasonRootThemeSwitch,
	{":root[data-theme=\"light\"]", "color-scheme", "light"}: reasonRootThemeSwitch,

	{":root[data-theme=\"dark\"]", "--bg", "#232a2e"}:              reasonRootPalette,
	{":root[data-theme=\"dark\"]", "--surface", "#2d353b"}:         reasonRootPalette,
	{":root[data-theme=\"dark\"]", "--surface-muted", "#343f44"}:   reasonRootPalette,
	{":root[data-theme=\"dark\"]", "--text", "#d3c6aa"}:            reasonRootPalette,
	{":root[data-theme=\"dark\"]", "--text-muted", "#9da9a0"}:      reasonRootPalette,
	{":root[data-theme=\"dark\"]", "--border", "#475258"}:          reasonRootPalette,
	{":root[data-theme=\"dark\"]", "--border-control", "#859289"}:  reasonRootPalette,
	{":root[data-theme=\"dark\"]", "--control-bg", "#232a2e"}:      reasonRootPalette,
	{":root[data-theme=\"dark\"]", "--accent", "#7fbbb3"}:          reasonRootPalette,
	{":root[data-theme=\"dark\"]", "--accent-contrast", "#232a2e"}: reasonRootPalette,
	{":root[data-theme=\"dark\"]", "--selected", "#3a515d"}:        reasonRootPalette,
	{":root[data-theme=\"dark\"]", "--danger", "#f48a8c"}:          reasonRootPalette,
	{":root[data-theme=\"dark\"]", "--warning", "#d9a400"}:         reasonRootPalette,
	{":root[data-theme=\"dark\"]", "--focus", "#dbbc7f"}:           reasonRootPalette,
	{":root[data-theme=\"dark\"]", "--attention", "#d9a400"}:       reasonRootPalette,
	{":root[data-theme=\"dark\"]", "--quote-1-bar", "#7fbbb3"}:     reasonRootPalette,
	{":root[data-theme=\"dark\"]", "--quote-2-bar", "#a7c080"}:     reasonRootPalette,
	{":root[data-theme=\"dark\"]", "--quote-3-bar", "#e67e80"}:     reasonRootPalette,

	{":root[data-theme=\"light\"]", "--bg", "#f4f0d9"}:              reasonRootPalette,
	{":root[data-theme=\"light\"]", "--surface", "#fdf6e3"}:         reasonRootPalette,
	{":root[data-theme=\"light\"]", "--surface-muted", "#efebd4"}:   reasonRootPalette,
	{":root[data-theme=\"light\"]", "--text", "#5c6a72"}:            reasonRootPalette,
	{":root[data-theme=\"light\"]", "--text-muted", "#5f6e5f"}:      reasonRootPalette,
	{":root[data-theme=\"light\"]", "--border", "#e0dcc7"}:          reasonRootPalette,
	{":root[data-theme=\"light\"]", "--border-control", "#7d8c7c"}:  reasonRootPalette,
	{":root[data-theme=\"light\"]", "--control-bg", "#efebd4"}:      reasonRootPalette,
	{":root[data-theme=\"light\"]", "--accent", "#1177a6"}:          reasonRootPalette,
	{":root[data-theme=\"light\"]", "--accent-contrast", "#fdf6e3"}: reasonRootPalette,
	{":root[data-theme=\"light\"]", "--selected", "#e9f0e9"}:        reasonRootPalette,
	{":root[data-theme=\"light\"]", "--danger", "#d22e33"}:          reasonRootPalette,
	{":root[data-theme=\"light\"]", "--warning", "#a35b00"}:         reasonRootPalette,
	{":root[data-theme=\"light\"]", "--focus", "#c07800"}:           reasonRootPalette,
	{":root[data-theme=\"light\"]", "--attention", "#a35b00"}:       reasonRootPalette,
	{":root[data-theme=\"light\"]", "--quote-1-bar", "#1177a6"}:     reasonRootPalette,
	{":root[data-theme=\"light\"]", "--quote-2-bar", "#668c3a"}:     reasonRootPalette,
	{":root[data-theme=\"light\"]", "--quote-3-bar", "#d22e33"}:     reasonRootPalette,

	// reasonRootPalette: the dark palette.
	{":root", "--bg", "#232a2e"}:              reasonRootPalette,
	{":root", "--surface", "#2d353b"}:         reasonRootPalette,
	{":root", "--surface-muted", "#343f44"}:   reasonRootPalette,
	{":root", "--text", "#d3c6aa"}:            reasonRootPalette,
	{":root", "--text-muted", "#9da9a0"}:      reasonRootPalette,
	{":root", "--border", "#475258"}:          reasonRootPalette,
	{":root", "--border-control", "#859289"}:  reasonRootPalette,
	{":root", "--control-bg", "#232a2e"}:      reasonRootPalette,
	{":root", "--accent", "#7fbbb3"}:          reasonRootPalette,
	{":root", "--accent-contrast", "#232a2e"}: reasonRootPalette,
	{":root", "--selected", "#3a515d"}:        reasonRootPalette,
	{":root", "--danger", "#f48a8c"}:          reasonRootPalette,
	{":root", "--warning", "#d9a400"}:         reasonRootPalette,
	{":root", "--focus", "#dbbc7f"}:           reasonRootPalette,
	{":root", "--attention", "#d9a400"}:       reasonRootPalette,
	{":root", "--quote-1-bar", "#7fbbb3"}:     reasonRootPalette,
	{":root", "--quote-2-bar", "#a7c080"}:     reasonRootPalette,
	{":root", "--quote-3-bar", "#e67e80"}:     reasonRootPalette,

	// reasonRootBulkBar: the bulk bar's height.
	{":root", "--bulk-bar-height", "5rem"}: reasonRootBulkBar,
}

// rootDeclarationViolations returns the :root declarations the inventory does not
// list: a token or a literal the grammar never argued for.
func rootDeclarationViolations(declarations []cssDeclaration) []cssDeclaration {
	var violations []cssDeclaration
	for _, decl := range declarations {
		if _, excused := rootDeclarationAllowlist[rawLengthKey{decl.selector, decl.property, decl.value}]; excused {
			continue
		}
		violations = append(violations, decl)
	}
	return violations
}

// TestAppCSSThemeOverridesMatchThePalettes keeps the manual theme's override
// blocks (ADR-0032) identical to the palettes they restate: the dark override
// must carry exactly the media query's dark tokens, and the light override
// exactly :root's, so a palette change lands once and is copied once. A drift
// here would ship a data-theme choice that disagrees with the OS-following
// palette — two dark themes, neither the one the sheet argues for.
//
// The comparison reads whole blocks rather than parseDeclarations' per-selector
// view, because the media query's :root and the grammar's :root share a selector
// text and would merge into one map neither palette could be checked against.
func TestAppCSSThemeOverridesMatchThePalettes(t *testing.T) {
	// blockTokens reads one flat rule body: comments stripped, declarations cut
	// on “;”, each split on its first “:”. Every block this test reads is a
	// custom-property palette with no nested rule, so the flat cut is exact.
	blockTokens := func(opener string) map[string]string {
		css := stripCSSComments(servedStylesheet(t))
		idx := strings.Index(css, opener)
		if idx < 0 {
			t.Fatalf("the sheet has no block opening %q", opener)
		}
		open := strings.Index(css[idx:], "{")
		close := strings.Index(css[idx:], "}")
		if open < 0 || close < 0 || close < open {
			t.Fatalf("the block at %q has no readable body", opener)
		}
		body := css[idx+open+1 : idx+close]
		out := map[string]string{}
		for _, decl := range strings.Split(body, ";") {
			decl = strings.TrimSpace(decl)
			if decl == "" {
				continue
			}
			prop, value, ok := strings.Cut(decl, ":")
			if !ok {
				t.Fatalf("unreadable declaration in the block at %q: %q", opener, decl)
			}
			out[strings.TrimSpace(prop)] = strings.TrimSpace(value)
		}
		return out
	}
	// innerTokens locates opener, then the named inner selector's block inside
	// it — how the media query's :root is reached without cutting the query's
	// own brace first.
	innerTokens := func(opener, inner string) map[string]string {
		css := stripCSSComments(servedStylesheet(t))
		idx := strings.Index(css, opener)
		if idx < 0 {
			t.Fatalf("the sheet has no block opening %q", opener)
		}
		at := strings.Index(css[idx:], inner)
		if at < 0 {
			t.Fatalf("the block at %q states no %q rule", opener, inner)
		}
		return blockTokens(css[idx+at:])
	}
	vars := func(tokens map[string]string) map[string]string {
		out := map[string]string{}
		for prop, value := range tokens {
			if strings.HasPrefix(prop, "--") {
				out[prop] = value
			}
		}
		return out
	}

	// The palette is the token set both palette blocks state: the grammar's
	// :root also carries the theme-independent structural tokens, which the
	// overrides deliberately omit, so the light source is the intersection.
	darkSource := vars(innerTokens("@media (prefers-color-scheme: dark)", ":root"))
	lightRoot := vars(blockTokens(":root {"))
	lightSource := map[string]string{}
	for prop, value := range lightRoot {
		if _, isPalette := darkSource[prop]; isPalette {
			lightSource[prop] = value
		}
	}
	darkOverride := blockTokens(`:root[data-theme="dark"] {`)
	lightOverride := blockTokens(`:root[data-theme="light"] {`)

	if got, want := darkOverride["color-scheme"], "dark"; got != want {
		t.Errorf("dark override color-scheme = %q, want %q: form controls must paint the chosen palette", got, want)
	}
	if got, want := lightOverride["color-scheme"], "light"; got != want {
		t.Errorf("light override color-scheme = %q, want %q: form controls must paint the chosen palette", got, want)
	}
	for _, tc := range []struct {
		name, selector string
		source         map[string]string
	}{
		{"dark override", `:root[data-theme="dark"] {`, darkSource},
		{"light override", `:root[data-theme="light"] {`, lightSource},
	} {
		override := vars(blockTokens(tc.selector))
		if len(override) != len(tc.source) {
			t.Errorf("%s carries %d tokens, want its source's %d", tc.name, len(override), len(tc.source))
		}
		for prop, value := range override {
			if tc.source[prop] != value {
				t.Errorf("%s %s = %q, want its source's %q", tc.name, prop, value, tc.source[prop])
			}
		}
	}
}

// TestAppCSSRootDeclarationsAreInventoried closes the ratchet's bypass: a token
// invented on :root and consumed with var() was invisible to the declaration scan,
// so the grammar could grow a step with no argument. Every :root declaration is
// now frozen here, and the inventory is proved to describe the served block rather
// than a block that existed once.
func TestAppCSSRootDeclarationsAreInventoried(t *testing.T) {
	for key, reason := range rootDeclarationAllowlist {
		// The theme overrides (ADR-0032) are part of this inventory: a root-level
		// palette restated under :root[data-theme=…] is the same kind of decision
		// the grammar's own block makes, so it is argued for here too.
		if key.selector != ":root" && !strings.HasPrefix(key.selector, `:root[data-theme=`) {
			t.Errorf("the :root inventory lists %q, which is not the grammar's block; a token elsewhere has its own argument to make", key.selector)
		}
		if strings.TrimSpace(reason) == "" {
			t.Errorf(":root { %s: %s } is excused with no reason; an entry with no argument is a name, not a decision", key.property, key.value)
		}
	}

	// The stated side reads the grammar's block and the theme overrides alike:
	// the inventory covers both, so the served sheet must state both.
	declarations := rootDeclarations(servedStylesheet(t))
	for _, decl := range parseDeclarations(servedStylesheet(t)) {
		if strings.HasPrefix(decl.selector, `:root[data-theme=`) {
			declarations = append(declarations, decl)
		}
	}
	if len(declarations) == 0 {
		t.Fatal("the scan read no :root declarations; the grammar's block would be exempt without being read at all")
	}
	for _, decl := range rootDeclarationViolations(declarations) {
		t.Errorf(":root { %s: %s } is a grammar decision the inventory does not list: add it with the argument for it, or take an existing token", decl.property, decl.value)
	}

	stated := make(map[rawLengthKey]bool, len(declarations))
	for _, decl := range declarations {
		stated[rawLengthKey{decl.selector, decl.property, decl.value}] = true
	}
	for key := range rootDeclarationAllowlist {
		if !stated[key] {
			t.Errorf(":root { %s: %s } is inventoried but the served block states no such declaration; a stale entry is an argument for a token nobody declares", key.property, key.value)
		}
	}
}

// TestRootDeclarationScanReportsWhatItClaims proves the :root scan both ways
// before its verdict is trusted: an invented token is reported, and the tokens the
// grammar already states are not.
func TestRootDeclarationScanReportsWhatItClaims(t *testing.T) {
	for _, tc := range []struct {
		name   string
		sheet  string
		want   []rawLengthKey
		reason string
	}{
		{
			name:   "an invented token",
			sheet:  ":root {\n  --anything: 3rem;\n}\n",
			want:   []rawLengthKey{{":root", "--anything", "3rem"}},
			reason: "a token nobody argued for is the bypass the inventory closes: consuming it with var() was invisible to the declaration scan",
		},
		{
			name:   "an inventoried token",
			sheet:  ":root {\n  --text-title: 1.1rem;\n}\n",
			reason: "the grammar's own steps are frozen here, not condemned",
		},
		{
			name:   "a token redeclared in a query",
			sheet:  "@media (max-width: 48rem) {\n  :root {\n    --bulk-bar-height: 5rem;\n  }\n}\n",
			reason: "a token redeclared inside an at-rule is still the grammar's block, and the inventory reads it",
		},
		{
			name:   "a surface, not the grammar",
			sheet:  ".x {\n  --anything: 3rem;\n}\n",
			reason: "a token invented on a surface is the declaration scan's business, not this one",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []rawLengthKey
			for _, decl := range rootDeclarationViolations(rootDeclarations(tc.sheet)) {
				got = append(got, rawLengthKey{decl.selector, decl.property, decl.value})
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("scan reported %v, want %v: %s", got, tc.want, tc.reason)
			}
		})
	}
}

// TestRawLengthScanReportsWhatItClaims proves both halves of the ratchet before
// its verdict is trusted: a literal no token provides is reported, and the
// lengths that are structural rather than chosen — a unitless zero, the 1px
// hairline, a share of the box, the viewport's own height — are not, nor is the
// grammar's own block on :root, which exists to declare literals.
func TestRawLengthScanReportsWhatItClaims(t *testing.T) {
	for _, tc := range []struct {
		name   string
		sheet  string
		want   []rawLengthKey
		reason string
	}{
		{
			name:   "an injected surface literal",
			sheet:  "/* == surface: x == */\n.x {\n  padding: 0.4rem;\n}\n",
			want:   []rawLengthKey{{".x", "padding", "0.4rem"}},
			reason: "a surface that states its own inset is the drift the gate exists to catch",
		},
		{
			name:   "an inventoried literal",
			sheet:  ".field label {\n  font-size: 0.9rem;\n}\n",
			reason: "the inventory is what makes the ratchet usable: today's literals are frozen, not condemned",
		},
		{
			name:   "the grammar's own block",
			sheet:  ":root {\n  --space-1: 0.25rem;\n}\n",
			reason: "declaring literals is what :root is for",
		},
		{
			name:   "a zero needs no unit",
			sheet:  ".x {\n  margin: 0;\n}\n",
			reason: "a zero length states nothing to drift",
		},
		{
			name:   "the hairline",
			sheet:  ".x {\n  border: 1px solid var(--border);\n}\n",
			reason: "1px is the edge step's stroke, not a size",
		},
		{
			name:   "a share of the box",
			sheet:  ".x {\n  width: 50%;\n  min-height: 100dvh;\n  max-width: 72ch;\n}\n",
			reason: "a percentage, a viewport unit and a `ch` resolve against the box, the window or the font, so they cannot hard-code a size",
		},
		{
			name:   "a width query's own condition",
			sheet:  "@media (max-width: 48rem) {\n  .x {\n    flex-direction: column;\n  }\n}\n",
			reason: "the breakpoint is the grammar's decision, and the condition is not a declaration a surface states",
		},
		{
			name:   "a sign is part of the length",
			sheet:  ".x {\n  outline-offset: -2px;\n}\n",
			want:   []rawLengthKey{{".x", "outline-offset", "-2px"}},
			reason: "a negative offset is a picked number like any other, so the scan reads the sign instead of excusing the row",
		},
		{
			name:   "one literal, read once",
			sheet:  ".search-chip {\n  border-radius: 999px;\n}\n",
			reason: "999px is inventoried, and the 99px or 9px inside it are not literals of their own; the same rule on a surface the inventory does not know is reported",
		},
		{
			name:   "an unlisted pill",
			sheet:  ".x {\n  border-radius: 999px;\n}\n",
			want:   []rawLengthKey{{".x", "border-radius", "999px"}},
			reason: "the inventory is per declaration: a shipped pill is excused where it ships, not wherever the shape is copied",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []rawLengthKey
			for _, decl := range rawLengthViolations(cssDeclarations(tc.sheet)) {
				got = append(got, rawLengthKey{decl.selector, decl.property, decl.value})
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("scan reported %v, want %v: %s", got, tc.want, tc.reason)
			}
		})
	}
}

// declaredValue returns the value a declaration block states for prop, and
// whether it states it at all. A check on a declaration reads it this way rather
// than as a substring: `margin: 0 0 var(--space-1)` contains "margin: 0", and a
// reserved track whose children bring a margin back grows, which is exactly what
// the substring form could not see.
func declaredValue(rule, prop string) (string, bool) {
	values := declaredValues(rule, prop)
	if len(values) == 0 {
		return "", false
	}
	return values[0], true
}

// declaredValues returns every value a declaration block states for prop, in
// source order. A block may state the same property twice, and CSS applies the
// last one, so a check on a question a block can answer twice reads every value
// rather than the first: `margin: 0; margin-top: var(--space-1)` is a box with a
// top margin.
func declaredValues(rule, prop string) []string {
	var values []string
	for line := range strings.Lines(rule) {
		name, value, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(name) != prop {
			continue
		}
		values = append(values, strings.TrimSuffix(strings.TrimSpace(value), ";"))
	}
	return values
}
