#!/usr/bin/env bash
# seed-mail.sh -- APPEND the deterministic fixture corpus into INBOX for ONE
# account, idempotently.
#
# Usage: scripts/seed-mail.sh <test1|test2|test3>
#
# Credentials are read only from /home/claude/webmail-dev/dev.env (sourced, never
# echoed). These scripts target the dedicated dev accounts only. Seeding is
# scoped to the named account, so parallel test lanes never collide. Re-running
# when the full corpus is already present is a no-op; a partial corpus is
# refused rather than duplicated.
set -euo pipefail

account="${1:-}"
case "$account" in
  test1 | test2 | test3) ;;
  *)
    echo "usage: $(basename "$0") <test1|test2|test3>" >&2
    exit 2
    ;;
esac

readonly DEV_ENV="/home/claude/webmail-dev/dev.env"
if [ ! -f "$DEV_ENV" ]; then
  echo "dev environment not found: $DEV_ENV (see docs/dev-environment.md)" >&2
  exit 1
fi

set -a
# shellcheck disable=SC1090
. "$DEV_ENV"
set +a

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
corpus_dir="$(mktemp -d)"
trap 'rm -rf "$corpus_dir"' EXIT
"$script_dir/import-corpus.sh" "$corpus_dir" >/dev/null

WEBMAIL_SEED_ACCOUNT="$account" WEBMAIL_SEED_CORPUS="$corpus_dir" python3 - <<'PY'
import datetime
import imaplib
import os
import sys

account = os.environ["WEBMAIL_SEED_ACCOUNT"]
corpus = os.environ["WEBMAIL_SEED_CORPUS"]
num = account.removeprefix("test")
files = sorted(f for f in os.listdir(corpus) if f.endswith(".eml"))

host = os.environ["WEBMAIL_IMAP_HOST"]
port = int(os.environ["WEBMAIL_IMAP_PORT"])
user = os.environ[f"WEBMAIL_TEST{num}_USER"]
password = os.environ[f"WEBMAIL_TEST{num}_PASS"]

base = datetime.datetime(2026, 10, 6, 12, 0, tzinfo=datetime.timezone.utc)

conn = imaplib.IMAP4_SSL(host, port)
try:
    conn.login(user, password)
    conn.select("INBOX")
    # Require both corpus headers: the marker value is matched by substring, so
    # a message carrying only one of them must not be counted as a fixture.
    # Every X-Corpus-Case value contains a hyphen (the server rejects an empty
    # search string), so this requires a real case header.
    typ, data = conn.search(
        None,
        "HEADER", "X-Webmail-Corpus", "v1",
        "HEADER", "X-Corpus-Case", "-",
    )
    existing = data[0].split() if typ == "OK" and data and data[0] else []

    if len(existing) == len(files):
        print(f"{account}: already seeded ({len(existing)} messages); nothing to do")
        raise SystemExit(0)
    if existing:
        raise SystemExit(
            f"{account}: found {len(existing)} fixture messages, expected 0 or "
            f"{len(files)}; run reset-mail.sh first"
        )

    for name in files:
        index = int(name[:3])
        internaldate = '"' + (base + datetime.timedelta(minutes=index)).strftime(
            "%d-%b-%Y %H:%M:%S +0000"
        ) + '"'
        with open(os.path.join(corpus, name), "rb") as fh:
            conn.append("INBOX", None, internaldate, fh.read())
    print(f"{account}: appended {len(files)} fixture messages")
finally:
    try:
        conn.logout()
    except Exception:
        pass
PY
