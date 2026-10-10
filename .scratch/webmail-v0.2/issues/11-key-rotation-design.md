# 11: Session key rotation (design)

**Type:** grilling
**Blocked by:** none
**Status:** resolved

## Question

The password vault stores a `key_id` label so the encryption key can be rotated, but nothing rotates it. Decide the rotation model:

- **offline CLI** — a `webmail-rotate-key` re-encrypts every vault row under a new key, run against a stopped or quiesced server; or
- **online dual-key** — a new key is introduced and written, the old key kept for read, rows lazily re-encrypted, old key retired once drained.

Decide the operational procedure, the failure/rollback mode, and how live sessions behave across rotation. Feeds ticket 12. Offer an ADR if the model is hard to reverse.

## Answer (2026-10-10)

**Offline CLI re-encrypt plus a read-side keyring.** A `webmail-rotate-key` command re-encrypts every vault row under a new key id, run against a stopped or quiesced server. The vault gains read-side support for retired keys (decrypt-only), so a rotation interrupted partway still leaves every row readable; config carries the active key plus retired keys. The vault itself stays — the Dovecot master-user/OAuth2 credential model is deferred to a later effort (operator decision), so rotation is still required.
