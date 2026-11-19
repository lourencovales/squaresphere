# Ticket 04 — phone density: implementation pass

**Status:** implemented, uncommitted (tree was clean at `ff1efef`).
**Ticket:** `.scratch/webmail-v1.10/issues/04-phone-density.md` (Status stays
`open`; the reviewer resolves it).

## The change

Five files. No fifth `z-index` (`grep -c z-index: static/app.css` is still 4),
no new token, no shadow, no transition.

`templates/partials/mail.html`

- The quick filter is wrapped in `<details class="list-filters" open>` with a
  `<summary>Filter</summary>`. The form itself is untouched: same
  `action="/mail"`, same `hx-get`/`hx-target`/`hx-swap`/`hx-trigger`/
  `hx-indicator`, same hidden `folder`/`refine` fields, same label, field,
  chips and `noscript` button. `data-filter-active` is rendered while
  `.Messages.Filtering` is set.

`static/app.css`

- Base rule `.list-filters > summary { display: none }`: above the breakpoint
  the disclosure has no summary at all, so the desktop shows the criteria with
  the same markup as before and no click — the `open` attribute is already on
  the element, so CSS has nothing to force.
- Inside the one `@media (max-width: 48rem)` block: the summary becomes a
  control-height row (`min-height: var(--control-height-touch)`,
  `border-control` edge, `surface-muted` fill, `cursor: pointer`), and when open
  it takes `margin-bottom: var(--space-2)` so it heads the criteria.
- Same query: `.mail-toolbar` trades its `0.4rem 0.5rem` literals for
  `var(--space-1)`/`var(--space-2)` and takes
  `min-height: var(--control-height-touch)` with `padding: 0 var(--space-2)`.
- Same query: `.folder-pane` becomes one flex row, `.folder-list` takes
  `flex: 1 1 auto`/`min-width: 0`, and `.folder-quota` becomes a trailing
  `flex: 0 0 auto`, `flex-direction: row`, `margin-top: 0` segment. Its phone
  `0.25rem 0.4rem` padding and the strip's `0.35rem` gap become ladder rungs.

`static/nav.js` (the sheet's existing progressive-enhancement line, extended —
the one place a phone-only state is set)

- `collapse()` now closes `.list-filters` as it already closed
  `.search-filters`, keyed to the same `(max-width: 48rem)` query.
- `adjust()` re-runs on `htmx:after:settle`, because a folder switch replaces
  `#main` and would otherwise hand the phone back the open block.
- A capturing `toggle` listener records a user's own opening as
  `data-open-by-user`, so a refinement settle cannot close the chips under the
  user; `data-filter-active` counts as the same intent. A swap that replaces the
  element drops both markers, so a fresh page starts closed again.

`internal/server/mail_density_css_test.go` (red first)

- `TestAppCSSPhoneCollapsesTheFilterCriteria`,
  `TestAppCSSPhoneFoldsTheQuotaIntoTheFolderStrip`,
  `TestAppCSSPhoneCompressesTheChrome`,
  `TestNavScriptClosesTheFilterDisclosureOnAPhone`.

`internal/server/mail_density_internal_test.go` (new, red first)

- `TestMailHeaderFoldsTheQuickFilterBehindADisclosure` (details wraps the whole
  form, summary first, rendered `open`, not marked active when unfiltered),
  `TestMailHeaderMarksTheFilterDisclosureWhileFiltering`
  (`open data-filter-active`).

`internal/server/layout_grammar_css_test.go` (one helper, co-edited)

- `phoneControlRule` found the phone control-scale block by the first
  `min-height: var(--control-height-touch)` in the sheet. The title card and the
  disclosure summary now state that step and sit earlier, so it found the mail
  block instead. It now locates the block by its own `.bulk-actions button`
  child, which only the scale query has. Every assertion is unchanged.

## What was deliberately not done

- The Design section's `display: none` on `.quick-filter-label`: the four-point
  mechanism keeps the caption, field, chips and `noscript` button intact behind
  the disclosure instead of deleting the text-search field at phone width.
