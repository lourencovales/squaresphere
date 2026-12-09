#!/usr/bin/env bash
#
# The v1.0 quality gate (ticket 05). Two checks:
#
#   1. the module statement-coverage floor (default 80%), and
#   2. every package ships with tests.
#
# Usage:
#   ./scripts/check-gate.sh [profile]        # both checks
#   ./scripts/check-gate.sh --shrinkage-only # the floor needs a DB-backed run;
#                                            # the test presence check does not
#
# The floor is measured from a coverage profile produced by `go test ./...
# -coverprofile`. It must come from a run with the dev services available
# (./scripts/ci.sh sources dev.env): without them the DB-backed packages report
# only their pure helpers and the total is not comparable.
set -euo pipefail

cd "$(dirname "$0")/.."

floor=1
if [[ "${1:-}" == "--shrinkage-only" ]]; then
  floor=0
  shift
fi

profile="${1:-${COVERAGE_OUT:-${TMPDIR:-/tmp}/squaresphere-coverage.out}}"
min="${COVERAGE_MIN:-80}"

if (( floor )); then
  if [[ ! -f "$profile" ]]; then
    echo "coverage profile not found: $profile" >&2
    echo "run the suite with -coverprofile first (./scripts/ci.sh does this)" >&2
    exit 1
  fi
  # `go tool cover -func` ends with "total:\t(statements)\tNN.N%".
  total="$(go tool cover -func="$profile" | tail -n 1 | awk '{print $NF}' | tr -d '%')"
  if [[ -z "$total" ]]; then
    echo "could not read a module total from $profile" >&2
    exit 1
  fi
  echo "==> coverage floor: ${total}% (minimum ${min}%)"
  if ! awk -v t="$total" -v m="$min" 'BEGIN { exit !(t >= m) }'; then
    cat >&2 <<EOF
coverage ${total}% is below the enforced minimum ${min}%.

The floor exists to stop a regression, not to demand a number: raise the tests
covering what you changed, or, if the drop is deliberate, say so and change the
floor in this script with the reason.
EOF
    exit 1
  fi
fi

# Every package that ships behaviour carries at least one test. This catches what
# the numeric floor cannot: a package whose tests were deleted, or a new package
# that arrived without any. A package's tests are what make its coverage real, so
# "no tests" is a stronger signal than a low percentage.
#
# Exemptions are deliberate and carry a reason. Adding one should be a decision.
#
# This is a function rather than an inline loop on purpose: `exit 0` inside the
# scan below would end that whole subshell, silently skipping every directory
# that sorts after the exempt one.
is_exempt() {
  case "$1" in
    ./internal/deps) return 0 ;; # dependency pins only: nothing to test
  esac
  return 1
}

echo "==> every package ships with tests"
untested="$(mktemp)"
trap 'rm -f "$untested"' EXIT

find . -name '*.go' -not -name '*_test.go' \
  -not -path './tools/*' -not -path './.git/*' -not -path './.scratch/*' \
  -print0 | xargs -0 -n1 dirname | sort -u | while IFS= read -r dir; do
      is_exempt "$dir" && continue
      # compgen is a bash builtin; -G globs in the current shell.
      if ! compgen -G "$dir/*_test.go" >/dev/null; then
        echo "$dir"
      fi
    done >"$untested"

if [[ -s "$untested" ]]; then
  cat >&2 <<'EOF'
these packages ship Go code but no tests:

EOF
  sed 's/^/  /' "$untested" >&2
  cat >&2 <<'EOF'

Add a test file, or add the package to the exemption list in
scripts/check-gate.sh with the reason it needs none.
EOF
  exit 1
fi

echo "GATE OK"
