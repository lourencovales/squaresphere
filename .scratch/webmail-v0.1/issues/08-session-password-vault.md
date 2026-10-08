# 08: Session password vault (AES-GCM, key id)

**What to build:** The user's password is encrypted at rest in the session and decryptable for later IMAP/SMTP calls, with a key id recorded for future rotation.

**Blocked by:** 06 Store scaffolding and user/session repositories

**Status:** ready-for-agent

- [ ] AES-GCM encrypt/decrypt round-trip with a random nonce per record
- [ ] ciphertext records the key id used; config supplies the current key and its id
- [ ] no plaintext password in the sessions row; vault unit tests pass
