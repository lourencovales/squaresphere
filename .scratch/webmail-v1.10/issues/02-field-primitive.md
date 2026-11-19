# 02: The `.field` primitive

**Status:** open
**Type:** task
**Blocked by:** 01

There are four field implementations (`.login-field`, `.settings-field`,
`.contact-field`, `.filters-field`), two more that are a label column rather than
a stacked row (`.compose-field`/`.calendar-field`, both
`grid-template-columns: 7rem minmax(0, 1fr)`) and a seventh under another name
(`.search-field`); each carries its own margin, gap, label size and width rule.
The pixels show the consequence inside one form: on
`compose-1440x900-light.png` the `From/To/Cc/Bcc` labels sit inline left of
351px fields while `Subject/Body format/Message/Attachments` sit above 479px
fields, and the label column ends 128px in from the field edge so the two label
styles never line up ([`../../ui-audit/visual-desktop.md`](../../ui-audit/visual-desktop.md),
"Not in the list" item 2). The type itself is *not* the drift — cap height is
11px on every surface ([`../../ui-audit/visual-desktop.md`](../../ui-audit/visual-desktop.md)
item 9); the placement is, and on `filters-390x844-light.png` the rules builder's
`Then` select starts 48px right of the field it pairs with
([`../../ui-audit/visual-phone.md`](../../ui-audit/visual-phone.md),
"Not in the list" item 4).

One primitive replaces all seven: label above control, ladder gap, token-based
margin, control width from the surface's measure. The 7rem label column goes
away entirely, which is why 02 has to co-edit the tests that pin it.

## Design

- `.field` is one rule: `display: flex; flex-direction: column;
  gap: var(--space-1); margin: 0 0 var(--space-3)` with the label at
  `--text-muted` and `0.9rem` (the size every current implementation already
  shares), and `max-width: var(--measure-form)` where the field sets its own
  width. `.field--wide` is the only variant: `max-width: none` so a message body
  or a Sieve textarea takes the panel width.
- The 7rem column is deleted, not narrowed: `.compose-field`,
  `.compose-field-wide`, `.calendar-field`, `.calendar-field-wide` and their
  phone overrides (`grid-template-columns: minmax(0, 1fr)`) are replaced by
  `.field`/`.field--wide`, so compose's 128px drift cannot recur. The label
  above the control is the desktop layout, not the phone one.
- The seven old classes are deleted from `static/app.css` and from the
  templates, not aliased: an alias leaves two spellings of one concept and the
  template scan in 10 would have to special-case it. Markup becomes
  `<p class="field">` (or `class="field field--wide"`), keeping the existing
  `<label for>`/`id` pairs so no accessible name changes.
- `.search-field`'s two jobs are split: the stacked field row is `.field`, and
  the wrapped-criteria width floor (`flex: 1 1 10rem` under
  `.search-more-body`) stays a layout rule on the search form, since it is a
  property of that grid and not of the primitive.
- `.settings .settings-field { scroll-margin-bottom: 4rem }` becomes
  `.settings .field { scroll-margin-bottom: 4rem }` — same declaration, the
  selector follows the class. The sticky Save's clearance arithmetic is
  unchanged.
- The rules that survive under a surface's own name keep their pinned
  declarations; this ticket changes which selector carries them, and every such
  co-edit is listed below.

## Acceptance

- `internal/server/page_shell_css_test.go`: `TestAppCSSFieldIsOnePrimitive`
  asserts `cssRule(t, css, ".field")` carries the four declarations and that the
  sheet contains no `.login-field`, `.settings-field`, `.contact-field`,
  `.filters-field`, `.compose-field`, `.calendar-field` or `.search-field`
  selector. **The absence check is selector-boundary-aware, not a bare
  substring**: it matches a class token followed by a delimiter (whitespace,
  `,`, `{`, `:`, `.`), so `.settings-field-error` — a distinct error-message node
  — does not match. That class is kept, not renamed, and is the one documented
  exception in both halves of the gate: here and in 10's
  `fieldClassAllowlist`.
- `TestAppCSSComposeHasNoLabelColumn` (same file) asserts the compose section
  (`composeCSSSection`) states no `7rem` and no `.compose-field` selector, and
  that `phoneRule(t, css, ".field")` states the stacked form (`flex-direction:
  column`) — written before the rule is deleted, so the test is red on the
  current tree for the right reason.
- Co-edits that must land in the same change, because each pins the rule this
  ticket deletes: `TestAppCSSComposeSitsOnTheFormMeasure` and
  `TestAppCSSComposeRhythmFromTheLadder` and `TestAppCSSLoginPanelComposesFromTheGrammar`
  (`compose_login_grammar_css_test.go`), `TestAppCSSCalendarFieldsTakeTheFormMeasure`
  (`calendar_grammar_css_test.go`), `TestAppCSSContactsComposesFormBesideTheBook`
  (`account_pages_css_test.go`), `TestAppCSSSearchFormTakesTheFormMeasure`
  (`mail_layout_css_test.go:138`, `.search-field` and
  `.search-more-body .search-field`), `TestAppCSSSettingsSectionPanels`
  (`settings_css_test.go`), and the template assertion at
  `calendar_grammar_internal_test.go:54` (`class="calendar-field
  calendar-field-wide"`).
- Template seam: a render test per surface asserts every field row carries
  `class="field"` (or `field field--wide`) and that the seven old class names
  appear in no rendered page — the same assertion 10's scan generalises. The
  class comparison is by whole class token, so `settings-field-error`
  (`templates/partials/settings.html:84,107`) is not reported as a
  `.settings-field` hit; that node stays as it is and is named as the known
  exception in `## Comments`.
- Rendered: re-capture `compose-1440x900-light.png` and
  `filters-390x844-light.png`; on the compose image all eight labelled rows must
  share one label left edge (today: two edges 128px apart), and on the filters
  image the `Then` select's left edge must equal the `folder / address /`
  input's (today 48px apart).
- `go build ./...`, `go vet ./...`, `go test ./...` green.

## Files likely touched

`static/app.css`,
`templates/partials/compose.html`, `templates/partials/calendar.html`,
`templates/partials/settings.html`, `templates/partials/contacts.html`,
`templates/partials/filters.html`, `templates/partials/search.html`,
`templates/partials/search-page.html`, `templates/partials/login.html`,
`internal/server/page_shell_css_test.go`, and the seven co-edited
`*_css_test.go` / `*_internal_test.go` files named above.

## Comments

- No passes yet.
