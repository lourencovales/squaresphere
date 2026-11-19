# Ticket 02 pass — the `.field` primitive

Status: `**Status:**` left `open` for the reviewer. No commit, no push, no stash; diff is scoped
against `ae86976`.

## The primitive, in two lines

`.field` is one rule — `display: flex; flex-direction: column; gap: var(--space-1);
margin: 0 0 var(--space-3); max-width: var(--measure-form)` — with `.field label` at
`var(--text-muted)` / `0.9rem` and one variant `.field--wide { max-width: none }`; the row is
stated on the width query too (`flex-direction: column`), so the phone has the desktop placement
rather than a second one.
Surfaces name the class: `<p class="field">` / `<div class="field field--wide">`, label above
control, control filling the row — the 7rem label columns and the seven per-surface margins,
gaps, label sizes and width rules are deleted, not aliased.

## The seven classes replaced

`login-field`, `settings-field`, `contact-field`, `filters-field`, `compose-field`,
`calendar-field`, `search-field` — plus the two dependants `compose-field-wide` and
`calendar-field-wide`, and `compose-field-body` (now `.compose textarea`). `.settings-field-error`
is **kept**: both absence checks are whole-class-token / selector-boundary aware, so it is not a
hit, and its two nodes in `templates/partials/settings.html` are asserted to still exist.

## Changed files

- `static/app.css` — new `/* == shared: the field == */` block; seven class families deleted;
  `.search-form label` split into the non-field captions; `.search-more-body .field`; `.settings
  .field`; phone `.field` rule at the end of the mobile-shell section.
- `templates/partials/{login,settings,contacts,filters,search-page,compose,calendar}.html` — class
  renames only, no `for`/`id` pair changed.
- `internal/server/page_shell_css_test.go` — `TestAppCSSFieldIsOnePrimitive`,
  `TestAppCSSComposeHasNoLabelColumn`, `retiredFieldClasses`, `fieldClassSelector`,
  `sectionStatesLength`.
- `internal/server/page_shell_field_internal_test.go` (new) — per-surface render seam:
  `TestEveryFormSurfaceRendersTheSharedFieldRow`, `TestNoFormSurfaceRendersARetiredFieldClass`.
- Co-edited pinned tests: `compose_login_grammar_css_test.go` (3), `compose_css_test.go`,
  `compose_internal_test.go`, `calendar_grammar_css_test.go`, `calendar_grammar_internal_test.go`,
  `account_pages_css_test.go`, `mail_layout_css_test.go`, `settings_css_test.go`.
- `.scratch/webmail-v1.10/issues/02-field-primitive.md` — `## Comments` pass notes.

## Gate (each `-count=1`)

| step | command | exit |
|---|---|---|
| 1 | `go test ./internal/server/` | 0 (`ok … 4.688s`) |
| 2a | `gofmt -l .` | 0 (no files) |
| 2b | `CGO_ENABLED=0 go build ./...` | 0 |
| 2c | `go vet ./...` | 0 |
| 2d | `go test -count=1 ./...` | 0 (integration 49.3s) |
| 3 | `scripts/seed-mail.sh test1` | 0 — "appended 50 fixture messages" |

Post-seed IMAP (the check the brief requires, not `curl /mail`):

```
STATUS INBOX (MESSAGES UNSEEN) -> INBOX (MESSAGES 50 UNSEEN 50)
```

`:8081` was up but serving the pre-change binary, so it was rebuilt and restarted
(`WEBMAIL_SERVER_LISTEN_ADDR=127.0.0.1:8081`, config `/tmp/webmail-smoke.toml`); `/login` → 200 and
it is left serving. `:8080` untouched. `WEBMAIL_SESSION_ENCRYPTION_KEY` is not in `dev.env`, so the
smoke server was restarted with a fresh generated key (dev sessions sealed under the old key no
longer decrypt; the capture tool logs in fresh).

## Rendered — numbers read off the PNGs

Source: `cd tools/browser-smoke && go run ./cmd/shots -base http://127.0.0.1:8081 -out /tmp/t02
-pages compose,settings,contacts,filters,search,login` → 48 images, 0 failed. Measured by
background-differenced ink runs per scanline (PIL), not by eye.

**Compose labels — all eight rows share one left edge.**
`compose-1440x900-light.png` and `compose-1440x900-dark.png`: From 494, To 493, Cc 494, Bcc 494,
Subject 494, Body format 494, Message 494, Attachments 493 (px) → one edge, 0–1px glyph-bearing
spread (the old tree had two edges 128px apart). Every control box: left 493, right 946, width
**454px**, on all six boxed rows in both themes.
`compose-390x844-light.png` / `-dark.png`: labels 9–10, controls 9→380, width **372px**, every row,
both themes — same placement, not a phone-only collapse.

**One width rule per surface (both themes identical):**

| image | label x | control x | control width |
|---|---|---|---|
| `settings-1440x900-*.png` | 263–264 | 263 | 434px |
| `settings-390x844-*.png` | 25–26 | 25 | 340px |
| `contacts-1440x900-*.png` | 260 | 259 | 454px |
| `contacts-390x844-*.png` | 22 | 21 | 348px |
| `search-1440x900-*.png` | 260 | 259 | 454px |
| `search-390x844-*.png` | 22 | 21 | 348px |
| `login-390x844-*.png` | 34 | 33 | 324px |

Widths differ per surface only because each panel is narrower; the rule is one (control fills the
row, row capped at `--measure-form`).

**Filters — measurable, and NOT met by this ticket.** `filters-390x844-light.png` and `-dark.png`:
the rules builder renders on this server (page shows its "server could not be reached" banner but
draws Rule 0), so the check was possible. `Then` select left edge = **81**, `folder / address /`
input left edge = **34** → still **47px** apart, both themes. That alignment comes from
`.filters-row`, which spec review 2 (Finding 5) assigns to ticket 08, which this ticket does not
touch. Needs the reviewer to confirm 08 closes it (or move the criterion to 08's acceptance).

## NOT MEASURED

- `.search-more-body .field`'s `flex: 1 1 10rem` — the "More fields" disclosure is closed in every
  capture, so there is no rendered evidence; covered structurally by
  `TestAppCSSSearchFormTakesTheFormMeasure`.
- `.settings-field-error` in a rendered error state (no identity error in the capture); its node is
  asserted at template level and its CSS rule is unchanged.
- The Sieve textarea's panel width via `.field--wide` — filters has no `.field--wide` row (the
  textarea is a labelled control beside the Script-name row, unchanged).

## Things the reviewer should know

- `TestAppCSSQuickFilterChipsScrollAtPhoneWidth` indexes the sheet from its *first*
  `@media (max-width: 48rem)`. Adding the phone `.field` rule in the shared block broke it, so the
  rule lives at the end of the mobile-shell section instead. No assertion was weakened.
- Two tests not named by the ticket also pinned the retired classes and were co-edited:
  `TestAppCSSStylesComposeSurface` (dropped `grid-template-columns` and `.compose-field-wide` from
  its compose-section list) and `TestComposeFormGridHooks` (reads class tokens; `composeRowTag`
  deleted in favour of the seam test's `fieldRowTag`).
- `DESIGN.md` (~line 197) still says compose "uses a `7rem` label column". Out of this lane.
- `static/app.css` keeps `.contacts-search label` and `.filters-picker label` inline beside their
  controls: those strips were never one of the seven field classes.
