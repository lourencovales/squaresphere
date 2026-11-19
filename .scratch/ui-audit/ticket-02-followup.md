# Ticket 02 — review follow-up (F1 + three P2s)

Working tree = checkpoint `ae86976` + the ticket-02 diff + this pass, uncommitted (no commit,
stash, tag or push; nothing staged). `:8080` untouched.

## F1 (P1) — **reconciled**, not accepted

Option chosen: **reconcile**. Reason: the review's own arithmetic (primitive margin `--space-3`
stacked on the containers' `--space-2` gap = 1.25rem for `.field` rows, 0.5rem for the
margin-less sibling beside them) is a form with two vertical rhythms — precisely the drift class
this ticket exists to remove — and nothing in `DESIGN.md` or the spec asks compose/search rows to
sit further apart than every other form's. Accepting it would mean recording a defect as intent.

One spacing authority per form: the `.field` row's `margin: 0 0 var(--space-3)`.

### Rules changed (`static/app.css`)

| rule | change |
|---|---|
| `.compose-grid` | dropped `gap: var(--space-2)` (kept `display: grid`; row margins space the rows) |
| `.compose-format` | `margin: 0` → `margin: 0 0 var(--space-3)` — the grid's one margin-less sibling takes the rung |
| `.search-form` | dropped `gap: var(--space-2)` |
| `.search-form > .search-more, > .search-scope, > .search-hint` | new grouped rule, `margin: 0 0 var(--space-3)`; the bare `.search-hint { margin: 0 }` rule and `.search-scope`'s `margin: 0` are gone |
| `.search-more-body` | `gap: var(--space-2) var(--space-3)` → `gap: 0 var(--space-3)` (inline gap only; wrapped rows keep their own margin) |
| `.search-checks` | `margin: 0` → `margin: 0 0 var(--space-3)` |

`.calendar-form` untouched: it is not a gap container, so its rows already had the primitive's
margin alone (0.75rem, up from 0.5rem pre-diff) with nothing stacked on it.

## Measurement

Rungs read from `:root`: `--space-2: 0.5rem` (8px), `--space-3: 0.75rem` (12px). Target = one
`--space-3` (12px) between rows, so compose's pitch should be **74px at 1440**
(label line box 22 + inner gap 4 + 36 control + 12) and **82px at 390** (… + 44 control + 12).

Capture, before and after the CSS change:

```
cd tools/browser-smoke && go run ./cmd/shots -base http://127.0.0.1:8081 \
  -out /tmp/t02f/before -pages compose,search     # 16 images, 0 failed
# (CSS change + rebuild + restart :8081 on the same env)
cd tools/browser-smoke && go run ./cmd/shots -base http://127.0.0.1:8081 \
  -out /tmp/t02f/after  -pages compose,search     # 16 images, 0 failed
```

Read with PIL 13.0.0, background-differenced scanlines: a pixel is ink when it differs from the
panel fill by > 30 summed RGB (light `253,246,227`, dark `45,53,59`); consecutive inked rows form
a band; pitches are band-top to band-top. Light and dark are identical in every table below.

### Compose — control-box top → next control-box top (From→To→Cc→Bcc→Subject)

| image | before (px) | after (px) |
|---|---|---|
| `compose-1440x900-light.png` / `-dark.png` | 82, 81, 82, 82, 81 | **74, 73, 74, 74, 73** |
| `compose-390x844-light.png` / `-dark.png` | 90, 89, 90, 90, 89 | **82, 81, 82, 82, 81** |

−8px per row at both widths; both land on the predicted 74/82.

Margin-less sibling in the same grid, `.compose-format` (legend ink top → next row's label ink
top): **53 → 57px** at 1440 and at 390 (+4, i.e. 8 → 12px rung). One rhythm, not two.

### Search — block tops (#search-subject box → More fields → Search in legend → radios → hint → submit)

| image | before (px) | after (px) |
|---|---|---|
| `search-1440x900-light.png` / `-dark.png` | 61, 27, 17, 28, 23 | **53, 31, 17, 32, 27** |
| `search-390x844-light.png` / `-dark.png` | 69, 27, 17, 29, 41 | **61, 31, 17, 33, 45** |

The field→disclosure gap loses 8 (20 → 12); the three sibling→sibling gaps each gain 4 (8 → 12).
Every block in the search form is now one 12px rung apart, both widths, both themes.

Horizontal evidence is unchanged by this pass: compose labels one left edge (493/494), control
boxes 493→946 = 454px at 1440 and 9→380 = 372px at 390; search form 259→712 at 1440, 21→368 at
390.

**Not measured:** `.search-more-body`'s wrapped-row rhythm — the disclosure is closed in every
capture, so that rule is covered structurally only.

## P2 fixes (Angle A), with their tests

1. **Primitive singularity.** `TestAppCSSFieldIsOnePrimitive` (`internal/server/page_shell_css_test.go`)
   now asserts `strings.Count(css, "\n.field {\n") == 1`, because `cssRule` returns the *first*
   match only — a duplicate `.field` with a label column would be read by nothing. Probed red by
   appending a second `.field` rule ("declares the .field row 2 times, want exactly 1"), then
   reverted.
2. **Login control coverage restored.** New `TestAppCSSLoginFieldsTakeTheSharedControlBox` +
   `loginCSSSection` helper (`internal/server/compose_login_grammar_css_test.go`): no selector in
   the login surface targets an `input`, so the deleted `.login-field input { width: 100% }`
   cannot return as a login rule restating a width or a padding; the control's stretch is the
   pinned `.field` column.
3. **`TestAppCSSComposeHasNoLabelColumn` tightened.** Uses `fieldClassSelector(section, …)` for
   `compose-field`/`compose-field-wide` instead of a bare substring. Probed both ways: a
   `.compose-fields` rule no longer trips it (the old substring check did), a real
   `.compose-field` still would.

Rhythm pins that changed with F1: `TestAppCSSComposeRhythmFromTheLadder` now asserts
`.compose-format { margin: 0 0 var(--space-3) }` and that `.compose-grid` states no gap (it
previously pinned the gap that was removed); new `TestAppCSSSearchFormSpacesItsRowsOnce`
(`internal/server/mail_layout_css_test.go`) pins the search form's one-rhythm shape.

Out of scope, untouched as instructed: F2 (phone `.field` rule — meaningful, test-anchored) and
F3 (`.pi/skills/design/baseline-ui/SKILL.md:110` type-scale omission).

## Gate (prescribed order)

| command | exit | note |
|---|---|---|
| `go test -count=1 ./internal/server/` | 0 | `ok … 4.660s` |
| `gofmt -l .` | 0 | no files listed |
| `CGO_ENABLED=0 go build ./...` | 0 | no output |
| `go vet ./...` | 0 | no output |
| `go test -count=1 ./...` | 0 | integration 48.016s, 49.8s wall |

Immediately after the suite: `scripts/seed-mail.sh test1` → exit 0 ("appended 50 fixture
messages"), and over IMAP (not `curl /mail`):

```
login: OK
STATUS INBOX (MESSAGES UNSEEN) -> [b'INBOX (MESSAGES 50 UNSEEN 50)']
```

`:8081` was rebuilt from this tree and restarted on the environment it already had (same session
key); `/login` 200, left serving. `:8080` returned 200 before and after and was not otherwise
touched.
