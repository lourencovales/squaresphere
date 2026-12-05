# webmail-v1.6

Closed 2026-10-30: UX continuity and recovery — focus restored after swaps, history preserved, search results
returned to, compose completed with draft recovery, `j`/`k` exposed through DOM focus, destructive
confirmations added and mobile tightened.
Full ticket bodies are in git history under `.scratch/webmail-v1.6/`.

## Decisions

Dates are the phase's recorded dates; where a decision carries none of its own, the date is
the phase close recorded in `CHANGELOG.md`.

- 2026-10-30 — Focus is restored after the swaps that replace their own trigger, rather than by a global
  after-swap hook.
- 2026-10-30 — Compose gains explicit next actions and saved drafts become recoverable through the existing
  draft representation, including attachments where that representation carries them.
- 2026-10-30 — `j`/`k` row navigation is exposed through DOM focus and appropriate semantics instead of new
  client state.
- 2026-10-30 — Sieve-script and calendar-event deletion use the existing confirmation pattern rather than a
  new one.
- 2026-10-30 — Native HTML and htmx first: no new client state or dependency without a demonstrated need, and
  both themes, delete semantics and IMAP-as-source-of-truth are preserved.

## Superseded

The silent-swap behaviour v1.5 left — focus falling to `<body>`, the unthreaded compose lifecycle and the
unguarded Sieve/calendar deletes.

## Tickets

One line per ticket, taken from its own title, `Status:` and `Type:`. Full ticket bodies, the phase's spec/map/plan and its review notes are in git history under `.scratch/webmail-v1.6/`.

### 01-focus-navigation-search

**Status:** resolved · **Type:** task — Shipped: focus, history, and search return.

### 02-compose-lifecycle

**Status:** resolved · **Type:** task — Shipped: compose completion and draft recovery.

### 03-accessible-keyboard-rows

**Status:** resolved · **Type:** task — Shipped: accessible keyboard row navigation.

### 04-destructive-confirmations

**Status:** resolved · **Type:** task — Shipped: filter and calendar delete confirmations.

### 05-mobile-calendar-polish

**Status:** resolved · **Type:** task — Shipped: mobile action and calendar polish.

### 06-integration-close

**Status:** resolved · **Type:** task — Shipped: integration and close.
