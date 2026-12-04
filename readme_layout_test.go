package webmail

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
)

// TestReadmeLayoutListsEveryPackage keeps the README's "How it is built" block
// in step with the tree. The block is prose an operator reads to learn what the
// module is made of, so it must not name a package that was deleted, and it must
// not omit one that exists: both failures were live before this test (a deleted
// `internal/deps` was listed, and three packages were missing).
func TestReadmeLayoutListsEveryPackage(t *testing.T) {
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatalf("read README.md: %v", err)
	}

	listed, err := readmeInternalPackages(string(readme))
	if err != nil {
		t.Fatalf("parse the internal/ block in README.md: %v", err)
	}
	present := internalPackageDirs(t)

	if missing, extra := diffSets(present, listed); len(missing) > 0 || len(extra) > 0 {
		t.Errorf("README.md's internal/ block is out of step with the tree:\n"+
			"  missing from README.md: %v\n  listed but absent:     %v\n"+
			"Update the \"How it is built\" block.", missing, extra)
	}
}

// readmeInternalPackages returns the names listed one level under `internal/`
// in the README's `text` layout block. Deeper entries (`storage/conformance/`)
// describe a listed package and are not top-level names.
func readmeInternalPackages(readme string) (map[string]bool, error) {
	const open, close = "```text\n", "```"

	start := strings.Index(readme, open)
	if start < 0 {
		return nil, errNoLayoutBlock
	}
	body := readme[start+len(open):]
	end := strings.Index(body, close)
	if end < 0 {
		return nil, errNoLayoutBlock
	}

	names := make(map[string]bool)
	inInternal := false
	for line := range strings.SplitSeq(body[:end], "\n") {
		if strings.TrimSpace(line) == "internal/" {
			inInternal = true
			continue
		}
		if !inInternal || strings.TrimSpace(line) == "" {
			continue
		}
		// Top-level entries are indented exactly two spaces; the block is
		// otherwise top-level paths at column 0.
		if !strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "   ") {
			inInternal = false
			continue
		}
		name, _, _ := strings.Cut(strings.TrimSpace(line), "/")
		names[name] = true
	}
	if len(names) == 0 {
		return nil, errNoLayoutBlock
	}
	return names, nil
}

func internalPackageDirs(t *testing.T) map[string]bool {
	t.Helper()

	entries, err := os.ReadDir("internal")
	if err != nil {
		t.Fatalf("read internal/: %v", err)
	}
	names := make(map[string]bool, len(entries))
	for _, e := range entries {
		if !e.IsDir() || e.Name() == "testdata" {
			continue
		}
		names[e.Name()] = true
	}
	return names
}

func diffSets(want, got map[string]bool) (missing, extra []string) {
	for name := range want {
		if !got[name] {
			missing = append(missing, name)
		}
	}
	for name := range got {
		if !want[name] {
			extra = append(extra, name)
		}
	}
	slices.Sort(missing)
	slices.Sort(extra)
	return missing, extra
}

var errNoLayoutBlock = errors.New("README.md has no `text` layout block listing internal/")
