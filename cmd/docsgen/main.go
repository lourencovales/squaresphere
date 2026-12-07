// Command docsgen writes the documentation sections that are derived from
// code, so the documents cannot drift from the router or the stylesheet.
//
// It is the only machine reader of documentation in this repository: the
// prose-reading tests were deleted in favour of it (ADR-0027). Two sections are
// derived today — the route inventory in docs/compatibility.md, from the
// registrations in internal/server/routes.go, and DESIGN.md's token
// frontmatter, from the custom properties in static/app.css.
//
// Run it with ./scripts/docs.sh. Without -check it rewrites both files in
// place; with -check it prints which of them is stale and exits 1, leaving the
// tree alone.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	check := flag.Bool("check", false, "report stale derived sections instead of rewriting them")
	root := flag.String("root", ".", "repository root")
	flag.Parse()

	if err := run(*root, *check); err != nil {
		fmt.Fprintln(os.Stderr, "docsgen:", err)
		os.Exit(1)
	}
}

func run(root string, check bool) error {
	targets := []struct {
		name   string
		render func(root, doc string) (string, error)
	}{
		{"docs/compatibility.md", renderCompatibility},
		{"docs/DESIGN.md", renderDesign},
	}

	var stale []string
	for _, target := range targets {
		path := filepath.Join(root, target.name)
		current, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", target.name, err)
		}
		want, err := target.render(root, string(current))
		if err != nil {
			return fmt.Errorf("%s: %w", target.name, err)
		}
		if want == string(current) {
			continue
		}
		stale = append(stale, target.name)
		if !check {
			if err := os.WriteFile(path, []byte(want), 0o644); err != nil {
				return fmt.Errorf("write %s: %w", target.name, err)
			}
		}
	}

	if len(stale) == 0 {
		return nil
	}
	if check {
		return fmt.Errorf("stale derived sections in %v — run ./scripts/docs.sh", stale)
	}
	fmt.Println("rewrote", stale)
	return nil
}

var errNoBlock = errors.New("the marked block is missing")