- Point 2's count half. The quota folds into the folder strip; `.mail-count-row`
  still owns a band. It is rendered inside the htmx-swapped `#message-list`, so
  moving it into `.mail-toolbar` means either taking it out of the swap (stale
  on every refinement unless an `hx-swap-oob` count update is added — a new
  mechanism, and it would move the count on the desktop too) or hiding it on the
  phone (information loss). Neither was invented; the fold target is met
  without it.

## Measured

PIL background-differenced scanlines on the capture tool's full-page PNGs, with
the 44px row pitch read off consecutive sender-ink runs.

| image | chrome above row 1 | rows fully inside 811px |
| --- | --- | --- |
| `/tmp/t04-before/mail-390x844-light.png` | **295px** (ink 312–322) | 11 |
| `/tmp/t04-after/mail-390x844-light.png` | **200px** (ink 217–227) | 13 |
| `/tmp/t04-before/mail-390x844-dark.png` | 295px | 11 |
| `/tmp/t04-after/mail-390x844-dark.png` | 200px | 13 |

811px is the fold above the pinned footer band (its rule is at y 811 on both
captures). Fourteen rows fit the raw 844px fold; the 14th is clipped 5px by the
footer band. The v1.9 audit's 345px is not reproducible at this HEAD — tickets
01–03 removed 50px of it — but its ~11 rows are, so 295 → 200 is the honest
comparison.

Bands on `mail-390x844-light.png`: title card 59→46 (y 8–66 → 8–53), folder card
69→42 (y 75–143 → 62–103), mail-pane top 152→112. Full-page height 2546→2451.

Desktop: `/tmp/t04-before/mail-1440x900-light.png` and
`/tmp/t04-after/mail-1440x900-light.png` have identical ink run lists above the
rows and the same **178px** chrome above row 1; the caption "Filter", the field
and the three chips are on screen with no summary. Same in `-dark`.

Open state (not clicked — `tools/browser-smoke` has no click harness): captured
through a local passthrough proxy that rewrites `GET /mail` to
`/mail?folder=INBOX&unread=1`, i.e. the server's own `data-filter-active` path,
into `/tmp/t04-open/mail-390x844-{light,dark}.png`: chrome **307px**, "Unread"
checked, the search field and the "Attachments" chip reachable,
"50 messages · 50 matches" and "Clear filter" rendered. Opening the disclosure
costs the phone today's density, which is the intended trade.

## Gate, in order

| step | result |
| --- | --- |
| `go test -count=1 ./internal/server/` | **exit 0** |
| `gofmt -l .` | **exit 0**, no output |
| `CGO_ENABLED=0 go build ./...` | **exit 0** |
| `go vet ./...` | **exit 0** |
| `go test -count=1 ./...` | **exit 0** — 30 packages ok, `tests/integration` 47.99s |

The SMTP certificate on `mail.assilvestrar.club:587` is renewed, so
`TestDevEnvironmentSMTP`, `TestSendRoundTrip` and
`TestComposeSendCopiesToSentFolder` pass and are no longer an environmental
exception:

```
sha256 Fingerprint=76:CC:45:C0:41:F8:0B:C1:DF:99:79:B4:A3:EB:4C:A2:F2:16:E2:FF:D1:3E:C1:BC:CE:CE:2A:0E:10:57:66:F9
notBefore=Nov 16 18:35:49 2026 GMT
notAfter=Feb 14 18:35:48 2027 GMT
```

Immediately after the root suite: `scripts/seed-mail.sh test1` appended 50
messages and IMAP reports `MESSAGES 50`.

## Not measured

- A click on the summary, a folder switch, and a refinement settle: the
  behaviour is asserted only in `TestNavScriptClosesTheFilterDisclosureOnAPhone`
  (source shape), not in a browser.
- The quota-*available* layout: the reference server advertises no `QUOTA`, so
  "Quota unavailable" is the only rendered path.
- The bulk-action bar (untouched, still not baselined).

Captures came from a build of this tree served on `127.0.0.1:8093`; `:8080` was
never touched.
