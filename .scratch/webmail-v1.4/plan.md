# webmail v1.4 — plan for phase D

**Status:** open — spec and tickets written, no lane merged
**Spec:** [`spec.md`](spec.md) · **Brief:** [`brief.md`](brief.md)

## Lanes

| Ticket | Surface | Blocked by | State |
| --- | --- | --- | --- |
| `01` `issues/01-chrome-colours.md` | `theme-color` in both documents, manifest colours | — | open |
| `02` `issues/02-icon-mark.md` | Icon mark recoloured, one-shot script on record | — | open |
| `03` `issues/03-queued-cleanups.md` | Sticky Save scroll clearance, duplicate doc comment | — | open |
| `04` `issues/04-version-close.md` | Blueprint, ADR correction, changelog, release notes, DESIGN | `01`–`03` | open |

## Carried findings from v1.3

Two review findings were merged report-only and are picked up here rather than lost:

- **Settings:** the sticky preferences Save can sit over a field that comes to rest at the
  viewport edge. Never unreachable — the button is in flow at the end of the section — but a
  keyboard user could focus a field that the dock covers. Ticket `03`.
- **Settings:** `internal/server/identity_internal_test.go` carries the `fakeIdentityStore`
  doc comment twice. Pre-existing, cosmetic. Ticket `03`.

The login/`#login` and local `.login .error` notes from v1.3/05 were rulings, not defects; no
change is planned.

## Blueprint statuses

`v1.0-2.1` is `resolved` in `.scratch/webmail-v1.0/issues/10-security-followups.md` with every
finding fixed or accepted, but the blueprint task carries no status: ticket `04` corrects it.
`v1.0-1.3` stays unset on purpose — its part 3, the external human review, is still
outstanding, and ticket `04` records that reason in the description instead of inventing a
status the vocabulary does not have.

## Parallelism

`01`, `02` and `03` own disjoint files and run in separate worktrees off `v1.4`. `04` runs
after all three merge. There is no shared-test-file reservation this time: each lane brings
its own new test file, and only `03` writes to `static/app.css`.

## Verification

The full gate runs on the merged branch before the close: `gofmt -l .`,
`CGO_ENABLED=0 go build ./...`, `go vet ./...`, `go test ./...`, with the v1.2 contrast gate,
`TestDesignMDMatchesAppCSS` and the accessibility tests untouched and green. Browser-smoke
evidence is recorded per ticket where a surface changes; nothing in this version changes a
rendered surface except the settings scroll clearance.
