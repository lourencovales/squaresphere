# 01: A text attachment with a filename is dropped

**Status:** open
**Type:** task
**Lane:** C — `../../ponytail/lane3-mail-security.md` finding 1
**Report finding:** 1 (must fix)
**Blocked by:** 13

## Brief

A `text/plain` or `text/html` part whose `Content-Disposition` is missing or
`inline` counts as body text, at `internal/mailparse/walk.go:146`
(`inline := disposition == "inline" || (disposition != "attachment" && strings.HasPrefix(mediaType, "text/"))`)
and again at `internal/imap/open.go:253` (`if (mediaType == "text/plain" || mediaType == "text/html") && !strings.EqualFold(disp, "attachment")`).
The body branch keeps only the first plain and first HTML part, so a **second**
part such as `text/plain; name="log.txt"` is neither body nor attachment: it is
not the body (first wins) and it never reaches the attachment list (it took the
body branch). The lane's probe returns `Attachments=[]` for both the
no-disposition and the `inline; filename=` shapes, and a row for the
`attachment; filename=` shape. Older Outlook and several list mailers send
exactly the first two shapes.

The rule: **a text part that carries `filename=` or `name=` is both an
attachment and a candidate body.** "Not named" is required for the body
branch. The rule is applied through finding 13's single classifier, so this
ticket is blocked by 13 and changes no predicate of its own.

## Reproduce first

`TestParseKeepsNamedTextPartsAsAttachments` in `internal/mailparse/mime_test.go`:
three table rows — named with no disposition, named with `Content-Disposition:
inline`, and named with `attachment` — asserting each yields one attachment
with its filename, and that only the unnamed part becomes `plain`/`html`. The
first two rows fail at HEAD with `Attachments=[]`.

## Acceptance

- `internal/mailparse/walk.go:146` no longer decides "inline" on its own: the
  body candidate test and the attachment test both come from
  `mailparse.Classify` (ticket 13), and the named-text rule lives in that one
  place.
- `internal/imap/open.go:253` calls `mailparse.Classify` for the same decision,
  so the production open path and the `mailparse.Parse` path agree for all
  three probe shapes. A test drives `OpenMessage` over the same three shapes
  (`internal/imap/part_test.go`) and asserts the named parts appear in the
  attachment list with their filenames.
- A named text part that is the **first** plain part still becomes the body
  *and* an attachment row: the body is not withdrawn from the reader to make the
  file downloadable. Asserted in the same table.
- The unnamed first plain part still becomes the body and nothing else, and an
  `attachment; filename=` text part still does not become the body — the two
  shapes that work today must keep working, asserted in the same table.
- `TestParseKeepsNamedTextPartsAsAttachments` fails at HEAD and passes after the
  change; `go test ./internal/mailparse/ ./internal/imap/` green.
- No change to the attachment template, the part-serving route or the download
  path: this ticket changes which parts reach the model, not what is rendered
  from them.

## Files likely touched

`internal/mailparse/walk.go`, `internal/mailparse/mime_test.go`,
`internal/imap/open.go`, `internal/imap/part_test.go`.
