#!/usr/bin/env bash
# import-corpus.sh -- derive the deterministic dev fixture corpus.
#
# Generates a fixed ~50-message MIME corpus locally (no network): the corpus is
# byte-stable, so INBOX counts and message bodies are reproducible across
# machines. It covers the cases the parsing tickets need: multipart/alternative,
# malformed base64, RFC 2047 subjects, a missing charset, a message/rfc822
# attachment, html-only, and an empty body.
#
# Every message carries X-Webmail-Corpus: v1 so seed-mail.sh/reset-mail.sh can
# find exactly the fixture messages, and X-Corpus-Case: <case> so tests can
# assert coverage with an IMAP SEARCH HEADER.
#
# Usage: scripts/import-corpus.sh [OUTDIR]
#   OUTDIR defaults to a fresh mktemp -d. The resolved directory is printed on
#   stdout as the final line; diagnostics go to stderr.
set -euo pipefail

python3 - "${1:-}" <<'PY'
import datetime
import os
import sys
import tempfile

COUNT = 50
CASES = (
    "multipart-alternative",
    "malformed-base64",
    "rfc2047-subject",
    "missing-charset",
    "rfc822-attachment",
    "html-only",
    "empty-body",
)
# Fixed base date: Date headers are deterministic, so date-ordered lists are too.
BASE_DATE = datetime.datetime(2026, 10, 6, 12, 0, tzinfo=datetime.timezone.utc)


def build(index: int) -> tuple[str, str, bytes]:
    """Return (case, filename, raw_message_bytes) for corpus message index."""
    case = CASES[index % len(CASES)]
    tag = f"fixture-{index:03d}"
    subject = f"Fixture message {index:03d} ({case})"
    if case == "rfc2047-subject":
        # Encoded-word subject (ISO-8859-1 Q-encoding), deterministic.
        subject = f"=?ISO-8859-1?Q?Fixtures=5B{index:03d}=5D_Caf=E9?="
    date = (BASE_DATE + datetime.timedelta(minutes=index)).strftime(
        "%a, %d %b %Y %H:%M:%S +0000"
    )

    if case == "multipart-alternative":
        boundary = f"{tag}-alt"
        content_type = f'multipart/alternative; boundary="{boundary}"'
        extra = "Content-Transfer-Encoding: 7bit"
        body = (
            f"--{boundary}\r\n"
            "Content-Type: text/plain; charset=utf-8\r\n"
            "Content-Transfer-Encoding: 7bit\r\n"
            "\r\n"
            f"Plain alternative for {tag}.\r\n"
            f"--{boundary}\r\n"
            "Content-Type: text/html; charset=utf-8\r\n"
            "Content-Transfer-Encoding: 7bit\r\n"
            "\r\n"
            f"<p>HTML alternative <b>{tag}</b></p>\r\n"
            f"--{boundary}--\r\n"
        ).encode("utf-8")
    elif case == "malformed-base64":
        content_type = "text/plain; charset=utf-8"
        extra = "Content-Transfer-Encoding: base64"
        # Illegal characters and missing padding: not fatal downstream.
        body = (
            "QmFzZTY0Qm9keUZvckZpeHR1cmU=\r\n"
            "@@not-base64**&&\r\n"
            " trailing-garbage-without-padding\r\n"
        ).encode("ascii")
    elif case == "rfc2047-subject":
        content_type = "text/plain; charset=utf-8"
        extra = "Content-Transfer-Encoding: 7bit"
        body = f"Body for {tag} with an RFC 2047 subject.\r\n".encode("ascii")
    elif case == "missing-charset":
        content_type = "text/plain"  # charset deliberately omitted
        extra = "Content-Transfer-Encoding: 8bit"
        # Raw Latin-1 byte so the declared -> utf-8 -> windows-1252 fallback runs.
        body = b"Missing charset: caf\xe9 r\xe9sum\xe9.\r\n"
    elif case == "rfc822-attachment":
        boundary = f"{tag}-mix"
        content_type = f'multipart/mixed; boundary="{boundary}"'
        extra = "Content-Transfer-Encoding: 7bit"
        inner = (
            "From: Inner Sender <inner@webmail.test>\r\n"
            "To: Fixture Inbox <inbox@webmail.test>\r\n"
            f"Subject: Attached message {index:03d}\r\n"
            f"Date: {date}\r\n"
            f"Message-ID: <inner-{index:03d}@webmail.test>\r\n"
            "\r\n"
            f"Body of the attached message {tag}.\r\n"
        )
        # The message carries an attached message *and* a file attachment with an
        # explicit disposition. The second is what makes this the corpus's
        # both-glyphs row once seed-mail.sh flags it: a message/rfc822 part is not
        # an attachment by the server's own verdict ($HasNoAttachment), so a flag
        # on it alone renders one glyph, and the phone geometry guard needs a row
        # with two.
        body = (
            f"--{boundary}\r\n"
            "Content-Type: text/plain; charset=utf-8\r\n"
            "Content-Transfer-Encoding: 7bit\r\n"
            "\r\n"
            f"See the attached message for {tag}.\r\n"
            f"--{boundary}\r\n"
            "Content-Type: message/rfc822\r\n"
            "Content-Transfer-Encoding: 7bit\r\n"
            "\r\n"
            f"{inner}"
            f"--{boundary}\r\n"
            "Content-Type: text/plain; charset=utf-8\r\n"
            "Content-Transfer-Encoding: 7bit\r\n"
            'Content-Disposition: attachment; filename="notes.txt"\r\n'
            "\r\n"
            f"An attached note for {tag}.\r\n"
            f"--{boundary}--\r\n"
        ).encode("utf-8")
    elif case == "html-only":
        content_type = "text/html; charset=utf-8"
        extra = "Content-Transfer-Encoding: 8bit"
        body = (
            f'<html><body><p>HTML only message {tag} with a '
            f'<a href="https://example.test/">link</a>.</p></body></html>\r\n'
        ).encode("utf-8")
    else:  # empty-body
        content_type = "text/plain; charset=utf-8"
        extra = "Content-Transfer-Encoding: 7bit"
        body = b""

    headers = [
        "From: Dev Fixture <fixture@webmail.test>",
        "To: Fixture Inbox <inbox@webmail.test>",
        f"Subject: {subject}",
        f"Date: {date}",
        f"Message-ID: <{tag}@webmail.test>",
        "MIME-Version: 1.0",
        "X-Webmail-Corpus: v1",
        f"X-Corpus-Case: {case}",
        f"Content-Type: {content_type}",
        extra,
    ]
    raw = ("\r\n".join(headers) + "\r\n\r\n").encode("utf-8") + body
    return case, f"{index:03d}-{case}.eml", raw


def main() -> None:
    outdir = (
        sys.argv[1]
        if len(sys.argv) > 1 and sys.argv[1]
        else tempfile.mkdtemp(prefix="webmail-corpus-")
    )
    os.makedirs(outdir, exist_ok=True)
    manifest = []
    for index in range(COUNT):
        case, filename, raw = build(index)
        with open(os.path.join(outdir, filename), "wb") as fh:
            fh.write(raw)
        manifest.append(f"{filename}\t{case}")
    with open(os.path.join(outdir, "manifest.tsv"), "w", encoding="utf-8") as fh:
        fh.write("\n".join(manifest) + "\n")
    print(os.path.abspath(outdir))


main()
PY
