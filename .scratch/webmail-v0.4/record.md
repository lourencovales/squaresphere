# webmail-v0.4

Closed 2026-10-11: the vendored frontend runtime moved from htmx 2.0.4 to htmx 4.0.0 with behaviour preserved,
and the 4.0-native mechanisms worth adopting (swap-all error responses) were adopted.
Full ticket bodies are in git history under `.scratch/webmail-v0.4/`.

## Decisions

Dates are the phase's recorded dates; where a decision carries none of its own, the date is
the phase close recorded in `CHANGELOG.md`.

- 2026-10-11 — v0.4 is the htmx 4 upgrade only; nothing else joins the release.
- 2026-10-11 — Error responses are swap content: a `renderError` floor plus section fragments, with the
  transitional `noSwap` override dropped because htmx 4 swaps 4xx/5xx.
- 2026-10-11 — Granular upload progress is dropped (the fetch port removed `htmx:xhr:progress`) in favour of an
  inherited `htmx-indicator` on the compose form.
- 2026-10-11 — htmx stays vendored and pinned, never loaded from a CDN, so its npm dist-tag is irrelevant to the
  repo.
- 2026-10-11 — Browser smoke is deferred for this release by operator decision; fragment and error-status
  behaviour is covered by automated tests instead.

## Superseded

ADR-0006's htmx 2 assumptions, now annotated by ADR-0012, and two mechanisms retired with the old runtime:
granular upload progress and the `noSwap` meta.

## Tickets

One line per ticket, taken from its own title, `Status:` and `Type:`. Full ticket bodies, the phase's spec/map/plan and its review notes are in git history under `.scratch/webmail-v0.4/`.

### 01-htmx-4-upgrade-research

**Status:** resolved · **Type:** research — Answered: htmx 4.0 upgrade — impact, breaking changes, and effort.

### 02-htmx4-runtime-port

**Status:** resolved · **Type:** task — Ported the vendored runtime to htmx 4.0.0 (parity release).

### 03-upload-progress-indicator

**Status:** resolved · **Type:** task — Replaced compose upload progress with an htmx indicator.

### 04-swap-all-error-responses

**Status:** resolved · **Type:** task — Adopted htmx 4 swap-all error responses.

### 05-verification-docs-release

**Status:** resolved · **Type:** task — Shipped: htmx 4 verification, docs, and release.
