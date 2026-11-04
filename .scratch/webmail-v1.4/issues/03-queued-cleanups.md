# 03: queued cleanups — sticky Save scroll clearance, duplicate doc comment

**Type:** task
**Status:** resolved
**Blocked by:** —
**Read first:** [`../plan.md`](../plan.md#carried-findings-from-v13),
[`../brief.md`](../brief.md#file-ownership)

## Context

Two v1.3 findings merged report-only and are picked up here rather than lost.

**A. The sticky preferences Save docks over a field.** `static/app.css` draws the preferences
section as a fieldset and marks its Save `position: sticky; bottom: 0.5rem`. While the section
is taller than the viewport, the button is pinned above the bottom edge, and a field that comes
to rest at that edge — which is exactly where a focus scroll leaves it — sits under the dock.
The field is never unreachable (the button is in flow at the end of the section), but a
keyboard user can focus a field they cannot see.

**B. The `fakeIdentityStore` doc comment is duplicated.**
`internal/server/identity_internal_test.go` declares the same two-line comment twice above the
type. Pre-existing, cosmetic, and cheap to fix while the file is in nobody else's lane.

## Work

**`static/app.css` (settings region only)**

- Keep `.settings-save` sticky at `bottom: 0.5rem`. Change the docking edge only if you find a
  real collision; report it instead of redesigning the section.
- Give the section's fields, scoped as `.settings .settings-field`, a `scroll-margin-bottom`
  larger than the Save's sticky offset (`4rem` covers the button height and its `0.5rem` gap
  with margin). Put it beside the existing settings rules, under the
  `/* == surface: settings == */` banner. Scoping it to `.settings` leaves the login panel,
  which reuses the shared field class, unchanged.
- Extend the comment on `.settings-save` to say what keeps a field from coming to rest under
  it, so the next reader does not read the sticky rule as an oversight.
- Do not change a colour, a token, `--border`, or any rule outside the settings region.

**`internal/server/settings_css_test.go`**

- Keep the existing assertions (the banner's position, the fieldset panel, legend weight, the
  Save's sticky positioning and offset) and add: the fields carry a `scroll-margin-bottom`
  larger than the sticky offset, so a focused field clears the dock, and a missing or
  non-`rem` declaration fails rather than silently skipping the comparison.
- Read the rule from the served stylesheet with the shared `cssRule` helper, not a substring
  guess.

**`internal/server/identity_internal_test.go`**

- Delete the duplicated comment line. No behaviour change; the fake and its methods stay as
  they are.

## Acceptance criteria

1. The preferences Save is still sticky within its section and still the only primary button
   there; each identity Save stays secondary.
2. A field focused near the bottom of the viewport is scrolled clear of the dock
   (`scroll-margin-bottom` larger than the sticky offset), pinned by the CSS test.
3. The duplicated `fakeIdentityStore` comment appears once, and `go vet` stays quiet.
4. No palette, control-token or non-settings rule changed; the contrast gate and
   `TestDesignMDMatchesAppCSS` still pass.
5. `gofmt -l .`, `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `go test ./...` pass,
   including the existing settings and identity render tests.

## Tests (drive with `tdd`)

Seam: `internal/server/settings_css_test.go` over the served stylesheet. Write the
`scroll-margin-bottom` assertion first; it must fail before the rule exists.

## Evidence

The review (bounded to `91d13ed`) returned PASS with findings. Two P3s were fixed in `b550259`: the scroll margin is now scoped as `.settings .settings-field` under the settings banner so the login panel keeps its default scroll behaviour, and the stylesheet test fails on a missing or unparseable offset instead of skipping the comparison. The ticket's "at least the offset" wording was corrected to "larger than the offset", matching what the test requires. The reviewer's P2 — that the no-palette-change claim could not be diffed without a shell — is discharged by the supervisor: `git show 91d13ed -- static/app.css` shows only the settings-region additions and the comment rewrite, no token or `--border` line.
