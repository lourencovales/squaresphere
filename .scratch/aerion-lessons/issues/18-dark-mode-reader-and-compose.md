# 18: Dark mail content — a mechanism that survives the sandboxed frame

**Status:** resolved
**Type:** research → task
**Blocked by:** (none)

## Problem

In dark mode an HTML email body renders as a bright white rectangle inside an otherwise
dark reader. That is the whole of our dark mode: `static/app.css:95-117` repaints the
chrome, and `internal/sanitize/message.css` carries only the quote-depth ramp
(`:24-29` is its dark block), so an email that sets its own white background and black ink
(sent inline, as almost all marketing and corporate mail does) paints exactly those colours
inside `iframe.message-body.message-html` (`templates/partials/message-body.html:2`).

Aerion solves this and the maintainer's warning is part of the brief: their implementation is
**known to have bugs**, so the research must enumerate the *failure modes* of their mechanism,
not just restate it.

### What aerion does (clone present at `/tmp/aerion`)

- The dark surface is a **CSS filter on the whole email document inside the iframe**:
  `html { filter: invert(A) hue-rotate(180deg) saturate(S) hue-rotate(Hdeg); background: #fff;
  color-scheme: dark }`, with media re-inverted so photos survive:
  `img:not([data-blocked-src]), video, iframe, [data-no-invert] { filter: invert(A)
  hue-rotate(180deg) saturate(1/S) hue-rotate(-Hdeg) }`
  (`frontend/src/lib/components/viewer/EmailBody.svelte:180-191`; the helper functions for
  `A`/`S`/`H` are `:109-168`).
- `A` is **not 1**: it is `1 - chromeBgLightness` so the inverted surface matches the active
  theme's chrome instead of going pure black (`:112-135, :182`). Each theme may therefore
  declare three overrides — `--dark-mail-bg-l`, `--dark-mail-saturate`, `--dark-mail-hue` —
  because a partial invert plus `hue-rotate` leaves a visible colour cast
  (`frontend/src/themes/github.css:52`, `catppuccin.css:49,90,131`).
- The mechanism is a **global setting** (`darkMailContent`, default off,
  `frontend/src/lib/stores/settings.svelte.ts:43,118,223,295`) with a **per-message runtime
  override** in the conversation viewer (`ConversationViewer.svelte:118-131`; reset on
  conversation change at `:378`; the toggle button is at `:1631`), and a separate
  **compose-body** setting that keeps the composer white unless opted in
  (`frontend/src/lib/components/composer/Composer.svelte:61-62`).
- Blocked remote images are rewritten to an inline SVG placeholder before the filter, and
  deliberately skip the re-invert so the placeholder darkens with the page
  (`EmailBody.svelte:95-101, 174-178`).
- `[data-no-invert]` is the per-element escape hatch (`:191`).

### Failure modes of that mechanism (the part this ticket must reason about)

1. **Colour-coded content is destroyed.** `hue-rotate(180deg)` is the standard remedy for
   invert's hue flip, but it is only approximate, so any content whose *meaning* is a colour
   shifts: a diff email's red/green, a red "overdue" status, a brand accent, a chart. A
   partial invert makes it worse (below).
2. **Partial invert leaves white near-white.** With `A = 0.86`, white becomes 14% grey — the
   "bright white" complaint becomes "slightly grey box" against a much darker chrome. The
   mechanism needs per-theme tuning to look right, which is why three custom properties
   exist per theme; a new theme that forgets them regresses silently.
3. **Images are compensated by a second filter, and the compensation is incomplete.** The
   re-invert keeps photos looking normal, but an image whose *own* background is white (a
   logo, a screenshot, a scanned invoice) is re-inverted back to that white — still a white
   rectangle, just a smaller one. CSS `background-image` URLs are not `<img>` elements, get no
   exception, and invert with the page. `[data-no-invert]` is opt-out authored in the *email*,
   which we do not control.
4. **Nested/inside chrome is inconsistent.** `color-scheme: dark` changes UA form controls and
   scrollbars; a message that specifies `color-scheme: light` inline, or that renders a
   nested `<iframe>`/video, may not participate in the same transform.
