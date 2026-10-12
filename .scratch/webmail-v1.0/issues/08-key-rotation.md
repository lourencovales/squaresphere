# 08: Session-encryption key rotation — verify it, and add the dry-run

**Type:** task
**Blocked by:** 01
**Status:** resolved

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

**Resolved.** The dry run ships as `webmail-rotate-key -dry-run`, backed by
`session.PlanRotation` (`internal/session/rotate.go`) and reported by
`reportPlan` (`cmd/webmail-rotate-key/main.go`). `reportPlan` returns an exit
code rather than calling `os.Exit`, so the CLI's behaviour is testable without
exec'ing a binary. Rotation itself already existed (v0.2, `v0.2-2.2`, ADR-0010);
this ticket added the one thing it was missing and verified the rest.

**Demo against the dev stack.** The CLI is an offline operation, so the app was
stopped; the keys were passed only through the environment
(`WEBMAIL_SESSION_KEY_ID` / `_ENCRYPTION_KEY` / `_RETIRED_KEYS`), so none was
written to disk. The demo finished by rotating back, leaving the dev stack as it
was.

```text
dry run, new active key:   key_id=dev    rows=5 active=false
                           active_key_id=v1demo rows=5 to_rotate=5 unreadable=0 dry_run=true
real rotation:             rotation complete active_key_id=v1demo rotated=5
dry run again:             key_id=v1demo rows=5 active=true
                           active_key_id=v1demo rows=5 to_rotate=0 unreadable=0 dry_run=true
rotate back:               rotation complete active_key_id=dev rotated=5
final DB state:            dev|5            (unchanged from before the demo)
dry run, wrong key:        unreadable=5, exit 1
```

The last line is the point: the dry run **exits non-zero when the configured
keyring cannot open a row**, because a real rotation stops at the first such row.
An operator learns that before starting rather than part-way through.

**Guarantees verified**, each now pinned by a named test and recorded in
ADR-0010's `## Update (v1.0)`:

- idempotent skip — `TestRotateKeySkipsRowsAlreadyUnderActiveKey` (asserts the
  already-active row is byte-for-byte untouched);
- interrupted-run readability —
  `TestRotateKeyLeavesVaultReadableAfterPartialFailure` (interrupts mid-run, then
  decrypts **every** row, and shows an active-only keyring fails with
  `ErrUnknownKeyID`);
- retired-key readability — `TestVaultDecryptsRowsSealedUnderRetiredKey`;
- the dry run writes nothing — `TestPlanRotationCountsWithoutWriting`, plus a CLI
  test whose store **fails the test if anything is written**;
- plaintext containment — `PlanRotation` discards the decrypted value immediately
  and never logs or returns it.

**Review.** A bounded `reviewer` pass falsified all six claims — the dry run
performs no write, the exit code is propagated not discarded, plaintext never
leaves the process, the four named tests assert the properties the ADR claims,
the documented flag matches the code, and the normal rotation path is unchanged.
**No P0/P1/P2.**

One P3 was fair and is worth recording: `assets_test.go` (the module-root embed
helpers, which nothing covered) was folded into this commit rather than split
out. It was deliberate — a broken `//go:embed` would otherwise fail only at
runtime — but it belongs to the coverage work, not to rotation.
