# The Attachments filter read the verdict it stored

**Status:** resolved
**Commit:** `3da94b7`
**Lane:** 2.0, found after the design batch

## The problem, in the reader's terms

The quick filter's Attachments chip returned nothing, in every folder.

## What it was not

The control was not at fault. `templates/partials/mail.html` carries
`name="attachments" value="1"` inside `form.quick-filter`, and the request it
sends is

```
GET /mail/messages?folder=INBOX&refine=1&q=&attachments=1
```

## What it was

`listFilterFromQuery` read the parameter with `vals.Has("attachments")` — a
presence check — while the handler stored the verdict the value states. A chip
that submits `1` and a query that asks "is the parameter there at all" disagree
the moment anything sends `attachments=0`, and the filter then reads a verdict it
never wrote. `3da94b7` (`fix: make the Attachments filter read the verdict it
stores`) makes the read match the store.

## Checkable acceptance

- `?attachments=1` filters to messages with attachments; `?attachments=0` and an
  absent parameter do the same thing — nothing filtered.
- The chip's markup is unchanged: it still posts `name="attachments" value="1"`.

## Deferred

- The other two chips (Unread, Flagged) were not re-read for the same
  presence-vs-verdict mismatch in this commit. Nothing claims they were.

## Files touched

`internal/server/messages.go`, `internal/server/messages_filter_internal_test.go`.
