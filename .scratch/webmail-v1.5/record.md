# webmail-v1.5

Closed 2026-10-28: the reader became a triage tool — list header and quick filter, selection with an action
bar, IMAP MOVE and batch move, attention folders, a dedicated search page and sender context. Every cluster
shipped, so no lane was cut.
Full ticket bodies and the interaction model's corrections are in git history under `.scratch/webmail-v1.5/`.

## Decisions

Dates are the phase's recorded dates; where a decision carries none of its own, the date is
the phase close recorded in `CHANGELOG.md`.

Grill, 2026-10-28 (D1–D31, condensed).

- 2026-10-28 — Keyboard-first daily desktop wins the trade-offs: success is a 20-message batch selected,
  flagged, moved and deleted from the list without the pointer, and mobile must not regress.
- 2026-10-28 — Additive only: delete stays expunge-with-confirm, no route changes an existing meaning, and new
  nullable columns, indexes and routes are allowed.
- 2026-10-28 — Four clusters ship in order Core → Move → Attention → Search; Core and Move must ship, and a
  cluster that cannot meet its criteria moves wholesale rather than half-shipping.
- 2026-10-28 — The quick filter is a server-side whole-folder query that writes its state to the URL with
  ANDed chips; a client-side filter and a command palette are rejected.
- 2026-10-28 — Move is `UID MOVE` only with no COPY+DELETE fallback; without MOVE the move and attention
  controls disappear together and existing attention folders stay ordinary folders.
- 2026-10-28 — Reply Later and Set Aside are two auto-created top-level folders, not IMAP keywords, with no
  focus page and no `g` sequences.
- 2026-10-28 — Global search is cache-first across mailboxes; a body term requires a folder and the page says
  so, with no IMAP fan-out.
- 2026-10-28 — Selection is a checkbox plus `x` keyed by folder+UID, preserved across realtime OOB swaps,
  announced in a live region and cleared by Esc.
- 2026-10-28 — There is no undo: flag and move carry no undo affordance, and confirmations plus result
  messages carry the safety.
- 2026-10-28 — Conversation threading, Trash semantics, undoable delete and multi-account stay out of scope.

## Superseded

The seven-field always-open search form in the header, the open → act → confirm flow for every batch action,
and the v1.4 message header with no sender context.

## Tickets

One line per ticket, taken from its own title, `Status:` and `Type:`. Full ticket bodies, the phase's spec/map/plan and its review notes are in git history under `.scratch/webmail-v1.5/`.

### 01-list-header-and-quick-filter

**Status:** resolved · **Type:** task — Shipped: list header and quick filter.

### 02-density-and-earlier-divider

**Status:** resolved · **Type:** task — Shipped: density preference and the "Earlier" divider.

### 03-selection-and-action-bar

**Status:** resolved · **Type:** task — Shipped: selection, action bar, and batch flag/delete.

### 04-keyboard-and-help

**Status:** resolved · **Type:** task — Shipped: keyboard additions and the help dialog.

### 05-status-footer

**Status:** resolved · **Type:** task — Shipped: minimal online/offline status footer.

### 06-imap-move

**Status:** resolved · **Type:** task — Shipped: IMAP MOVE client and capability detection.

### 07-batch-move

**Status:** resolved · **Type:** task — Shipped: batch move UI and destination picker.

### 08-attention-folders

**Status:** resolved · **Type:** task — Shipped: reply Later and Set Aside folders.

### 09-search-page

**Status:** resolved · **Type:** task — Shipped: dedicated search page.

### 10-sender-context

**Status:** resolved · **Type:** task — Shipped: sender context in the message header.

### 11-close

**Status:** resolved · **Type:** task — Shipped: close v1.5.
