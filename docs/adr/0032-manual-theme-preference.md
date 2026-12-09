# The interface theme is an account preference, rendered server-side

**Status:** accepted (v2.0).

## Context

The sheet's theme stance was stated in `static/app.css`'s header: every colour
flows from custom properties on `:root`, redefined under
`prefers-color-scheme: dark`, and "no JavaScript is needed to pick a theme" —
the operating system's colour scheme is the only switch, and the two shipped
screenshots show the two palettes that switch produces. A reader whose OS is
dark but who wants the light interface (or the reverse) had no way to say so,
and the screenshots implied a choice that did not exist.

Choosing a theme by hand reverses a documented stance, so it is recorded here
rather than edited into the stylesheet silently.

The alternatives, and why they lost:

- **Keep OS-follow only** denies the complaint the ticket reports; a preference
  is the feature.
- **A client-side override in localStorage** needs an inline script that applies
  the stored choice before first paint, or every page loads flashes the wrong
  palette; the app CSP allows `unsafe-inline` styles but the codebase's
  convention is that the server renders what the reader sees. The preference
  would also be stranded per browser rather than following the account.

## Decision

The theme is a per-account preference stored in `user_settings.theme`
(`''` follows the operating system — the old behaviour and the column default;
`light` and `dark` fix the palette). The settings page owns the control. The
layout renders the chosen theme as `data-theme` on the document root, so every
response carries the choice and there is no flash before first paint; nothing
runs client-side to pick a theme, so the sheet's CSP story is unchanged.

`static/app.css` states each palette once more under `:root[data-theme="dark"]`
and `:root[data-theme="light"]` — verbatim copies of the media query's dark
palette and `:root`'s light one, plus the `color-scheme` pin that makes form
controls and scrollbars paint the chosen palette whatever the OS reports. The
attribute selector outranks the media query's `:root`, so an explicit choice
always wins, and an account with no preference renders no attribute and
behaves exactly as before.

## Consequences

- A theme change takes effect on the next **full-document** response. The
  settings form saves through an htmx swap, and a swap answers with the
  fragment alone — the `<html data-theme>` root is only rendered when the
  layout wraps a page — so the palette changes on the next reload or plain
  navigation, not the moment the form's "saved" notice renders. Retinting the
  root from a swap needs client script, which this decision declines; a test
  pins that the htmx path renders no root, so the limit stays stated rather
  than rediscovered. No client state exists to invalidate otherwise.
- The palette is stated twice per side. The duplication is deliberate — the
  alternative (`light-dark()` everywhere, or a build step) rewrites every
  token for one feature — and `TestAppCSSThemeOverridesMatchThePalettes`
  keeps each copy identical to its source, so a palette change lands once and
  is copied once.
- The browser tab's `theme-color` stays keyed to `prefers-color-scheme`; a
  forced theme can disagree with the tab chrome's tint. Fixing that needs
  client script, which this decision declines; the tint mismatch is cosmetic
  and confined to the browser frame.
- Unauthenticated surfaces (sign-in, error) render no `data-theme` and follow
  the OS, as they always have.
