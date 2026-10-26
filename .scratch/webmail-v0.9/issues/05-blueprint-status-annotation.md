# 05: Blueprint MVP status annotation

**Type:** task
**Blocked by:** —
**Status:** resolved

## Context

`docs/blueprint.json` is the plan of record. Phases `1`–`8` — the original
37-task MVP plan — carry **no `status` field on any task**
(`{"id","title","description","acceptance_criteria","file_targets","dependencies"}`),
unlike the version phases, whose tasks carry `status: "shipped"` / `"deferred"` /
`"inherent"`. So the canonical plan never records that the MVP shipped, and a
reader (or an agent) cannot tell a done phase from an unstarted one.

The v0.8 reconciliation (ticket 06) swept only the *version* phases, which is why
this survived.

## Work

- **Verify, do not assume.** For each of the 37 tasks in phases 1–8, confirm the
  capability exists (a named file, handler, or test) **before** giving it a
  status. A task that cannot be verified stays unannotated, or is annotated
  `deferred` with the reason — never marked shipped on faith.
- Use the vocabulary already in the file (`shipped`, `deferred`, `inherent`); do
  not invent a new one.
- Add the `v0.9-1` phase for this effort's work, in the same shape as the other
  version phases.
- Re-render `docs/BLUEPRINT.md` with `scripts/render-blueprint.py` and confirm
  the rendered output matches.
- Fix the **stale pointer in `AGENTS.md`**: the working agreements say work status
  lives in `.scratch/webmail-v0.1/issues/`, but current work is version-scoped
  (`.scratch/webmail-v0.9/issues/`). Make it point at the convention, not one
  frozen effort.

## Acceptance criteria

- Phases 1–8 tasks carry a status that matches the code, and any deliberate
  omission is explained in the resolution.
- `v0.9-1` exists and lists this effort's tickets with their statuses.
- `docs/BLUEPRINT.md` is regenerated and consistent with the JSON.
- `AGENTS.md` no longer points at a stale effort directory.

## Verification

- `python3 -c "import json; json.load(open('docs/blueprint.json'))"` parses;
  re-running `scripts/render-blueprint.py` produces no further diff.
- Spot-check a sample of the annotations against the tree (the ticket must say
  which).
- Independent `reviewer` pass.

## Resolution

Commit `a6063b4` (the annotation, the `v0.9-1` phase, the re-render and the
AGENTS fix) and a follow-up commit for this resolution on `v0.9`.

All **37 tasks in phases 1-8 are annotated `status: "shipped"`**. No task was
left unannotated, marked `deferred`, or marked `inherent`: each capability was
verified against the live tree, not read off the plan. The MVP's own release
notes (`docs/release-notes-v0.1.md`) describe the same floor.

**Method.** For each task I started from its `file_targets`, then confirmed the
named capability itself - a route/handler, store method, migration, template,
or test - rather than only that a path existed. The plan's paths are original and
several moved during v0.2-v0.8; where a target moved I verified the capability at
its current home (listed below). Every check was a read of the working tree; the
final gate (`gofmt -l .`, `CGO_ENABLED=0 go build ./...`, `go vet ./...`,
`go test ./...`) is green.

**Spot-check log (task -> evidence):**

- 1.1 `go.mod` pins go-imap/v2 beta.8, go-smtp v0.25, go-message v0.18.2,
  bluemonday, pgx v5; layout, `templates/`, `static/`, `migrations/` present;
  README documents the stack and "Why not `go-mail/mail`".
- 1.2 `internal/config/config.go`, `config.example.toml`, `docs/configuration.md`,
  `config_test.go`.
- 1.3 `migrations/postgres/0001_init.sql` creates users, sessions,
  mailbox_index, envelope_cache, rate_limit; `internal/store/users.go` users +
  session methods (`internal/store/store.go`), exercised by
  `internal/storage/sqlite/session_test.go`.
- 1.4 `internal/server/{server,middleware,routes}.go` (GET /login, POST
  /logout), `internal/web/render.go`.
- 1.5 `docs/dev-environment.md`, `scripts/seed-mail.sh`, `scripts/import-corpus.sh`.
- 2.1 `internal/imap/client.go` (UnilateralDataHandler, Login/Authenticate).
- 2.2 `internal/imap/pool.go` Acquire/Release/revive + `pool_test.go`.
- 2.3 `internal/auth/auth.go`, `internal/session/vault.go` (AES-256-GCM),
  `internal/server/login.go` handleLogout, `internal/store/ratelimit.go`.
