#!/usr/bin/env bash
#
# One-command CI for webmail: format check, vet, the full test suite under the
# race detector, then the integration suite against the provided dev stack.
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

echo "==> go build ./..."
go build ./...

echo "==> go vet ./..."
go vet ./...

echo "==> go test ./... -race"
go test ./... -race -count=1

echo "==> integration suite (tests/integration)"
go test ./tests/integration/ -count=1 -v

echo "CI OK"
