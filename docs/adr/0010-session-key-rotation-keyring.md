# Session key rotation uses an offline re-encrypt CLI and a read-side keyring

ADR-0003's password vault seals each session's IMAP/SMTP password under a single configured key, labelled by a `key_id` stored beside the ciphertext. That leaves no way to retire a key: `Decrypt` rejects any ciphertext whose key id is not the configured one, so introducing a new key would strand every existing session row.

We keep the vault and add two things. The vault holds a **keyring**: the active key seals new records, and retired keys are held decrypt-only, so rows written under an older key stay readable during and after a rotation. Rotation itself is an **offline** operation — a `webmail-rotate-key` command re-encrypts every row under the active key, skipping rows already under it so an interrupted run resumes idempotently, and rewriting one row at a time so a partial failure leaves every row readable under either the active or a retired key.

## Considered Options

- **Online dual-key, lazy re-encrypt** — write with the new key, keep the old one for reads, re-encrypt rows on access, retire the old key once drained. No downtime, but a longer window with two live keys and more moving parts.
- **Keyring only, manual rotation** — add multi-key reads and document a manual/SQL rotation. Less code, more operator error surface.
- **Dovecot master user / OAuth2** — remove the per-user secret entirely. Rejected for v0.2 as its own architectural effort; the vault stays.

## Consequences

Rotation is manual and offline (quiesce the server), and a retirement window with two live keys is expected. The sealed-envelope format is unchanged, so no data migration is needed to adopt the keyring; a `key_id` that is neither active nor retired still fails closed with `ErrUnknownKeyID`.
