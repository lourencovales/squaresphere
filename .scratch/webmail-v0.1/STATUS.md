# Webmail v0.1 — status and resume notes

Snapshot of the `v0.1-integration` branch. Everything here is committed; the working tree is clean.

**Health:** `gofmt -l .` empty; `go build ./...`, `go vet ./...`, `go test ./...` all pass with a clean environment **and** with the dev env sourced (`set -a; . /home/claude/webmail-dev/dev.env; set +a`). No known failing tests.

## Done (reviewed + re-verified)

`01`–`13`, `14`–`18`, `28`, `29`, `44`. That is 21 of 44 tickets.

Covered so far: module/layout/config; HTTP + htmx baseline; dev environment (provided mail server + local Postgres); fixture corpus; Postgres schema + migrations; session repository; IMAP wrapper; password vault; login/logout + CSRF; connection pool; per-user pool registry; folder model + tree UI; cache repositories; initial sync; message list UI; incremental sync; deletes; message open/parse; message view UI; MIME robustness; message writer; compose UI + draft; bluemonday policy + CSS allowlist; IDLE watcher + update bus.

## Merged, awaiting independent review

These are implemented, merged, and green, but have **not** had their mandated `reviewer` pass:

| Ticket | What | Ref |
| --- | --- | --- |
| `19` | Message view UI (text) | `refs/heads/tickets/19` → `b847d9c` |
| `20` | MIME charset, RFC 2047, content-type defaults | `refs/heads/tickets/20` → `e576f07` |
| `24` | bluemonday email policy + CSS allowlist | `refs/heads/tickets/24` → `8fd303e` |
| `33` | IDLE watcher + in-process update bus | `refs/heads/tickets/33` → `13638e6` |

Their ticket `Status:` is `in-review`. Next step is a fresh `reviewer` pass each, then a fix pass for anything raised, then mark done.

## Frontier (unblocked once the four above clear review)

- `21` MIME multipart/transfer/header-safety ← `20`
- `25` remote content blocking + cid resolution ← `24`
- `30` reply/forward ← `29`, `19`
- `34` realtime UI ← `33`, `15`
- `35` search ← `15`
- `36` quota display ← `12`

Then `22`, `23`, `26`, `27`, `31`, `32`, `37`, `38`, `39`, `40`, `41`, `42`, `43` downstream.

## Open notes and residual risks (carried from reviews)

- **`17` deletes fallback:** without UIDPLUS, a plain `EXPUNGE` removes *every* `\Deleted` message; the SEARCH diff only cleans the cache. ADR-0007 accepts this. Optional hardening: refuse the fallback when other `\Deleted` messages exist.
- **`33` watcher:** `NewWatcher` owns a dedicated one-connection `Pool` (cap 1) because `UnilateralDataHandler` is fixed at dial time. One connection per watcher, within budget, but ticket `34` should decide whether it should borrow the request pool instead.
- **`24` sanitize:** `cid:` images are stripped by the http/https/mailto allowlist — ticket `25` must rewrite `cid:` to part URLs before/around sanitize. A valid `http(s)` `<img>` inside a stripped `<math>`/`<svg>` wrapper survives as a *remote load* (not XSS); `25`'s remote-content blocking covers it.
- **`29` drafts:** the `X-Webmail-Draft` marker is the account name and is spoofable by mail that later lands in `\Drafts`; documented, deferred. The per-user draft-save lock map is never pruned (bounded by distinct usernames).
- **`15` message list:** cold sync for a first visit runs synchronously in the request, now bounded by a 60s context timeout; a very large folder can still be cut off mid-sync (the cache is written page by page, so the next visit continues). Revisit with paginated/background sync if it matters.
- **`19` message view:** the manual browser smoke against corpus messages was not performed (no browser in the VM); handler-level tests cover the render paths.
- **Test-code advisories** (pi-lens) are false positives: `go-insecure-random` resolves to `crypto/rand`; `waitgroup-done-scope` fires on Go 1.25 `wg.Go`; `go-goroutine-loop-capture` is obsolete on Go 1.22+; `go-context-background-handler` is the IMAP command-timeout context, not an HTTP handler.

## Process rules in force (see `AGENTS.md`)

- Every implemented ticket gets an independent `reviewer` pass (different model, fresh context) before it counts as done; findings are fixed by a `worker` pass and re-verified.
- `use-modern-go` is mandatory; the module targets Go 1.27.
- **Exported interfaces/signatures are frozen** for in-flight work: additive changes only. Two semantic merge breaks happened because a later ticket changed a shared signature (`Conn.Select` gained `ctx`; the sync writer seams widened) while an earlier branch was in flight — caught at the post-merge build. Keep that guard, and have reviewers flag signature changes as P1.
- Secrets live only in `/home/claude/webmail-dev/dev.env` (outside the repo, chmod 600); never committed.

## How to resume

```sh
# dev environment
set -a; . /home/claude/webmail-dev/dev.env; set +a
pg_ctl -D /home/claude/webmail-pg/data -l /home/claude/webmail-pg/postgres.log -o "-p 55432 -k /tmp" start

# verify
gofmt -l . && go build ./... && go vet ./... && go test ./...

# tracker
ls .scratch/webmail-v0.1/issues/           # one file per ticket; Status: line
# persistent branch refs for anything not yet merged
git for-each-ref --format='%(refname:short) %(objectname:short)' refs/heads/tickets refs/heads/fixes
```

Plan of record is `docs/blueprint.json` (rendered to `docs/BLUEPRINT.md` by `scripts/render-blueprint.py`). Domain vocabulary is `GLOSSARY.md`; decisions are `docs/adr/`; research is `docs/research/`.
