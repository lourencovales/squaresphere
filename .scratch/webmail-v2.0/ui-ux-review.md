# Webmail UI/UX and front-end code review

Scope: visual review, server-rendered templates, CSS architecture, accessibility, and htmx composition at HEAD `3da94b7`. Evidence included current screenshots under `/tmp/validate-*.png` and `/tmp/webmail-ui-review-shots/`, `DESIGN.md`, templates, `static/app.css`, and the rendering seam in `internal/web/render.go`. This was a review only; no application code was changed.

## Overall assessment

The project has a real design system, but the implementation is not as finished as `DESIGN.md` makes it sound. The visual language is coherent; the main weakness is **maintainability caused by incomplete primitives, repeated markup, source-order-dependent CSS, and extensive historical commentary inside implementation files**.

The recommended direction is **not** a frontend rewrite, a framework, or splitting the stylesheet. Finish and simplify the existing system.

## What is already strong

- **Good native HTML foundations.** Forms are labelled, disclosures use `<details>`, help uses `<dialog>`, and confirmation views work without JavaScript.
- **Useful shared primitives.** `.panel`, `.field`, `.empty-state`, the type scale, spacing tokens, focus rings, and the two palettes provide a strong base.
- **Good template reuse in important places.** `message-rows` is shared between mailbox and search, and the mailbox uses one composition for list, reader, compose, and search.
- **Responsive design is deliberate.** The phone mailbox in `/tmp/webmail-ui-review-shots/mail-390x844-dark.png` is dense but coherent, with clear rows, usable controls, and a good dark palette.
- **The CSS documents non-obvious layout decisions.** The fixed-origin message grid and measured form/prose measures are valuable. The problem is that documentation often overwhelms the code.

## Highest-value code improvements

### 1. Finish the shared button/control primitive

This is the clearest architectural gap. Native buttons receive shared styling near the bottom of `static/app.css`, but anchor-buttons are repaired surface by surface:

- `.mail-search-link` — `static/app.css:476`
- `.filters a.btn-secondary` — `static/app.css:2169`
- `.compose a.btn-primary, .compose a.btn-secondary` — `static/app.css:4232`

Meanwhile:

- Calendar uses undefined `.primary` and `.danger` classes in `templates/partials/calendar.html:217-219,240,259`, instead of `.btn-primary` and `.btn-danger`.
- `templates/partials/leave.html:12-13` uses button classes on anchors outside those surface scopes. The primary class supplies color, but not normal control padding and height.
- `.btn-secondary` has hover and disabled rules, but no complete standalone base rule.

**Recommendation:** create one shared control base covering native buttons and anchor-buttons, with complete standalone `.btn-primary`, `.btn-secondary`, and `.btn-danger` modifiers. Remove surface-specific anchor repairs and normalize calendar class names.

This is a small-to-medium change with immediate visual and maintainability benefits.

### 2. Reorganize the stylesheet around its actual cascade

Shared form-control rules appear at `static/app.css:3904-3975`, after most surface rules. Button variants appear at `static/app.css:4285`, under the misleading `/* == mobile shell == */` section. Earlier rules consequently depend on later rules winning the cascade, and comments explicitly describe those ordering dependencies.

**Recommended order:**

1. Tokens and reset
2. Base elements and shared controls
3. Primitives and variants
4. Shared states
5. Surfaces
6. Responsive overrides

Do this as a reordering pass before considering CSS layers. Layers could help later, but introducing them now would make verification harder.

The message-row grid is another consolidation candidate: track definitions are repeated for normal, bulk, search, and phone variants at `static/app.css:858,875,998` and in the phone query. Custom properties for the track template could preserve one anatomy while reducing restatement.

### 3. Make token discipline semantic, not merely allowlisted

Several rules duplicate values for which tokens already exist:

- `.settings fieldset` uses `max-width: 30rem` instead of `var(--measure-form)` — `static/app.css:1751`.
- Several touch controls restate `2.75rem` instead of using `--control-height-touch`.
- The page-measure formula is repeated at `static/app.css:563,1792,4001`; it could be a `--measure-page` token.

Some tests require those duplicated literals. `internal/server/settings_css_test.go:33-36` explicitly requires `max-width: 30rem`, while other tests compare it against the token's value. That protects equivalence but prevents the cleaner implementation.

**Recommendation:** keep contrast, token-inventory, and behavioral gates, but change implementation-specific assertions so they test design invariants rather than exact CSS spelling.

Two token-related design defects also need fixes:

- `.calendar-warning` uses `color: var(--focus)` — `static/app.css:3399`. `DESIGN.md` reserves `focus` exclusively for focus rings.
- `.calendar-cell.outside` applies `opacity: 0.6` to the entire cell — `static/app.css:2925`. That fades dates, event titles, links, and borders together, likely reducing text contrast below AA.

