# 21: MIME robustness: multipart, transfer encodings, header safety

**What to build:** Nested multiparts, corrupt transfer encodings, folded/duplicate headers, and injection attempts are handled per the decided rules.

**Blocked by:** 20 MIME robustness: charset, RFC 2047, content-type defaults

**Status:** ready-for-agent

- [x] multipart/alternative selects text/plain when present, else last-renderable (ADR-0008); multipart/related and nesting handled
- [x] lenient base64/quoted-printable (bad padding, invalid chars, soft breaks, overlong lines) never fatal
- [x] folded/duplicate headers normalized; every header value CR/LF-sanitized before storage/rendering; message/rfc822 recursion handled
