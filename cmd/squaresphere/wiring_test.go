package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"
)

// TestServerConstructionWiresUndoMover pins the one thing no other test can: that
// the entrypoint hands the built server an undo mover.
//
// internal/server's own tests supply the seam themselves, so they stay green
// whether or not production wires it; a server built without it silently offers
// no undo toast at all (undo.go: "A server built without it offers no toast"),
// and POST /undo/{id} can never claim an entry. That is exactly the defect the
// visual pass caught in ticket 05, after the unit and handler tests had passed.
// Building the entrypoint's server in a test is not an option — main() opens the
// configured storage backend and listens — so the option list is read out of the
// source instead: removed from the server.New call, this test fails.
func TestServerConstructionWiresUndoMover(t *testing.T) {
	t.Parallel()

	opts := serverNewOptions(t, "main.go")
	if !slices.Contains(opts, "WithUndoMover") {
		t.Errorf("cmd/squaresphere/main.go's server.New call passes %v, want WithUndoMover among them: "+
			"without it the undo toast never renders and POST /undo/{id} cannot claim an entry", opts)
	}
}

// serverNewOptions returns the server.Option constructors passed to the
// package's server.New call in the named file, in source order.
func serverNewOptions(t *testing.T, filename string) []string {
	t.Helper()

	file, err := parser.ParseFile(token.NewFileSet(), filename, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse %s: %v", filename, err)
	}

	var opts []string
	found := false
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "server" && sel.Sel.Name == "New" {
			found = true
			for _, arg := range call.Args {
				if opt, ok := arg.(*ast.CallExpr); ok {
					if optSel, ok := opt.Fun.(*ast.SelectorExpr); ok &&
						strings.HasPrefix(optSel.Sel.Name, "With") {
						opts = append(opts, optSel.Sel.Name)
					}
				}
			}
		}
		return true
	})
	if !found {
		t.Fatalf("%s has no server.New call to inspect", filename)
	}
	return opts
}
