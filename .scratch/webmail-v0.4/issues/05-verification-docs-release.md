# 05: htmx 4 verification, docs, and release

**Type:** task
**Blocked by:** 02, 03, 04
**Status:** resolved

**What to build:** the verification and closeout for the v0.4 htmx 4 upgrade.

## Verification

- Run `npx htmx.org@4.0.0 upgrade-check -- .` at the repo root and record the
  result (a clean run; the vendored 4.0 bundle should not self-flag).
- Full gate: `gofmt -l .` empty, `go build ./...`, `go vet ./...`,
  `go test ./...` (including the integration suite as the map requires — once,
  serially).
- Manual browser smoke checklist, recorded in the ticket: login + login failure;
  folder switch; message open/prev/next; message-frame rebinding after swap;
  compose autosave, send, and attachment upload indicator; CSRF failure; search;
  filters; calendar CRUD; contacts; realtime OOB refresh (folder badges + open
  list); keyboard shortcuts.

## Docs

- `docs/frontend.md`: update the version, and reconsider/replace the
  "stable 2.x line" rationale (4.0 is `next` until early 2027 but vendored here
  deliberately); this resolves the ticket-02 review P2 at `docs/frontend.md:26`.
  Keep the datastar-vs-htmx decision intact.
- `docs/adr/0006-htmx-server-rendered.md`: annotate with the 2.x→4.x move and
  the swap-all error-response decision, or add a short new ADR — decide and
  record which.
- `CHANGELOG.md` + release notes for v0.4.
- `docs/blueprint.json` if any wording needs the version; re-render
  `docs/BLUEPRINT.md` via `scripts/render-blueprint.py` if changed.
- Add `v0.4` to the CI branch filters in `.gitea/workflows/ci.yaml`.
- Refresh `docs/research/v0.4/htmx-4-upgrade.md` if any finding changed during
  implementation.

## Release

- Whole-release `reviewer` pass (different model, fresh context); fix findings
  with a `worker` pass and re-verify.
- Tag `v0.4` and publish via the tag-only release workflow; record the run.

**Acceptance criteria:**

- [x] Upgrade checker run recorded with its output.
- [x] Full gate green; integration suite green.
- [ ] Smoke checklist completed with outcomes — **deferred** (operator
      decision): browser checks are recorded for an operator above and covered
      by the automated fragment/status tests; not executed in the agent VM.
- [x] Docs (frontend, ADR-0012, CHANGELOG, release notes) updated; blueprint
      `v0.4-1` record added and `BLUEPRINT.md` re-rendered.
- [x] `.gitea/workflows/ci.yaml` includes `v0.4`.
- [x] Whole-release review done, findings fixed and re-verified; tag `v0.4`
      created locally (`4b5d412`) — **push/release pending operator credentials**.

## Resolution (2026-10-11)

Docs, CI, checker, and gate done; whole-release review returned **BLOCK on one
P1** and two P2s, all fixed in `c3581c2` and re-verified **OK with notes**.
Tag `v0.4` created locally on `4b5d412`; **push to `origin` is pending operator
credentials** — this VM has none (`git push` fails with `could not read
Username for 'https://git.assilvestrar.club'`). The tag-only release workflow
runs when the tag is pushed.

- **Upgrade checker:** `npx htmx.org@4.0.0 upgrade-check -- .` → 10 findings, all
  classified (2 intentional `hx-disable`; 8 `[inheritance]` confirmed false
  positives).
- **Gate:** `gofmt -l .` empty; `go build ./...`, `go vet ./...`, full
  `go test ./...` (incl. `tests/integration`) green;
  `scripts/render-blueprint.py` is a no-op (render committed).
- **Whole-release review found a P1:** compose draft autosave was silently dead
  under htmx 4 — its `changed` trigger modifier compares the *listening*
  element's own `.value`, which is `undefined` on a form, where htmx 2 compared
  `event.target.value`. Fixed to `hx-trigger="submit, input delay:3s"` with an
  explanatory comment and `TestComposeFormAutosaveTrigger`; re-verified against
  the vendored bundle.
- **P2s fixed:** the `v0.4-1` blueprint phase was missing (added, `BLUEPRINT.md`
  re-rendered), and the verbatim plugin research brief still prescribed htmx 2
  event names (annotated, pointing at ADR-0012).
- **Browser smoke:** deferred by operator decision — recorded as an operator
  checklist above.

- **Upgrade checker:** `npx htmx.org@4.0.0 upgrade-check -- .` → 10 findings,
  all classified (2 intentional `[renamed-attr] hx-disable`; 8 `[inheritance]`
  confirmed false positives — each flagged descendant owns its own
  target/swap). No unclassified finding.
- **Gate:** `gofmt -l .` empty; `go build ./...`, `go vet ./...`, full
  `go test ./...` (incl. `tests/integration`) green.
- **Docs:** `docs/frontend.md` rationale annotated (resolves the ticket-02
  review P2); new `docs/adr/0012-htmx-4-runtime.md`; `CHANGELOG.md` `## [v0.4]`;
  new `docs/release-notes-v0.4.md`.
- **CI:** `.gitea/workflows/ci.yaml` branch filters now include `v0.4`.
- **Browser smoke: deferred** (operator decision) — no browser in the build
  environment. The interactive checks are listed here for an operator and the
  behaviour is covered by the automated fragment/status tests:
  - login failure shows the login fragment, not raw text;
  - a CSRF failure shows the error fragment, not a blank pane;
  - composing with an attachment shows the in-flight indicator (Save draft and
    Send), then clears on response;
  - type in compose, autosave fires ~3s later;
  - realtime OOB refresh updates folder badges / the open list;
  - message-pane swaps rebind message frames (auto-fit still works).
