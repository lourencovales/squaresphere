package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const stylesheetPath = "static/app.css"

// designTokens is everything DESIGN.md's frontmatter states and app.css
// declares: the dark palette, the type rules, the one radius and the spacing
// ladder. Order is preserved from the stylesheet so the document reads in the
// order the sheet paints.
type designTokens struct {
	colours    [][2]string
	bodyFont   string
	bodySize   string
	bodyHeight string
	monoFont   string
	radius     string
	spacing    [][2]string
}

// renderDesign rewrites DESIGN.md's YAML frontmatter from the stylesheet, so
// the palette table in the document is a view of app.css rather than a second
// copy of it. The keys above `colors:` are prose the generator leaves alone.
func renderDesign(root, doc string) (string, error) {
	css, err := os.ReadFile(filepath.Join(root, stylesheetPath))
	if err != nil {
		return "", fmt.Errorf("read %s: %w", stylesheetPath, err)
	}
	tokens, err := tokensFromCSS(string(css))
	if err != nil {
		return "", err
	}

	front, rest, err := splitFrontmatter(doc)
	if err != nil {
		return "", err
	}
	head, err := frontmatterHead(front)
	if err != nil {
		return "", err
	}
	return "---\n" + head + tokens.frontmatter() + "---\n" + rest, nil
}

// tokensFromCSS reads the custom properties the frontmatter states: the dark
// palette (the document describes the dark theme), and the light :root block's
// spacing ladder and radius, which is where the grammar declares them.
func tokensFromCSS(css string) (designTokens, error) {
	// Comments are stripped first: the sheet's own header comments mention
	// "prefers-color-scheme: dark", and anchoring on the first occurrence of that
	// string inside prose finds the light palette instead of the dark one.
	css = stripComments(css)

	dark, err := customProperties(css, "prefers-color-scheme: dark")
	if err != nil {
		return designTokens{}, err
	}
	light, err := customProperties(css, ":root")
	if err != nil {
		return designTokens{}, err
	}

	var tokens designTokens
	for _, decl := range dark.order {
		if !isHexColour(dark.values[decl]) {
			continue
		}
		tokens.colours = append(tokens.colours, [2]string{strings.TrimPrefix(decl, "--"), dark.values[decl]})
	}
	if len(tokens.colours) == 0 {
		return designTokens{}, fmt.Errorf("%s's dark palette declares no colour tokens", stylesheetPath)
	}

	font, ok := ruleDeclarations(css, "body")["font"]
	if !ok {
		return designTokens{}, fmt.Errorf("%s states no `font` shorthand on body, which DESIGN.md's type rules describe", stylesheetPath)
	}
	if tokens.bodySize, tokens.bodyHeight, tokens.bodyFont, err = splitFontShorthand(font); err != nil {
		return designTokens{}, err
	}
	if tokens.monoFont, ok = firstFontFamily(css, "ui-monospace"); !ok {
		return designTokens{}, fmt.Errorf("%s declares no mono font stack", stylesheetPath)
	}
	tokens.radius = light.values["--radius"]
	if tokens.radius == "" {
		return designTokens{}, fmt.Errorf("%s's :root declares no --radius", stylesheetPath)
	}

	for _, decl := range light.order {
		step, ok := strings.CutPrefix(decl, "--space-")
		if !ok {
			continue
		}
		tokens.spacing = append(tokens.spacing, [2]string{step, light.values[decl]})
	}
	sort.Slice(tokens.spacing, func(i, j int) bool { return tokens.spacing[i][0] < tokens.spacing[j][0] })
	return tokens, nil
}

// frontmatter renders the derived keys in the shape the design-document format
// uses: quoted colours, a quoted numeric spacing key, and the two type roles.
func (t designTokens) frontmatter() string {
	var b strings.Builder
	b.WriteString("colors:\n")
	for _, colour := range t.colours {
		fmt.Fprintf(&b, "  %s: %q\n", colour[0], colour[1])
	}
	b.WriteString("typography:\n")
	b.WriteString("  body:\n")
	fmt.Fprintf(&b, "    fontFamily: %s\n", t.bodyFont)
	fmt.Fprintf(&b, "    fontSize: %s\n", t.bodySize)
	fmt.Fprintf(&b, "    lineHeight: %s\n", t.bodyHeight)
	b.WriteString("  mono:\n")
	fmt.Fprintf(&b, "    fontFamily: %s\n", t.monoFont)
	b.WriteString("rounded:\n")
	fmt.Fprintf(&b, "  base: %s\n", t.radius)
	b.WriteString("spacing:\n")
	for _, step := range t.spacing {
		fmt.Fprintf(&b, "  %q: %s\n", step[0], step[1])
	}
	return b.String()
}

// splitFrontmatter cuts DESIGN.md at its two `---` fences.
func splitFrontmatter(doc string) (front, rest string, err error) {
	if !strings.HasPrefix(doc, "---\n") {
		return "", "", fmt.Errorf("DESIGN.md does not open with a YAML frontmatter fence")
	}
	end := strings.Index(doc[len("---\n"):], "\n---\n")
	if end < 0 {
		return "", "", fmt.Errorf("DESIGN.md's frontmatter is not closed by a second --- fence")
	}
	end += len("---\n")
	return doc[len("---\n") : end+1], doc[end+len("\n---\n"):], nil
}

