package webmail

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// TestADRIndexListsEveryDecision fails when docs/adr/ holds an ADR the index
// does not list, so adding a decision without its index line cannot pass the
// gate. The index is the only place a set of 23+ numbered decisions is
// navigable, and a missing row is invisible in review.
func TestADRIndexListsEveryDecision(t *testing.T) {
	entries, err := os.ReadDir("docs/adr")
	if err != nil {
		t.Fatalf("read docs/adr: %v", err)
	}

	var onDisk []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".md") || name == "README.md" {
			continue
		}
		onDisk = append(onDisk, name)
	}
	if len(onDisk) == 0 {
		t.Fatal("docs/adr has no ADR files; the test is looking in the wrong place")
	}

	index, err := os.ReadFile("docs/adr/README.md")
	if err != nil {
		t.Fatalf("read docs/adr/README.md: %v", err)
	}

	var missing []string
	for _, name := range onDisk {
		// Each ADR has exactly one index row, linking to the file by its name.
		if !strings.Contains(string(index), "("+name+")") {
			missing = append(missing, name)
		}
	}
	slices.Sort(missing)
	if len(missing) > 0 {
		t.Errorf("docs/adr/README.md does not list %d ADR(s): %v\n"+
			"Add one row per ADR in the same commit that adds the file.", len(missing), missing)
	}
}
