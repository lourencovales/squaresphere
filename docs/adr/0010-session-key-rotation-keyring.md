# Session key rotation uses an offline re-encrypt CLI and a read-side keyring

ADR-0003's password vault seals each session's IMAP/SMTP password under a single configured key, labelled by a `key_id` stored beside the ciphertext. That leaves no way to retire a key: `Decrypt` rejects any ciphertext whose key id is not the configured one, so introducing a new key would strand every existing session row.

We keep the vault and add two things. The vault holds a **keyring**: the active key seals new records, and retired keys are held decrypt-only, so rows written under an older key stay readable during and after a rotation. Rotation itself is an **offline** operation — a `squaresphere-rotate-key` command re-encrypts every row under the active key, skipping rows already under it so an interrupted run resumes idempotently, and rewriting one row at a time so a partial failure leaves every row readable under either the active or a retired key.

## Considered Options

- **Online dual-key, lazy re-encrypt** — write with the new key, keep the old one for reads, re-encrypt rows on access, retire the old key once drained. No downtime, but a longer window with two live keys and more moving parts.
- **Keyring only, manual rotation** — add multi-key reads and document a manual/SQL rotation. Less code, more operator error surface.
- **Dovecot master user / OAuth2** — remove the per-user secret entirely. Rejected for v0.2 as its own architectural effort; the vault stays.

## Consequences

Rotation is manual and offline (quiesce the server), and a retirement window with two live keys is expected. The sealed-envelope format is unchanged, so no data migration is needed to adopt the keyring; a `key_id` that is neither active nor retired still fails closed with `ErrUnknownKeyID`.

## Update (v1.0)

Rotation gained a **dry run** (`squaresphere-rotate-key -dry-run`), and it is part of
the operator contract rather than a convenience. It performs the same read the
rotation begins with and stops short of every write, reporting how many rows are
sealed under each key id, how many a rotation would rewrite, and — the point of
it — how many rows the configured keyring **cannot open**. It exits non-zero when
any row is unreadable, because the real rotation stops at the first one: an
operator should learn that before starting rather than part-way through.

The guarantees stated above are unchanged and are now pinned by named tests: a
row already under the active key is skipped (`TestRotateKeySkipsRowsAlreadyUnderActiveKey`),
an interrupted run leaves every row readable
(`TestRotateKeyLeavesVaultReadableAfterPartialFailure`), a row sealed under a
retired key stays readable (`TestVaultDecryptsRowsSealedUnderRetiredKey`), and
the dry run writes nothing (`TestPlanRotationCountsWithoutWriting`).

## Update (v1.0): envelope v2 binds row identity

The Consequences above say "the sealed-envelope format is unchanged". That was
true when the keyring was adopted: adopting it needed no migration. It is no
longer true of the format in general. The vault now has a **version-2
envelope** that authenticates the row's identity — the session's user id — as
GCM additional data alongside the version/key-id header, so an attacker with
database write access cannot relocate a sealed password to another user's
session sealed under the same key. `Encrypt(password, binding)` always writes
version 2 and refuses an empty binding (`ErrEmptyBinding`), since an empty one
would authenticate nothing about the row; `Decrypt(ciphertext, keyID, binding)`
opens either version, because a version-1 envelope keeps the header-only rule,
and refuses an empty binding too.

This does not retroactively change the keyring decision, and no migration is
required to deploy it: version-1 rows stay readable as they are, and a key
rotation re-seals each version-1 row as version 2 using that row's user id. A
row already sealed as version 2 under the active key is still skipped, so the
rotation stays idempotent and an interrupted run still leaves every row
readable under the active or a retired key. The dry run continues to report the
rows the configured keyring cannot open.
