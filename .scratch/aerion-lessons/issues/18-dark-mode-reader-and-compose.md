# 18: Dark mail content — a mechanism that survives the sandboxed frame

**Status:** open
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
