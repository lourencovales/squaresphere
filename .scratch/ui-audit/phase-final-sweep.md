# v1.10 phase — final independent sweep

**Verdict: PHASE CLOSED WITH 4 ITEMS**

Run: independent sweep worker, read-only except the mandated `scripts/seed-mail.sh test1`.
Repo `/home/claude/webmail`, phase range `50f6856..HEAD`. Every number below is from a command
run in this session; nothing is copied from earlier tickets.

---

## 1. Ticket states — twelve resolved

`grep -n '^\*\*Status' .scratch/webmail-v1.10/issues/*.md`, plus a per-file `grep -m1` so a
missing header could not hide:

| ticket | status |
| --- | --- |
| 01-page-shell-grammar | resolved |
| 02-field-primitive | resolved |
| 03-pinned-footer | resolved |
| 04-phone-density | resolved |
| 05-row-legibility-phone | resolved |
| 06-state-primitive | resolved |
| 07-compose-completion | resolved |
| 08-filters-coherence | resolved |
| 09-calendar-desktop-cells | resolved |
| 10-positive-structural-gate | resolved |
| 11-docs-blueprint-ci | resolved |
| 12-reader-baseline-tooling | resolved |

**Twelve of twelve `resolved`; no exceptions.**

Two historical lines are *inside* resolved bodies and do not contradict the headers (checked so
they are not mistaken for live status):
- `07-compose-completion.md:169` — "**Status left `open`** for the reviewer. No commit." (pass-1 log)
- `11-docs-blueprint-ci.md:137` — "`v1.10-1` `in-progress` with `.1`–`.10` and `.12` shipped …"
  (written before ticket 11 landed; the blueprint now reads `shipped` — see §5)

## 2. The commit trail — 12 commits, `50f6856..HEAD`

| hash | subject | files | +/− |
| --- | --- | --- | --- |
| 8ea07a1 | v1.10: docs, blueprint and CI bookkeeping (ticket 11) | 12 | +1702 / −71 |
| 8b1bea3 | v1.10: positive structural gate (ticket 10) | 10 | +2348 / −9 |
| f8772c1 | v1.10: calendar desktop cells (ticket 09) | 12 | +1085 / −20 |
| 4dbada3 | v1.10: filters coherence (ticket 08) | 11 | +1127 / −44 |
| 5db6838 | v1.10: compose surface completion (ticket 07) | 6 | +486 / −8 |
| a235705 | v1.10: state primitive (ticket 06) | 20 | +1312 / −63 |
| 719c032 | v1.10: message-row legibility at 390px (ticket 05) | 13 | +949 / −47 |
| f1c5ac0 | v1.10: phone density (ticket 04) | 20 | +1977 / −21 |
| ff1efef | v1.10: ticket 03 rendered verification (IMAP renewed; SMTP cert still expired) | 1 | +80 / −1 |
| f450e04 | v1.10: pinned footer (ticket 03) | 3 | +227 / −11 |
| 34547e8 | v1.10: the .field primitive (ticket 02) | 26 | +1606 / −283 |
| ae86976 | v1.10: page shell grammar and reader capture (tickets 01, 12) | 46 | +3645 / −78 |

Range total: `132 files changed, 16510 insertions(+), 622 deletions(-)`.

Git status: nothing modified, nothing staged (`git diff --cached` empty; the only porcelain
entries are `??`). Untracked, `-uall`, **115 files, all `??`**:

| class | count | detail |
| --- | --- | --- |
| PNG shot sets | 101 | `.scratch/ui-audit/phase0-shots/` (50: the committed-indexed set re-captured), `ticket-07-shots/`, `ticket-08-shots/`, `ticket-09-shots/`, `ticket-09-followup-shots/`, and a **stray root `shots/`** (13 PNGs, all duplicates of `phase0-shots` 1440x900-light entries) |
| audit markdown | 13 | review/close notes in `.scratch/ui-audit/` (`review-ticket-07-*.md`, `ticket-06..11-close.md`, `ticket-07-pass.md`, …) |
| stray binary | 1 | **`tools/browser-smoke/shots` — 5,993,885-byte statically linked x86-64 ELF** (Go build of `cmd/shots`), unignored |

Neither `shots/` path nor `tools/browser-smoke/shots` appears in `.gitignore` (root or nested), so
both are live `git add -A` hazards. See item 1 in the findings.

## 3. The gate, once, from a clean state

| command | exit | output |
| --- | --- | --- |
| `gofmt -l .` | **0** | no files listed |
| `CGO_ENABLED=0 go build ./...` | **0** | — |
| `go vet ./...` | **0** | — |
| `go test -count=1 ./internal/server/` | **0** | `ok … internal/server 4.778s` |
| `go test -count=1 ./...` | **0** | all 30 packages ok, incl. `tests/integration 48.248s` |

