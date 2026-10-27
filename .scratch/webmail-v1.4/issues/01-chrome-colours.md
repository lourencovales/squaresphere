# 01: chrome colours — `theme-color` in both documents, manifest to everforest

**Type:** task
**Status:** open
**Blocked by:** —
**Read first:** [`../spec.md`](../spec.md#decisions) (decisions 1, 2, 5) and
[`../brief.md`](../brief.md#file-ownership)

## Context

`templates/base.html`, `static/offline.html` and `static/manifest.webmanifest` all still name
`#2b6cb0`, the placeholder blue from before the palette existed. ADR-0016 decision 8 deferred
them on purpose. The result today is a blue tab strip, a blue PWA title bar and a blue splash
screen around an everforest app.

The `--bg` tokens in `static/app.css` are `#f4f0d9` (light `:root`) and `#232a2e` (dark block).
Those are the values the chrome must carry, and the test must read them from the sheet so a
future palette change cannot leave the head behind.

## Work

**`templates/base.html` (head only)** — replace the single meta with two, in this order:

```html
<meta name="theme-color" content="#232a2e">
<meta name="theme-color" content="#f4f0d9" media="(prefers-color-scheme: light)">
```

The un-scoped meta comes first so a browser that ignores the `media` attribute still gets the
dark default; the light one follows and wins only when the media query matches. Do not touch
`color-scheme`, the manifest link, the icon links or anything below the head.

**`static/offline.html`** — the same two metas, same order. This document is served from the
service worker's cache and is not templated, so it carries its own copy.

**`static/manifest.webmanifest`** — `background_color` and `theme_color` both become
`#232a2e`. Leave `name`, `short_name`, `start_url`, `scope`, `display` and the icon block
exactly as they are.

**`internal/server/branding_test.go` (new, package `server_test`)** — derive the expected
values from the served `static/app.css` (light `:root --bg`, dark block `--bg`) and assert:

1. `GET /login` carries two `theme-color` metas, the un-scoped one equal to the dark `--bg`,
   the scoped one equal to the light `--bg` with `media="(prefers-color-scheme: light)"`, in
   that source order;
2. the same for the offline document, fetched directly from disk if it is not routed — if it
   is served by the app, fetch it; otherwise read `static/offline.html` and parse it;
3. the served manifest's `theme_color` and `background_color` both equal the dark `--bg`;
4. no served document, manifest or icon-adjacent markup names `#2b6cb0`.

Reuse the `get()` helper from `assets_test.go`. Parse the palette with the same regex shape the
contrast gate uses rather than a second hand-rolled parser, or keep a local helper if the gate's
functions are not reusable from this package.

## Acceptance criteria

1. Both documents carry the two metas in the required order, with values taken from the
   `--bg` tokens.
2. The manifest names `#232a2e` for both colours and every other manifest field is unchanged.
3. The new test fails if either token changes without the chrome changing with it, and the
   existing `TestManifestServedAndValid` / `TestBaseIncludesPWAAssets` still pass untouched.
4. No occurrence of `#2b6cb0` remains in a served resource.
5. `gofmt -l .`, `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `go test ./...` pass; the
   contrast gate and `TestDesignMDMatchesAppCSS` stay green.

## Tests (drive with `tdd`)

Seams: `internal/server/branding_test.go` via the `get()` helper. Write the failing assertion
first — the current head has one blue meta, so the two-meta assertion must fail before the
markup changes.

## Evidence

The test output showing the two metas and the manifest colours, plus a one-line note on what a
browser without `media` support falls back to.
