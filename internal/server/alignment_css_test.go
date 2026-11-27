package server_test

import (
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail"
)

// TestAppCSSActionRowsShareOneCentre proves the two rows that hold a bare link
// beside a boxed control centre them on one line. `.mail-toolbar-actions` held
// the Compose `<button>` (a 36px control box, its label centred) beside seven
// plain anchors with no box of their own, and `.calendar-form .actions` holds
// Save changes beside a bare Delete link the same way: with no `align-items` the
// flex default `stretch` made every anchor as tall as the button while its text
// stayed at the top of that box, so the link ink sat ~7px above the button's
// (measured centre 32 against 39 on `/mail` at 1440×900). `center` rather than
// `baseline`, because it is what the bar above the row already states and what
// `.message-actions`, `.calendar-nav` and `.compose-draft-actions` state too.
func TestAppCSSActionRowsShareOneCentre(t *testing.T) {
	css := servedStylesheet(t)
	for _, row := range []string{".mail-toolbar-actions", ".calendar-form .actions"} {
		rule := cssRule(t, css, row)
		for _, want := range []string{"display: flex", "align-items: center"} {
			if !strings.Contains(rule, want) {
				t.Errorf("%s does not state %q, so its link ink rides the top of the button's box:\n%s", row, want, rule)
			}
		}
	}
}

// cssComment matching the sheet's only comment form.
var cssComment = regexp.MustCompile(`(?s)/\*.*?\*/`)

// topLevelRule is one rule of the served stylesheet outside every at-rule, with
// its selector list split apart. Rules inside a width query are skipped: this
// guard is about the shape a row has at desktop width, and the phone query only
// narrows what the desktop sheet already declares.
type topLevelRule struct {
	selectors []string
	body      string
}

// topLevelRules parses the sheet into the rules a test can then ask about by
// selector, so a guard reads the declarations the browser is served instead of
// trusting a substring anywhere in the file.
func topLevelRules(css string) []topLevelRule {
	css = cssComment.ReplaceAllString(css, "")
	var rules []topLevelRule
	var walk func(text string, nested bool)
	walk = func(text string, nested bool) {
		for i := 0; i < len(text); {
			open := strings.IndexByte(text[i:], '{')
			if open < 0 {
				return
			}
			open += i
			selector := strings.TrimSpace(text[i:open])
			depth, end := 1, open+1
			for end < len(text) && depth > 0 {
				switch text[end] {
				case '{':
					depth++
				case '}':
					depth--
				}
				end++
			}
			body := text[open+1 : end]
			if strings.HasSuffix(body, "}") {
				body = body[:len(body)-1]
			}
			switch {
			case strings.HasPrefix(selector, "@"):
				walk(body, true)
			case !nested:
				rules = append(rules, topLevelRule{selectors: strings.Split(selector, ","), body: body})
			}
			i = end
		}
	}
	walk(css, false)
	return rules
}

var (
	cssClassToken  = regexp.MustCompile(`\.([A-Za-z0-9_-]+)`)
	cssBoxedAnchor = regexp.MustCompile(`\ba\.([A-Za-z0-9_-]+)`)
	cssFlexDisplay = regexp.MustCompile(`display:\s*(inline-)?flex`)
)

// subjectClass returns the class the rule's own element carries: the last class
// token of the selector's subject, so `.calendar-form .actions` answers for the
// row and not for the form around it. A selector with no class ("button") has no
// subject class, because no markup element can be found by it alone.
func subjectClass(selector string) string {
	tokens := cssClassToken.FindAllStringSubmatch(selector, -1)
	if len(tokens) == 0 {
		return ""
	}
	return tokens[len(tokens)-1][1]
}

// unalignedFlexRowClasses returns the classes whose rule makes an element a flex
// row that states no cross-axis alignment. A row that states `align-items`
// anywhere is not a risk, and neither is one that stacks its children in a
// column: there the cross axis is horizontal, so no ink and box can part on the
// block axis.
func unalignedFlexRowClasses(rules []topLevelRule) map[string]bool {
	type rowFacts struct{ flex, aligned, column bool }
	facts := map[string]*rowFacts{}
	for _, rule := range rules {
		for _, selector := range rule.selectors {
			class := subjectClass(selector)
			if class == "" {
				continue
			}
			f, ok := facts[class]
			if !ok {
				f = new(rowFacts)
				facts[class] = f
			}
			if cssFlexDisplay.MatchString(rule.body) {
				f.flex = true
			}
			if strings.Contains(rule.body, "align-items") {
				f.aligned = true
			}
			if strings.Contains(rule.body, "flex-direction: column") {
				f.column = true
			}
		}
	}
	rows := make(map[string]bool, len(facts))
	for class, f := range facts {
		if f.flex && !f.aligned && !f.column {
			rows[class] = true
		}
	}
	return rows
}

// boxedAnchorClasses returns the anchor classes the sheet gives a control's box,
// `display: inline-flex` with `align-items: center`. An anchor wearing one of
// them lines its own ink up inside its own box, which is why it is not a bare
// anchor even though it is an `<a>`: `.compose`'s sent view holds two of them
// beside each other on purpose.
func boxedAnchorClasses(rules []topLevelRule) map[string]bool {
	boxed := map[string]bool{}
	for _, rule := range rules {
		if !strings.Contains(rule.body, "display: inline-flex") || !strings.Contains(rule.body, "align-items") {
			continue
		}
		for _, selector := range rule.selectors {
			for _, match := range cssBoxedAnchor.FindAllStringSubmatch(selector, -1) {
				boxed[match[1]] = true
			}
		}
	}
	return boxed
}