Re-seed and mailbox proof (the root suite does expunge `test1`'s INBOX):

```
$ ./scripts/seed-mail.sh test1
test1: appended 50 fixture messages        (exit 0)
```

Verified over **IMAP implicit TLS**, `mail.assilvestrar.club:993` (`imaplib.IMAP4_SSL`, TLSv1.3
negotiated, login `OK`):

```
SELECT: OK [b'50']
MESSAGES: 50
search count: 50
```

No `curl /mail` was used.

## 4. The invariants the phase promised (`static/app.css`)

| invariant | requirement | observed | verdict |
| --- | --- | --- | --- |
| `z-index` declarations | exactly 4: 2/5/10/100, no fifth | **4** — `205:10`, `2779:2`, `2844:5`, `2976:100` | pass |
| `@media` blocks | one breakpoint family, all `max-width: 48rem` | **4+4 = 9 blocks total**: 8 `@media (max-width: 48rem)` (`1958, 1995, 2424, 2593, 3132, 3209, 3416, 3520`) + 1 `@media (prefers-color-scheme: dark)` (`95`). No `min-width` and no other pixel/rem breakpoint anywhere | pass (8 breakpoint blocks, single family) |
| `filter:` as a declaration | absent | **0** declarations (`grep -E '^\s*filter\s*:'` exit 1). The single `filter` hit at `1015` is prose inside a comment: "the way out of the filter: the link lives in …" | pass |
| `box-shadow` | 0 | **0** | pass |
| `transition` | 0 | **0** | pass |
| `@keyframes` | 0 | **0** | pass |
| `backdrop-filter` | 0 | **0** | pass |
| `!important` | 0 | **0** | pass |
| `--text-title` | declared once, light `:root` only | **1 declaration** — `92: --text-title: 1.1rem;` inside `:root {` at `23`. The dark `:root` at `96` and `:root` at `2226` do not redeclare it. 8 read sites (`304, 316, 346, 391, 454, 1604, 2362, 3251`) | pass |
| `.panel`, `.field`, `.empty-state`, `.app-footer { position: sticky` | each present | `.panel` (`221`), `.field` (`263`), `.empty-state` (`237`), `.app-footer` (`3005`) all exist as rules; **only `.app-footer` has `position: sticky`** (`3006`). `.panel`, `.field`, `.empty-state` carry no `position` at all. The other three sticky rules in the file are `.bulk-actions` (`942`), `.settings-save` (`1551`), `.offline-banner` (`2974`) | **partly — see item 3** |

For context on the last row, the `.panel` comment states the design intent explicitly: "It carries
no stacking level and no position: a panel is chrome, not a layer." `DESIGN.md:277` and `:421`
document sticky for the footer only. Nothing in `DESIGN.md`/`docs/frontend.md` claims the other
three primitives are sticky.

## 5. Blueprint in sync

```
$ python3 scripts/render-blueprint.py
wrote docs/BLUEPRINT.md            (exit 0)
$ git diff --stat docs/BLUEPRINT.md
                                   (empty)
$ git status --porcelain docs/BLUEPRINT.md
                                   (empty)
```

Byte-stable: the render reproduces the committed file exactly. Re-ran the render a second time —
`md5 29bf5ef740a420485a560603ca596e6d` before and after, still no diff. (Ticket 11's note records
`0300bf3e…` from mid-ticket; the committed file and the renderer agree now.)

`docs/blueprint.json`: **37 phases**. `v1.10-1` = "twelve tasks, all `shipped`" (`Counter({'shipped': 12})`);
neighbouring `v1.9-1` shipped/7 tasks, `v1.8-1` shipped/3 tasks.

## 6. The new gate actually runs

```
$ go test -count=1 ./internal/server -run \
  'TestEveryRouteRendersTheShellPrimitives|TestTemplateFieldClassesAreThePrimitive|TestAppCSSRawLengthsAreAllowlisted|TestAppCSSRootDeclarationsAreInventoried'
```

- exit **0**, `ok git.assilvestrar.club/lourenco/webmail/internal/server 0.038s`
- **4 top-level tests ran, all `PASS`**, with **17 passing subtests**, 0 `FAIL` lines:
  - `TestEveryRouteRendersTheShellPrimitives` (per-route subtests: mail, search, compose, calendar, settings, contacts, filters, help, error)
  - `TestTemplateFieldClassesAreThePrimitive` (7 subtests)
  - `TestAppCSSRawLengthsAreAllowlisted`
  - `TestAppCSSRootDeclarationsAreInventoried`

## 7. Environment (reported, nothing restarted)

| port | `/login` | listener |
| --- | --- | --- |
| 8080 | **200** | `*:8080`, `v19d` pid 127071 |
| 8081 | **200** | `127.0.0.1:8081`, `webmail-8081` pid 239085 |
| 8082 | **000** (connection refused / no answer) | **no listener** |

---

## Findings

1. **Two unignored stray artefacts in the tree.** `tools/browser-smoke/shots` is a 5.9 MB ELF
   binary built from `cmd/shots`; root `shots/` is a 13-file duplicate of the
   `phase0-shots` 1440x900-light captures. Neither is gitignored, so a `git add -A` would commit
   both. Not fixed (read-only sweep).
2. **115 uncommitted evidence files.** 101 PNGs + 13 audit markdown notes + that binary, all
   untracked under `.scratch/ui-audit/` and `tools/browser-smoke/`. Nothing is *modified* or
   *staged*; the working tree has no pending edits to tracked files.
3. **The sticky invariant is only partly observable.** Of the four named primitives, only
   `.app-footer` is `position: sticky`; `.panel`, `.field`, `.empty-state` exist but are
   deliberately unpositioned ("a panel is chrome, not a layer"), and `DESIGN.md` documents sticky
   for the footer alone. Either the invariant's wording meant "these four selectors each exist, and
   the footer is the sticky one" (then it passes), or it assumed four sticky rules (then three are
   missing). Neither resolved ticket asserts the latter, so this is a wording question for the
   phase owner, not a code defect found by this sweep.
4. **`:8082` is not serving.** `:8080` and `:8081` both return 200 at `/login`; the third port has
   no listener at all. Reported, not restarted — if a third dev instance was expected to be up, it
   is down.

No ticket, source, config, CSS, template or blueprint file was edited. No commit, push, tag or
stash. The only writes were the mandated re-seed and this report.
