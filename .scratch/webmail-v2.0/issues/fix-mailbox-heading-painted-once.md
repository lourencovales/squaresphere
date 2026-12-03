# Fix: stop painting the mailbox heading twice

**Status:** resolved
**Lane:** 2.0 design pass — the triage's outstanding small items
**Commit:** `8cac10a`
**Ruling source:** triage §"State at the time of the decisions"

## The problem

The mailbox's one `h1` sits directly above the selected folder row, which already
says which folder is on screen (`aria-current` plus the selected row's ink), so a
sighted reader saw the folder named twice — INBOX as ink and again as the
highlight under it.

## What landed

`8cac10a` (`fix: stop painting the mailbox heading twice`). The heading stays
where it is, in the `aside`, as the document's outline and as the section's
`aria-labelledby`; it is now painted by nothing but `.visually-hidden`, the
sheet's existing utility.

Red proof (`TestEveryRouteRendersTheShellPrimitives`, pinning the class):

```
page_shell_css_test.go:977: mail renders its heading
<h1 id="mail-title" class="visually-hidden"> 0 times, want exactly one
```

## Checkable acceptance

- Exactly one `h1` in the mailbox document, carrying `id="mail-title"` and
  `class="visually-hidden"`.
- The section still names it; the smoke harness's `h1InAside` and the
  composition invariants are untouched — the element and its id are still there.

## Deferred

- The *duplication* itself is only hidden from sighted readers, which is what the
  ruling asked for. On the phone the folder name still appears as the h1 and as
  the selected chip (decision 8's surface); nothing re-litigates it.

## Files touched

`templates/partials/mail.html`, `internal/server/page_shell_css_test.go`.
