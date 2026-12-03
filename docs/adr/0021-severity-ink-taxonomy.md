# Four ink roles: severity text, advisory text, state glyph and focus ring

**Status:** accepted (v2.1). It does not supersede
[ADR-0018](0018-design-language-evolution.md); it fixes the boundary between the
inks ADR-0016 and ADR-0018 fitted, because until now that boundary existed only
in `DESIGN.md` prose, a comment above `.status-warning` in `static/app.css`, and
the argument that produced them. Ratified by the operator when the `--warning`
token landed.

## Context

The palette carries four inks that can all be read as "something is happening
here", and each one was at some point borrowed for another's job:

- The warning polarity of the status line was painted in `--text-muted` — there
  was no warning token — so a warning read exactly like secondary metadata. That
  is the defect this record closes.
- `--focus` was used as warning text before it was ring-only. On `--surface` it
  measures **3.28:1**, under the 4.5:1 body-text floor; a warning written in it
  was unreadable for exactly the users a warning is for.
- `--attention` (ADR-0018) is fitted per theme so a *glyph* clears 3:1. Its
  contrast was measured for graphics, not for prose, so the numbers do not
  transfer to a text role even though the values do.

`--warning` was added: `#a35b00` light, `#d9a400` dark, **4.80:1** and
**5.50:1** on `--surface`, **ΔE76 41.5** (light) and **65.6** (dark) from
`--danger`, **58.4/72.1** from `--text-muted`. Note honestly that these values
coincide with `--attention`'s in both themes: the tokens are separate roles that
happen to share a fit, which is the whole reason to name them separately.

## Decision

Four roles, one meaning each, never borrowed:

1. **`--danger`** — error text and destructive intent. A failure, or an action
   that cannot be undone.
2. **`--warning`** — advisory prose: something the user should know that is not
   a failure. Body-text contrast required (4.5:1); measured 4.80/5.50:1 on
   `--surface`.
3. **`--attention`** — the starred/flagged glyph's ink only, per ADR-0018,
   in a reserved glyph slot; graphics contrast (3:1), never prose, never an
   action.
4. **`--focus`** — the focus ring, and nothing else. Never body ink, never a
   status colour, never decoration.

The consumer for role 2 is the `.status-warning` primitive, declared beside the
other two polarities in `static/app.css`; a surface keeps its own layout class
and `role="alert"`/`role="status"`, so the primitive is only the paint.

## Alternatives considered

- **`--focus` as the warning ink.** Rejected on measurement: 3.28:1 on
  `--surface` fails the body-text floor. The ring also stops being unambiguous —
  a focus colour that also means "warning" makes the one thing that must be
  found by eye compete with state.
- **Reuse `--attention` for warnings.** Rejected because it was contrast that
  qualified `--attention`, not a ruling: 3:1 suffices for a glyph and does not
  for a sentence, and ADR-0018's reservation of the token for the flagged-glyph
  slot was never withdrawn. One token with two meanings also makes each role's
  next re-fit a change to the other; two names keep the fits independent even
  while the values agree.
- **Keep `--text-muted` for warnings.** Rejected: it made a warning read as
  prose. ΔE76 58.4/72.1 away from the ink it was replacing is the measurement of
  that defect, not a matter of taste.

## Consequences

- A fifth severity ink is now a design change and an ADR amendment, not a
  token addition: the four roles are exhaustive.
- The taxonomy is documented once (`DESIGN.md`, "The three severity inks"), and
  the contrast gate holds `--warning` to 4.5:1 on `--surface` in both themes.

## Reversal

Reverse a role's ink only with a measurement that fails it, and record the fit
in ADR-0018's manner; do not merge two roles to save a token — that is the
defect this record exists to prevent.
