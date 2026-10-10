# 24: In-process fake tier for hermetic CI

**Type:** task
**Blocked by:** none
**Status:** resolved

**What to build:** the hermetic fake tier that ticket 23 recommended. `go test ./...` must run it with no external services (the Gitea runner is host-mode, no Docker). Read ticket 23's Answer first.

The split is fixed by ticket 23: fakes cover auth, pool, IDLE, initial sync, deletes (UIDPLUS), search, append/drafts/Sent, attachments, and sanitization; **CONDSTORE `CHANGEDSINCE`, QUOTA, and true SPECIAL-USE discovery stay in the real-stack pre-release suite.**

- [x] in-process IMAP fake (`imapserver` + `imapmemserver`) wired to the client's code paths, with `imap.CapUIDPlus` enabled
- [x] in-process SMTP submission backend via `emersion/go-smtp` (~60-line in-memory backend, STARTTLS + AUTH) for the send path
- [x] migrate the feasible `tests/integration` scenarios to the fake tier; leave the three unfakeable paths in the real-stack suite
- [x] `ci.yaml` runs the fake tier through `go test ./...`; document the covered/uncovered split

## Resolution (2026-10-10)

Implemented on `pi-subagents/worker-…` (`b22bb3b9`), merged to `v0.2` (`472e77e`). `tests/faketier` stands up an in-process IMAP server (`imapserver` + `imapmemserver`, implicit TLS, UIDPLUS + IDLE) and an in-memory `go-smtp` submission backend (STARTTLS + AUTH), driving the real client paths for auth, pool/registry reuse, IDLE, cold sync, `UID EXPUNGE` delete + cache drop, search, drafts/Sent append, attachment/inline download, sanitization, and send. It reads no `dev.env` and runs under plain `go test ./...` (0.56s; `-race` 1.8s). Coverage is **additive**: `tests/integration` stays the full pre-release gate, where the three unfakeable paths (CONDSTORE, QUOTA, SPECIAL-USE discovery) live. Review: **OK with notes**; P2 nits fixed. CI picks it up through `go test ./... -race`.
