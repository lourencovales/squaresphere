# Map: Webmail v0.4

**Label:** wayfinder:map

## Destination

v0.4 upgrades the vendored frontend runtime from **htmx 2.0.4 to htmx 4.0.0**,
preserving current behaviour, and adopts the 4.0-native mechanisms where they are
a straight improvement (error-response swaps, `hx-status`). The rest of the v0.4
scope is not yet specified — the htmx upgrade is the first effort and may be the
whole of v0.4 unless more is added.

## Notes

- **Domain:** self-hosted IMAP/SMTP webmail in Go + htmx on postfix + dovecot +
  postgres. Read `GLOSSARY.md` and the `docs/adr/` touching the area before
  starting. Frontend decision: [ADR-0006](../../docs/adr/0006-htmx-server-rendered.md);
  rationale note in [docs/frontend.md](../../docs/frontend.md).
- **Skills every session consults:** `use-modern-go` (Go 1.27), `tdd`; plus by
  ticket type — `research`, `grilling` + `domain-modeling`, or `prototype`.
- **Reference primary source:** the htmx 4 site at **`four.htmx.org`** (4.x
  docs live there; `htmx.org` is the 2.x site). Research brief:
  [`docs/research/v0.4/htmx-4-upgrade.md`](../../docs/research/v0.4/htmx-4-upgrade.md).
- **Release timing:** htmx 4.0.0 shipped 2026-08-28; it is npm `next`, not
  `latest`, until early 2027. This repo vendors a pinned file (no CDN, no range),
  so the npm dist-tag does not affect us.
- **Work branch:** `v0.4`, forked from `v0.3`. Add `v0.4` to the CI branch
  filters (`ci.yaml` + tag-only `release.yaml`).
- **Standing:** every implemented ticket gets an independent `reviewer` pass
  (different model, fresh context) before it counts done; findings fixed by a
  `worker` pass and re-verified.
- **Before launching worktree lanes, confirm `git status --porcelain` is
  empty.** Never issue an edit and the commit that captures it in the same tool
  batch.
- **Plan of record:** `docs/blueprint.json`, rendered to `docs/BLUEPRINT.md`.
  If the htmx version is named in the blueprint, update it there and re-render.

## Decisions so far

- [htmx 4 upgrade research](issues/01-htmx-4-upgrade-research.md): repo's htmx
  surface is core-only (9 attributes, 5 JS event listeners, `HX-Request`/
  `HX-Redirect`); history changes are a **no-op** here, and inheritance is
  implicit in exactly one place — `filters.html` (found by the checker, fixed in
  ticket 02); mechanical changes are `hx-disabled-elt → hx-disable` and the
  `htmx:phase:action` event renames with `ctx` detail. Open engineering items: upload progress
  (`htmx:xhr:progress` removed by the fetch port) and the error-response
  strategy (4.0 swaps 4xx/5xx; audit plain-text `http.Error` paths). Brief:
  `docs/research/v0.4/htmx-4-upgrade.md`.
- **Operator decisions (2026-10-11):** v0.4 is the **htmx 4 upgrade only**;
  adopt **swap-all + rendered error fragments + `hx-status`** for error
  responses; **drop granular upload progress** in favour of an htmx indicator;
  implementation proceeds as tickets 02–05.
- [Runtime port](issues/02-htmx4-runtime-port.md): vendor 4.0.0, rename the
  attribute and events/`ctx`, remove the dead progress listener, and hold 2.x
  parity with a transitional `noSwap` meta until 04. Implemented in `e47f4b8`:
  the upgrade checker found the `filters.html` inheritance reliance, fixed there
  with `hx-target:inherited`/`hx-swap:inherited`; reviewed **OK with notes**
  (one P2 on a stale doc line dispositioned to ticket 05); gate green.
- [Upload indicator](issues/03-upload-progress-indicator.md): replaced the
  progress bar with `hx-indicator:inherited="#compose-uploading"` on the compose
  form (so the Send button shows it too); `c59b4a3`, merged `7149a3b`; reviewed
  **OK with notes**.
- [Swap-all errors](issues/04-swap-all-error-responses.md): dropped `noSwap`,
  added `renderError` + section fragments for htmx-reachable error paths,
  verified the login-error path; `e54c757` + `6fd5d93`, merged `54de8ed`;
  reviewed **OK with notes**, P2s fixed and re-verified OK.
- [Verification/docs/release](issues/05-verification-docs-release.md): upgrade
  checker classified; gate green; docs (`frontend.md` rationale, ADR-0012,
  CHANGELOG, release notes, `v0.4-1` blueprint phase) and the `v0.4` CI filter
  done. The whole-release review found a **P1** (compose autosave dead under
  htmx 4's `changed` on a form) plus two P2s, all fixed in `c3581c2` and
  re-verified OK; browser smoke deferred by operator decision; tag `v0.4`
  created locally (`4b5d412`), push pending operator credentials.

## Not yet specified

- Nothing beyond the htmx 4 upgrade is in v0.4 unless added.
- Whether to add a small JS test harness for the event-listener behaviour
  (currently only smoke-tested) — deferred to ticket 05's judgement.
- Whether the htmx 2→4 move gets a new ADR or an annotation on ADR-0006
  (ticket 05 decides).
