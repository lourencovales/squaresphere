package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRoutesFromSourceReadsTheRegistrationShape(t *testing.T) {
	t.Parallel()

	src := `package server

func (s *Server) registerRoutes(reg routeRegistrar, static fs.FS) {
	reg.HandleFunc("GET /healthz", s.handleHealthz)
	reg.Handle("GET /mail", s.requireAuth(http.HandlerFunc(s.handleMail)))
	reg.HandleFunc("POST /login", s.handleLoginPost)
	reg.Handle("GET /static/", http.StripPrefix("/static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})))
}
`
	routes, err := routesFromSource(src)
	if err != nil {
		t.Fatalf("routesFromSource: %v", err)
	}
	want := []route{
		{method: "GET", path: "/healthz", access: "public"},
		{method: "POST", path: "/login", access: "public"},
		{method: "GET", path: "/mail", access: "session"},
		{method: "GET", path: "/static/", access: "public"},
	}
	if len(routes) != len(want) {
		t.Fatalf("routes = %v, want %v", routes, want)
	}
	for i := range want {
		if routes[i] != want[i] {
			t.Errorf("routes[%d] = %v, want %v", i, routes[i], want[i])
		}
	}
}

func TestRouteTableRendersTheGivenOrder(t *testing.T) {
	t.Parallel()

	table := routeTable([]route{
		{method: "GET", path: "/mail", access: "session"},
		{method: "POST", path: "/mail", access: "session"},
	})
	lines := strings.Split(strings.TrimSpace(table), "\n")
	if len(lines) != 4 {
		t.Fatalf("table = %q, want a header, a rule and two rows", table)
	}
	if !strings.Contains(lines[2], "`GET /mail`") || !strings.Contains(lines[3], "`POST /mail`") {
		t.Errorf("rows = %q, want the order it was given", table)
	}
}

func TestReplaceBlockKeepsMarkersAndTrimsOldBody(t *testing.T) {
	t.Parallel()

	doc := "before\n<!-- begin:x -->\nold\n<!-- end:x -->\nafter\n"
	got, err := replaceBlock(doc, "<!-- begin:x -->", "<!-- end:x -->", "new\n")
	if err != nil {
		t.Fatalf("replaceBlock: %v", err)
	}
	want := "before\n<!-- begin:x -->\nnew\n<!-- end:x -->\nafter\n"
	if got != want {
		t.Errorf("replaceBlock = %q, want %q", got, want)
	}

	if _, err := replaceBlock("no markers here", "<!-- begin:x -->", "<!-- end:x -->", ""); err == nil {
		t.Error("replaceBlock accepted a document with no markers")
	}
}

func TestTokensFromCSSAnchorsOnBlocksNotComments(t *testing.T) {
	t.Parallel()

	css := `/* Theme: prefers-color-scheme: dark is honoured via color-scheme. */
:root {
  --bg: #f4f0d9;
  --radius: 6px;
  --space-1: 0.25rem;
  --space-2: 0.5rem;
}

@media (prefers-color-scheme: dark) {
  :root {
    --bg: #232a2e;
    --accent: #7fbbb3;
    --text: #d3c6aa;
  }
}

body {
  margin: 0;
  font: 15px/1.5 system-ui, sans-serif;
}

code {
  font-family: ui-monospace, Menlo, monospace;
}
`
	tokens, err := tokensFromCSS(css)
	if err != nil {
		t.Fatalf("tokensFromCSS: %v", err)
	}
	if len(tokens.colours) != 3 {
		t.Fatalf("colours = %v, want the dark block's three tokens", tokens.colours)
	}
	if tokens.colours[0] != [2]string{"bg", "#232a2e"} {
		t.Errorf("colours[0] = %v, want the dark block's first token, not the light one from the header comment", tokens.colours[0])
	}
	if tokens.bodySize != "15px" || tokens.bodyHeight != "1.5" || tokens.bodyFont != "system-ui, sans-serif" {
		t.Errorf("type = %q %q %q, want 15px / 1.5 / system-ui, sans-serif",
			tokens.bodySize, tokens.bodyHeight, tokens.bodyFont)
	}
	if tokens.monoFont != "ui-monospace, Menlo, monospace" {
		t.Errorf("mono = %q", tokens.monoFont)
	}
	if tokens.radius != "6px" {
		t.Errorf("radius = %q, want 6px", tokens.radius)
	}
	if len(tokens.spacing) != 2 || tokens.spacing[0] != [2]string{"1", "0.25rem"} {
		t.Errorf("spacing = %v, want the ladder in step order", tokens.spacing)
	}

	rendered := tokens.frontmatter()
	for _, want := range []string{
		"colors:\n  bg: \"#232a2e\"\n",
		"typography:\n  body:\n    fontFamily: system-ui, sans-serif\n    fontSize: 15px\n    lineHeight: 1.5\n",
		"rounded:\n  base: 6px\n",
		"spacing:\n  \"1\": 0.25rem\n",
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("frontmatter() is missing %q:\n%s", want, rendered)
		}
	}
}

func TestRenderDesignKeepsTheHandWrittenHead(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeFile(t, filepath.Join(root, "static", "app.css"), `:root {
  --radius: 6px;
  --space-1: 0.25rem;
}
@media (prefers-color-scheme: dark) {
  :root {
    --bg: #232a2e;
  }
}
body {
  font: 15px/1.5 system-ui, sans-serif;
}
code {
  font-family: ui-monospace, monospace;
}
`)
	doc := "---\nversion: alpha\nname: Webmail\ncolors:\n  bg: \"#000000\"\n---\n\n## Overview\n"

	got, err := renderDesign(root, doc)
	if err != nil {
		t.Fatalf("renderDesign: %v", err)
	}
	if !strings.HasPrefix(got, "---\nversion: alpha\nname: Webmail\ncolors:\n  bg: \"#232a2e\"\n") {
		t.Errorf("renderDesign lost the hand-written frontmatter keys:\n%s", got)
	}
	if !strings.HasSuffix(got, "---\n\n## Overview\n") {
		t.Errorf("renderDesign damaged the body:\n%s", got)
	}
}

// writeFile writes a fixture, creating its parent directories.
func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
