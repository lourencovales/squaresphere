# Server-side session password vault (Roundcube model)

The user's IMAP/SMTP password is stored AES-GCM-encrypted in the server-side session, not re-prompted per action and not replaced with a delegated token. Arbitrary IMAP servers offer no OAuth-style delegation, so the password must be recoverable by the server for every IMAP and SMTP call within the session; this is the Roundcube model.

## Consequences

- The session encryption key is a production secret. Key rotation is deferred past v1, but the vault encoding must leave room for a key identifier so rotation does not require a blind re-encrypt.
- Session compromise exposes mail credentials, so session expiry, rotation on privilege change, and a concurrent-session cap are security-critical, not optional.
