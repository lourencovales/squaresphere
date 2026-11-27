#!/usr/bin/env bash
#
# One-command CI for webmail: format check, vet, the vulnerability scan, the
# full test suite under the race detector, then the integration suite against
# the provided dev stack.
#
#   ./scripts/ci.sh
#
# The integration suite needs the shared dev environment: the provided
# IMAP/SMTP server and the local Postgres cluster. Secrets live outside the repo
# in /home/claude/webmail-dev/dev.env; when that file is absent the integration
# tests skip cleanly (see tests/integration/README.md), so this script still
# passes on a machine without those services.
set -euo pipefail

cd "$(dirname "$0")/.."

# CGO-free is a hard requirement for the shipped binary (v0.7 ticket 01). The
# build is what proves it; the race detector below needs cgo, so this is not a
# global export.
cgo_free() { CGO_ENABLED=0 "$@"; }

dev_env=/home/claude/webmail-dev/dev.env
if [[ -f "$dev_env" ]]; then
  set -a
  # shellcheck disable=SC1090
  . "$dev_env"
  set +a
fi

echo "==> gofmt -l ."
unformatted="$(gofmt -l .)"
if [[ -n "$unformatted" ]]; then
  echo "these files are not gofmt-clean:" >&2
  echo "$unformatted" >&2
  exit 1
fi

echo "==> go build ./... (CGO_ENABLED=0)"
cgo_free go build ./...

echo "==> go vet ./..."
CGO_ENABLED=0 go vet ./...

# govulncheck is a tool, not a module dependency: run it through the module
# proxy so it never enters go.mod. It resolves the advisory database over the
# network, so this is the one step here that needs connectivity; it exits
# non-zero on a vulnerability reachable from this module's call graph.
echo "==> govulncheck ./..."
go run golang.org/x/vuln/cmd/govulncheck@latest ./...

# The coverage profile is written outside the repo by default so a CI run does
# not dirty the working tree; set COVERAGE_OUT to keep the report.
coverage_out="${COVERAGE_OUT:-${TMPDIR:-/tmp}/webmail-coverage.out}"

echo "==> go test ./... -race (with coverage)"
go test ./... -race -count=1 -covermode=atomic -coverprofile="$coverage_out"

echo "==> coverage report ($coverage_out)"
# `go test` above printed the per-package statement totals; this is the
# whole-module total, and docs/coverage.md records the expected picture.
go tool cover -func="$coverage_out" | tail -n 1

echo "==> quality gate (coverage floor + every package has tests)"
./scripts/check-gate.sh "$coverage_out"

echo "==> integration suite (tests/integration)"
go test ./tests/integration/ -count=1 -v

echo "CI OK"
