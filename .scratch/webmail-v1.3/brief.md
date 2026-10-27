# Phase C brief — four surfaces, one integration rule

Five tickets, then the version close. The decisions are in [`spec.md`](spec.md#decisions-grill-2026-10-26);
this file is the operating brief for the lanes.

## File ownership

Every ticket declares the files it owns. Anything not listed is off limits: if a lane needs a
change outside its ownership it reports the need instead of editing.

| Ticket | Owns |
| --- | --- |
| `01` message view | `templates/partials/message.html`, `templates/partials/message-body.html` (markup only), `static/app.css` (message region), `internal/server/message_internal_test.go`, a **new** message CSS test file |
| `02` compose | `templates/partials/compose.html`, `static/compose.js`, `static/app.css` (compose region), `internal/server/compose_internal_test.go`, a **new** compose CSS test file |
| `03` settings | `templates/partials/settings.html`, `static/app.css` (settings region), `internal/server/settings_internal_test.go`, `internal/server/identity_internal_test.go`, a **new** settings CSS test file |
| `04` calendar | `templates/partials/calendar.html`, `templates/partials/settings.html` (reminder section only, after 03), `static/calendar-alarms.js`, `static/app.css` (calendar region), `internal/server/calendar.go` (default view only), `internal/server/assets_test.go` (reminder assertions), calendar view tests, `tools/browser-smoke/cmd/smoke/main.go` (calendar-reminders check only) |
| `05` login/prose | `templates/partials/login.html`, `templates/partials/help.html` (markup only), `static/app.css` (base + login regions), `internal/server/login_internal_test.go`, a **new** login CSS test file |
| `06` close | `docs/blueprint.json`, `docs/BLUEPRINT.md` (generated), `CHANGELOG.md`, `docs/release-notes-v1.3.md`, `DESIGN.md`, `.scratch/webmail-v1.3/**` |

**`internal/server/assets_test.go` is owned by ticket `04` alone.** Every other lane puts new
stylesheet-contract assertions in its own new test file (package `server_test`, reusing the
`get()` helper). This is the test-file equivalent of the one-writer-per-region rule: the
lanes run in parallel worktrees and must not share a file.

`app.css` is one file. Each worker inserts its rules **beside the existing rules for its
surface**, never at end of file, under a banner:

```css
/* == surface: message == */
```

The orchestrator merges lanes one at a time and resolves `app.css` by keeping both sections.
No two lanes run in the same checkout; each gets a git worktree off `v1.3`.

## Lanes and order

| Lane | Tickets | Why |
| --- | --- | --- |
| A | `01` | message markup + measure |
| B | `02` | compose form + attachment input |
| C | `03` → `04` | calendar reminders edit settings, so `04` is serial after `03` |
| D | `05` | login, prose; base CSS and login region only |

Lanes A, B, C(`03`) and D may run in parallel worktrees. `04` starts after `03` merges.
`06` runs last, after every lane is merged and reviewed.

## Gates

Every ticket, before review:

```sh
gofmt -l .
CGO_ENABLED=0 go build ./...
go vet ./...
go test ./...
```

Plus, when the ticket changes rendered markup:

- `TestAppCSSTokenContrast` and the `DESIGN.md` drift check stay green untouched.
- The accessibility tests added in `v1.2/04` (live-region mirroring, `data-error-for`,
  `data-focus-after-swap`) stay green; a changed fragment keeps its hooks.
- A browser smoke pass from `tools/browser-smoke/` for the touched surface at 1440×900 and
  390×844 when the lane is done, with the screenshots linked from the ticket. The suite
  empties INBOX: run `scripts/seed-mail.sh test1` first.

## Review protocol

Bounded, per the working agreement:

1. Name the commit and the ticket file.
2. Inline `git show --stat` and the ticket's acceptance criteria.
3. Name the handful of files to read (the diff and at most two supporting files).
4. Tell the reviewer to answer the criteria one by one and stop.
5. Partition by angle if a review is large: server (default view, reminders) vs client
   (markup, CSS, JS) rather than widening one prompt.

A reviewer timeout is retried with a tighter brief; it is never replaced with another agent or
silently skipped.

## Definition of done for the version

- All five tickets merged and reviewed, findings fixed and re-verified.
- `docs/blueprint.json` phase `v1.3-1` statuses all `shipped`; `BLUEPRINT.md` regenerated.
- `CHANGELOG.md` and `docs/release-notes-v1.3.md` written.
- `DESIGN.md` reflects the login panel, the message measure and the reminder location.
- Full gate green on the merged `v1.3` branch.
- Tagging is the maintainer's call; pushing a `v*` tag fires the release workflow.
