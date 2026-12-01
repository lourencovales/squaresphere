# 01: A text attachment with a filename is dropped

**Status:** resolved
**Type:** task
**Lane:** C — audit lane 3 (mail-security) finding 1.
The whole-repo audit's report is not carried on `main`; the finding is restated
under **Brief**.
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

## Resolution

**Merged:** `fdfb1ed` (`merge v1.11-lane-c: tickets 01, 06, 12, 13, 14 and the
address-row a11y fix`); ticket commits `dd2e11f` (the rule, through the shared
classifier) and `79e4886` (the fourth call site).

**Pinning test:** `TestParseKeepsNamedTextPartsAsAttachments`
(`internal/mailparse/mime_test.go`) — five rows, three red at HEAD (named with no
disposition, named with an `inline` disposition, named first plain part);
`TestAttachmentFlagAgreesWithReader` (`internal/imap/envelope_test.go`) pins the
paperclip half of the same rule.

**Review:** lane C verdict **OK with notes**; no P0/P1 against this ticket.

**The fourth call site, and the behaviour delta.** `hasAttachmentPart`
(`internal/imap/envelope.go`) was deleted. `hasAttachment` now answers from
`attachmentMetadata`, the same BODYSTRUCTURE-derived list the reader renders, so
one predicate (`mailparse.Classify`) decides and no part bytes are fetched. The
delta is user-visible in the folder list: HTML mail whose only attachment is an
embedded image now shows a paperclip, matching the reader's attachment strip —
the `inline image under multipart related` row of `TestHasAttachment` moved from
"no paperclip" to "paperclip" and carries the reason.