// frontmatterHead returns the hand-written keys above `colors:`, which name the
// document rather than describe the stylesheet.
func frontmatterHead(front string) (string, error) {
	idx := strings.Index(front, "colors:")
	if idx < 0 {
		return "", fmt.Errorf("DESIGN.md's frontmatter has no colors mapping to regenerate")
	}
	return front[:idx], nil
}

// cssBlock is one brace-delimited block of declarations, in declaration order.
type cssBlock struct {
	order  []string
	values map[string]string
}

// customProperties returns the custom properties of the first block anchored by
// anchor: for ":root" that is the light palette, and for the dark media query
// it is the nested :root beneath it.
func customProperties(css, anchor string) (cssBlock, error) {
	at := strings.Index(css, anchor)
	if at < 0 {
		return cssBlock{}, fmt.Errorf("%s has no %q block", stylesheetPath, anchor)
	}
	brace := strings.Index(css[at:], "{")
	if brace < 0 {
		return cssBlock{}, fmt.Errorf("%s's %q block is not brace-delimited", stylesheetPath, anchor)
	}
	body, ok := balancedBlock(css[at+brace:])
	if !ok {
		return cssBlock{}, fmt.Errorf("%s's %q block is not closed", stylesheetPath, anchor)
	}
	if anchor != ":root" {
		inner := strings.Index(body, ":root")
		if inner < 0 {
			return cssBlock{}, fmt.Errorf("%s's %q block holds no :root", stylesheetPath, anchor)
		}
		body, ok = balancedBlock(body[inner+len(":root"):])
		if !ok {
			return cssBlock{}, fmt.Errorf("%s's %q :root is not closed", stylesheetPath, anchor)
		}
	}

	block := cssBlock{values: make(map[string]string)}
	for decl := range strings.SplitSeq(body, ";") {
		name, value, ok := strings.Cut(decl, ":")
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		if !ok || !strings.HasPrefix(name, "--") {
			continue
		}
		if _, seen := block.values[name]; seen {
			continue
		}
		block.order = append(block.order, name)
		block.values[name] = value
	}
	return block, nil
}

// stripComments removes CSS comments, so an anchor cannot match prose.
func stripComments(css string) string {
	var b strings.Builder
	for {
		open := strings.Index(css, "/*")
		if open < 0 {
			b.WriteString(css)
			return b.String()
		}
		b.WriteString(css[:open])
		close := strings.Index(css[open:], "*/")
		if close < 0 {
			return b.String()
		}
		css = css[open+close+len("*/"):]
	}
}

// balancedBlock returns the declarations between the opening brace at the start
// of s and its matching close, ignoring comments and nested braces.
func balancedBlock(s string) (string, bool) {
	var b strings.Builder
	depth := 0
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '{':
			depth++
			if depth == 1 {
				continue
			}
		case s[i] == '}':
			depth--
			if depth == 0 {
				return b.String(), true
			}
		}
		if depth >= 1 {
			b.WriteByte(s[i])
		}
	}
	return "", false
}

// ruleDeclarations returns the declarations of the first rule whose selector is
// exactly selector.
func ruleDeclarations(css, selector string) map[string]string {
	decls := make(map[string]string)
	for chunk := range strings.SplitSeq(css, "}") {
		head, body, ok := strings.Cut(chunk, "{")
		if !ok {
			continue
		}
		if last := strings.LastIndex(head, "}"); last >= 0 {
			head = head[last+1:]
		}
		if strings.TrimSpace(head) != selector {
			continue
		}
		for decl := range strings.SplitSeq(body, ";") {
			name, value, ok := strings.Cut(decl, ":")
			if !ok {
				continue
			}
			decls[strings.TrimSpace(name)] = strings.TrimSpace(value)
		}
		return decls
	}
	return decls
}

// splitFontShorthand reads "15px/1.5 family stack" into its three parts.
func splitFontShorthand(font string) (size, height, family string, err error) {
	first, family, ok := strings.Cut(strings.TrimSpace(font), " ")
	if !ok {
		return "", "", "", fmt.Errorf("body's font shorthand %q has no family", font)
	}
	size, height, ok = strings.Cut(first, "/")
	if !ok {
		return "", "", "", fmt.Errorf("body's font shorthand %q states no size/line-height pair", font)
	}
	return size, height, family, nil
}

// firstFontFamily returns the first font-family declaration mentioning marker.
func firstFontFamily(css, marker string) (string, bool) {
	for line := range strings.SplitSeq(css, "\n") {
		trimmed := strings.TrimSpace(line)
		value, ok := strings.CutPrefix(trimmed, "font-family:")
		if !ok {
			continue
		}
		value = strings.TrimSuffix(strings.TrimSpace(value), ";")
		if strings.Contains(value, marker) {
			return value, true
		}
	}
	return "", false
}

func isHexColour(value string) bool {
	if len(value) < 4 || len(value) > 9 || value[0] != '#' {
		return false
	}
	for _, r := range value[1:] {
		isHex := (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')
		if !isHex {
			return false
		}
	}
	return true
}