5. **Print is unhandled unless explicitly reset.** An inverted document sent to print is dark
   ink on dark paper, or the theme-tuned partial invert prints grey. Aerion has no print rule
   in this filter block.
6. **The filter is per-theme state, not a palette.** Every theme addition has three tuning
   knobs and no test that the result is legible; the constants live in CSS comments, so the
   regression is visual only.
7. **A per-message toggle is state the page has to own.** Aerion keeps it in a component
   store and resets it on conversation change; in a server-rendered, htmx-swapped page that
   is a client-state decision with no URL, so it will not survive a refresh without a
   server-side field.

### Our surface differs in ways that change the answer

- **The HTML body is a sandboxed `srcdoc` iframe** (`templates/partials/message-body.html:2`,
  built by `sanitize.MessageDocument`, `internal/sanitize/render.go:62-80`). `app.css` cannot
  reach inside it: the frame has an opaque origin and a CSP that allows inline styles only
  (`static/app.css:1386-1398` says so, and `sanitize.MessageScopeCSP`/`insertFrameStyles`
  enforce it). The frame carries exactly one stylesheet, `internal/sanitize/message.css`,
  injected as an inline `<style>` (`render.go:110-125`).
- Our dark mode is **`prefers-color-scheme`**, not a class or a theme picker
  (`static/app.css:24,95`). A `srcdoc` frame evaluates `prefers-color-scheme` against the same
  user preference as the parent, so a frame-side media query can fire at the same moment as
  the app's palette with no JS or value plumbing. This is the single biggest difference from
  aerion, whose themes are page classes the frame cannot see.
- We sanitize at `internal/sanitize` and already have an HTML→text extractor for snippets
  (`internal/server/snippet.go:39-64`) and replies (`internal/compose/reply.go:249-261`), and
  a bluemonday document walk (`render.go`) that could rewrite inline styles server-side if
  the research favours that.
- Blocked remote images are our own placeholder path (`internal/sanitize/remote.go:156-175`),
  so they can be styled by the frame's sheet directly.
- Print: the message page is printable today, and a dark filter must be reset in print.

### Deliverable — the research answer, then the implementation

Write the answer as a `## Answer` section in this file before implementing. It must:

- name the candidate mechanisms with their trade-offs:
  (i) **frame-side CSS filter** — `@media (prefers-color-scheme: dark)` in
  `internal/sanitize/message.css`, `html { filter: invert(…) hue-rotate(180deg) }` plus an
  exempt list (`img, video, iframe, [data-no-invert]`) and `@media print { filter: none }`;
  (ii) **server-side inline-style rewrite** in `internal/sanitize` using colour math over
  `safeStyleValue`-approved declarations and background/colour attributes, plus generated
  dark classes; (iii) **`prefers-color-scheme`-conditional defaults only** (`color-scheme:
  dark` and a dark body background) which cannot fix emails that hard-code white;
  (iv) any combination, e.g. filter now with a documented fidelity ceiling and (ii) later.
- state the **failure modes we inherit** from whichever mechanism is chosen (for the filter,
  the list above verbatim), and which are acceptable for a first cut;
- decide the **fidelity warning**: a message whose meaning is colour-coded (diff mails,
  status badges, charts) is degraded; record that in `DESIGN.md` and in the frame stylesheet's
  comment, not only here;
