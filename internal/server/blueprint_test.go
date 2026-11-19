package server_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestBlueprintMDMatchesJSON keeps the plan of record and its rendered copy from
// drifting: docs/BLUEPRINT.md must be exactly what scripts/render-blueprint.py
// produces from docs/blueprint.json. The renderer resolves its input and output
// paths relative to the repository root, so the test re-runs it against a copy
// of those two files under t.TempDir() and compares the fresh render with the
// committed markdown. The tracked file is never written.
func TestBlueprintMDMatchesJSON(t *testing.T) {
	python3, err := exec.LookPath("python3")
	if err != nil {
		t.Fatalf("python3 is required to re-render docs/BLUEPRINT.md but is not on PATH (%v): "+
			"install it, then run `python3 scripts/render-blueprint.py`", err)
	}
	root := repoRoot(t)
	committed := readRepoFile(t, root, "docs", "BLUEPRINT.md")
	renderer := readRepoFile(t, root, "scripts", "render-blueprint.py")
	blueprint := readRepoFile(t, root, "docs", "blueprint.json")

	work := t.TempDir()
	writeFile(t, filepath.Join(work, "scripts", "render-blueprint.py"), renderer)
	writeFile(t, filepath.Join(work, "docs", "blueprint.json"), blueprint)

	cmd := exec.CommandContext(t.Context(), python3, filepath.Join(work, "scripts", "render-blueprint.py"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("scripts/render-blueprint.py failed: %v\n%s", err, out)
	}
	rendered := string(readFile(t, filepath.Join(work, "docs", "BLUEPRINT.md")))

	if rendered == committed {
		return
	}
	t.Errorf("docs/BLUEPRINT.md is stale against docs/blueprint.json: "+
		"run `python3 scripts/render-blueprint.py` and commit the result (never edit the markdown by hand).\n%s",
		blueprintDiffExcerpt(committed, rendered))
}

// repoRoot walks up from the test's working directory to the directory holding
// go.mod, so the test finds the repository regardless of where `go test` runs.
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("no go.mod above %s", dir)
		}
		dir = parent
	}
}

// readRepoFile reads a file of the repository at root, joining path.
func readRepoFile(t *testing.T, root string, path ...string) string {
	t.Helper()
	return string(readFile(t, filepath.Join(append([]string{root}, path...)...)))
}

// readFile reads name or fails the test naming it.
func readFile(t *testing.T, name string) []byte {
	t.Helper()
	content, err := os.ReadFile(name)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return content
}

// writeFile writes content to name, creating its parent directory.
func writeFile(t *testing.T, name, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(name), err)
	}
	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

// blueprintDiffExcerpt describes where the committed markdown and the fresh
// render diverge, in at most 2*diffContext+2 lines per side, so a stale render
// names the drift instead of dumping the whole 40 KB file.
func blueprintDiffExcerpt(committed, rendered string) string {
	const diffContext = 8
	committedLines := strings.Split(committed, "\n")
	renderedLines := strings.Split(rendered, "\n")

	first := 0
	for first < min(len(committedLines), len(renderedLines)) &&
		committedLines[first] == renderedLines[first] {
		first++
	}
	start := max(0, first-diffContext)

	var b strings.Builder
	fmt.Fprintf(&b, "committed has %d lines, the render has %d; first difference at line %d\n",
		len(committedLines), len(renderedLines), first+1)
	writeExcerpt := func(label string, lines []string) {
		fmt.Fprintf(&b, "--- %s\n", label)
		if start >= len(lines) {
			b.WriteString("(file ends)\n")
			return
		}
		for i := start; i < min(len(lines), start+2*diffContext+1); i++ {
			fmt.Fprintf(&b, "%6d| %s\n", i+1, lines[i])
		}
	}
	writeExcerpt("committed docs/BLUEPRINT.md", committedLines)
	writeExcerpt("rendered from docs/blueprint.json", renderedLines)
	return b.String()
}
