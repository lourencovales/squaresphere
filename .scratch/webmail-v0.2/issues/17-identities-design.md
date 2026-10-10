# 17: Identities and aliases (send-as) design

**Type:** grilling
**Blocked by:** none
**Status:** open

## Question

Decide the identities model: what an identity is (display name + From address, per user), where it is stored, and how it interacts with:

- the password vault — does an identity carry its own SMTP credentials, or reuse the session's?
- the SMTP envelope/`From` and the save-to-Sent path;
- reply/reply-all address selection when a message was received on an alias.

Feeds ticket 18. Surfaces fog about the Sent path.
