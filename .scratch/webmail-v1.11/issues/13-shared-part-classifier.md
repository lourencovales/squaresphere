# 13: Two copies of "is this part an attachment" already disagree

**Status:** resolved
**Type:** task
**Lane:** C — audit lane 3 (mail-security) finding 8.
The whole-repo audit's report is not carried on `main`; the finding is restated
under **Brief**.
**Report finding:** 13 (should fix)
**Blocked by:** (none)

## Brief

`internal/mailparse/walk.go:130-215` and `internal/imap/open.go:169,240` each
decide what counts as the body, what counts as an attachment, and which HTML
part wins. They already disagree, probe-confirmed by the lane: for a
`multipart/alternative` holding plain text plus HTML A and HTML B,
`mailparse.Parse` returns B (last wins) while `selectTextParts` picks A (first
wins); and an `image/png` with a `Content-ID` and no disposition is inline in
one and not inline in the other — and `Inline` is rendered
(`templates/partials/attachment-list.html:7`). Both paths are live:
`imap.OpenMessage` → `mailparse.Open` is production, and `mailparse.Parse` is
used by the calendar/invite readers and tests.

**Decided:** export one predicate from `mailparse` — `Classify` — and call it
from all three sites, with one test table. This is the phase's first commit and
ticket 01 is blocked by it.

## Reproduce first

`TestClassifyAgreesAcrossBothOpenPaths` in `internal/mailparse/mime_test.go`:
the two probe cases above are driven through `mailparse.Parse` and through
`imap.OpenMessage` (the latter in `internal/imap/part_test.go`, sharing the same
table), asserting both produce the same attachment set and the same body part.
At HEAD the two paths disagree on both cases, so the shared table fails on both
sides.

## Acceptance

- `mailparse` exports one classifier with one contract: given (media type,
  disposition, params) it returns whether the part is a body candidate, whether
  it is an attachment, and whether it is inline. `walkLeaf`
  (`internal/mailparse/walk.go`), `selectTextParts`
  (`internal/imap/open.go:169-201`) and `attachmentMetadata`
  (`internal/imap/open.go:240-275`) all call it; none of the three keeps a
  predicate of its own.
- The one test table covers at least: unnamed plain and HTML, named plain with
  no disposition, named plain with `inline`, `attachment; filename=`, `image/png`
  with a `Content-ID` and no disposition, `text/calendar` with an iMIP `method`,
  and a `multipart/alternative` with two HTML siblings. Both paths are driven
  from the same table and must agree on every row.
- The two probe discrepancies are gone: the HTML body winner is the same on both
  paths, and `Inline` is the same on both paths. Whichever winner is chosen is
  recorded in `## Comments` with its reason — the ticket fixes the disagreement,
  and the reason is a note, not a re-opened design question.
- `Classify` is documented with the constraint it enforces (one rule, two call
  sites) and is covered by its own table, not only by its callers.
- Existing tests that pinned the old per-path behaviour are co-edited and the
  edit is named in the ticket; no test is deleted to accommodate the change.
- `go test ./internal/mailparse/ ./internal/imap/ ./internal/server/` green.

## Files likely touched

`internal/mailparse/walk.go`, `internal/mailparse/mime_test.go`,
`internal/imap/open.go`, `internal/imap/part_test.go`.

## Comments

- **A fourth call site, found in review.** `hasAttachment` /
  `hasAttachmentPart` (`internal/imap/envelope.go`) kept its own
  media-type/disposition rule for the folder list's paperclip and disagreed with
  `Classify` on ticket 01's shapes: a message whose only attachment is a named
  `text/plain` part was listed by the reader and showed no paperclip.
  `hasAttachment` now answers from `attachmentMetadata` — the same
  BODYSTRUCTURE-derived list the reader renders — so there is one predicate and
  no part bytes are needed. `TestAttachmentFlagAgreesWithReader` fails on the
  named part before the change and passes after.
- **Test co-edited, not deleted:** the `inline image under multipart related` row
  of `TestHasAttachment` asserted no paperclip while `Classify` calls an inline
  image an attachment and the reader lists it in the attachment strip. The row
  now expects the paperclip and carries the reason; a `named text part` row was
  added beside it.

## Resolution

**Merged:** `fdfb1ed` (`merge v1.11-lane-c`); `8bc963d` (the classifier) and
`79e4886` (the fourth call site).

**Pinning test:** `TestClassifyAgreesAcrossBothOpenPaths`
(`internal/imap/part_test.go`) — one table of MIME shapes driven through
`mailparse.Parse` and through `imap.OpenMessage`, requiring the same plain body,
HTML body, attachment set and calendar count. Red at HEAD on exactly the two
probe cases. `TestClassify` holds the acceptance rows.

**Review:** lane C verdict **OK with notes**; the classifier passed, and the
review's P2 — a surviving second predicate — was closed before the phase ended.

**The fourth call site.** `hasAttachmentPart`
(`internal/imap/envelope.go`) kept its own media-type/disposition rule for the
folder list's paperclip, so two predicates remained. It was deleted and
`hasAttachment` now answers from `attachmentMetadata` (`79e4886`), which is what
makes `mailparse.Classify` the one predicate. The behaviour delta is
product-visible: HTML mail whose only attachment is an embedded image now shows
a paperclip in the list, matching the reader
(`TestAttachmentFlagAgreesWithReader`).
