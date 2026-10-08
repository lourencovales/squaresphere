#!/usr/bin/env bash
# reset-mail.sh -- expunge the fixture corpus from INBOX for ONE account.
#
# Usage: scripts/reset-mail.sh <test1|test2|test3>
#
# Credentials are read only from /home/claude/webmail-dev/dev.env (sourced, never
# echoed). Only messages carrying X-Webmail-Corpus: v1 are expunged, so any other
# mail in the account is left untouched; the operation is idempotent.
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

WEBMAIL_RESET_ACCOUNT="$account" python3 - <<'PY'
import imaplib
import os

account = os.environ["WEBMAIL_RESET_ACCOUNT"]
num = account.removeprefix("test")

host = os.environ["WEBMAIL_IMAP_HOST"]
port = int(os.environ["WEBMAIL_IMAP_PORT"])
user = os.environ[f"WEBMAIL_TEST{num}_USER"]
password = os.environ[f"WEBMAIL_TEST{num}_PASS"]

conn = imaplib.IMAP4_SSL(host, port)
try:
    conn.login(user, password)
    conn.select("INBOX")
    typ, data = conn.search(None, "HEADER", "X-Webmail-Corpus", "v1")
    nums = data[0].split() if typ == "OK" and data and data[0] else []

    if not nums:
        print(f"{account}: no fixture messages to reset")
        raise SystemExit(0)

    conn.store(",".join(n.decode() for n in nums), "+FLAGS", "\\Deleted")
    conn.expunge()
    print(f"{account}: expunged {len(nums)} fixture messages")
finally:
    try:
        conn.logout()
    except Exception:
        pass
PY
