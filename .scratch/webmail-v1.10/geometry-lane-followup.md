# Geometry lane — follow-up: the five review findings, fixed

Follows `review-geometry-lane.md` (PASS WITH FINDINGS on `c287cef`) and
supersedes the numbers in `geometry-lane.md` that the findings corrected: the
metric count is now **110** (not 104), `-base` has **no default** (the earlier
record documents `:8080`), and the baseline's provenance now says `:8081`.

## P1 — the wrong-target false pass

`-check` (and `-update`) now require a target. `appBase` is gone from
`cmd/geometry`; `target()` returns exit 2 with the command to run when neither
`-base` nor `WEBMAIL_SMOKE_BASE` is set:

```
$ env -u WEBMAIL_SMOKE_BASE /tmp/geometry -check ; echo exit=$?
geometry: no target: pass -base or set WEBMAIL_SMOKE_BASE, naming the server you started from this tree
  e.g.  geometry -base http://127.0.0.1:8081 -check     (after building and starting the app on :8081)
  there is no default: static/ is go:embed'ed, so each process serves the sheet it was
  built with, and measuring the wrong build is a green run about the wrong tree
exit=2
```

`-update` refuses identically — a guessed base would write a misleading
`provenance.base`, which is the same defect one step later.

`compare()` now takes the effective base and prints it in the summary line beside
the provenance it was compared against, and precedes the metric lines with a
`WARN:` block when the two differ. Provoked by pointing `-baseline` at a copy
whose `provenance.base` was edited to `:8082` (all values identical, so the run
is green — which is exactly the case that had to be visible):

```
WARN: measuring http://127.0.0.1:8081, but the baseline was captured against http://127.0.0.1:8082.
WARN: a different server is usually a different build (static/ is go:embed'ed, so each
WARN: process serves the sheet it was built with), so a green line below may describe a
WARN: tree you never edited. Re-capture with -update against the server you mean, or point
WARN: -base at the one the baseline names.

geometry: 110 metrics measured against http://127.0.0.1:8081, compared with the committed
baseline (Google Chrome for Testing 155.0.8059.39, captured 2026-11-19T22:07:48+01:00 against
http://127.0.0.1:8081) — 110 pass, 0 fail — ok
```

Warn, not fail, per the ruling: a worker's `:8082` and the smoke `:8081`
legitimately differ.

### The hazard was real, not hypothetical

The `:8081` port was already occupied by a leftover `webmail-8081` (pid 239085,
built 2026-11-19 11:18) serving an `app.css` whose md5 is `e9017f58…` while the
tree at `c287cef` is `5ebe2326…` — a different build on the documented port. It
was stopped and replaced with a binary built from this tree; `-base :8081` now
means this tree.

### Re-capture against `:8081`: all 104 values reproduced

`-update` against `:8081` (this tree, `c287cef`) reproduced **every one of the 104
recorded values exactly** — 0 value changes, 0 tolerance changes; the only note
changes are the 12 `page.content-left` notes that now name `section.contacts` /
`section.settings`. So the `:8082` capture and this `:8081` capture are the same
build, and the old baseline's provenance was accurate, just not the workflow the
README documented. Six new `mail.footer-gap` entries bring the file to 110.

Provenance now: `base: http://127.0.0.1:8081`, `commit: c287cef`,
`captured: 2026-11-19T22:07:48+01:00`, chrome `155.0.8059.39`.

## P2 — loose selector

`route` carries its own `section` (`#main > section.mail`, `.calendar`,
`.contacts`, `.settings`, `.compose`), which `metricsJS(section)` splices into the
JS instead of `document.querySelector('#main > section')`. The selector is echoed
back in `raw.Section`, so notes and error messages name the element actually
read (`content edge of #main > section.contacts`), and a selector that stops
matching fails the run (exit 2) instead of silently measuring a neighbour.

## P2 — sticky footer

New metric `mail.footer-gap`: `/mail` is scrolled 600px down, then the gap
between the footer's bottom edge and the viewport bottom is measured
(`innerHeight − (footer.top + footer.height − scrollY)`). Pinned at **0** (tol
2px) at 390/768/1440, both themes — 6 entries. Two guards against a vacuous
pass: the probe errors out (exit 2) if `scrollY` is 0, and 600px is far short of
the document bottom, where even a static footer would reach the viewport bottom
and pass.

