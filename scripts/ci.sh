#!/usr/bin/env bash
#
# One-command CI for squaresphere: format check, vet, the vulnerability scan, the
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

# WEBMAIL_DEV_ENV names the credentials file; the default is the dev VM's path,
# so an unset variable still finds it there.
dev_env="${WEBMAIL_DEV_ENV:-/home/claude/webmail-dev/dev.env}"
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
# network, so this is the one step here that needs connectivity.
#
# The version is PINNED, matching .gitea/workflows/ci.yaml. `@latest` let a
# scanner upgrade or a new advisory flip the verdict on a commit that had not
# changed, which makes a green history meaningless as evidence.
GOVULNCHECK_VERSION=v1.10.0

echo "==> govulncheck $GOVULNCHECK_VERSION -version"
go run "golang.org/x/vuln/cmd/govulncheck@$GOVULNCHECK_VERSION" -version

# The gate is the default `-scan=symbol`: a vulnerability *reachable* from this
# module's call graph, i.e. one that can actually be triggered. This exits
# non-zero on a finding.
echo "==> govulncheck $GOVULNCHECK_VERSION ./... (gate: reachable, symbol level)"
go run "golang.org/x/vuln/cmd/govulncheck@$GOVULNCHECK_VERSION" ./...

# Advisory only: every known advisory touching a dependency, reachable or not
# (normally a transitive module this code never calls). It must not fail CI -
# a dependency's unrelated bug would red-line an unchanged tree - but it is
# printed so the picture is visible. `-scan=module` takes no package patterns.
echo "==> govulncheck $GOVULNCHECK_VERSION -scan=module (advisory)"
go run "golang.org/x/vuln/cmd/govulncheck@$GOVULNCHECK_VERSION" -scan=module \
  || echo "advisory module scan reported findings (not a gate failure)"

# The coverage profile is written outside the repo by default so a CI run does
# not dirty the working tree; set COVERAGE_OUT to keep the report.
coverage_out="${COVERAGE_OUT:-${TMPDIR:-/tmp}/squaresphere-coverage.out}"

echo "==> go test ./... -race (with coverage)"
go test ./... -race -count=1 -covermode=atomic -coverprofile="$coverage_out"

echo "==> coverage report ($coverage_out)"
# `go test` above printed the per-package statement totals; this is the
# whole-module total. The floor it is checked against, and how to override it,
# are in scripts/check-gate.sh's header — that script is the one record of the
# policy, so there is no document to keep in step.
go tool cover -func="$coverage_out" | tail -n 1

echo "==> quality gate (coverage floor + every package has tests)"
./scripts/check-gate.sh "$coverage_out"

echo "==> integration suite (tests/integration)"
go test ./tests/integration/ -count=1 -v

echo "CI OK"
