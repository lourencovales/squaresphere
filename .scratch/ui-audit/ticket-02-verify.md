# Ticket 02 — independent verification

Read-only run against the working tree (no source/test/template/ticket/doc edits; no commits).
Fresh captures in `/tmp/t02v`; every number below was computed by me from those PNGs with PIL
13.0.0 (background-differenced scanlines), not copied from `.scratch/ui-audit/ticket-02-pass.md`.

## 1. Gate — each exit code recorded separately, all `-count=1`

| command | exit | note |
|---|---|---|
| `gofmt -l .` | 0 | 0 files listed |
| `CGO_ENABLED=0 go build ./...` | 0 | no output |
| `go vet ./...` | 0 | no output |
| `go test -count=1 ./...` | 0 | `tests/integration 48.841s`; all 29 packages `ok`, no `FAIL` |

`real 0m50.327s` for the test run. The implementer's claim (all four exit 0, integration 49.3s) is
consistent; my measured integration time was 48.841s.

## 2. Fixture restored immediately after the test run

`scripts/seed-mail.sh test1` → exit 0, `test1: appended 50 fixture messages`.

Verified over IMAP (not `curl /mail`), per the brief:

```
IMAP4_SSL login: OK
STATUS INBOX (MESSAGES UNSEEN) -> INBOX (MESSAGES 50 UNSEEN 50)
```

## 3. Servers

`:8080` `/login` → 200, `:8081` `/login` → 200 (start of run and again at the end). `:8080` was not
touched; `:8081` needed no restart.

## 4. Capture

```
cd tools/browser-smoke && go run ./cmd/shots -base http://127.0.0.1:8081 -out /tmp/t02v -pages compose,filters
```

exit 0 — `captured 16 images, 0 failed` (+`index.md`). Pages `compose` and `filters` only;
`compose-sent` and `filters-confirm` were never invoked.

That the served page is the post-change build is visible in the captures themselves: every label
sits *above* its control at the same left edge (no 7rem label column anywhere), and no
`.*-field` layout class remains in the rendered markup.

## 5. Compose, 1440×900 — label ink left x, eight rows

Method: per text band, the leftmost column whose colour differs from the card background
(`253,246,227` light / `35,42,46` dark) by > 30 summed RGB. Panel interior is x 481–958.

| row | light | dark | implementer |
|---|---|---|---|
| From | 494 | 494 | 494 |
| To | 493 | 493 | 493 |
| Cc | 493 | 493 | 494 |
| Bcc | 494 | 494 | 494 |
| Subject | 493 | 494 | 494 |
| Body format (legend) | 494 | 494 | 494 |
| Message | 494 | 494 | 494 |
| Attachments | 493 | 493 | 493 |

All eight share one left edge: the layout column is x=493 and the 1px spread is first-glyph
side-bearing (`F`, `B`, `S`/`M` start one pixel in; `T`, `C`, `A` at 493). Cc and Subject differ
from the implementer by 1px (glyph/threshold sensitivity), Attachments matches, everything else
matches exactly. **AGREES** — one left edge, spread ≤ 1px, not two edges 128px apart.

## 6. Compose, 1440×900 — control boxes

Method: columns differing from the card background on every interior row of the band (i.e. the
vertical borders of the box).

| control | left | right | width | theme |
|---|---|---|---|---|
| From select | 493 | 946 | 454 | light + dark |
| To input | 493 | 946 | 454 | light + dark |
| Cc input | 493 | 946 | 454 | light + dark |
| Bcc input | 493 | 946 | 454 | light + dark |
| Subject input | 493 | 946 | 454 | light + dark |
| Message textarea | 493 | 946 | 454 | light + dark |
| Attachments file input | 493 | 946 | 454 | light + dark |

**AGREES** — every control box left 493, right 946, width 454 px, identical in both themes.

## 7. Compose, 390×844

Labels (light / dark): From 10/10, To 9/9, Cc 9/9, Bcc 10/10, Subject 9/10, Body format 10/10,
Message 10/10, Attachments 9/9 → the 9–10 range the implementer claims.

Controls (all seven, light **and** dark): left 9, right 380, width **372 px**.

**AGREES** — labels 9–10, controls 9→380, width 372 px.

## 8. Filters, 390×844 — the non-fix

Vertical control borders measured on rules-builder Rule 0 (`filters-390x844-light.png` and
`-dark.png`, identical in both):

- `Then` action select: **81 … 238**
- `folder / address / subject` target input: **34 … 211**
- For context, the `If` row's two inputs also start at 34 (`34…179`, `192…353`), so 34 is the row's
  control column and the `Then` select is the one that misses it.

`81 − 34 = 47 px`. **AGREES** — the 47px offset (81 vs 34) is real and still present, i.e.
deliberately not fixed by ticket 02. It comes from `.filters-row` / `.filters-then`, which ticket 08
owns; nothing in this change touched it.

## 9. NOT MEASURED

- **The "previously two edges 128px apart" half of the label claim.** I did not render the
  pre-change tree (that needs the base commit served on another port, out of this lane's scope).
  The *number* is corroborated at source level only: `git show ae86976:static/app.css` has
  `.compose-field { grid-template-columns: 7rem minmax(0, 1fr); gap: var(--space-1) var(--space-4) }`
  and `--space-4: 1rem`, i.e. 112 + 16 = 128 px between the two label edges. The *current* one-edge
  result is measured above; the *previous* state is not re-rendered.
- Per-surface tables for settings/contacts/search/login (not part of this brief).

## Verdict

| claim | verdict |
|---|---|
| Gate: gofmt, build, vet, `go test -count=1 ./...` all exit 0 | **AGREES** (0/0/0/0; integration 48.841s) |
| Compose's eight label rows share one left edge at 1440 | **AGREES** (493–494, spread ≤1px, both themes) |
| Every compose control box 493→946, width 454 at 1440 | **AGREES** (all seven boxes, both themes) |
| Compose at 390: labels 9–10, controls 9→380, width 372 | **AGREES** |
| `filters` `Then` select 81 vs input 34 → 47px, not fixed here | **AGREES** |
| "previous two edges 128px apart" | **NOT MEASURED** (source-level corroboration only) |
