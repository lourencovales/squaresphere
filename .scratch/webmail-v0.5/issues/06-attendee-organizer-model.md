# 06: Calendar attendee and organizer model

**Type:** task
**Blocked by:** 05
**Status:** resolved

**What to build:** make `ORGANIZER`, `ATTENDEE`, and `SEQUENCE` first-class on
`calendar.Event` so the send/receive tickets have real state to work with.

## Design

Implement §1 of [`docs/research/v0.5/imip-invitations.md`](../../../docs/research/v0.5/imip-invitations.md).

- Types `Organizer{Address, CN}` and
  `Attendee{Address, CN, Role, PartStat, RSVP, CUTYPE}`; `Event` gains
  `Organizer *Organizer`, `Attendees []Attendee`, `Sequence int`.
- Parse in `parseEvent`: `ORGANIZER` (single), every `ATTENDEE` (repeatable),
  `SEQUENCE`. A non-integer `SEQUENCE` is treated as `0` without failing the
  event (unlike a missing `DTSTART`); the parse path has no logger, so it is not
  logged (review P2, accepted).
- Encode in `component()` exactly like `Status`, because the `raw` clone still
  holds the old lines: `Set` the organizer (or `Del` when nil), **`Del` all
  `ATTENDEE` then `Add` each in order** (so a no-op save is byte-stable and does
  not duplicate), and `Set` `SEQUENCE` (or `Del` when 0).
- Parameter defaults per [RFC 5545]: emit `CN`/`ROLE`/`RSVP`/`CUTYPE` only when
  non-default; always emit `PARTSTAT`. Values are written as `mailto:` +
  address.
- Do **not** model delegation (`DELEGATED-FROM`/`DELEGATED-TO`/`SENT-BY`): leave
  them on the raw component so a round-trip preserves them. *Superseded by the
  ticket-06 review:* because `component()` rebuilds the organizer/attendee lines,
  those parameters are **dropped** on re-encode; only fully unmodelled
  properties survive. See design §1.4/§6, and the ticket-08 note to merge
  unmodelled attendee parameters by cal-address.

## Tests

- Parse/encode round-trip of an event with an organizer and several attendees
  (parameters preserved: `CN`, `ROLE`, `PARTSTAT`, `RSVP`, `CUTYPE`).
- An event with neither organizer nor attendees round-trips unchanged (no empty
  `ORGANIZER`/`ATTENDEE`/`SEQUENCE` lines emitted).
- A non-integer `SEQUENCE` parses as `0` without failing the event.
- Attendee order is preserved across a parse/encode; re-encoding a parsed event
  does not duplicate attendees (the `Del`-then-`Add` guard).
- A merge-on-edit save (ticket 01 path) keeps the organizer/attendees/sequence.

## Verification

- `gofmt -l .`, `go build ./...`, `go vet ./...`, `go test ./...`.
- No sending/receiving in this ticket; `internal/compose`/`internal/mailparse`
  are untouched.
- Independent `reviewer` pass.
