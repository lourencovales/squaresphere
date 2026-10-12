# 08: Session-encryption key rotation (`webmail-rotate-session-key`)

**Type:** task
**Blocked by:** 01, 02
**Status:** open

## Context

Task 8.5 records session-encryption key rotation as "designed-for (vault key id)
but not implemented". The design is already written down: `GLOSSARY.md` defines
**Keyring** ("one active key that seals, plus retired keys that only open") and
**Key rotation** ("re-encrypting every vault row under a new active key, returning
the previous key to the keyring as decrypt-only so an interrupted rotation leaves
every row readable"). ADR-0003 is the password-vault decision this implements.

**Decision (D5, settled during scoping).** Rotation **ships in v1.0**. The release
blocker was named as credential compromise, and rotation is the one lever that
responds to a suspected vault-key compromise — leaving it deferred would be
inconsistent with that. The scoping note that flagged this collision is worth
keeping: it was the plan's own deferral list that disagreed with the stated
blocker.

## Work

- Add `cmd/webmail-rotate-session-key`, shaped like the existing
  `cmd/webmail-migrate-store`: real flag parsing, a config path, structured
  logging, and non-zero exit on failure.
- Implement rotation as the glossary describes: re-encrypt every vault row under
  the **new active key**, and demote the previous key to **decrypt-only** in the
  keyring. An interrupted rotation must leave every row readable — i.e. a row is
  re-encrypted and committed before the keyring stops treating the new key as
  optional, and each row records which key id sealed it.
- **Dry-run mode** that reports how many rows are sealed under each key and what
  would change, without writing. Rotation is a security operation an operator
  should trigger knowingly.
- Do not break live sessions: rows are rewritten in place, so an active session
  keeps working — state that explicitly and test it.
- Extend **ADR-0003** with the rotation contract (which key seals, which only
  opens, what an interrupted run guarantees) rather than adding a new ADR.
- Document it in the deployment guide: when to rotate, the exact command, the
  dry-run first, and how to confirm success.

## Acceptance criteria

- Rotation re-encrypts every vault row under the new active key and demotes the
  old one to decrypt-only; a dry run changes nothing.
- An interrupted rotation leaves every row readable, demonstrated by a test that
  stops mid-run.
- A live session survives rotation, demonstrated by a test.
- ADR-0003 records the contract; the deployment guide documents the procedure.

## Verification

- Red-green tests: rotate → old key cannot seal, new key opens everything,
  interrupted run is recoverable, live session unaffected.
- A demo run of the dry-run and the real rotation against the dev stack, with the
  output quoted in the resolution.
- Independent `reviewer` pass, with `oracle` checking the ADR wording against the
  implementation (drift is the risk here).

## Resolution

_(pending)_
