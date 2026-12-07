#!/bin/sh
# Regenerate the documentation sections that are derived from code: the route
# inventory in docs/compatibility.md and docs/DESIGN.md's token frontmatter.
#
# Run it in the same commit as a change that moves a route or a design token
# (AGENTS.md working agreement, ADR-0027). With -check it reports staleness and
# exits non-zero instead of rewriting the files.
set -eu
cd "$(dirname "$0")/.."
exec go run ./cmd/docsgen "$@"
