package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const (
	routesBlockBegin = "<!-- begin:routes -->"
	routesBlockEnd   = "<!-- end:routes -->"
	routesSource     = "internal/server/routes.go"
)

// route is one registered method+path, with whether it is behind the session
// guard. The document promises routes; the access column is what a reader
// needs to know which they can reach without signing in.
type route struct {
	method string
	path   string
	access string
}

// renderCompatibility regenerates the route inventory between the markers in
// docs/compatibility.md from the registrations in internal/server/routes.go.
func renderCompatibility(root, doc string) (string, error) {
	src, err := os.ReadFile(filepath.Join(root, routesSource))
	if err != nil {
		return "", fmt.Errorf("read %s: %w", routesSource, err)
	}

	routes, err := routesFromSource(string(src))
	if err != nil {
		return "", err
	}
	if len(routes) == 0 {
		return "", fmt.Errorf("%s registers no routes; the parser is looking at the wrong call shape", routesSource)
	}

	return replaceBlock(doc, routesBlockBegin, routesBlockEnd, routeTable(routes))
}

// routesFromSource extracts every route registration: a call on `reg` to
// Handle or HandleFunc whose first argument is a constant "METHOD /path"
// string. Access is decided by whether the handler expression is wrapped in
// the session guard.
func routesFromSource(src string) ([]route, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, routesSource, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", routesSource, err)
	}

	var routes []route
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		recv, ok := sel.X.(*ast.Ident)
		if !ok || recv.Name != "reg" || (sel.Sel.Name != "Handle" && sel.Sel.Name != "HandleFunc") {
			return true
		}
		lit, ok := call.Args[0].(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		pattern, err := strconv.Unquote(lit.Value)
		if err != nil {
			return true
		}
		method, path, ok := strings.Cut(pattern, " ")
		if !ok {
			return true
		}
		access := "public"
		for _, arg := range call.Args[1:] {
			if callsMethodNamed(arg, "requireAuth") {
				access = "session"
				break
			}
		}
		routes = append(routes, route{method: method, path: path, access: access})
		return true
	})

	sort.Slice(routes, func(i, j int) bool {
		if routes[i].path != routes[j].path {
			return routes[i].path < routes[j].path
		}
		return routes[i].method < routes[j].method
	})
	return routes, nil
}

// callsMethodNamed reports whether expr contains a call to a method with the
// given name, which is how a handler is wrapped in the session guard.
func callsMethodNamed(expr ast.Expr, name string) bool {
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if ok && sel.Sel.Name == name {
			found = true
		}
		return !found
	})
	return found
}

// routeTable renders the inventory. The path is the sort key, so the table
// reads as the tree an operator navigates rather than as routes.go's order.
func routeTable(routes []route) string {
	var b strings.Builder
	b.WriteString("| Route | Access |\n| --- | --- |\n")
	for _, r := range routes {
		fmt.Fprintf(&b, "| `%s %s` | %s |\n", r.method, r.path, r.access)
	}
	return b.String()
}

// replaceBlock swaps the content between the two markers, keeping the markers
// themselves so the generator can find the block again.
func replaceBlock(doc, begin, end, body string) (string, error) {
	start := strings.Index(doc, begin)
	if start < 0 {
		return "", fmt.Errorf("%w: %s", errNoBlock, begin)
	}
	start += len(begin)
	stop := strings.Index(doc[start:], end)
	if stop < 0 {
		return "", fmt.Errorf("%w: %s", errNoBlock, end)
	}
	stop += start
	return doc[:start] + "\n" + strings.TrimRight(body, "\n") + "\n" + doc[stop:], nil
}