- 2.4 `internal/imap/watcher.go` (the IDLE watcher; plan's `idle.go`) +
  `internal/updates/bus.go`, `tests/integration/idle_test.go`.
- 2.5 `internal/imap/registry.go` + `registry_test.go`.
- 3.1 `internal/imap/folders.go` (SPECIAL-USE + name fallback),
  `templates/partials/folder-list.html`.
- 3.2 `internal/cache/index.go` + `envelopes.go` (mailbox index and envelope CRUD),
  `cache_test.go`/`index_test.go`.
- 3.3 `internal/imap/sync.go` + `envelope.go`; `internal/server/messages.go`
  (page size + page+1); `templates/partials/message-list.html`.
- 3.4 `internal/imap/incremental.go` (+ `sync_modseq_test.go`), `flag.go`,
  `delete.go` (UID EXPUNGE, VANISHED).
- 3.5 list/row/pagination live in `templates/partials/message-list.html` +
  `internal/server/messages.go` (the plan's `message-row.html`/
  `pagination.html` were folded in; `static/app.js` never existed - the list is
  server-rendered htmx, keyboard handling is `static/keyboard.js`); verified by
  `internal/server/messages_internal_test.go` and `tests/integration/sync_test.go`.
- 4.1 `internal/imap/open.go` OpenMessage (BODYSTRUCTURE + section fetch,
  truncation) + `internal/mailparse/{parse,model,walk}.go`.
- 4.2 `internal/mailparse/charset.go`, `filename.go` (RFC 2231 continuations),
  `headers.go` (RFC 2047); `internal/mailparse/testdata/`, `robustness_test.go`.
- 4.3 `internal/imap/part.go` DownloadPart (capped slices), `internal/server/part.go`,
  `templates/partials/attachment-list.html`.
- 4.4 `internal/server/message.go`, `templates/partials/message.html`.
- 5.1 `internal/sanitize/policy.go` (UGCPolicy + RequireParseableURLs +
  AllowURLSchemes), `policy_test.go`.
- 5.2 `internal/sanitize/css.go` (property allowlist; `url(`/`position` blocking),
  `css_test.go`.
- 5.3 `internal/sanitize/remote.go` (Ask/Allow/Never, blocked.svg),
  `templates/partials/remote-content-banner.html`.
- 5.4 `templates/partials/message-body.html` (`sandbox=""` iframe),
  `internal/sanitize/render.go` MessageScopeCSP, `static/message-frame.js`.
- 5.5 `internal/sanitize/probe_test.go` (hostile/SVG probes; plan's
  `suite_test.go`) + `internal/cache/rendercache.go`.
- 6.1 `internal/server/compose.go` (recipient parse, size cap, attachments) +
  `templates/partials/compose.html`, `static/compose.js`.
- 6.2 `internal/compose/message.go` Write + `sanitizeHeaderValue` CR/LF guards
  (`message_headers_test.go`).
- 6.3 `internal/compose/reply.go` threading + Re:/Fwd: prefix (`reply_test.go`).
- 6.4 `internal/smtp/client.go` Send, `internal/imap/sent.go` AppendSent,
  `internal/server/send.go`, `tests/integration/{send,sent_copy}_test.go`.
- 7.1 `internal/server/realtime.go` long-poll updates endpoint (the task's htmx
  polling fallback), `internal/updates/bus.go`.
- 7.2 `internal/server/search.go` + `internal/imap/search.go`,
  `internal/cache/search.go`, `templates/partials/search.html`.
- 7.3 `internal/server/quota.go` + `internal/imap/quota.go`, footer in
  `templates/partials/mail.html`, `tests/integration/quota_test.go`.
- 7.4 `static/keyboard.js`, `templates/partials/settings.html`,
  `internal/server/settings.go`, `internal/store/settings.go`, shortcuts surfaced
  in `templates/partials/keyboard-shortcuts.html` (plan's `docs/keybindings.md`
  was never written).
- 8.1 `internal/server/middleware.go` app-global CSP string + HSTS,
  `internal/store/ratelimit.go`, session hardening in `internal/session`.
- 8.2 `tests/integration/` (24 test files) + `scripts/ci.sh`, `docs/coverage.md`.
- 8.3 `internal/cache/bench_test.go` + `internal/sanitize/bench_test.go`,
  `docs/benchmarks.md`.
- 8.4 `internal/plugins/hookbus.go` typed bus + `hookbus_test.go`,
  `docs/plugins.md`, `docs/frontend.md`.
- 8.5 `docs/deployment.md`, `systemd/webmail.service`.

**Could not verify: none.** Every task's capability was located, so no phase-1-8
entry was left unannotated or marked `deferred`.

**Deliberate omission (`v0.9-1.6`).** Ticket 06 is pending, and the file's
vocabulary has no member for in-flight work (`shipped`/`deferred`/`inherent` all
denote a settled state). Marking it `deferred` would misstate it as postponed, so
`v0.9-1.6` deliberately carries **no `status`** - exactly the mechanism the file
uses for undone work. It is the one task in the new phase without a status; the
five shipped tickets (01-05) are annotated `shipped`.

**Refactored targets.** Several plan paths moved (e.g. `internal/imap/idle.go`
-> `watcher.go`, `internal/imap/msg.go` -> `open.go`, `internal/compose/writer.go`
-> `message.go`, `internal/sanitize/suite_test.go` -> `probe_test.go`,
`static/app.js` -> server-rendered htmx + `static/keyboard.js`,
`internal/store/prefs.go` -> `settings.go`). `file_targets` in the plan are
unchanged; the annotations rest on the verified capability, not the literal path.

**AGENTS.md.** The working agreement now reads: "Work status lives in
version-scoped issue directories under `.scratch/` (`.scratch/<version>/issues/`,
e.g. `.scratch/webmail-v0.9/issues/`)." - it points at the convention, not one
frozen effort.

**Render.** `python3 scripts/render-blueprint.py` writes `docs/BLUEPRINT.md`;
re-running is byte-identical (`md5sum` unchanged across runs). The renderer does
not emit the `status` field, so the 37 MVP annotations change only the JSON; the
new `v0.9-1` phase adds the rendered phase.

**Review fix.** The review passed (a falsification attempt on the eight
highest-risk tasks found no `shipped` unearned) and raised one P2: tasks 3.5 and
7.4 are shipped while two of their planned deliverables (`static/app.js`,
`docs/keybindings.md`) never existed, and that deviation was disclosed only in
this resolution rather than in the plan of record. Each description now carries a
one-line landing note naming where the deliverable actually lives, so the plan
tells the truth on its own. Re-rendered; the render stays idempotent.
