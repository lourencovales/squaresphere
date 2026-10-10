# 24: In-process fake tier for hermetic CI

**Type:** task
**Blocked by:** none
**Status:** open

**What to build:** the hermetic fake tier that ticket 23 recommended. `go test ./...` must run it with no external services (the Gitea runner is host-mode, no Docker). Read ticket 23's Answer first.

The split is fixed by ticket 23: fakes cover auth, pool, IDLE, initial sync, deletes (UIDPLUS), search, append/drafts/Sent, attachments, and sanitization; **CONDSTORE `CHANGEDSINCE`, QUOTA, and true SPECIAL-USE discovery stay in the real-stack pre-release suite.**

- [ ] in-process IMAP fake (`imapserver` + `imapmemserver`) wired to the client's code paths, with `imap.CapUIDPlus` enabled
- [ ] in-process SMTP submission backend via `emersion/go-smtp` (~60-line in-memory backend, STARTTLS + AUTH) for the send path
- [ ] migrate the feasible `tests/integration` scenarios to the fake tier; leave the three unfakeable paths in the real-stack suite
- [ ] `ci.yaml` runs the fake tier through `go test ./...`; document the covered/uncovered split
