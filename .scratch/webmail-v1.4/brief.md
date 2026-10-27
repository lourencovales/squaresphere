# Phase D brief — branding chrome, four lanes

Four tickets: chrome colours, the icon mark, the v1.3 cleanups, then the close. The decisions
are in [`spec.md`](spec.md#decisions); this file is the operating brief for the lanes.

## File ownership

Every ticket declares the files it owns. Anything not listed is off limits: if a lane needs a
change outside its ownership it reports the need instead of editing.

| Ticket | Owns |
| --- | --- |
| `01` chrome colours | `templates/base.html` (head only), `static/offline.html`, `static/manifest.webmanifest`, a **new** `internal/server/branding_test.go` |
| `02` icon mark | `static/icons/*.png`, a **new** `scripts/recolour-icons.py`, a **new** `internal/server/icons_test.go` |
| `03` cleanups | `static/app.css` (settings region only), `internal/server/settings_css_test.go`, `internal/server/identity_internal_test.go` (one doc comment) |
| `04` close | `docs/blueprint.json`, `docs/BLUEPRINT.md` (generated), `docs/adr/0016-ui-design-direction.md`, `CHANGELOG.md`, `docs/release-notes-v1.4.md`, `DESIGN.md`, `.scratch/webmail-v1.4/**` |

`internal/server/pwa_test.go` is **not** owned by any lane. It already asserts that the
manifest parses, points at icons that exist, and that the layout has a `theme-color` meta; if
a lane needs a stronger assertion it puts it in its own new test file (package `server_test`,
reusing the `get()` helper). `internal/server/assets_test.go` keeps its existing ownership —
the contrast gate and the `DESIGN.md` drift check are read-only for this version.

`static/app.css` is one file and only ticket `03` writes to it. Tickets `01` and `02` read
tokens from it and must not add rules to it: the theme-colour values are copied into the head
and the manifest, and the test derives the expected values from the sheet.

## Lanes and order

| Lane | Tickets | Why |
| --- | --- | --- |
| A | `01` | document head and manifest |
| B | `02` | binary assets and the script that produced them |
| C | `03` | stylesheet and one test comment |
| D | `04` | runs last; owns the blueprint and every close artefact |

A, B and C touch disjoint files and can run in parallel worktrees off `v1.4`; `04` starts
after all three merge and are reviewed.

## Gates

Every ticket, before review:

```sh
gofmt -l .
CGO_ENABLED=0 go build ./...
go vet ./...
go test ./...
```

Plus, when the ticket changes rendered markup or the stylesheet:

- `TestAppCSSTokenContrast` and `TestDesignMDMatchesAppCSS` stay green untouched.

## Definition of done for the version

1. No served document or manifest declares `#2b6cb0`; the chrome colours equal the `--bg`
   tokens they are copied from, and a test fails if either drifts.
2. The three icons carry the everforest surface/text pair, keep their dimensions, and the
   maskable variant keeps its safe zone; a test decodes the pixels rather than trusting the
   script.
3. The v1.3 report-only findings are fixed or re-recorded as accepted with a reason, and the
   stale `v1.0-2.1` blueprint status is corrected.
4. The blueprint is the renderer's output, the changelog and release notes name every
   user-visible change, and `DESIGN.md` plus ADR-0016 describe the shipped chrome.
5. Each ticket has a bounded `reviewer` verdict on the record, and its findings are fixed or
   explicitly accepted.
