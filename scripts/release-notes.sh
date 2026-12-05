#!/bin/sh
# Extract one version's release body from CHANGELOG.md.
#
#   scripts/release-notes.sh v1.2 [CHANGELOG.md]
#
# The body is the section under `## [<tag>]`, up to the `<!-- /release-body -->`
# marker or the next `## [` heading. The narrative below the marker is the
# release's why, not its changelog, and is not part of the body.
#
# The tag is compared as data, not pasted into a pattern: `v1.2` must not match
# `v1x2`, and a tag carrying a regex metacharacter must not change what matches.
set -eu
tag=${1:?usage: release-notes.sh <tag> [changelog]}
file=${2:-CHANGELOG.md}

awk -v tag="$tag" -v prefix="## [$tag]" '
	index($0, prefix) == 1 { found = 1; next }
	found && /^## \[/ { exit }
	found && /<!-- \/release-body -->/ { exit }
	found { print }
	END { exit found ? 0 : 2 }
' "$file"
