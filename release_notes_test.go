package squaresphere

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestReleaseNotesExtraction pins the release body the tag workflow publishes.
// The extraction was a step-line in release.yaml with no test: it matched the
// tag as a regex, ended only at a heading shaped like a version, and would have
// swallowed the next section's prose. The three cases below are those defects.
func TestReleaseNotesExtraction(t *testing.T) {
	t.Parallel()

	fixture := `# Changelog

## [v1.2] - 2026-10-26

<a id="release-v1.2"></a>

- The shipped entry.

<!-- /release-body -->

### Release notes

The why, which is not part of the body.

## [Unreleased]

- Not this section.

## [v1x2] - 2026-10-27

- A near-miss heading.

## [v1.2.1] - 2026-10-28

- A longer tag.
`

	tests := []struct {
		name    string
		tag     string
		want    string
		wantErr bool
	}{
		{
			name: "a present section yields its entries and stops at the marker",
			tag:  "v1.2",
			want: "<a id=\"release-v1.2\"></a>\n\n- The shipped entry.",
		},
		{
			name: "a tag that is a prefix of another does not match it",
			tag:  "v1.2",
			want: "<a id=\"release-v1.2\"></a>\n\n- The shipped entry.",
		},
		{
			name:    "a tag absent from the file fails rather than publishing nothing",
			tag:     "v9.9",
			wantErr: true,
		},
		{
			name: "a nearer section is not swallowed into the tagged one",
			tag:  "v1x2",
			want: "- A near-miss heading.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			path := filepath.Join(dir, "CHANGELOG.md")
			if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
				t.Fatalf("write fixture: %v", err)
			}

			out, err := exec.Command("sh", "scripts/release-notes.sh", tt.tag, path).Output()
			if tt.wantErr {
				if err == nil {
					t.Fatalf("extraction of %s exited 0, want a failure for an absent section", tt.tag)
				}
				var exitErr *exec.ExitError
				if !errors.As(err, &exitErr) || exitErr.ExitCode() != 2 {
					t.Fatalf("extraction of %s failed with %v, want exit 2", tt.tag, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("extraction of %s: %v", tt.tag, err)
			}
			if got := strings.TrimSpace(string(out)); got != tt.want {
				t.Errorf("extraction of %s =\n%q\nwant\n%q", tt.tag, got, tt.want)
			}
		})
	}
}
