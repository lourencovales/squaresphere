# 20: MIME robustness: charset, RFC 2047, content-type defaults

**What to build:** Real-world broken encodings and missing headers no longer produce mojibake or crashes.

**Blocked by:** 18 Message open fetch and streaming parse

**Status:** ready-for-agent

- [ ] charset fallback chain (declared -> utf-8-valid check -> windows-1252) applied to headers and bodies
- [ ] RFC 2047 encoded-words (including malformed) decoded in From/To/Subject/filenames
- [ ] missing Content-Type/CTE default to text/plain US-ASCII per RFC 5322; unit tests per case
