# 19: ManageSieve client library and server support

**Type:** research
**Blocked by:** none
**Status:** resolved

## Question

What does ManageSieve filter editing require on this stack?

- Is there a maintained **Go ManageSieve client** library (script list/get/put, active-script selection, `SETACTIVE`)? If not, how large is the protocol surface to implement directly (it is close to IMAP SIEVE/managesieve with SASL)?
- Can the reference dev dovecot run **ManageSieve** (`sieve`/`pigeonhole`, port 4190, TLS)? How is it authenticated — with the same password the vault holds?
- What server-side Sieve dialect can we assume (Pigeonhole extensions)?

Recommend an approach and cite primary sources. Feeds tickets 20 and 21.

## Answer (verified 2026-10-10)

Protocol: ManageSieve, RFC 5804 (confirmed; the brief's command surface is consistent).

**Verified library options:**

- `github.com/migadu/go-managesieve` — **MIT, dependency-free, requires Go 1.25**; provides `managesieveserver`, a `managesieveclient` (minimal, proxy-oriented), and `managesievemem` (in-memory store for tests). Handles the RFC 5804 state machine, `{N}`/`{N+}` literals, SASL PLAIN, STARTTLS. Maintained (2026). **Best-maintained option.**
- `github.com/cuonglm/managesieve` — RFC 5804 client; tiny and stale-looking (single `client.go`, 13 commits, 9 stars, no releases). Fallback only.
- `git.sr.ht/~emersion/go-sieve` / `github.com/migadu/go-sieve` — Sieve **parser/generator**, not a ManageSieve transport client; relevant only for validating/editing script text.

**Still unknown (gating prerequisite — a live task, not a research question):** whether the reference Dovecot runs Pigeonhole with a 4190 listener, and whether Postfix delivers via Dovecot LMTP/LDA. Without LMTP delivery, scripts are stored but never executed. `docs/dev-environment.md` documents no 4190. Probe and record before tickets 20/21 can ship.

**Recommendation:** probe the server prerequisites first; then prefer `migadu/go-managesieve`'s client, or hand-roll `internal/managesieve` behind an interface using the already-pinned `go-sasl`; use go-sieve only if a rule builder needs server-side validation.

Sources: https://github.com/migadu/go-managesieve ; https://github.com/cuonglm/managesieve ; https://pkg.go.dev/git.sr.ht/~emersion/go-sieve ; https://datatracker.ietf.org/doc/rfc5804/
