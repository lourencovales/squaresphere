# 23: Attachments: model, streaming download, cid mapping, UI

**What to build:** The user can see and download attachments and inline images, with size caps enforced.

**Blocked by:** 21 MIME robustness: multipart, transfer encodings, header safety

**Status:** in-review

- [x] attachment model (filename via RFC 2231/2047/legacy name=, content-type, size, inline vs attachment disposition)
- [x] streaming download with per-file and total size caps and truncation handling; cid: mapped to part URLs for inline images
- [x] attachment list UI with download links; integration test downloads an attachment