var (
	markupTag   = regexp.MustCompile(`<(/?)([A-Za-z][A-Za-z0-9]*)([^<>]*)>`)
	markupClass = regexp.MustCompile(`class="([^"]*)"`)
)

// markupVoid lists the elements that never take a closing tag, so the tag scan
// below does not expect one and mis-nest everything after it.
var markupVoid = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true, "hr": true,
	"img": true, "input": true, "link": true, "meta": true, "param": true,
	"source": true, "track": true, "wbr": true,
}

// markupElement is one element of a template with its direct children, which is
// all the guard needs: whether a row stretches its links is the row's own
// property, so an anchor declared in a nested block must not answer for it.
type markupElement struct {
	tag      string
	classes  []string
	children []markupElement
}

// parseMarkup reads a template fragment into an element tree. The stack holds
// the open elements themselves, and each one is the newest child of its parent
// while it is open, so no append can move an element that is still being filled.
func parseMarkup(src string) *markupElement {
	root := new(markupElement)
	stack := []*markupElement{root}
	for _, m := range markupTag.FindAllStringSubmatch(src, -1) {
		closing, tag, attrs := m[1] == "/", strings.ToLower(m[2]), m[3]
		if closing {
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
			continue
		}
		var classes []string
		if c := markupClass.FindStringSubmatch(attrs); c != nil {
			classes = strings.Fields(c[1])
		}
		parent := stack[len(stack)-1]
		parent.children = append(parent.children, markupElement{tag: tag, classes: classes})
		if markupVoid[tag] || strings.HasSuffix(strings.TrimSpace(attrs), "/") {
			continue
		}
		stack = append(stack, &parent.children[len(parent.children)-1])
	}
	return root
}

// bareAnchorRowFindings returns one line per element that is a flex row without
// align-items and holds a bare anchor beside a control. Those are the rows that
// can show the toolbar's ink offset, whether or not they do today.
func bareAnchorRowFindings(templates fs.FS, rows, boxed map[string]bool) ([]string, error) {
	names, err := fs.Glob(templates, "partials/*.html")
	if err != nil {
		return nil, err
	}
	slices.Sort(names)
	var findings []string
	seen := 0
	for _, name := range names {
		src, err := fs.ReadFile(templates, name)
		if err != nil {
			return nil, err
		}
		var visit func(element *markupElement)
		visit = func(element *markupElement) {
			for i := range element.children {
				element := &element.children[i]
				var rowClass string
				for _, class := range element.classes {
					if rows[class] {
						rowClass = class
						break
					}
				}
				if rowClass != "" {
					seen++
					var bare, control bool
					for _, child := range element.children {
						isBoxed := slices.ContainsFunc(child.classes, func(class string) bool { return boxed[class] })
						switch {
						case child.tag == "a" && !isBoxed:
							bare = true
						case child.tag == "button" || isBoxed:
							control = true
						}
					}
					if bare && control {
						findings = append(findings, fmt.Sprintf(
							"%s: <%s class=%q> holds a bare anchor beside a control but states no align-items",
							name, element.tag, strings.Join(element.classes, " ")))
					}
				}
				visit(element)
			}
		}
		visit(parseMarkup(string(src)))
	}
	if seen == 0 {
		return nil, fmt.Errorf("no template element carries a flex row class, so the guard read nothing")
	}
	return findings, nil
}

// TestAppCSSFlexRowsWithBareAnchorsStateAlignment is the lint-style guard the
// large-display diagnosis asked for: a bare anchor beside a button in a flex row
// that states no `align-items` reintroduces the toolbar's ink offset, so the row
// must state one. The guard reads what it can actually parse — the served
// stylesheet for the rows and the sheet's own `a.<class>` box rules for the
// anchors that carry a box of their own — and it is itself checked against a
// copy of the sheet with the toolbar's declaration removed, so a scanner that
// quietly stopped matching cannot pass.
func TestAppCSSFlexRowsWithBareAnchorsStateAlignment(t *testing.T) {
	css := servedStylesheet(t)
	findings, err := bareAnchorRowFindings(webmail.Templates(), unalignedFlexRowClasses(topLevelRules(css)), boxedAnchorClasses(topLevelRules(css)))
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range findings {
		t.Errorf("%s\nwith no align-items the flex default stretch makes the anchor as tall as the control with its text at the top, so the two inks part", finding)
	}

	// The same guard, run against the sheet as it was before ticket 14: the
	// toolbar's declaration taken out must be reported, or the guard proves
	// nothing about the tree it passes.
	toolbar := cssRule(t, css, ".mail-toolbar-actions")
	if !strings.Contains(toolbar, "align-items: center") {
		t.Fatalf(".mail-toolbar-actions states no align-items, so the guard has nothing to remove:\n%s", toolbar)
	}
	stretched := strings.Replace(css, toolbar, strings.Replace(toolbar, "align-items: center;\n", "", 1), 1)
	rules := topLevelRules(stretched)
	selfCheck, err := bareAnchorRowFindings(webmail.Templates(), unalignedFlexRowClasses(rules), boxedAnchorClasses(rules))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(selfCheck, func(finding string) bool { return strings.Contains(finding, "mail-toolbar-actions") }) {
		t.Errorf("the guard does not report the toolbar row once its align-items is removed, so it cannot catch the bug it exists for: %v", selfCheck)
	}
}
