#!/usr/bin/env bash
# reset-mail.sh -- expunge the fixture corpus from one mailbox of ONE account.
#
# Usage: scripts/reset-mail.sh <test1|test2|test3> [mailbox]
#
# The mailbox defaults to INBOX, so `scripts/reset-mail.sh test1` is unchanged
# for a human; the integration suite passes its own folder so it never touches
# the INBOX the screenshots are captured from. A missing mailbox is created, so
# a reset of a suite folder is always followed by a selectable, empty mailbox.
#
# Credentials are read only from /home/claude/webmail-dev/dev.env (sourced, never
# echoed). These scripts target the dedicated dev accounts only. Only messages
# carrying BOTH X-Webmail-Corpus: v1 and X-Corpus-Case are expunged, so any other
# mail in the mailbox is left untouched; the operation is idempotent.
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
# IMAP mailbox names are case-insensitive, so `inbox` already selects INBOX.
# Normalise the spelling instead of rejecting it (the default is that same
# mailbox) and print the resolved name below, so an operator can see where the
# reset actually went rather than guessing from what they typed.
case "$mailbox" in
  [Ii][Nn][Bb][Oo][Xx]) mailbox="INBOX" ;;
esac
echo "${account}: resetting mailbox ${mailbox}"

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

WEBMAIL_RESET_ACCOUNT="$account" WEBMAIL_RESET_MAILBOX="$mailbox" python3 - <<'PY'
import imaplib
import os

account = os.environ["WEBMAIL_RESET_ACCOUNT"]
mailbox = os.environ["WEBMAIL_RESET_MAILBOX"]
num = account.removeprefix("test")

host = os.environ["WEBMAIL_IMAP_HOST"]
port = int(os.environ["WEBMAIL_IMAP_PORT"])
user = os.environ[f"WEBMAIL_TEST{num}_USER"]
password = os.environ[f"WEBMAIL_TEST{num}_PASS"]

conn = imaplib.IMAP4_SSL(host, port)
try:
    conn.login(user, password)

    # Create the mailbox when it is missing: a reset is the suite's first step,
    # and the caller selects the mailbox straight afterwards.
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
    # a message carrying only one of them must not be treated as a fixture.
    # Every X-Corpus-Case value contains a hyphen (the server rejects an empty
    # search string), so this requires a real case header.
    typ, data = conn.search(
        None,
        "HEADER", "X-Webmail-Corpus", "v1",
        "HEADER", "X-Corpus-Case", "-",
    )
    nums = data[0].split() if typ == "OK" and data and data[0] else []

    if not nums:
        print(f"{account} {mailbox}: no fixture messages to reset")
        raise SystemExit(0)

    typ, _ = conn.store(",".join(n.decode() for n in nums), "+FLAGS", "\\Deleted")
    if typ != "OK":
        raise SystemExit(f"{account} {mailbox}: STORE of \\Deleted flag failed: {typ}")
    typ, _ = conn.expunge()
    if typ != "OK":
        raise SystemExit(f"{account} {mailbox}: EXPUNGE failed: {typ}")
    print(f"{account} {mailbox}: expunged {len(nums)} fixture messages")
finally:
    try:
        conn.logout()
    except Exception:
        pass
PY
