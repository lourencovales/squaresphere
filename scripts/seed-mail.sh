#!/usr/bin/env bash
# seed-mail.sh -- APPEND the deterministic fixture corpus into one mailbox of ONE
# account, idempotently.
#
# Usage: scripts/seed-mail.sh <test1|test2|test3> [mailbox]
#
# The mailbox defaults to INBOX, so `scripts/seed-mail.sh test1` still loads the
# capture fixture; the integration suite passes its own folder instead. A missing
# mailbox is created.
#
# Credentials are read only from /home/claude/webmail-dev/dev.env (sourced, never
# echoed). These scripts target the dedicated dev accounts only. Seeding is
# scoped to the named account, so parallel test lanes never collide. Re-running
# when the full corpus is already present is a no-op; a partial corpus is
# refused rather than duplicated.
set -euo pipefail

account="${1:-}"
mailbox="${2:-INBOX}"
case "$account" in
  test1 | test2 | test3) ;;
  *)
    echo "usage: $(basename "$0") <test1|test2|test3> [mailbox]" >&2
    exit 2
    ;;
esac
# A flat IMAP mailbox name: it goes straight into SELECT/CREATE/APPEND commands,
# so an odd character would be a command injection, not a folder.
case "$mailbox" in
  "" | *[!A-Za-z0-9._-]*)
    echo "usage: $(basename "$0") <test1|test2|test3> [mailbox]; mailbox must match [A-Za-z0-9._-]+" >&2
    exit 2
    ;;
esac

# The credentials file lives outside the repo. WEBMAIL_DEV_ENV names it; the
# default is the path the dev VM uses, so an unset variable still works here.
readonly DEV_ENV="${WEBMAIL_DEV_ENV:-/home/claude/webmail-dev/dev.env}"
if [ ! -f "$DEV_ENV" ]; then
  echo "dev environment not found: $DEV_ENV" >&2
  echo "set WEBMAIL_DEV_ENV to the credentials file (chmod 600, outside the repo)" >&2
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

WEBMAIL_SEED_ACCOUNT="$account" WEBMAIL_SEED_MAILBOX="$mailbox" \
  WEBMAIL_SEED_CORPUS="$corpus_dir" python3 - <<'PY'
import datetime
import imaplib
import os
import sys

account = os.environ["WEBMAIL_SEED_ACCOUNT"]
mailbox = os.environ["WEBMAIL_SEED_MAILBOX"]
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

    # Create the mailbox when it is missing, so a fresh suite folder starts empty
    # instead of failing the select below.
    typ, listed = conn.list('""', mailbox)
    if typ != "OK":
        raise SystemExit(f"{account}: LIST of {mailbox!r} failed: {typ} {listed}")
    if not (listed and listed[0]):
        typ, data = conn.create(mailbox)
        if typ != "OK":
            raise SystemExit(
                f"{account}: the server refused to create mailbox {mailbox!r}: "
                f"{typ} {data}; refusing to fall back to INBOX"
            )

    conn.select(mailbox)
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

    # One attachment-case message is flagged, so the list carries the three row
    # shapes the phone geometry guard compares: no glyph, one glyph, and both a
    # flag and an attachment. Without it a drift measured across "both" cannot be
    # seen at all, and the guard would quietly measure a fixture that cannot fail.
    def flag_one_attachment() -> None:
        typ, data = conn.search(None, "HEADER", "X-Corpus-Case", "rfc822-attachment")
        if typ != "OK" or not data or not data[0]:
            raise SystemExit(f"{account} {mailbox}: the fixture has no rfc822-attachment message to flag")
        typ, stored = conn.store(data[0].split()[0], "+FLAGS", "(\\Flagged)")
        if typ != "OK":
            raise SystemExit(f"{account} {mailbox}: STORE \\Flagged failed: {typ} {stored}")

    if len(existing) == len(files):
        flag_one_attachment()
        print(f"{account} {mailbox}: already seeded ({len(existing)} messages); nothing to do")
        raise SystemExit(0)
    if existing:
        raise SystemExit(
            f"{account} {mailbox}: found {len(existing)} fixture messages, expected 0 or "
            f"{len(files)}; run reset-mail.sh first"
        )

    for name in files:
        index = int(name[:3])
        internaldate = '"' + (base + datetime.timedelta(minutes=index)).strftime(
            "%d-%b-%Y %H:%M:%S +0000"
        ) + '"'
        with open(os.path.join(corpus, name), "rb") as fh:
            conn.append(mailbox, None, internaldate, fh.read())
    flag_one_attachment()
    print(f"{account} {mailbox}: appended {len(files)} fixture messages")
finally:
    try:
        conn.logout()
    except Exception:
        pass
PY
