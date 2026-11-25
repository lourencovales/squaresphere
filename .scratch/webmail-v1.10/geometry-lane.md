# Geometry lane — a pass/fail guard on rendered geometry

> **Superseded (2026-11-19) by [`geometry-lane-followup.md`](geometry-lane-followup.md).**
> Three facts below are out of date and are deliberately left as written, because
> this is a dated record: the metric count is **110**, not 104; `-base` has **no
> default** (the `:8080` fallback described under "The command" is gone); and the
> baseline's provenance now names `:8081`, not `:8082`. Read the followup for the
> current state.

Commit `c287cef` (pushed to `origin main`, `git ls-remote` equals HEAD).
Backlog item 6 in `.scratch/webmail-v1.10/backlog.md`.

## The command

```sh
cd tools/browser-smoke
go build -o /tmp/geometry ./cmd/geometry        # build ONCE; never `go run` a capture
/tmp/geometry -base http://127.0.0.1:8082 -check   # the guard
/tmp/geometry -base http://127.0.0.1:8082 -update  # regenerate (deliberate; reviewed in the diff)
```

Flags: `-base` (default `WEBMAIL_SMOKE_BASE`, else `http://127.0.0.1:8080`),
`-baseline` (default `geometry-baseline.json`), `-check` / `-update` (exactly
one). Exit codes: **0** green, **1** drift (or a missing / stale baseline entry),
**2** cannot measure (dev env, baseline file, a missing element), **4** the
whole-run watchdog.

## The baseline

`tools/browser-smoke/geometry-baseline.json` — **104 metrics**. Per metric:
value, tolerance, unit, route, viewport, colour scheme, and a note saying what
the number is. Provenance at the top: Chrome version asked of the binary
(`Google Chrome for Testing 155.0.8059.39`), `captured` timestamp, `base` URL,
the fixture (`test1` INBOX, 50 fixture messages), the commit and the command.

Measured: `mail.chrome-above`, `mail.toolbar-height`, `mail.modebar-height`,
`mail.footer-height`, `mail.row-pitch`, `mail.subject-lane`,
`calendar.week-row-height`, `<route>.content-left`, `compose.field-pitch`,
`overflow.horizontal` — on `/mail`, `/calendar`, `/contacts`, `/settings`,
`/compose` × 390×844, 768×900, 1440×900 × light, dark.

Reference values the baseline reproduces (they match the tickets):
subject lane **156 / 534 / 590** at 390 / 768 / 1440; row pitch **44**;
calendar week row **80** at 1440; compose field pitch **73.6** at 1440 and
**81.6** below it; content edge **8** at phone/tablet and
**60 (/mail) / 246 (pages) / 493 (compose)** at 1440.

## Tolerances

- **2px** for every edge, pitch and height. Subpixel layout puts a few tenths
  between runs of the same sheet (fractional rems, baseline centring, font
  metrics); 2px is still finer than the smallest deliberate spacing change on
  the ladder (4px), so a 4px move cannot hide.
- **0px** for horizontal overflow. `scrollWidth` is an integer count of layout
  overflow with no subpixel noise, and a page that scrolls sideways is wrong at
  0.4px too. Written in the README as "must be exactly zero".

## Red proof 1 — phone row pitch (44 → 52)

`static/app.css`, inside `@media (max-width: 48rem)`: `.message-row` gained
`min-height: 3.25rem`; the app rebuilt (the sheet is `go:embed`ed) and restarted
on **:8082**. Verbatim:

```
FAIL mail.row-pitch             /mail      390x844  dark   got   52.0px  want   44.0 ±2  (drift +8.0)
FAIL mail.row-pitch             /mail      390x844  light  got   52.0px  want   44.0 ±2  (drift +8.0)
FAIL mail.row-pitch             /mail      768x900  dark   got   52.0px  want   44.0 ±2  (drift +8.0)
FAIL mail.row-pitch             /mail      768x900  light  got   52.0px  want   44.0 ±2  (drift +8.0)
geometry: 104 metrics against the committed baseline (Google Chrome for Testing 155.0.8059.39, captured 2026-11-19T21:50:12+01:00) — 100 pass, 4 fail — FAILED
exit=1
```

## Red proof 2 — calendar cell height (5rem → 6rem), an unrelated metric

`.calendar-cell { height: 5rem }` → `6rem`, rebuilt and restarted. Verbatim:

```
FAIL calendar.week-row-height   /calendar  1440x900 dark   got   96.0px  want   80.0 ±2  (drift +16.0)
FAIL calendar.week-row-height   /calendar  1440x900 light  got   96.0px  want   80.0 ±2  (drift +16.0)
geometry: 104 metrics against the committed baseline (Google Chrome for Testing 155.0.8059.39, captured 2026-11-19T21:50:12+01:00) — 102 pass, 2 fail — FAILED
exit=1
```

Different route, different metric, so the check is not pinned to one page. Both
mutations reverted (`git diff static/app.css` empty); `static/app.css` is not in
the commit.

## Determinism

Two consecutive `-check` runs after the reverts, same server, same binary:
`— 104 pass, 0 fail — ok`, exit 0 both, output byte-identical
(`md5 89404caf696a97ed180709c5f91cc1b9` for both logs). An earlier pair against
the pre-cleanup binary was identical too.

## Gates

- `cd tools/browser-smoke && go build ./... && go vet ./...` — exit 0;
  `gofmt -l .` empty.
- Root module: `git diff go.mod go.sum` empty, no `chromedp` in the root
  `go.mod`.
- `go test -count=1 ./internal/server/` — `ok … 4.819s` (untouched).
- `test1` INBOX over IMAP (`imaplib.IMAP4_SSL`, `mail.assilvestrar.club:993`)
  after the suite: `SELECT: OK [b'50']`. No `curl /mail` used.
- No credential value appears in the diff, the baseline or this file (scanned
  the staged diff against every value in `/home/claude/webmail-dev/dev.env`:
  no match).
- `:8080` (pid 127071) never touched; the capture ran against a worker-started
  `:8082`, now stopped.

## What this does not cover (limits, from the README)

Hover and focus are never rendered (no pointer or key events are sent); rows
carrying both a flag and an attachment are not exercised because the fixture has
no real attachment, so `mail.subject-lane` pins the no-glyph lane and the
0/16/36px origin drift stays a recorded open debt; motion is not measured at
all; the stacked month grid's row height is deliberately not pinned (below
48rem `.calendar-cell` is `height: auto`, so it follows fixture events, not the
stylesheet); and none of it is in CI.

## One observation, not a defect claim

`mail.chrome-above` at 390×844 measures **223.6px**, above ticket 04's stated
"≤ 220" verified figure and above the 200px that `templates/partials/mail.html`
cites for the closed filter disclosure. The baseline records 223.6 rather than
asserting either figure; whether the difference is the box top vs the ink the
audit measured, or a small regression since then, is a separate question this
lane does not settle.

## Files

- `tools/browser-smoke/cmd/geometry/main.go` — new command.
- `tools/browser-smoke/probe/browser.go` — shared Chrome/credentials plumbing;
  `cmd/shots` now uses it (its local allocator and `loadDevEnv` are gone).
- `tools/browser-smoke/geometry-baseline.json` — the committed baseline.
- `tools/browser-smoke/README.md` — command, metrics, tolerances and why, the
  "regenerating is a deliberate act" rule, the red-proof procedure, and the
  limits.
