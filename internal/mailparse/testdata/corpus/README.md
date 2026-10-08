# MIME regression corpus

Fixed messages for the mailparse regression wall (ticket 22),
`internal/mailparse/corpus_test.go`. Every `*.raw` file here must have an entry
in `corpusCases` in that test; an unlisted file fails the run.

## Vendored from enmime

The `low-quality--*.raw` and `mail--*.raw` files are copied verbatim from
[jhillyerd/enmime](https://github.com/jhillyerd/enmime):

- repository: https://github.com/jhillyerd/enmime
- commit: `904d7c56af82a90ea39393974ec06fc8430bdc69`
- original paths: `testdata/low-quality/` and `testdata/mail/`
- license: MIT, see [LICENSE.enmime](LICENSE.enmime)

They are vendored (not fetched at test time) so the corpus is deterministic and
works offline. `enmime` is MIT-licensed; the license text is included alongside
this notice.

### Deliberately not vendored

`testdata/low-quality/bad-header-start.raw` is omitted. Its header block begins
with a continuation line, which is not a valid RFC 5322 message; `net/mail`
rejects it before any part is parsed, so it cannot pass the wall's "no fatal
error" guarantee. The clean-error boundary is pinned separately by
`TestParseMalformedHeaderBlockReportsError`.

## Hand-made samples

The `handmade--*.raw` files are written for this repo and need no attribution.
They cover duplicate/folded headers, encoded-word header injection, a nested
depth bomb past `maxPartDepth`, lenient base64 with bad padding and invalid
characters, an overlong quoted-printable line, a multipart without a boundary,
a `message/rfc822` attachment, and several broken parts in one message.
