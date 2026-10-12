# 08: Session-encryption key rotation — verify it, and add the dry-run

**Type:** task
**Blocked by:** 01
**Status:** open

## Context

**Correction, found while writing ticket `01`'s contract: rotation is not
unimplemented.** It shipped in v0.2 as blueprint task `v0.2-2.2` (`status:
"shipped"`): `internal/session/rotate.go` (`RotateKey`),
`cmd/webmail-rotate-key/main.go`, the read-side keyring,
`[[session.retired_keys]]` in the config, and `internal/session/rotate_test.go`.
The decision record is **ADR-0010** (`0010-session-key-rotation-keyring.md`) —
not ADR-0003, which covers the vault itself. `README.md`'s feature matrix already
lists "Session encryption key rotation | Yes (`webmail-rotate-key`)".

So the original framing of this ticket — "implement rotation as an operator CLI
sweep" — was wrong, and the assumption that it needed ADR-0003 was wrong twice
over.

The plan of record is **inconsistent about it**: task **8.5** still reads
"session-key rotation is designed-for (vault key id) but not implemented" while
task `v0.2-2.2` says it shipped. Ticket `01` corrects that sentence as part of
adding the `v1.0-1` phase.

What remains is genuinely small: the **dry-run** promised by decision D5, and
demonstrating the guarantees the 1.0 contract is about to claim.

## Work

- **Add `--dry-run`** to `webmail-rotate-key`: report how many rows are sealed
  under each key id, and what a rotation would change, **writing nothing**. D5
  settled on "an explicit operator CLI sweep (dry-run)" because rotation is a
  security operation an operator should trigger knowingly.
- **Verify the guarantees** the contract will assert, and report which existing
  tests already prove each one. `internal/session/rotate_test.go` is the starting
  point:
  - a row already sealed under the active key is skipped (idempotent resume);
  - an interrupted run leaves every row readable under the active **or** a
    retired key;
  - `key_id` bookkeeping survives rotation and restart;
  - the plaintext never leaves the process.
  Add only what is missing. **Do not rewrite a passing test to make a claim
  easier** — if a guarantee is not actually held, that is a finding for ticket
  `09`, not a test to soften.
- **Extend ADR-0010** if the dry-run changes the operating contract; it is the
  rotation decision record.
- Ensure `docs/configuration.md` documents the dry-run alongside the rotation
  procedure.

## Acceptance criteria

- `--dry-run` reports rows per key and changes nothing, asserted by a test.
- Every guarantee above is backed by a test that existed or was added, named in
  the resolution; any guarantee **not** held is reported rather than papered over.
- ADR-0010 records the operating contract, including the dry-run.

## Verification

- Red-green test for the dry-run.
- A demo run of the dry-run **and** a real rotation against the dev stack, with
  the output quoted.
- Bounded `reviewer` pass.

## Resolution

_(pending)_
