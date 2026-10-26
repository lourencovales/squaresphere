# webmail v1.3 — plan for phase C

**Status:** closed — all five surface tickets merged and reviewed; the version artefacts are in
this close
**Spec:** [`spec.md`](spec.md) · **Brief:** [`brief.md`](brief.md)

## Lanes

| Ticket | Surface | Blocked by | State |
| --- | --- | --- | --- |
| `01` `issues/01-message-view.md` | Message view: one-line headers, one action row, `72ch` | — | merged `3a84126`, fix `646fb03`; review PASS + 1 P2 fixed |
| `02` `issues/02-compose.md` | Compose: field grid, primary Send, styled attachment input | — | merged `bb15e68`, fixes `bac51cc` `ebe2d56`; review PASS + safety regression fixed |
| `03` `issues/03-settings.md` | Settings: one idiom, section fieldsets, per-section Save | — | merged `5e67aed`; review PASS, 2 P2s report-only |
| `04` `issues/04-calendar.md` | Calendar: one toolbar row, month default, reminder consent in settings | `03` | merged `74f9578`, fixes `ffb792e` `77d1e2c`; reviews PASS + 4 P2s fixed |
| `05` `issues/05-login-and-prose.md` | Login panel/measure, prose measure, z-index note | — | merged `4336a9a`; review PASS, 2 P2s report-only |
| `06` `issues/06-version-close.md` | Blueprint, changelog, release notes, DESIGN | `01`–`05` | this commit |

## Review outcomes worth carrying

- **`01`** — a message with no `To` header used to render a bare `To ` disclosure; fixed and
  pinned by a negative-control test. The full-address summary plus expanded list is a
  deliberate duplicate announcement, accepted.
- **`02`** — moving Send to the front of the DOM made Enter-in-a-field send the message.
  Save draft is now first in DOM *and* visual order, with Send as the accent-filled primary to
  its right, so implicit submission and focus order both stay safe.
- **`03`** — the sticky preferences Save can transiently overlay a field while scrolling; the
  field is never unreachable. The duplicated `fakeIdentityStore` doc comment is pre-existing.
- **`04`** — the save path reads the posted view rather than the new default, so an edit with
  no `view` still re-renders the agenda; pinned by test after review. The browser-smoke probe
  moved with the consent control.
- **`05`** — the login panel is the swapped element itself, so an htmx error cannot nest a
  second panel. The local `.login .error` rule is deliberate lane scoping.

## Parallelism (as executed)

`01`, `02`, `03` and `05` ran in separate worktrees off `v1.3`; `04` ran after `03` merged.
The orchestrator merged one lane at a time, resolving `static/app.css` by keeping both
sections; one duplicate test helper (`cssRule` in settings and login CSS tests) was unified at
merge. `internal/server/assets_test.go` stayed owned by `04`.

## Verification

Full gate on the merged branch: `gofmt -l .` clean, `CGO_ENABLED=0 go build ./...`,
`go vet ./...`, `go test ./...` all green, including the v1.2 contrast gate,
`TestDesignMDMatchesAppCSS` and the accessibility tests. Browser-smoke evidence is recorded
per ticket; the smoke probe now covers the moved reminder consent.