## P2 — determinism wording

README no longer implies byte-determinism. New "Reproducibility, honestly"
section: two consecutive runs were byte-identical **on this machine**; the only
structural defences are the 400ms settle, rounding to 0.1px and (added, cheap)
an awaited `document.fonts.ready` before the read; the sheet declares no
`@font-face`; the 2px tolerance absorbs the rest. Overflow tolerance reworded:
`scrollWidth` rounds, so sub-0.5px overflow can read as 0 — the tolerance is 0
because the correct value is 0, not because the reading is exact.

## P2 — provenance sentence

README's "the viewport set" claim is gone: provenance carries chrome, `captured`,
base, fixture, commit, command, and each metric carries its own `viewport`.

## Red proofs (fixed harness, `:8081`, 110 metrics)

1. `.app-footer { position: static }` (stickiness removed):

```
FAIL mail.footer-gap            /mail      1440x900 dark   got -999.0px  want    0.0 ±2  (drift -999.0)
FAIL mail.footer-gap            /mail      1440x900 light  got -999.0px  want    0.0 ±2  (drift -999.0)
FAIL mail.footer-gap            /mail      390x844  dark   got -1029.5px  want    0.0 ±2  (drift -1029.5)
FAIL mail.footer-gap            /mail      390x844  light  got -1029.5px  want    0.0 ±2  (drift -1029.5)
FAIL mail.footer-gap            /mail      768x900  dark   got -973.5px  want    0.0 ±2  (drift -973.5)
FAIL mail.footer-gap            /mail      768x900  light  got -973.5px  want    0.0 ±2  (drift -973.5)
geometry: … 110 metrics … — 104 pass, 6 fail — FAILED      exit=1
```

Only the six new entries failed — nothing else moved.

2. `.calendar-cell { height: 6rem }` (5rem → 6rem), an existing, unrelated metric:

```
FAIL calendar.week-row-height   /calendar  1440x900 dark   got   96.0px  want   80.0 ±2  (drift +16.0)
FAIL calendar.week-row-height   /calendar  1440x900 light  got   96.0px  want   80.0 ±2  (drift +16.0)
geometry: … 110 metrics … — 108 pass, 2 fail — FAILED      exit=1
```

Both reverted; `git diff static/app.css` empty, the app rebuilt and restarted
from the reverted tree.

## Green, twice, byte-identical

Four `-check` runs on the clean binary and reverted tree (two before the
mutations, two after): exit 0, `md5 962c99e0fe777498759c91d1b47363d5` on all four
logs.

## Gates

- `cd tools/browser-smoke && go build ./... && go vet ./...` — exit 0;
  `gofmt -l .` empty.
- Root `git diff go.mod go.sum` empty; no `chromedp` in the root `go.mod`.
- `test1` INBOX over IMAP (`imaplib.IMAP4_SSL`): `SELECT: ('OK', [b'50'])`. No
  `curl /mail`.
- `:8080` (pid 127071, `/tmp/v19d`) never touched. `:8081` is this run's own
  server, built from this tree; the stale binary that held the port was stopped
  (see P1 above).
- No credential value in the diff, the baseline or this file.

## Files

- `tools/browser-smoke/cmd/geometry/main.go` — required target, base printed and
  compared in the summary with a mismatch `WARN`, per-route section selector,
  `mail.footer-gap` (+ scroll step, `scrollY`/`innerHeight`/`section` in `raw`),
  `document.fonts.ready` before the settle.
- `tools/browser-smoke/geometry-baseline.json` — re-captured against `:8081`;
  104 values identical, 6 `mail.footer-gap` entries added (110 total).
- `tools/browser-smoke/README.md` — no-default target, the 110 metrics incl.
  footer gap, the selector pinned per route, the provenance and overflow
  rewordings, "Reproducibility, honestly", footer limits.

## Residual, not fixed here

- The footer is pinned only on `/mail` at one scroll offset per viewport; the
  `body:has(.bulk-actions:not([hidden]))` footer-padding variant is still
  unmeasured (no selected rows on the fixture page). Stated in the README limits.
- `mail.chrome-above` at 390×844 is still 223.6 — the earlier record's open
  observation, unchanged by this pass.