- record the **toggle decision as a maintainer decision**: global (settings, like aerion's
  `darkMailContent`) vs per-message (a viewer control, like aerion's runtime override) vs
  always-on in dark mode. Present the options and a recommendation; do not implement a toggle
  until the maintainer picks, unless the chosen mechanism makes the default safe without one;
- keep **light mode byte-identical** and check the surrounding frame styles (quote ramp,
  blocked-image placeholder) still compose with the chosen transform.

## Acceptance

- The `## Answer` section exists and is complete per the deliverable above, including the
  failure-mode enumeration and the toggle decision recorded for the maintainer.
- Implemented per the answer. Explicit minimum: **no change to light mode**; the dark rules
  activate only under the same `prefers-color-scheme: dark` condition as `app.css`; print
  resets the transform; the exempt list covers `<img>`, `<video>`, nested `<iframe>` and
  `[data-no-invert]` if the filter is chosen; blocked-image placeholders and the quote bars
  are checked visually in the frame.
- Fidelity warning documented where a reader meets it (`DESIGN.md` and the frame stylesheet
  comment): colour-coded content may be unreadable under the transform, and this is a known
  limit, not a defect.
- Tests: a frame-stylesheet test in `internal/sanitize/frame_css_test.go` (beside
  `TestFrameStylesheetEncodesTheDepthRamp:59`) proves the dark block exists, the exempt list
  is inside it, and the print reset exists; `TestFrameQuoteRampMatchesAppCSS:133` still passes
  or is extended honestly. If the mechanism is server-side, its own unit tests cover the
  colour rewrite and the light path.
- Rendered check in headless Chrome, dark and light, at 1440×900: an HTML message with a
  white background and black text (and one with a logo image and one with a colour-coded
  table) is legible in dark mode, and the light render is unchanged.
- `go build ./... && go vet ./... && go test ./...` pass;
  `cd tools/browser-smoke && go build ./... && go vet ./... && go test ./...` passes.

## Files likely touched

`internal/sanitize/message.css`, `internal/sanitize/render.go` (only if the mechanism is
server-side or needs frame values), `internal/sanitize/frame_css_test.go`,
`internal/sanitize/render_test.go`, `internal/sanitize/remote.go` (placeholder only if it must
exempt the filter), `static/app.css` (only to keep `.message-body.message-html`'s frame edge
consistent in dark mode), `DESIGN.md`.

## Maintainer decisions

Recorded after the research above was reviewed. These override the research's framing where
they conflict.

1. **The observed aerion dark-mode bugs are app-behaviour bugs, not colour-fidelity bugs.**
   The maintainer confirms that the failures the research traced to aerion's Svelte client —
   theme-class plumbing, the `srcdoc` rebuild on toggle, the un-controlled host
   `prefers-color-scheme` — are bugs *in that implementation*. They do not transfer to this
   server-rendered, iframe-`srcdoc` codebase, so the frame-side filter carries **less** risk
   here than the failure-mode list implies. What does remain is the intrinsic fidelity
   ceiling of inverting colour-coded content (a diff mail's red/green, a status badge, a
   chart); that is the known limit this ticket still documents, not a reason to reject the
   filter.

2. **Improve on aerion where practical; do not copy it.** The mechanism is the reference for
   the *shape* of the feature, not the target quality bar. The following are **design goals**
   for the implementation, each documented against the aerion mechanism it replaces:

   - **Gate the transform on the app's existing `prefers-color-scheme`** — a media query in
     `internal/sanitize/message.css` fires against the same user preference as
     `static/app.css:24,95`, with no JS, class, or value plumbing. Replaces aerion's
     per-theme fudge variables `--dark-mail-saturate` (`.scratch/aerion-lessons/dark-reader-research.md:30`,
     defined `EmailBody.svelte:139-149`, used `:183`) and `--dark-mail-hue`
     (`dark-reader-research.md:31`, `EmailBody.svelte:151-166`, used `:184`), and its
     "is a dark theme active" class mirror `frontend/src/lib/stores/theme.svelte.ts:18-38`
     (`dark-reader-research.md:41`). No per-theme knobs: the filter parameters are fixed and
     there is nothing for a new theme to forget.
   - **Detect email HTML that opts into its own dark styling** — a `color-scheme`/`dark` media
     query visible in the sanitized markup — and skip or adapt the filter for those messages.
     Replaces aerion's unconditional application, which double-processes exactly those emails
     (`dark-reader-research.md:111-127`; the `color-scheme: dark` declaration at
     `EmailBody.svelte:190` alongside a host-driven media query). This is the research's
     failure mode 3 and the densest column of the list; it is an added guard, not a copied one.
   - **Keep the global-setting-plus-per-message-toggle UX** — a setting like aerion's
     `darkMailContent` (`settings.svelte.ts:43,118,223,295`, `dark-reader-research.md:37`) and
     a per-message override in the viewer (`ConversationViewer.svelte:118-131`, button
     `:1629-1639`, `dark-reader-research.md:38-39`). This is the maintainer's answer to the
     ticket's toggle decision: neither always-on nor per-message-only. How the override
     persists across a refresh is left to the implementation (research failure mode 7,
     `dark-reader-research.md:161-169`; the ticket notes it needs a server-side field) rather
     than inherited from aerion's client-only reset on conversation change
     (`ConversationViewer.svelte:378`).
   - **Document each improvement next to the aerion mechanism it replaces, with `file:line`
     from `dark-reader-research.md`**, so the next reader can see what was deliberately
     changed rather than assume an omission.

## Answer

**(i) Frame-side CSS filter, gated on `prefers-color-scheme`, with the four
additions the maintainer's decisions asked for.** The message frame is already a
`srcdoc` document with exactly one stylesheet of ours (`internal/sanitize/message.css`,
injected by `sanitize.MessageDocument`), so the transform belongs there: it needs no
JavaScript, no theme class, no value plumbing, and it cannot touch the app's own
chrome.

- `@media (prefers-color-scheme: dark)` — the same preference `static/app.css:24,95`
  follows, so the frame and the app flip together (re-derived at HEAD: the
  `color-scheme` declaration is `static/app.css:23` and the dark palette block
  starts at `static/app.css:95`).
- `html[data-dark-mail] { filter: invert(1) hue-rotate(180deg); color-scheme: light;
  background-color: #fff }`, with `img`, `video`, nested `iframe` and
  `[data-no-invert]` re-inverted so replaced content keeps its colours, and a
  `@media print` block that resets both.
- The marker is the opt-out: `sanitize.MessageDocument` sets `data-dark-mail` only
  when the reader's setting allows it, the per-message URL override allows it, and
  the message does not ship its own dark styling.
- `invert(1)`, not aerion's `A = 1 - chromeBgLightness`: at 1 the surface is exactly
  the complement, the image counter-filter is exactly its inverse, and there is no
  per-theme fudge variable for a new palette to forget.

**Alternatives rejected.** (ii) a server-side inline-style colour rewrite (the
sanitizer's style allowlist is a small subset, `<style>` is dropped outright, and
every colour literal would need colour math against an unknown background — a much
larger change for a first cut); (iii) `color-scheme` defaults only, which cannot fix
an email that hard-codes `background:#fff` — the whole complaint. (iv) filter now,
rewrite later, is what this ships.

**Failure modes inherited, and which are accepted.** 1 colour-coded content is
hue-shifted (accepted, documented); 2 near-white stays near-white — not inherited,
a full invert maps white to black; 3 images compensated by a second filter — kept,
but exact at `A = 1`, and measured to lose chroma rather than invert (below);
4 nested chrome inconsistent — partly avoided by asking for `color-scheme: light`
instead of dark; 5 print — explicitly reset; 6 per-theme tuning — removed; 7 the
toggle is client state — replaced by a URL parameter; 9 cost — accepted (the filter
promotes the document to one composited layer), noted in `DESIGN.md`.

**Toggle decision (as the maintainer decided).** A global setting
(`user_settings.dark_mail`, default on) plus a per-message override carried in the
message URL as `dark=on`/`dark=off`, so it survives a refresh and a copied link
without a store row.

## Implementation

**Mechanism as built.** `sanitize.SelfDarkStyling` (`internal/sanitize/selfdark.go`)
reads the *raw* part — the last point a `color-scheme` meta tag, a
`prefers-color-scheme: dark` media query or a `color-scheme: dark` declaration
exists, because the policy drops `<style>` and `<meta>` outright — and answers
whether the message styles its own dark variant. `internal/server/message.go`
decides once, from three inputs: the reader's setting (`AuthUser.DarkMail`), the
URL override (`darkParam`), and that detection. `darkMailOverride.filter` is the
whole decision table; `MessageDocument` then either marks the frame's root element
or does not, and the toggle link is built from the same bool, so the control and the
document cannot disagree. The stylesheet needs no negated selector: an unmarked
document is simply not filtered.

**Compose side: already covered, no change needed.** Our composer is a plain
`<textarea>` (`templates/partials/compose.html`) painted by the sheet's shared
control block — `background: var(--control-bg); color: var(--text)`
(`static/app.css:3410-3416`), both of which the dark palette redefines — so it is
dark in dark mode with no filter, no setting and no script. Aerion needed
`darkComposerBody` and a `composer-body--light` variable-redefinition
(`dark-reader-research.md:56`, `Composer.svelte:61-63`) because its editor is a rich
contenteditable surface whose own document had to be kept white; we have no such
surface, and there is nothing to keep in step with what a recipient sees, because
we do not author HTML. The rider's stale comment in `static/app.css` (which still
named the deleted `message-frame.js`) is reworded to say the frame carries no
scripts at all.

