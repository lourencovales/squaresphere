# 23: In-process protocol fakes for hermetic CI

**Type:** research
**Blocked by:** none
**Status:** resolved

## Question

The `linux-amd64` Gitea runner is Host mode with no Docker, so `services:` is unavailable and the real-stack integration suite cannot run in hosted CI (ticket 02). The chosen replacement is a **hermetic in-process fake tier** that `go test ./...` runs with no external services. Determine whether that is achievable and exactly what it covers:

- Can `github.com/emersion/go-imap/v2`'s `imapmemserver` serve the paths our client actually exercises — `IDLE`, CONDSTORE `CHANGEDSINCE`, `UID EXPUNGE` (UIDPLUS), `LIST (SPECIAL-USE)`, `QUOTA`, and SASL `PLAIN`/`LOGIN`? Which are supported, which need stubbing, and which are absent?
- Is there a usable in-process SMTP submission server for the send path (587 STARTTLS + SASL), or must one be built?
- Which `tests/integration` scenarios (auth, pool, IDLE delivery, initial/incremental sync, deletes, search, send, attachments, sanitization) can move to the fake tier, and which genuinely require a real server (and so stay in the dedicated-stack pre-release suite)?
- If the fakes fall short of the critical paths, say so plainly and propose the alternative (dedicated test host, hand-rolled fake, or re-scope).

Record the recommended split (what CI covers hermetically vs what stays in the real-server suite) and the fake harness's shape. Feeds an implementation ticket; the real-stack suite (tickets 09/10 territory and `tests/integration`) remains the pre-release gate.

## Answer (2026-10-10)

Hermetic in-process fakes are **mostly achievable**, with three named gaps, verified against the pinned `go-imap/v2 v2.0.0-beta.8` source and `emersion/go-smtp`.

**Covered by `imapmemserver`:** IDLE (`MailboxTracker`), UIDPLUS `UID EXPUNGE` (set `imap.CapUIDPlus`), SASL `PLAIN`, LIST-STATUS/ESEARCH, APPEND/COPY/MOVE, NAMESPACE, and the FETCH/BODYSTRUCTURE/SEARCH surface — so auth, pool, IDLE delivery, initial sync, deletes, search, drafts/Sent append, attachments, and sanitization can run hermetically.

**Not covered — keep in the real-stack pre-release suite:**
- **CONDSTORE `CHANGEDSINCE`** — no server-side CONDSTORE exists in beta.8 (upstream issue #690); the incremental-sync patch path cannot be faked.
- **QUOTA** — absent from `imapserver` entirely.
- **true `LIST (SPECIAL-USE)` discovery** — protocol plumbing exists but the fake cannot tag a mailbox's special-use attribute (`User.Create` discards `CreateOptions.SpecialUse`), so the client falls back to name heuristics. Looks like an upstream bug/example drift — worth a 5-line local check.

**SMTP:** no ready-made in-process submission server; `emersion/go-smtp` supports a ~60-line in-memory backend with STARTTLS + AUTH.

**Recommendation:** run everything except CONDSTORE / QUOTA / special-use hermetically in CI; keep those three in the real-stack suite. Implementation graduates to ticket 24.
