# 17: Identities and aliases (send-as) design

**Type:** grilling
**Blocked by:** none
**Status:** resolved

## Question

Decide the identities model: what an identity is (display name + From address, per user), where it is stored, and how it interacts with:

- the password vault — does an identity carry its own SMTP credentials, or reuse the session's?
- the SMTP envelope/`From` and the save-to-Sent path;
- reply/reply-all address selection when a message was received on an alias.

Feeds ticket 18. Surfaces fog about the Sent path.

## Answer (2026-10-10)

**Send-as identities built on the session credential.** A per-user identity is a display name + From address + optional Reply-To, stored in Postgres (new table). SMTP still authenticates with the session password from the vault; save-to-Sent is unchanged in mechanism. Compose and reply/reply-all select the identity matching the address a message was received on. No second mailbox and no per-identity credentials — multi-account is out of scope. Note the current code hard-sets `From` to `user.Username` in the draft and send paths (`internal/server/compose.go`, `send.go`), so those call sites change.
