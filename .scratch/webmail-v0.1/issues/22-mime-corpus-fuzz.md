# 22: MIME corpus and fuzz suite

**What to build:** The robustness layer is locked down by a regression corpus and a fuzz test, so regressions are caught.

**Blocked by:** 21 MIME robustness: multipart, transfer encodings, header safety

**Status:** ready-for-agent

- [ ] corpus from enmime testdata/mail + testdata/low-quality runs green through the parser
- [ ] fuzz test on header values finds no CR/LF leak
- [ ] parse errors collected per part, never fatal to the whole message
