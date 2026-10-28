# 06: IMAP MOVE client and capability detection

**Type:** task
**Status:** ready-for-agent
**Blocked by:** —
**Read first:** [`../spec.md`](../spec.md), `internal/imap/delete.go`, `internal/imap/flag.go`, `internal/imap/pool.go`

## Context

There is no move path. Delete is `UID EXPUNGE`; flag is `UID STORE`; the client
pool can probe capabilities (`capability`, `supportsCondStore`) but nothing asks
for `MOVE`. The envelope cache keys rows by `(user, mailbox, uidvalidity, uid)`,
so a move must delete the source rows and invalidate the destination's mailbox
index — the destination UIDs are assigned by the server and are not known here.

D10 says `MOVE` only: no COPY+DELETE fallback. D11 says the UI hides move and
attention when the capability is absent.

## Work

### Client

- Add `internal/imap/move.go`:
  - `MoveConn` interface: `Select`, `UIDValidity`, `SupportsMove(ctx)`, and
    `Move(set goimap.UIDSet, dest string) error`.
  - `Mover` with narrow seams: `EnvelopeDeleter` (source rows, existing) and a
    new `MailboxInvalidator` (`Invalidate(ctx, userID, mailbox) error`).
  - `Move(ctx, conn, userID, mailbox string, uids []uint32, dest string) (MoveResult, error)`.
    Reject an empty set. Select the source mailbox once, check the capability,
    send one `UID MOVE`, then delete the source cache rows and invalidate the
    destination index. A cache cleanup failure is logged and the destination is
    still invalidated; the IMAP move is authoritative and the next sync
    reconciles.
  - `ErrMoveUnsupported` for a server without RFC 6851.
- Implement `*Conn.SupportsMove` and `*Conn.Move` in `internal/imap/pool.go` /
  `move.go` using `c.capability(ctx)` and `goimap.CapMove`, and
  `c.client.c.Move(set, dest).Wait()`. Bound the command with the pool timeout
  like every other pooled command.
- Add a `MoveAvailable(ctx)` probe to the registry/pool surface the server can
  call once per page render (cache the answer per connection or per pool
  generation; do not advertise a capability the connection has not confirmed).
- Add `Invalidate` to `cache.IndexStore`, `IndexRepository`, and the SQLite
  implementation: delete the `mailbox_index` row for `(user, mailbox)` so the next
  open cold-syncs and learns the new UIDVALIDITY/UIDNEXT.

### Fake tier

- Add `goimap.CapMove` to the `Caps` set in `tests/faketier/fakeimap_test.go`;
  `imapmemserver` implements `Move`.
- Add tests: one message, a set, destination contents after the move, source rows
  gone, destination index invalidated, and `ErrMoveUnsupported` when the
  capability is removed.

### Server

- Expose `MoveAvailable bool` on `MessagePage` and `mailPage` (computed from the
  probe). Ticket `07` renders the control; ticket `08` uses it for attention.
- On `ErrMoveUnsupported`, return a clear error and never render a move control;
  do not fall back.

## Do not

- Do not implement COPY+STORE+EXPUNGE or any fallback.
- Do not use sequence numbers; every command is UID-addressed.
- Do not assume the destination UID; invalidate the index instead.
- Do not add a move UI in this ticket; `07` owns it.
- Do not probe CAPABILITY on every row or every request if it can be cached per
  pooled connection.

## Acceptance criteria

- Against the fake tier with `MOVE`, one message and a set of messages move to
  the destination; the source list no longer shows them; the destination list
  shows them after a sync.
- With `MOVE` removed from `Caps`, the probe reports unavailable and the move
  returns `ErrMoveUnsupported` without sending a command.
- The destination `mailbox_index` row is gone after a successful move.
- A cache-cleanup failure is logged and does not report the IMAP move as failed.
- No COPY/DELETE fallback appears in the code path.
- Full gate passes.

## Verification notes

Unit-test the `Mover` with a fake `MoveConn` for success, unsupported, and empty
set. Fake-tier integration for single and batch. Real-stack smoke against
Dovecot in `tests/integration` if the dev stack is available; otherwise record the
gap and rely on the fake plus the capability probe.
