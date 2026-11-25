# README intro fix + superseded pointer on `geometry-lane.md` — 2026-11-19

Two documentation corrections from `review-geometry-closure.md` (P2 stale instruction,
note-only superseded record). No code, no `static/`, no templates, no tests, no blueprint,
no baseline JSON touched.

## Task 1 — the scoped intro sentence (`tools/browser-smoke/README.md:13-21`)

New text (replaces the old "address the app at `http://127.0.0.1:8080` (override with
`-base` or `WEBMAIL_SMOKE_BASE`)" clause):

> `smoke`, `diag` and `shots` default to the app at `http://127.0.0.1:8080`:
> `shots` takes `-base` (else `WEBMAIL_SMOKE_BASE`), `smoke` honours
> `WEBMAIL_SMOKE_BASE`, and `diag` takes no override. `geometry` has **no
> default** — it requires an explicit `-base` (else `WEBMAIL_SMOKE_BASE`) and
> exits 2 with the command to run when neither is set; see
> [The geometry baseline](#the-geometry-baseline). The browser and credential
> plumbing they share lives in the `probe` package.

### Per-command flag verification

The old clause was not only wrong for `geometry`: "override with `-base` or
`WEBMAIL_SMOKE_BASE`" was wrong for `smoke` (no flag) and `diag` (no flag, no env).
Each claim is checked against the command's own source, not the README:

| command | default target | override as implemented | evidence |
|---|---|---|---|
| `smoke` | `http://127.0.0.1:8080` | `WEBMAIL_SMOKE_BASE` only — **no `-base` flag** (`flag` is not even imported) | `cmd/smoke/main.go:44` (`appBase`), `:57-63` (`probeBase()`), `:95` (`base := probeBase()`) |
| `diag` | `http://127.0.0.1:8080` | **none** — `base := appBase`, the const, never reassigned; no `-base`, no `WEBMAIL_SMOKE_BASE` read | `cmd/diag/main.go:43` (`appBase`), `:95` (`base := appBase`) |
| `shots` | `http://127.0.0.1:8080` | `-base` (default `""`) → `WEBMAIL_SMOKE_BASE` → `appBase` | `cmd/shots/main.go:37` (`appBase`), `:93` (`flag.String("base", "", …)`), `:98-105` (flag → env → const) |
| `geometry` | **none** | `-base` (default `""`) → `WEBMAIL_SMOKE_BASE` → error, `fail(2, …)` before credentials/capture | `cmd/geometry/main.go:183` (`flag.String("base", "", "… (required; else WEBMAIL_SMOKE_BASE)")`), `:198-200` (`target()` then `fail(2, err.Error())`), `:242-254` (`target()` returns the no-target error) |

`grep -n '8080' tools/browser-smoke/README.md` after the edit — three mentions, all accurate:

- `16` — the new sentence, now naming exactly `smoke`/`diag`/`shots` as the `:8080` defaulters.
- `83` — "Start the dev app first (Postgres on `127.0.0.1:55432`, the app on `:8080`)": the
  dev server's port, true regardless of which command reads it.
- `247` — "Start your own server on a spare port (`:8081`, `:8082`); `:8080` is the …": still
  the shared dev port and still the reason for a spare port.

The geometry-specific mentions (`README.md:87`, `:139-140`, `:143`) already say `-base` is
required and `:8081` is the capture base; unchanged and consistent.

## Task 2 — superseded pointer on the first lane record (`:1-7`)

Added verbatim under the heading of `.scratch/webmail-v1.10/geometry-lane.md`; **no old
number was rewritten** (104, `:8080` and `:8082` all remain as written):

> **Superseded (2026-11-19) by [`geometry-lane-followup.md`](geometry-lane-followup.md).**
> Three facts below are out of date and are deliberately left as written, because
> this is a dated record: the metric count is **110**, not 104; `-base` has **no
> default** (the `:8080` fallback described under "The command" is gone); and the
> baseline's provenance now names `:8081`, not `:8082`. Read the followup for the
> current state.

Date taken from the clock (`date -I` → 2026-11-19), the same date the followup and the
closure review carry. The three named facts match `geometry-lane-followup.md:3-6`
("the metric count is now **110** (not 104), `-base` has **no default** …, and the
baseline's provenance now says `:8081`") and the baseline's own provenance block.

## Diff, commit, push

```
$ git diff --cached --stat
 tools/browser-smoke/README.md | 13 +++++++++----
 1 file changed, 9 insertions(+), 4 deletions(-)
```

`git diff --stat` is confined to one file, not two: `.scratch/webmail-v1.10/geometry-lane.md`
is **untracked** (so are `geometry-lane-followup.md`, `review-geometry-*.md` and every other
v1.10 lane/review record — `git ls-files .scratch/webmail-v1.10` lists only the 18
backlog/issue/spec files). The edit is on disk and persists with the rest of the untracked
record set; it was not committed, which is the channel's existing pattern for these records.

- Secret scan: staged diff (24 lines) checked against all 11 values in
  `/home/claude/webmail-dev/dev.env` — 0 hits; no `BEGIN … PRIVATE KEY`, no `token = …`.
  (Only the count is recorded here, never a value.)
- Pathspec used on both `git add` and `git commit`: `tools/browser-smoke/README.md`. No
  `*.png`, no `shots/`, no `tools/browser-smoke/shots`.
- Commit `fd437e3` — `docs(browser-smoke): scope the 8080 default to the commands that have it`
- `git ls-remote origin refs/heads/main` → `fd437e35b7183b2a1ae82b2c9c65da9e038867a5`,
  equal to `git rev-parse HEAD`.

## Residual notes

- The intro now carries four commands' worth of targeting detail in one paragraph. I kept it
  because the alternative — a vague sentence plus a pointer — is what the review called out;
  the per-command detail is one line each.
- `README.md:247` reads "`:8080` is the …" (truncated in the grep view); it is outside the
  intro and still true, so untouched.
- Not re-run: the browser smoke suite (nothing executable changed). No Go file was touched, so
  `go build`/`go vet`/`go test` results are unchanged from `42a2a74`.