**Measured, not inferred** (headless Chrome, chrome-headless-shell, emulated
`prefers-color-scheme`, the *real* `sanitize.MessageDocument` output served and
sampled pixel by pixel; 400×300):

| scheme | document | computed `filter` on `html` | background pixel | image pixel (red PNG) |
| --- | --- | --- | --- | --- |
| dark | white body, marker on | `invert(1) hue-rotate(180deg)` | `(0,0,0)` | `(172,63,63)` |
| dark | white body, marker off | `none` | `(255,255,255)` | `(255,0,0)` |
| dark | self-dark body, skipped | `none` | `(16,16,16)` | — |
| dark | self-dark body, forced on | `invert(1) hue-rotate(180deg)` | `(0,0,0)` | — |
| light | all four | `none` | unchanged | `(255,0,0)` |

So: a white message renders dark, a self-dark message is not double-processed, the
override flips it, and light mode is untouched. The one number worth recording is
the image: a red PNG comes back `(172,63,63)`, not `(255,0,0)` — the two
`hue-rotate(180deg)` passes do **not** cancel exactly, because CSS's hue-rotate is a
luminance-preserving linear approximation, not an orthogonal rotation: `M² ≠ I` and
the intermediate value clips. Images keep their orientation and brightness (never a
negative) but lose roughly a third of their chroma on saturated colours. That is a
measured, fixed property of the mechanism, not a theme-tunable knob, and it is
documented rather than papered over with a `saturate()` fudge. `A = 1` still buys
the important thing: the *invert* cancels exactly, so no image is washed out the way
aerion's fractional double-invert leaves it (`dark-reader-research.md:74-90`).

