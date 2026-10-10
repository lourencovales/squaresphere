# 23: In-process protocol fakes for hermetic CI

**Type:** research
**Blocked by:** none
**Status:** open

## Question

The `linux-amd64` Gitea runner is Host mode with no Docker, so `services:` is unavailable and the real-stack integration suite cannot run in hosted CI (ticket 02). The chosen replacement is a **hermetic in-process fake tier** that `go test ./...` runs with no external services. Determine whether that is achievable and exactly what it covers:

- Can `github.com/emersion/go-imap/v2`'s `imapmemserver` serve the paths our client actually exercises — `IDLE`, CONDSTORE `CHANGEDSINCE`, `UID EXPUNGE` (UIDPLUS), `LIST (SPECIAL-USE)`, `QUOTA`, and SASL `PLAIN`/`LOGIN`? Which are supported, which need stubbing, and which are absent?
- Is there a usable in-process SMTP submission server for the send path (587 STARTTLS + SASL), or must one be built?
- Which `tests/integration` scenarios (auth, pool, IDLE delivery, initial/incremental sync, deletes, search, send, attachments, sanitization) can move to the fake tier, and which genuinely require a real server (and so stay in the dedicated-stack pre-release suite)?
- If the fakes fall short of the critical paths, say so plainly and propose the alternative (dedicated test host, hand-rolled fake, or re-scope).

Record the recommended split (what CI covers hermetically vs what stays in the real-server suite) and the fake harness's shape. Feeds an implementation ticket; the real-stack suite (tickets 09/10 territory and `tests/integration`) remains the pre-release gate.