Use explicit surface/text tokens for outside-month cells rather than opacity on a container.

### 4. Remove repetitive template branching

Settings selects repeat whole option lists for every selected value (`templates/partials/settings.html:17-63`). The filters builder does the same for each operator and action in `templates/partials/filters.html`. This makes templates longer and allows labels or values to drift between branches.

**Recommendation:**

- Render each option once, adding `selected` with a small conditional.
- Where several surfaces have option lists, pass an option collection with `Value`, `Label`, and `Selected`.
- Extract repeated calendar event-row markup into a partial where month and agenda share the same anatomy.

No client-side abstraction is needed; this is server-template cleanup.

### 5. Consolidate status and feedback styling

Errors and notices are reimplemented across surfaces:

- Message/search/settings errors — `static/app.css:1599`
- Contacts — `static/app.css:1984-1991`
- Filters — `static/app.css:2181-2193`
- Calendar — `static/app.css:3394-3405`

Most repeat the same danger color, accent color, and font weight.

**Recommendation:** introduce shared status primitives—such as `.status`, `.status-error`, `.status-success`, and `.status-warning`—while retaining surface classes for layout and `role="alert"`/`role="status"` for behavior. That also provides one correct place to fix warning color usage.

### 6. Reduce historical commentary in templates and CSS

Many comments contain valuable reasoning, but also ticket numbers, abandoned implementations, pixel archaeology, and multi-paragraph explanations of bugs that no longer exist. Examples include extended shell commentary in `templates/base.html`, mailbox history in `templates/partials/mail.html`, and large responsive explanations throughout `static/app.css`.

The current selector or markup is often a small island inside a large historical narrative.

**Recommendation:**

- Keep comments for non-obvious invariants and current constraints.
- Move historical decisions and measurements to ADRs or `DESIGN.md`.
- Remove superseded alternatives and ticket archaeology.
- Format long, attribute-heavy template elements across multiple lines.

Do this opportunistically while editing each surface, not as one enormous comment-only diff.

### 7. Complete the htmx rendering migration

`internal/web/render.go` explicitly describes `Render` versus `RenderPage` as a transition seam. Templates reflect that transitional state through different targets: `#mail-pane`, `closest .mail-pane`, `#main`, `closest .settings`, and `closest .contacts`.

Some differences are intentional, but the overall model is harder to reason about than necessary, especially around focus and confirmation cancellation.

**Recommendation:** finish the one-document migration and then standardize swap targets and focus behavior by surface. This is higher effort than the CSS cleanup, so do not combine it with the visual refactor.

## Rendered issues directly confirmed by the code

| Issue | Evidence | Recommended change |
| --- | --- | --- |
| Reader frame dominates the viewport and pushes navigation below the fold | `static/app.css:1539`; `/tmp/validate-message-1440.png` | Restore a visible desktop return link above the body immediately; then reconcile fixed `70vh` sizing with the documented content-fit decision. |
| Compose busy/status feedback is below the visible form | `templates/partials/compose.html:93-99`; `/tmp/validate-compose-1440.png` | Mirror sending state beside Send or move status above attachments; disable or relabel Send during flight. |
| Search heading is not centered on the form axis | `static/app.css:586`; `/tmp/validate-search-1440.png` | Add `margin-inline: auto` to the flex-item heading; `text-align: center` alone cannot center it. |
| Contacts search has no visible purpose cue | `templates/partials/contacts.html:11-16`; `/tmp/validate-contacts-1440.png` | Add a visible label or at least `placeholder="Search contacts"`. |
| Contacts panels and fields use incompatible measures | `.contact-form` has no measure while `.field` caps at 30rem | Either cap the panel to the form measure or deliberately release its fields to the panel edges. |
| Short calendar events clip their time text | `.grid-event` uses fixed inline height plus `overflow: hidden` — `static/app.css:3274`; visible in `/tmp/webmail-ui-review-shots/calendar-week-1440x900-dark.png` | Add a compact short-duration variant that shows one line, retaining the full accessible label. |
| Unread state is visual-only | `templates/partials/message-list.html:43` | Add visually hidden “Unread” text to the row/link; the dot is correctly decorative but has no non-visual equivalent. |

## Suggested order

1. **Shared button primitive, calendar class names, warning/outside-cell colors, unread text.**
2. **Reader, compose feedback, search, contacts, and short-event fixes.**
3. **Template option deduplication and shared status primitives.**
4. **CSS ordering and token cleanup, updating implementation-specific tests.**
5. **Complete the renderer/htmx migration separately.**

That sequence improves the rendered UI first while making subsequent design changes substantially cheaper.