**App-level, in the running app** (test2, headless Chrome, dark scheme): the
settings form saved `dark_mail=on`; the newest HTML message opened with the frame
marked and the control labelled "Lighten this message"; clicking it re-rendered the
message with `&dark=off` in the URL, the marker gone and the label read "Darken this
message"; a reload kept `dark=off` — the property aerion's client-only override
loses (failure mode 7). The dev account's body preference the probe changed was
restored afterwards.

**Documented where a reader meets it.** `DESIGN.md` gains a **Dark mail content**
component bullet (mechanism, the three gates, the fidelity warning) and a do/don't
rule; `internal/sanitize/message.css` carries the same warning at the rule itself,
plus the three deliberate differences from aerion with `dark-reader-research.md`
line references.

**Tests.** `internal/sanitize/selfdark_test.go` (the detector's signal table);
`frame_css_test.go` (the dark block, its exempt list, the print reset, no filter
outside those two blocks, no per-theme variable);
`render_test.go` (the marker lands on `<html>`, and a light frame has none);
`internal/server/message_dark_mail_internal_test.go` (the decision table and the
view's four conditions, including that plain text offers no control);
`settings_internal_test.go` (the setting round-trips, renders stored, and reaches
`AuthUser`).

**Schema.** One additive, defaulted column: `migrations/postgres/0011_user_dark_mail.sql`
and `migrations/sqlite/0012_user_dark_mail.sql` add `user_settings.dark_mail`
(`NOT NULL DEFAULT true`). `docs/deployment.md` records it under "v1.12 adds a
migration too", as that gate requires.

**Known limits carried forward** (all in `DESIGN.md`): colour-coded content is
shifted; a `background-image` is not a replaced element and inverts with the page;
saturated images lose about a third of their chroma (measured above); the filter
makes the frame one composited layer, so a long image-heavy message costs more to
scroll; and the toggle states the intent for the message, so in a light-preference
browser it is inert — the price of gating on the media query with no script.

